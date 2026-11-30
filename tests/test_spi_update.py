"""Run the native image helper and actual Bash programming loop on fake NOR."""
import hashlib
import os
from pathlib import Path
import shlex
import struct
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
HEADER, FACTORY, CAPACITY = 0x30800, 0x200000, 0x1000000


def region(ub_size, vendor=False):
    sizes = [600, ub_size, 600]
    plain = struct.pack('<III', *(n - 520 for n in sizes)) + bytes(52)
    plain += hashlib.sha256(plain).digest()
    header = subprocess.check_output(['openssl', 'enc', '-aes-128-ecb', '-nopad',
                                      '-K', bytes(16).hex()], input=plain)
    ub = b'U' * ub_size
    if vendor:
        prefix = b'U-Boot 2015.07 rtkspi'
        ub = prefix + ub[len(prefix):]
    return bytes(HEADER) + header + b'H' * 600 + ub + b'F' * 600


class SpiUpdateTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.build = tempfile.TemporaryDirectory()
        cls.tool = Path(os.getenv('SPI_IMAGE_TOOL', str(Path(cls.build.name) / 'image-tool')))
        if os.getenv('SPI_IMAGE_TOOL'):
            return
        subprocess.run(['go', 'build', '-buildvcs=false', '-trimpath', '-ldflags=-s -w',
                        '-o', str(cls.tool), './cmd/bpi-m4-spi-image'], cwd=ROOT,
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
        result = subprocess.run([str(self.tool)] + list(map(str, args)), capture_output=True, text=True)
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
        self.assertEqual(writer, vendor[HEADER + 96 + 600:HEADER + 96 + 600 + 9000])
        words = struct.unpack_from('<II', (self.stage / 'SPIHAND.BIN').read_bytes(), 12)
        self.assertEqual(words, (0xd2800002 | (9000 << 5), 0xf2a00002))
        other = self.path / 'other'
        other.mkdir()
        result = self.run_tool('recovery', self.path / 'a', self.path / 'key', self.path / 'template', other, ok=False)
        self.assertEqual(result.returncode, 4)
        self.assertEqual(list(other.iterdir()), [])
        invalid = vendor.replace(b'U-Boot 2015.07', b'U-Boot 2015.0X')
        (self.path / 'vendor').write_bytes(invalid + b'\xa5' * (CAPACITY - len(invalid)))
        result = self.run_tool('recovery', self.path / 'vendor', self.path / 'key', self.path / 'template', other, ok=False)
        self.assertEqual(result.returncode, 4)
        self.assertEqual(list(other.iterdir()), [])

    def fake_loop(self, fault='', mismatch=False):
        self.prepare()
        tools = self.path / 'tools'
        tools.mkdir()
        chip = self.path / 'chip'
        chip.write_bytes(self.original)
        fixture = '''#!/usr/bin/python3
import os,pathlib,sys
chip=pathlib.Path(os.environ['CHIP'])
log=pathlib.Path(os.environ['LOG'])
name=pathlib.Path(sys.argv[0]).name
with log.open('a') as f:f.write(name+' '+repr(sys.argv[1:])+'\\n')
if name=='mtd_debug':
 assert sys.argv[1:5]==['read',os.environ['CHIP'],'0','16777216']
 data=chip.read_bytes()
 if os.environ.get('MISMATCH') and log.read_text().count('mtd_debug')==2:data=b'X'+data[1:]
 pathlib.Path(sys.argv[5]).write_bytes(data)
else:
 assert sys.argv[1:3]==['-p','-v']
 data=pathlib.Path(sys.argv[3]).read_bytes()
 fault=os.environ.get('FAULT','')
 if fault=='always' or fault in ['once','verify'] and log.read_text().count('flashcp')==1:
  chip.write_bytes(data[:10000]+b'X'+data[10001:])
  sys.exit(0 if fault=='verify' else 1)
 chip.write_bytes(data)
'''
        for name in ['mtd_debug', 'flashcp']:
            (tools / name).write_text(fixture)
            (tools / name).chmod(0o755)
        firmware = self.path / 'firmware/2GB'
        firmware.mkdir(parents=True)
        (firmware / 'header-key.bin').write_bytes(bytes(16))
        script = (ROOT / 'scripts/bpi-m4-spi').read_text().rsplit('main "$@"', 1)[0]
        runner = self.path / 'loop'
        # Override paths only in the test harness; production has no bypass mode.
        script += '\nimage_tool='+shlex.quote(str(self.tool))
        script += '\nfirmware='+shlex.quote(str(firmware.parent))
        script += '\ndevice='+shlex.quote(str(chip))+'\nram=2\nerase=4096\n'
        script += 'program_image "$1"\n'
        runner.write_text(script)
        env = dict(os.environ, PATH=str(tools)+':'+os.environ['PATH'],
                   CHIP=str(chip), LOG=str(self.path / 'operations'),
                   FAULT=fault, MISMATCH='1' if mismatch else '')
        return runner, env

    def loop(self, runner, env):
        return subprocess.run(['bash', str(runner), str(self.stage)], env=env, capture_output=True, text=True)

    def test_real_bash_programming_and_rollback(self):
        runner, env = self.fake_loop()
        result = self.loop(runner, env)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.path / 'chip').read_bytes(), (self.stage / 'TARGET.BIN').read_bytes())
        before = (self.stage / 'ORIGINAL.BIN').read_bytes()
        target = (self.stage / 'TARGET.BIN').read_bytes()
        (self.stage / 'ORIGINAL.BIN').write_bytes(target)
        (self.stage / 'TARGET.BIN').write_bytes(before)
        result = self.loop(runner, env)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.path / 'chip').read_bytes(), self.original)

    def test_program_failure_readback_failure_and_failed_restoration(self):
        runner, env = self.fake_loop()
        for fault, code in [('once', 2), ('verify', 2), ('always', 3)]:
            with self.subTest(fault=fault):
                (self.path / 'chip').write_bytes(self.original)
                (self.path / 'operations').unlink(missing_ok=True)
                env['FAULT'] = fault
                result = self.loop(runner, env)
                self.assertEqual(result.returncode, code, result.stderr)
                if code == 2:
                    self.assertEqual((self.path / 'chip').read_bytes(), self.original)
                else:
                    self.assertIn('Keep power on', result.stderr)

    def test_noop_changed_baseline_and_mismatching_reads_never_program(self):
        runner, env = self.fake_loop()
        chip = self.path / 'chip'
        chip.write_bytes((self.stage / 'TARGET.BIN').read_bytes())
        self.assertEqual(self.loop(runner, env).returncode, 0)
        chip.write_bytes(b'X' + self.original[1:])
        self.assertIn('baseline', self.loop(runner, env).stderr)
        chip.write_bytes(self.original)
        (self.path / 'operations').unlink()
        env['MISMATCH'] = '1'
        self.assertIn('reads differ', self.loop(runner, env).stderr)
        self.assertNotIn('flashcp', (self.path / 'operations').read_text())

    def test_uart_instructions_use_stage_span_and_standard_crc(self):
        import zlib
        result = self.prepare()
        (self.stage / 'SPAN').write_text(result.stdout)
        recovery = self.path / 'recovery'
        recovery.mkdir()
        (recovery / 'SPICRC.BIN').write_bytes(bytes(88))
        script = (ROOT / 'scripts/bpi-m4-spi').read_text().rsplit('main "$@"', 1)[0]
        runner = self.path / 'instructions'
        runner.write_text(script+'\nimage_tool='+shlex.quote(str(self.tool))+'\nrecovery_instructions "$1"\n')
        result = subprocess.run(['bash', str(runner), str(self.path)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        commands = (recovery / 'UART-RAM.txt').read_text()
        start, count = map(int, (self.stage / 'SPAN').read_text().split())
        self.assertIn(f'rtkspi erase 0x{start:x} 0x{count:x}', commands)
        self.assertIn(f'rtkspi write 0x{start:x} 0x{0x24000000+start:x} 0x{count:x}', commands)
        crc = zlib.crc32((self.stage / 'TARGET.BIN').read_bytes())
        self.assertIn(f'CRC32 {crc:08x}', commands)
        self.assertIn('No vendor writer', (recovery / 'RAM-HANDOFF.txt').read_text())
        subprocess.run(['sha256sum', '--check', '--strict', 'SHA256SUMS'], cwd=recovery,
                       stdout=subprocess.DEVNULL, check=True)

    def extracted_bundle(self):
        bundle = self.path / 'bundle'
        fw = bundle / 'usr/lib/bpi-m4/spi/2GB'
        fw.mkdir(parents=True)
        (bundle / 'usr/libexec').mkdir()
        (bundle / 'usr/bin').mkdir()
        import shutil
        shutil.copy2(self.tool, bundle / 'usr/libexec/bpi-m4-spi-image')
        shutil.copy2(ROOT / 'scripts/bpi-m4-spi', bundle / 'usr/bin/bpi-m4-spi')
        shutil.copy2(ROOT / 'scripts/bpi-m4-spi', bundle / 'bpi-m4-spi')
        (fw / 'boot.bin').write_bytes(region(3000))
        (fw / 'header-key.bin').write_bytes(bytes(16))
        (fw / 'build-info').write_text('repository=BOPOHA/BPI-M4-SPI\nrevision=fixture\nram_gib=2\n')
        (fw.parent / 'SPICRC.BIN').write_bytes(bytes(88))
        template = bytearray(76)
        struct.pack_into('<II', template, 12, 0xd2800002, 0xf2a00002)
        (fw.parent / 'handoff-template.bin').write_bytes(template)
        for directory, files in [(fw.parent, fw.parent),
                                 (bundle / 'usr/share/bpi-m4-spi-tools', bundle / 'usr')]:
            directory.mkdir(parents=True, exist_ok=True)
            names = sorted(str(p.relative_to(bundle)) for p in files.rglob('*')
                           if p.is_file() and p.name != 'SHA256SUMS' and
                           (directory == fw.parent or '/lib/bpi-m4/spi/' not in str(p)))
            sums = subprocess.check_output(['sha256sum']+names, cwd=bundle)
            (directory / 'SHA256SUMS').write_bytes(sums)
        return bundle

    def test_first_install_from_unpacked_rpm_and_uart_captures(self):
        bundle = self.extracted_bundle()
        work = self.path / 'first-install'
        env = dict(os.environ)
        env.pop('SPI_IMAGE_TOOL', None)
        command = ['bash', str(bundle / 'bpi-m4-spi'), 'prepare-files', '2',
                   str(self.path / 'a'), str(self.path / 'b'), '4096', str(work)]
        result = subprocess.run(command, env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((work / 'stage/ORIGINAL.BIN').read_bytes(), self.original)
        self.assertEqual((work / 'stage/TARGET.BIN').stat().st_size, CAPACITY)
        self.assertIn('no erase/write', result.stdout)
        self.assertTrue((work / 'recovery/UART-RAM.txt').exists())
        subprocess.run(['sha256sum', '--check', '--strict', 'SHA256SUMS'], cwd=work / 'stage',
                       stdout=subprocess.DEVNULL, check=True)
        # Corrupted firmware and a mismatching downloaded script fail before staging.
        for file in [bundle / 'usr/lib/bpi-m4/spi/2GB/boot.bin',
                     bundle / 'usr/libexec/bpi-m4-spi-image', bundle / 'bpi-m4-spi']:
            saved = file.read_bytes()
            file.write_bytes(saved+b'\n# changed\n')
            bad = self.path / 'rejected'
            result = subprocess.run(command[:-1]+[str(bad)], env=env, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(bad.exists())
            file.write_bytes(saved)

    def test_native_crc_without_new_coreutils_algorithm(self):
        import zlib
        result = self.run_tool('crc', self.path / 'a')
        self.assertEqual(result.stdout.strip(), f'{zlib.crc32(self.original):08x}')
        self.run_tool('crc', '/dev/null', ok=False)

    def test_standard_stage_checksum_rejects_changed_target(self):
        self.prepare()
        (self.stage / 'RAM').write_text('2\n')
        (self.stage / 'SPAN').write_text('196608 8192\n')
        sums = subprocess.check_output(['sha256sum', 'ORIGINAL.BIN', 'TARGET.BIN', 'SPAN', 'RAM'], cwd=self.stage)
        (self.stage / 'SHA256SUMS').write_bytes(sums)
        script = (ROOT / 'scripts/bpi-m4-spi').read_text().rsplit('main "$@"', 1)[0]
        runner = self.path / 'verify'
        runner.write_text(script+'\nverify_stage "$1"\n')
        command = ['bash', str(runner), str(self.stage)]
        self.assertEqual(subprocess.run(command, capture_output=True).returncode, 0)
        (self.stage / 'SHA256SUMS').write_bytes(sums.splitlines(keepends=True)[0])
        self.assertNotEqual(subprocess.run(command, capture_output=True).returncode, 0)
        (self.stage / 'SHA256SUMS').write_bytes(sums)
        (self.stage / 'TARGET.BIN').write_bytes(b'changed')
        self.assertNotEqual(subprocess.run(command, capture_output=True).returncode, 0)
