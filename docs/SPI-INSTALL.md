# SPI installation and original restoration

Use the original BPI-M4 / RTD1395 with physically confirmed 1 GiB or 2 GiB RAM.
The tools repository supplies one static Linux Go executable. The separate
[BPI-M4-SPI firmware repository](https://github.com/BOPOHA/BPI-M4-SPI) supplies
both RAM variants and recovery helpers. Packages install files only. The user
runs privileged commands manually in the board administrator terminal.

## Obtain the executable and firmware

For a local source build, run `make test tools`. Cross-build the board executable:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath \
  -ldflags='-s -w' -o bin/bpi-m4-spi-linux-arm64 ./cmd/bpi-m4-spi
```

Transfer it to the board as `/var/tmp/bpi-m4-spi` and make it executable.
Tagged GitHub releases provide equivalent archives and `SHA256SUMS`.

Fedora can install both RPMs from COPR:

```sh
dnf copr enable vorona/bpi-m4
dnf install bpi-m4-spi bpi-m4-spi-tools
```

Tools 1.x builds contain the old Bash command. Tools 2.0 or later contains
the new executable. Check `bpi-m4-spi --version` after installation; `inspect`
is supported by the Go command.

Ubuntu/Armbian can extract the firmware RPM without installing Fedora libraries.
A pinned firmware build compatible with this tool is:

```sh
curl -fL 'https://download.copr.fedorainfracloud.org/results/vorona/bpi-m4/fedora-45-aarch64/11408134-bpi-m4-spi/bpi-m4-spi-2027.01~rc3-8.git93a920c2ec8f.fc45.aarch64.rpm' \
  -o bpi-m4-spi.rpm
printf '%s  bpi-m4-spi.rpm\n' \
  54a1bf5b047d62beb82a9bcc7b2e6155b331ead82b58ddbd9949c789a656b27d \
  | sha256sum --check --strict
mkdir -m 0700 user-spi
bsdtar -xf bpi-m4-spi.rpm -C user-spi
```

The extraction utility is needed only to unpack the RPM. Run the static
executable with `--root /absolute/path/user-spi`, or place it in that root's
`usr/bin/bpi-m4-spi` for automatic root discovery. No matching shell entry
point needs to be downloaded. Firmware checksums are verified by Go.
`--firmware /path/to/usr/lib/bpi-m4/spi` selects an explicit firmware directory.
Obtain RPM/release hashes from the trusted publication; manifests detect file
corruption, not authenticity of an arbitrary download.

## Inspect the board

A usable whole-chip MTD character device is required for Linux flashing.
The native Go MTD interface works with old and current Linux MTD APIs; it
cannot add a missing boot-NOR controller driver. The BSP's Linux 4.9 driver
and older Armbian 5.9 kernels must be inspected on the actual board. Header
SPI and eMMC are separate controllers.

Run manually:

```sh
uname -a
cat /proc/mtd
/var/tmp/bpi-m4-spi inspect
```

Default discovery requires the unique `bpi-m4-boot-nor` on
`9801a800.flash-controller`, JEDEC `ef4018`, NOR type, 16,777,216-byte capacity,
4–64 KiB power-of-two erase size, writesize 1 and matching character-device
numbers. It holds an exclusive advisory lock on the opened device.

Older inspected drivers may have another name and no JEDEC attribute. Select
the confirmed **whole-chip** node explicitly:

```sh
/var/tmp/bpi-m4-spi inspect /dev/mtdN
```

Never select a partition, NAND, `/dev/mtdblock*` or `/dev/mmcblk*`. Both sysfs
and `MEMGETINFO` geometry must agree. Preserve restricted device permissions.
If a whole-chip interface is unavailable, use the UART/capture route below.

## Install or update our SPI

Use persistent SD storage and a new private directory with at least 128 MiB
free. The following prepares and applies one update:

```sh
/var/tmp/bpi-m4-spi flash 2 /var/tmp/spi-go-update
```

Supply the inspected `/dev/mtdN` as the last argument when needed. Use `1` on
a confirmed 1 GiB board. For a review point before programming:

```sh
/var/tmp/bpi-m4-spi prepare 2 /var/tmp/spi-go-update
cat /var/tmp/spi-go-update/discovery.txt
cat /var/tmp/spi-go-update/stage/SPAN
/var/tmp/bpi-m4-spi apply /var/tmp/spi-go-update/stage
```

Two complete reads must agree. The selected firmware's encrypted header,
SHA256 digest, exact DDR record and retained FSBL are checked. Preparation
overlays only the candidate header/payload; it preserves bytes below `0x30800`,
bytes after the candidate, and factory data from `0x200000`.

The stage contains a private full `TARGET.BIN`, `SPAN`, `RAM`, checksums and
normally one full `ORIGINAL.BIN`. It does not save duplicate capture files.
`recovery/` contains exact UART instructions, the CRC helper, and an original
vendor writer/handoff when extraction succeeds. Keep the stage and a verified
copy on another device. Originals contain private board data.

Apply rechecks the stage, RAM variant and actual geometry, persists the recovery
image, reads the chip twice again and requires the baseline. An already-installed
target is a no-op. It erases only changed blocks in the validated span, checks
that each whole block is blank, handles short PIO writes and verifies the block.
Complete 16 MiB target readback is required. No command reboots.

On failure it attempts to restore the pre-update complete original. Status `2`
means restoration verified, `3` means restoration failed. Keep power on and
use the generated recovery instructions after a failed restoration. Signals
are deferred while programming/restoration is running. Power loss or a kernel
crash cannot be made atomic by this procedure.

## Skip a backup for a known complete original

Supply both the original image bytes and their trusted complete-image hash:

```sh
/var/tmp/bpi-m4-spi --original /path/original-16MiB.bin \
  --original-sha256 TRUSTED_FULL_CHIP_SHA256 \
  flash 2 /var/tmp/spi-go-update
```

The tool verifies the reference first and compares both complete chip reads
with it. On an exact match it saves `stage/ORIGINAL_REF` with the absolute
path/hash and skips a new chip backup. Apply and rollback reread/reverify that
reference. Keep it available; moving, changing or deleting it stops those
commands. A chip that differs gets its own full backup.

The tested board's **first vendor-loader capture** (U-Boot 2015.07, Feb 2024)
is stored privately at:

```text
~/.local/share/bpi-m4/spi-backups/2026-11-26/spi-backup-20261126-a.bin
SHA256 40585e79626f72b3364658a1ce170101debc2a54e1bab347fdf80eab147fc286
```

This identifies that board's complete image. The later `f7ae1a...` capture in
the historical record already contains a modern loader. A hash of a loader
component cannot establish that the remaining chip bytes/factory data match.

## Restore the original SPI

With an earlier stage, first prepare rollback from fresh chip reads:

```sh
/var/tmp/bpi-m4-spi rollback /var/tmp/spi-go-update/stage /var/tmp/spi-go-rollback
/var/tmp/bpi-m4-spi apply /var/tmp/spi-go-rollback/stage
```

Without a stage, restore an independently retained, hash-verified original:

```sh
/var/tmp/bpi-m4-spi --original /path/original-16MiB.bin \
  --original-sha256 TRUSTED_FULL_CHIP_SHA256 \
  restore-original 2 /var/tmp/spi-go-original
```

A complete image must have matching protected ranges and DDR/FSBL; it restores
the exact full image. A raw boot region restores its header/payload while
preserving the rest of the current chip.

The vendor BSP also provides a recognized **loader component**, not a whole
chip or self-flashing image. The [README board test](../README.md#board-test-get-the-original-loader-restore-it-flash-ours)
and [SVG demo](demo/spi-flash.svg) show how to download it, restore it, and
flash our 2 GiB firmware again without rebooting between writes.

Copy these commands into the same board root shell. They create a new private
test directory, download from the pinned BSP revision, and verify SHA256:

```sh
spi_test_dir="$(mktemp -d /var/tmp/spi-test.XXXXXX)"
bsp_revision='25f5b88ec4ba34029f964693dc34028b26e6c67c'
bsp_url='https://raw.githubusercontent.com/BPI-SINOVOIP/BPI-M4-bsp'
vendor_sha256='7bb1a0310090aac90dcac9a6e792120639039fbdebd4a4789a9770c63df60915'
curl -fL \
  "$bsp_url/$bsp_revision/rtk-pack/rtk/bpi-m4/"\
"configs/default/linux/u-boot-bpi-m4.bin" \
  -o "${spi_test_dir:?}/u-boot-bpi-m4.bin" &&
printf '%s  %s\n' "$vendor_sha256" "$spi_test_dir/u-boot-bpi-m4.bin" |
  sha256sum --check --strict
```

Require `u-boot-bpi-m4.bin: OK`. Then use the installed executable to restore
the loader on a confirmed **2 GiB** board; this command writes SPI:

```sh
bpi-m4-spi --original "${spi_test_dir:?}/u-boot-bpi-m4.bin" \
  --original-sha256 "${vendor_sha256:?}" \
  restore-original 2 "$spi_test_dir/restore"
```

This component is 551,808 bytes and identifies U-Boot 2015.07, Mar 29 2019.
The tool packs it with the selected board's installed DDR and FSBL, computes
and encrypts the vendor header, then uses the same bounded programming flow.
It restores a vendor loader for the legacy SD boot path, rather than a universal
factory chip image. Its actual cold boot with the intended 4.9/5.9 SD image
must be tested on hardware. Do not execute `boot.bin` with `go` or program
an unwrapped loader directly to the chip.

After verified restoration, manually power-cycle and boot the intended legacy
SD image. Record the vendor banner, kernel version, RAM, SD root and network.
SPI restoration does not replace the kernel files on the SD card.

## UART and file-only preparation

If Linux has no usable MTD, capture the chip twice through the vendor UART
console (115200 8N1), with caches disabled and actual chip/geometry verified:

```text
base 0
icache off
dcache off
rtkspi init
md.l 0x98000010 1
md.l 0x9801a108 1
rtkspi read 0x0 0x24000000 0x1000000
rtkspi read 0x0 0x26000000 0x1000000
cmp.b 0x24000000 0x26000000 0x1000000
fatwrite sd 0:1 0x24000000 SPIA.BIN 0x1000000
fatwrite sd 0:1 0x26000000 SPIB.BIN 0x1000000
```

Run one command at a time. Require JEDEC `00ef4018`, all 16 MiB equal,
ACPU bit `0x10` clear at `0x98000010` and RPC zero at `0x9801a108`. Use the
actual legacy FAT partition, unused bare 8.3 filenames, and reload/compare each
saved file before using it. Vendor FAT writing mishandles a leading slash.

On a Linux host or board, without privileges:

```sh
bpi-m4-spi --root /path/user-spi prepare-files 2 /path/SPIA.BIN /path/SPIB.BIN \
  4096 /path/new-stage
```

`rollback-files OLD_STAGE FIRST SECOND ERASE NEW_DIR` prepares rollback offline.
`--original FILE --original-sha256 HASH restore-original-files 2 FIRST SECOND
ERASE NEW_DIR` prepares original restoration offline. These operations never
open MTD devices. The generated `recovery/UART-RAM.txt` and `RAM-HANDOFF.txt`
specify exact erase/write bounds, sizes, SHA256s, full readback and CRC32 checks.
They are instructions for manual execution, never commands run by preparation.

If no original writer is extracted, use the privately retained qualified writer
set. UART recovery requires a working console; a loader that cannot start needs
a separately qualified ROM rescue or external-programmer path.

## Qualification

`make test` verifies the new software flow and simulated failures. The existing
RPM firmware is unchanged. [Historical board evidence](QUALIFICATION.md)
records earlier Go/Bash updates and cold boots. The new Go MTD backend must be
manually tested through read-only inspection, install/update, exact original
restoration and legacy/modern cold boots before those results are claimed.
