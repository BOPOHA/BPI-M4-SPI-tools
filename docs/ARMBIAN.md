# Update the original SPI from Armbian

Use this guide while the original BPI-M4 / RTD1395 is running aarch64 Armbian
or Ubuntu, booted by its old vendor SPI. You do **not** need to restore or
download the original loader first: the updater reads the installed chip and
backs it up before programming our firmware.

![Armbian first-install walkthrough](demo/armbian-update.svg)

[Copyable demo transcript](demo/armbian-update.txt). The animation is
illustrative, with condensed example output and accelerated timing; it is not
a recording of an Armbian hardware update.

The examples use a physically confirmed **2 GiB** board. Run privileged
commands manually in the board's root terminal, using the same shell
throughout. Keep the original Armbian SD card and have a compatible new SD
image ready for the first boot. No updater command reboots the board.

## Get the existing COPR binary and firmware

Check that the running userspace is aarch64, then install download/extraction
utilities in the board terminal:

```sh
uname -m
uname -r
apt-get update
apt-get install --no-install-recommends ca-certificates curl libarchive-tools
```

Require `aarch64`. The RPMs below were built in COPR, not on your laptop or
board. Download **both** packages; no DNF, RPM installation, Go compiler,
Python, OpenSSL or `mtd-utils` is needed. The extraction utility is
`bsdtar`, supplied by `libarchive-tools`.

