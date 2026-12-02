"""Exercise the single Go binary with independent vendor-format fixtures."""
import hashlib
import json
import os
from pathlib import Path
import struct
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
HEADER, FACTORY, CAPACITY = 0x30800, 0x200000, 0x1000000


def boot_record(raw):
    # Independent fixture: standard SHA256 padding, then the raw-code digest.
    zeros = (55 - len(raw)) % 64
    return raw + b'\x80' + bytes(zeros) + struct.pack('>Q', len(raw) * 8) + hashlib.sha256(raw).digest()


def region(ub_size, vendor=False):
    raw = b'U' * ub_size
    if vendor:
        prefix = b'U-Boot 2015.07 rtkspi'
        raw = prefix + raw[len(prefix):]
    ub = boot_record(raw)
    sizes = [600, len(ub), 600]
    plain = struct.pack('<III', *(n - 520 for n in sizes)) + bytes(52)
    plain += hashlib.sha256(plain).digest()
    header = subprocess.check_output(['openssl', 'enc', '-aes-128-ecb', '-nopad',
                                      '-K', bytes(16).hex()], input=plain)
    return bytes(HEADER) + header + b'H' * 600 + ub + b'F' * 600


class SpiUpdateTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.build = tempfile.TemporaryDirectory()
        cls.tool = Path(os.getenv('SPI_TOOL', str(Path(cls.build.name) / 'bpi-m4-spi')))
        if os.getenv('SPI_TOOL'):
            return
        subprocess.run(['go', 'build', '-buildvcs=false', '-trimpath', '-ldflags=-s -w',
                        '-o', str(cls.tool), './cmd/bpi-m4-spi'], cwd=ROOT,
                       env=dict(os.environ, CGO_ENABLED='0', GOTOOLCHAIN='local'), check=True)

    @classmethod
    def tearDownClass(cls):
        cls.build.cleanup()

    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.path = Path(self.temp.name)
        old = region(9000)
        self.original = b'\xff' * 0x30000 + b'P' * 0x800 + old[HEADER:]
        self.original += b'\xa5' * (CAPACITY - len(self.original))
        for name in ['a', 'b']:
            (self.path / name).write_bytes(self.original)
        (self.path / 'candidate').write_bytes(region(3000))
        (self.path / 'key').write_bytes(bytes(16))
        self.stage = self.path / 'stage'
        self.stage.mkdir()

    def run_tool(self, *args, ok=True):
        result = subprocess.run([str(self.tool), 'image'] + list(map(str, args)), capture_output=True, text=True)
        if ok:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
        return result

    def prepare(self, erase=4096, ok=True):
        return self.run_tool('prepare', self.path / 'a', self.path / 'b',
                             self.path / 'candidate', self.path / 'key', erase, self.stage, ok=ok)

    def test_forward_restore_and_real_erase_bounds(self):
        result = self.prepare()
        target = (self.stage / 'TARGET.BIN').read_bytes()
        end = len(region(3000))
        self.assertEqual(target[:HEADER], self.original[:HEADER])
        self.assertEqual(target[end:], self.original[end:])
        start, count = map(int, result.stdout.split())
        self.assertEqual(start, 0x30000)
        self.assertEqual(start + count, (end + 4095) // 4096 * 4096)
        restore = self.path / 'restore'
        restore.mkdir()
        self.run_tool('restore', self.stage / 'TARGET.BIN', self.stage / 'TARGET.BIN',
                      self.stage / 'ORIGINAL.BIN', self.path / 'key', 4096, restore)
        self.assertEqual((restore / 'TARGET.BIN').read_bytes(), self.original)
        self.assertEqual((restore / 'ORIGINAL.BIN').read_bytes(), target)
        self.assertEqual((self.stage / 'ORIGINAL.BIN').stat().st_mode & 0o777, 0o600)

    def test_larger_payload_noop_and_64k_geometry(self):
        (self.path / 'candidate').write_bytes(region(18000))
        result = self.prepare(65536)
        start, count = map(int, result.stdout.split())
        self.assertEqual(start, 0x30000)
        self.assertEqual((start + count) % 65536, 0)
        self.assertGreaterEqual(start + count, len(region(18000)))
        result = self.run_tool('check', self.path / 'a', self.path / 'a', self.path / 'key', 4096)
        self.assertEqual(result.stdout, '196608 0\n')

    def test_reject_bad_captures_and_nonregular_files(self):
        for data in [self.original[:-1], b'X' * CAPACITY]:
            (self.path / 'b').write_bytes(data)
            self.prepare(ok=False)
        (self.path / 'b').unlink()
        (self.path / 'b').symlink_to(self.path / 'a')
        self.prepare(ok=False)
        self.run_tool('check', '/dev/null', self.path / 'a', self.path / 'key', 4096, ok=False)
        (self.path / 'b').unlink()
        os.mkfifo(self.path / 'b')
        self.prepare(ok=False)

    def test_reject_wrong_ddr_fsbl_corrupt_header_and_factory_overlap(self):
        for offset, reason in [(HEADER + 10, 'digest'), (HEADER + 96, 'DDR'),
                               (len(region(9000)) - 1, 'FSBL')]:
            damaged = bytearray(self.original)
            damaged[offset] ^= 1
            for name in ['a', 'b']:
                (self.path / name).write_bytes(damaged)
            self.assertIn(reason, self.prepare(ok=False).stderr)
        for name in ['a', 'b']:
            (self.path / name).write_bytes(self.original)
        (self.path / 'candidate').write_bytes(region(FACTORY))
        self.prepare(ok=False)
        (self.path / 'candidate').write_bytes(region(3000)[:-1])
        self.prepare(ok=False)

    def test_check_rejects_protected_changes_bad_geometry_and_output_reuse(self):
        self.prepare()
        target = (self.stage / 'TARGET.BIN').read_bytes()
        for offset in [0, 0x30000, FACTORY, CAPACITY - 1]:
            damaged = bytearray(target)
            damaged[offset] ^= 1
            (self.path / 'bad').write_bytes(damaged)
            self.run_tool('check', self.path / 'a', self.path / 'bad', self.path / 'key', 4096, ok=False)
        for erase in [0, 2048, 5000, 131072, '4096junk', '-4096']:
            self.run_tool('check', self.path / 'a', self.path / 'a', self.path / 'key', erase, ok=False)
        self.prepare(ok=False)

    def test_private_vendor_writer_and_bounded_handoff(self):
        vendor = region(9000, vendor=True)
        (self.path / 'vendor').write_bytes(vendor + b'\xa5' * (CAPACITY - len(vendor)))
        template = bytearray(76)
        struct.pack_into('<II', template, 12, 0xd2800002, 0xf2a00002)
        (self.path / 'template').write_bytes(template)
        self.run_tool('recovery', self.path / 'vendor', self.path / 'key', self.path / 'template', self.stage)
        writer = (self.stage / 'SPIWR.BIN').read_bytes()
        self.assertEqual(writer, vendor[HEADER + 96 + 600:-600])
        words = struct.unpack_from('<II', (self.stage / 'SPIHAND.BIN').read_bytes(), 12)
        self.assertEqual(words, (0xd2800002 | (len(writer) << 5), 0xf2a00002))
        other = self.path / 'other'
        other.mkdir()
        result = self.run_tool('recovery', self.path / 'a', self.path / 'key', self.path / 'template', other, ok=False)
        self.assertEqual(result.returncode, 4)
        self.assertEqual(list(other.iterdir()), [])
        invalid = bytearray(vendor.replace(b'U-Boot 2015.07', b'U-Boot 2015.0X'))
        boot_start = HEADER + 96 + 600
        invalid[-632:-600] = hashlib.sha256(invalid[boot_start:boot_start + 9000]).digest()
        (self.path / 'vendor').write_bytes(invalid + b'\xa5' * (CAPACITY - len(invalid)))
        result = self.run_tool('recovery', self.path / 'vendor', self.path / 'key', self.path / 'template', other, ok=False)
        self.assertEqual(result.returncode, 4)
        self.assertEqual(list(other.iterdir()), [])

    def extracted_bundle(self):
        import shutil
        bundle = self.path / 'bundle'
        fw = bundle / 'usr/lib/bpi-m4/spi/2GB'
        fw.mkdir(parents=True)
        (bundle / 'usr/bin').mkdir()
        shutil.copy2(self.tool, bundle / 'usr/bin/bpi-m4-spi')
        loader = bytearray(b'U' * 3000)
        struct.pack_into('<I', loader, 0, 0x1400000a)
        marker = b'U-Boot 2027.01-rc3 BOPOHA/BPI-M4-SPI BPI_M4_SPI_BOOT'
        loader[100:100 + len(marker)] = marker
        loader = boot_record(loader)
        (fw / 'uboot.bin').write_bytes(loader)
        def record(data):
            return {'bytes': len(data), 'sha256': hashlib.sha256(data).hexdigest()}
        (fw / 'compatibility.json').write_text(json.dumps({
            'format': 'bpi-m4-spi-loader-v1', 'ram_gib': 2,
            'ddr': record(b'H' * 600), 'fsbl': record(b'F' * 600),
            'loader': record(loader)}) + '\n')
        (fw / 'header-key.bin').write_bytes(bytes(16))
        (fw / 'build-info').write_text('repository=BOPOHA/BPI-M4-SPI\nrevision=fixture\nram_gib=2\n')
        (fw.parent / 'SPICRC.BIN').write_bytes(bytes(88))
        template = bytearray(76)
        struct.pack_into('<II', template, 12, 0xd2800002, 0xf2a00002)
        (fw.parent / 'handoff-template.bin').write_bytes(template)
        for directory, files in [(fw.parent, fw.parent),
                                 (bundle / 'usr/share/bpi-m4-spi-tools', bundle / 'usr/bin')]:
            directory.mkdir(parents=True, exist_ok=True)
            names = sorted(str(p.relative_to(bundle)) for p in files.rglob('*')
                           if p.is_file() and p.name != 'SHA256SUMS')
            (directory / 'SHA256SUMS').write_bytes(subprocess.check_output(['sha256sum']+names, cwd=bundle))
        return bundle

    def board_command(self, bundle, *args, ok=True):
        # No external utilities are available to the program at runtime.
        result = subprocess.run([str(bundle / 'usr/bin/bpi-m4-spi')]+list(map(str, args)),
                                env=dict(os.environ, PATH='/nonexistent'), capture_output=True, text=True)
        if ok:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
        return result

    def prepare_board(self, bundle, work, *options):
        return self.board_command(bundle, *options, 'prepare-files', '2', self.path / 'a',
                                  self.path / 'b', '4096', work)

    def test_first_install_unpacked_rpm_and_native_uart_instructions(self):
        import zlib
        bundle = self.extracted_bundle()
        work = self.path / 'first-install'
        self.prepare_board(bundle, work)
        self.assertEqual((work / 'stage/ORIGINAL.BIN').read_bytes(), self.original)
        self.assertEqual((work / 'stage/TARGET.BIN').stat().st_size, CAPACITY)
        self.assertEqual(work.stat().st_mode & 0o777, 0o700)
        self.assertEqual((work / 'stage/TARGET.BIN').stat().st_mode & 0o777, 0o600)
        start, count = map(int, (work / 'stage/SPAN').read_text().split())
        commands = (work / 'recovery/UART-RAM.txt').read_text()
        self.assertIn(f'rtkspi erase 0x{start:x} 0x{count:x}', commands)
        self.assertIn(f'rtkspi write 0x{start:x} 0x{0x24000000+start:x} 0x{count:x}', commands)
        crc = zlib.crc32((work / 'stage/TARGET.BIN').read_bytes())
        self.assertIn(f'CRC32 {crc:08x}', commands)
        for directory in [work, work / 'stage', work / 'recovery']:
            subprocess.run(['sha256sum', '--check', '--strict', 'SHA256SUMS'], cwd=directory,
                           stdout=subprocess.DEVNULL, check=True)
        for file in [bundle / 'usr/lib/bpi-m4/spi/2GB/uboot.bin', bundle / 'usr/bin/bpi-m4-spi']:
            saved = file.read_bytes()
            file.write_bytes(saved+b'changed')
            bad = self.path / 'rejected'
            self.board_command(bundle, 'prepare-files', '2', self.path / 'a', self.path / 'b',
                               '4096', bad, ok=False)
            self.assertFalse(bad.exists())
            restored = file.with_name(file.name + '.restored')
            restored.write_bytes(saved)
            restored.chmod(file.stat().st_mode & 0o777)
            restored.replace(file)

    def test_loader_only_package_retains_board_components(self):
        bundle = self.extracted_bundle()
        fw = bundle / 'usr/lib/bpi-m4/spi/2GB'
        self.assertFalse((fw / 'boot.bin').exists())
        loader = (fw / 'uboot.bin').read_bytes()
        self.assertNotIn(b'H' * 600, loader)
        self.assertNotIn(b'F' * 600, loader)
        work = self.path / 'loader-only'
        self.prepare_board(bundle, work)
        target = (work / 'stage/TARGET.BIN').read_bytes()
        start = HEADER + 96
        self.assertEqual(target[:HEADER], self.original[:HEADER])
        self.assertEqual(target[start:start + 600], b'H' * 600)
        self.assertEqual(target[start + 600:start + 600 + len(loader)], loader)
        self.assertEqual(target[start + 600 + len(loader):start + 1200 + len(loader)], b'F' * 600)
        self.assertEqual(target[FACTORY:], self.original[FACTORY:])

    def test_board_metadata_rejects_wrong_ram_ddr_fsbl_and_format(self):
        bundle = self.extracted_bundle()
        fw = bundle / 'usr/lib/bpi-m4/spi/2GB'
        path = fw / 'compatibility.json'
        original = json.loads(path.read_text())
        for field in ('ram_gib', 'ddr', 'fsbl', 'loader', 'format', 'unknown'):
            metadata = dict(original)
            if field == 'ram_gib': metadata[field] = 1
            elif field == 'format': metadata[field] = 'unsupported'
            elif field == 'unknown': metadata[field] = True
            else: metadata[field] = {'bytes': original[field]['bytes'], 'sha256': '0' * 64}
            path.write_text(json.dumps(metadata) + '\n')
            sums = fw.parent / 'SHA256SUMS'
            names = sorted(str(p.relative_to(bundle)) for p in fw.parent.rglob('*')
                           if p.is_file() and p.name != 'SHA256SUMS')
            sums.write_bytes(subprocess.check_output(['sha256sum'] + names, cwd=bundle))
            work = self.path / ('bad-' + field)
            self.board_command(bundle, 'prepare-files', '2', self.path / 'a', self.path / 'b',
                               4096, work, ok=False)
            self.assertFalse(work.exists())

    def test_known_original_skips_backup_and_rollback_uses_reference(self):
        bundle = self.extracted_bundle()
        work = self.path / 'known'
        opts = ['--original', self.path / 'a', '--original-sha256', hashlib.sha256(self.original).hexdigest()]
        result = self.prepare_board(bundle, work, *opts)
        self.assertIn('no new chip backup', result.stdout)
        self.assertFalse((work / 'stage/ORIGINAL.BIN').exists())
        self.assertTrue((work / 'stage/ORIGINAL_REF').exists())
        target = work / 'stage/TARGET.BIN'
        back = self.path / 'rollback'
        self.board_command(bundle, 'rollback-files', work / 'stage', target, target, '4096', back)
        self.assertEqual((back / 'stage/TARGET.BIN').read_bytes(), self.original)
        # A reference changed after preparation must reject rollback before staging.
        (self.path / 'a').write_bytes(b'X'+self.original[1:])
        self.board_command(bundle, 'rollback-files', work / 'stage', target, target, '4096',
                           self.path / 'bad-reference', ok=False)
        self.assertFalse((self.path / 'bad-reference').exists())

    def test_unknown_original_keeps_backup_and_wrong_hash_rejects(self):
        bundle = self.extracted_bundle()
        changed = bytearray(self.original)
        changed[-1] ^= 1
        ref = self.path / 'other-original'
        ref.write_bytes(changed)
        opts = ['--original', ref, '--original-sha256', hashlib.sha256(changed).hexdigest()]
        work = self.path / 'unknown'
        self.prepare_board(bundle, work, *opts)
        self.assertEqual((work / 'stage/ORIGINAL.BIN').read_bytes(), self.original)
        self.assertFalse((work / 'stage/ORIGINAL_REF').exists())
        self.board_command(bundle, '--original', ref, '--original-sha256', '0'*64,
                           'prepare-files', '2', self.path / 'a', self.path / 'b', '4096',
                           self.path / 'bad-hash', ok=False)
        self.assertFalse((self.path / 'bad-hash').exists())

    def test_stage_corruption_and_duplicate_checksums_reject_rollback(self):
        bundle = self.extracted_bundle()
        work = self.path / 'stage-validation'
        self.prepare_board(bundle, work)
        target = work / 'stage/TARGET.BIN'
        sums = work / 'stage/SHA256SUMS'
        saved = sums.read_bytes()
        for damaged in [saved.splitlines(keepends=True)[0], saved+saved.splitlines(keepends=True)[0]]:
            sums.write_bytes(damaged)
            self.board_command(bundle, 'rollback-files', work / 'stage', target, target, '4096',
                               self.path / 'bad-stage', ok=False)
        sums.write_bytes(saved)
        target.write_bytes(b'changed')
        self.board_command(bundle, 'rollback-files', work / 'stage', target, target, '4096',
                           self.path / 'bad-stage', ok=False)
        self.assertFalse((self.path / 'bad-stage').exists())

    def test_hash_verified_original_full_image_restore(self):
        bundle = self.extracted_bundle()
        work = self.path / 'forward'
        self.prepare_board(bundle, work)
        target = work / 'stage/TARGET.BIN'
        back = self.path / 'original-restore'
        self.board_command(bundle, '--original', self.path / 'a', '--original-sha256',
                           hashlib.sha256(self.original).hexdigest(), 'restore-original-files',
                           '2', target, target, '4096', back)
        self.assertEqual((back / 'stage/TARGET.BIN').read_bytes(), self.original)

    def test_vendor_loader_repacked_with_retained_ddr_fsbl(self):
        bundle = self.extracted_bundle()
        loader = bytearray(b'V'*10000)
        struct.pack_into('<I', loader, 0, 0x1400000a)
        loader[100:119] = b'U-Boot 2015.07 rtkspi'
        ref = self.path / 'vendor-loader'
        ref.write_bytes(loader)
        work = self.path / 'vendor-restore'
        self.board_command(bundle, '--original', ref, '--original-sha256', hashlib.sha256(loader).hexdigest(),
                           'restore-original-files', '2', self.path / 'a', self.path / 'b', '4096', work)
        loader = boot_record(loader)
        target = (work / 'stage/TARGET.BIN').read_bytes()
        start = HEADER+96+600
        self.assertEqual(target[start:start+len(loader)], loader)
        self.assertEqual(target[:HEADER], self.original[:HEADER])
        self.assertEqual(target[FACTORY:], self.original[FACTORY:])
        self.assertEqual(target[start+len(loader):start+len(loader)+600], b'F'*600)
        header = subprocess.check_output(['openssl', 'enc', '-d', '-aes-128-ecb', '-nopad',
                                         '-K', bytes(16).hex()], input=target[HEADER:HEADER+96])
        self.assertEqual(struct.unpack_from('<III', header), (80, len(loader)-520, 80))
        self.assertEqual(header[64:], hashlib.sha256(header[:64]).digest())
        self.assertEqual((work / 'recovery/SPIWR.BIN').read_bytes(), loader)


    def test_rejects_boot_record_corruption_before_staging(self):
        valid = (self.path / 'candidate').read_bytes()
        start = HEADER + 96 + 600
        for offset in [start + 10, start + 3000, len(valid) - 601, len(valid) - 640]:
            damaged = bytearray(valid)
            damaged[offset] ^= 1
            (self.path / 'candidate').write_bytes(damaged)
            self.assertIn('U-Boot SHA256', self.prepare(ok=False).stderr)
            self.assertEqual(list(self.stage.iterdir()), [])
        # The image command uses the same validation as MTD apply.
        (self.path / 'candidate').write_bytes(valid)
        self.prepare()
        target = bytearray((self.stage / 'TARGET.BIN').read_bytes())
        target[start + 10] ^= 1
        (self.path / 'bad').write_bytes(target)
        self.assertIn('U-Boot SHA256', self.run_tool(
            'check', self.path / 'a', self.path / 'bad', self.path / 'key', 4096, ok=False).stderr)
        self.run_tool('check', self.path / 'bad', self.path / 'bad', self.path / 'key', 4096, ok=False)

    def test_package_checksums_cannot_replace_boot_record_validation(self):
        bundle = self.extracted_bundle()
        fw = bundle / 'usr/lib/bpi-m4/spi/2GB'
        valid = (fw / 'uboot.bin').read_bytes()
        raw = valid[:3000]
        damaged = bytearray(valid)
        damaged[200] ^= 1
        for index, loader in enumerate([raw, damaged]):
            (fw / 'uboot.bin').write_bytes(loader)
            metadata = json.loads((fw / 'compatibility.json').read_text())
            metadata['loader'] = {'bytes': len(loader), 'sha256': hashlib.sha256(loader).hexdigest()}
            (fw / 'compatibility.json').write_text(json.dumps(metadata) + '\n')
            names = sorted(str(p.relative_to(bundle)) for p in fw.parent.rglob('*')
                           if p.is_file() and p.name != 'SHA256SUMS')
            (fw.parent / 'SHA256SUMS').write_bytes(subprocess.check_output(['sha256sum'] + names, cwd=bundle))
            work = self.path / f'invalid-record-{index}'
            result = self.board_command(bundle, 'prepare-files', '2', self.path / 'a', self.path / 'b',
                                        '4096', work, ok=False)
            self.assertIn('U-Boot SHA256', result.stderr)
            self.assertFalse(work.exists())


    def test_rollback_rejects_invalid_boot_record_with_matching_manifest(self):
        bundle = self.extracted_bundle()
        work = self.path / 'rollback-validation'
        self.prepare_board(bundle, work)
        stage = work / 'stage'
        original = bytearray((stage / 'ORIGINAL.BIN').read_bytes())
        original[HEADER + 96 + 600 + 100] ^= 1
        (stage / 'ORIGINAL.BIN').write_bytes(original)
        names = ['ORIGINAL.BIN', 'TARGET.BIN', 'SPAN', 'RAM']
        (stage / 'SHA256SUMS').write_bytes(subprocess.check_output(['sha256sum'] + names, cwd=stage))
        rejected = self.path / 'invalid-rollback'
        result = self.board_command(bundle, 'rollback-files', stage, stage / 'TARGET.BIN',
                                    stage / 'TARGET.BIN', '4096', rejected, ok=False)
        self.assertIn('U-Boot SHA256', result.stderr)
        self.assertFalse(rejected.exists())

    def test_vendor_packed_record_is_not_packed_twice(self):
        bundle = self.extracted_bundle()
        raw = bytearray(b'V' * 551808)
        struct.pack_into('<I', raw, 0, 0x1400000a)
        raw[100:119] = b'U-Boot 2015.07 rtkspi'
        loader = boot_record(raw)
        self.assertEqual(len(loader), 551904)
        ref = self.path / 'packed-vendor'
        ref.write_bytes(loader)
        work = self.path / 'packed-vendor-restore'
        self.board_command(bundle, '--original', ref, '--original-sha256', hashlib.sha256(loader).hexdigest(),
                           'restore-original-files', '2', self.path / 'a', self.path / 'b', '4096', work)
        target = (work / 'stage/TARGET.BIN').read_bytes()
        start = HEADER + 96 + 600
        self.assertEqual(target[start:start + len(loader)], loader)
        self.assertEqual(target[start + len(loader):start + len(loader) + 600], b'F' * 600)

    def test_native_crc_without_new_coreutils_algorithm(self):
        import zlib
        result = self.run_tool('crc', self.path / 'a')
        self.assertEqual(result.stdout.strip(), f'{zlib.crc32(self.original):08x}')
        self.run_tool('crc', '/dev/null', ok=False)