Download tools 2.0 from [COPR build 11411650](https://copr.fedorainfracloud.org/coprs/build/11411650):

```sh
spi_armbian_dir="$(mktemp -d /var/tmp/spi-armbian.XXXXXX)"
copr_base='https://download.copr.fedorainfracloud.org/results/vorona/bpi-m4'
copr_arch="$copr_base/fedora-45-aarch64"
curl -fL "$copr_arch/11411650-bpi-m4-spi-tools/"\
'bpi-m4-spi-tools-2.0-1.gitab3cb3795b04.fc45.aarch64.rpm' \
  -o "${spi_armbian_dir:?}/tools.rpm" &&
printf '%s  %s\n' \
  4f116ca495fff27d1e389c12f1832ca12c26aed810040217435751ebe132894c \
  "$spi_armbian_dir/tools.rpm" | sha256sum --check --strict
```

Require `tools.rpm: OK`. Download compatible firmware from
[COPR build 11408134](https://copr.fedorainfracloud.org/coprs/build/11408134):

```sh
curl -fL "$copr_arch/11408134-bpi-m4-spi/"\
'bpi-m4-spi-2027.01~rc3-8.git93a920c2ec8f.fc45.aarch64.rpm' \
  -o "${spi_armbian_dir:?}/firmware.rpm" &&
printf '%s  %s\n' \
  54a1bf5b047d62beb82a9bcc7b2e6155b331ead82b58ddbd9949c789a656b27d \
  "$spi_armbian_dir/firmware.rpm" | sha256sum --check --strict
```

Require `firmware.rpm: OK`. Unpack both into the same private root and verify
the packaged manifests:

```sh
mkdir -m 0700 "${spi_armbian_dir:?}/root"
bsdtar -xf "$spi_armbian_dir/firmware.rpm" -C "$spi_armbian_dir/root" &&
bsdtar -xf "$spi_armbian_dir/tools.rpm" -C "$spi_armbian_dir/root" &&
(cd "$spi_armbian_dir/root" &&
  sha256sum --check --strict usr/lib/bpi-m4/spi/SHA256SUMS \
    usr/share/bpi-m4-spi-tools/SHA256SUMS)
spi_tool="${spi_armbian_dir:?}/root/usr/bin/bpi-m4-spi"
"$spi_tool" --version
```

Require all checksum lines to say `OK` and the version to be
`bpi-m4-spi 2.0-1.gitab3cb3795b04.fc45`. Extraction preserves the executable's
0755 mode; no `chmod` is needed. Its location under `root/usr/bin`
automatically selects the adjacent firmware and tools manifests. The program
is a static AArch64 ELF and does not use Fedora shared libraries. Nothing in
this step opens or writes the SPI.

## Identify the old kernel's boot NOR

Read the actual MTD mapping before selecting a device:

```sh
cat /proc/mtd
for mtd_sysfs in /sys/class/mtd/mtd[0-9]*; do
  [ -d "$mtd_sysfs" ] || continue
  printf '\n%s\n' "$mtd_sysfs"
  cat "$mtd_sysfs/name" "$mtd_sysfs/type" "$mtd_sysfs/size" \
    "$mtd_sysfs/erasesize" "$mtd_sysfs/writesize"
  readlink -f "$mtd_sysfs"
done
```

Select the **whole-chip boot NOR** at the RTD1395 SFC controller
(registers `0x9801a800`). It must be NOR, 16,777,216 bytes
(`01000000` in `/proc/mtd`), with writesize 1 and a 4–64 KiB
power-of-two erase size. Its character node is `/dev/mtdN`; a partition,
header SPI device, `/dev/mtdblockN`, SD card or eMMC is not the boot NOR.

The next commands use `/dev/mtd0` **only after confirming that mapping**.
Change the assignment if the confirmed whole-chip node has another number.
Old drivers can expose different names, so pass the confirmed node explicitly:

```sh
spi_mtd=/dev/mtd0
spi_ram=2
"$spi_tool" inspect "$spi_mtd"
```

Use `spi_ram=1` only on a physically confirmed 1 GiB board. Do not infer the
variant from Linux's usable RAM or test by switching RAM images. Inspection
requires two matching full-chip reads and prints the SHA256. Both sysfs and
MTD ioctl geometry are checked against the opened character device.

If `/proc/mtd` is absent, contains only partitions, or inspection fails,
**do not run prepare/apply on a guessed device**. This binary cannot add a
missing SFC driver. Use the [vendor UART capture and file-only route](SPI-INSTALL.md#uart-and-file-only-preparation)
to capture the original twice, prepare on Armbian with this same binary, and
follow the generated UART instructions. Linux 4.9/Armbian 5.9 MTD support
must be established on that exact kernel; the modern Fedora mapping does
not establish it.

## Prepare the update and retain rollback

With at least 128 MiB free on persistent SD storage:

```sh
"$spi_tool" prepare "$spi_ram" "${spi_armbian_dir:?}/update" "$spi_mtd"
cat "$spi_armbian_dir/update/discovery.txt"
cat "$spi_armbian_dir/update/stage/SPAN"
(cd "$spi_armbian_dir/update/stage" &&
  sha256sum --check --strict SHA256SUMS)
```

Preparation performs **no erase/write**. It checks the old chip's header,
DDR and FSBL against the selected firmware, preserves ROM/parameters/factory
data, and saves a full original, full target, checksums and recovery
instructions. Copy the private `update/` directory to another device and
verify that copy before applying; the original contains board-specific data.

Keep `update/stage/ORIGINAL.BIN` for exact rollback. There is no need to
download a public original in this flow. An independently retained, trusted
full-chip reference can [skip a duplicate backup](SPI-INSTALL.md#skip-a-backup-for-a-known-complete-original)
when it matches both complete chip reads. A public loader-component hash
cannot establish that match.

## Apply and verify

After preparation and the backup copy succeed, run manually:

```sh
"$spi_tool" apply "${spi_armbian_dir:?}/update/stage" "$spi_mtd"
```

Keep power on and wait for:
`Complete 16777216-byte target verified. No reboot performed.`
The tool programs only differing erase blocks, checks each block, and verifies
all 16 MiB. It restores the pre-update image after a detected write/readback
failure: exit 2 means restoration verified; exit 3 means restoration failed
and the generated recovery instructions are needed.

Check the installed whole-chip hash against the saved target:

```sh
sha256sum "${spi_armbian_dir:?}/update/stage/TARGET.BIN"
"$spi_tool" inspect "$spi_mtd"
```

The two SHA256 values must match. The current Armbian Linux session remains
running; the new bootloader takes effect on the next boot.

## First boot or return to the old SPI

Our SPI reads `/boot/extlinux/extlinux.conf` from an SD partition with a
PARTUUID and loads the kernel, initramfs and matching BPI-M4 DTB directly.
It does not run the old SD U-Boot or convert Armbian's vendor boot layout.
Adding an extlinux file alone does not qualify an arbitrary old kernel/DTB
for this firmware's CPU and Server/Media handoff.

For the first modern boot, shut down the running system, switch to the
compatible SD image prepared following [BPI-M4-IMAGE](https://github.com/BOPOHA/BPI-M4-IMAGE),
and manually power-cycle with UART attached. Keep the original Armbian card.
Do not reboot expecting the unchanged legacy Armbian card to boot with our SPI.

For a flash-process test that ends back on the old SPI, keep Armbian running
and restore the exact chip captured before the update:

```sh
"$spi_tool" rollback "${spi_armbian_dir:?}/update/stage" \
  "$spi_armbian_dir/rollback" "$spi_mtd"
"$spi_tool" apply "${spi_armbian_dir:?}/rollback/stage" "$spi_mtd"
sha256sum "$spi_armbian_dir/update/stage/ORIGINAL.BIN"
"$spi_tool" inspect "$spi_mtd"
```

Require complete verification and matching original/inspect hashes before
manually power-cycling with the original Armbian SD card. Keep the extracted
root, stages and their verified copies until both boot paths are tested.

## When the old kernel has no whole-chip MTD

Keep the vendor SPI installed. Follow the
[manual vendor UART capture commands](SPI-INSTALL.md#uart-and-file-only-preparation)
to read the chip twice and save `SPIA.BIN` and `SPIB.BIN` on the legacy FAT
partition. Return to Armbian and copy both verified files from that partition
into the private `$spi_armbian_dir` created above. Keep the extracted RPM root.

For the confirmed `ef4018` NOR with 4 KiB erase geometry, prepare the same
2 GiB target from those files without opening any MTD device:

```sh
spi_ram=2
"$spi_tool" prepare-files "$spi_ram" "${spi_armbian_dir:?}/SPIA.BIN" \
  "$spi_armbian_dir/SPIB.BIN" 4096 "$spi_armbian_dir/update-uart"
(cd "$spi_armbian_dir/update-uart/stage" &&
  sha256sum --check --strict SHA256SUMS)
cat "$spi_armbian_dir/update-uart/recovery/UART-RAM.txt"
cat "$spi_armbian_dir/update-uart/recovery/RAM-HANDOFF.txt"
```

Use `1` for physically confirmed 1 GiB RAM and the actual supported erase size
if it differs. Preparation requires complete, matching 16 MiB captures and
checks the same DDR/FSBL and protected ranges as Linux preparation. Copy and
verify the resulting stage and recovery files on another device.

Programming remains manual in the vendor UART console. Follow the generated
instructions one command at a time: they contain the exact file sizes,
addresses, erase/write bounds, CRC32 and complete readback checks for this
stage. Linux `apply` cannot operate without MTD. Retain the original writer
and recovery set; manually power-cycle with the compatible SD image only
after full verification.

This guide describes the first-install procedure. The native Go backend's
Armbian 4.9/5.9 write and cold-boot results are not yet recorded; see
[qualification](SPI-INSTALL.md#qualification).

