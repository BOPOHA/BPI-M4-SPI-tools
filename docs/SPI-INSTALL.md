# SPI installation and rollback

Use the original BPI-M4 / RTD1395 and a physically confirmed 1 GiB or 2 GiB
RAM size. `bpi-m4-spi` supplies both firmware variants; the independently
built `bpi-m4-spi-tools` supplies a static aarch64 Go image preparation program
and one Bash command from [BPI-M4-SPI-tools](https://github.com/BOPOHA/BPI-M4-SPI-tools).
Firmware remains in [BPI-M4-SPI](https://github.com/BOPOHA/BPI-M4-SPI). First installation can run on Ubuntu/Armbian without
installing the Fedora RPM or Fedora libraries. Updates on Fedora can use DNF.
The user runs privileged/physical operations manually; no command requests
privileges or automatically flashes/reboots during preparation.

## First installation on Ubuntu/Armbian

Use an aarch64 Linux image and the distribution's native utilities. From an
existing administrator terminal, the user installs prerequisites manually:

```sh
apt-get update
apt-get install curl libarchive-tools mtd-utils diffutils
uname -m
uname -r
cat /proc/mtd
```

This does not install or enable a NOR controller driver. A 5.9 kernel's usable
boot NOR interface must be inspected; enabling MTD alone is insufficient.
If there is no whole-chip MTD character device, use the SD/UART capture route
below. The Go program has no shared-library/interpreter dependency and uses
standard-library AES/SHA/CRC32; first-install runtime
on each older image still needs qualification. The RPM uses gzip payloads so
older libarchive/rpm2cpio versions can extract it.

Select a successful `fedora-45-aarch64` build from
[COPR](https://copr.fedorainfracloud.org/coprs/vorona/bpi-m4/builds/) and its
binary `bpi-m4-spi-...aarch64.rpm` and `bpi-m4-spi-tools-...aarch64.rpm`,
not source RPMs. They build from separate repositories and may have different source
revisions. Read both repository and revision from the tools build-info; this
also supports older reviewed tools RPMs built from BPI-M4-SPI. Set the exact URLs/hashes from the [qualification record](#qualification-record):

```sh
curl -fL "$firmware_rpm_url" -o bpi-m4-spi.rpm
curl -fL "$tools_rpm_url" -o bpi-m4-spi-tools.rpm
printf '%s  bpi-m4-spi.rpm\n%s  bpi-m4-spi-tools.rpm\n' \
  "$firmware_sha256" "$tools_sha256" | sha256sum --check --strict
mkdir -m 0700 user-spi
cd user-spi
bsdtar -xf ../bpi-m4-spi.rpm
bsdtar -xf ../bpi-m4-spi-tools.rpm
sha256sum --check --strict usr/lib/bpi-m4/spi/SHA256SUMS \
  usr/share/bpi-m4-spi-tools/SHA256SUMS
repository=$(awk -F= '$1 == "repository" {print $2}' usr/share/bpi-m4-spi-tools/build-info)
revision=$(awk -F= '$1 == "revision" {print $2}' usr/share/bpi-m4-spi-tools/build-info)
curl -fL "https://raw.githubusercontent.com/${repository}/${revision}/scripts/bpi-m4-spi" -o bpi-m4-spi
cmp bpi-m4-spi usr/bin/bpi-m4-spi
```

Stop after any failed download/check. Use `1GB` for a confirmed 1 GiB board.
The script finds the extracted helper/firmware beside it, verifies standard
checksums and does not call RPM/DNF. The extracted command also works directly
as `bash usr/bin/bpi-m4-spi ...`; downloading its matching entry point is optional.

Inspect all `/sys/class/mtd/mtdN/{name,type,size,erasesize,dev}` values, the
resolved sysfs/driver mapping, and the UART chip ID. Select the **complete boot
NOR**: Winbond `ef4018`/vendor `00ef4018`, 16,777,216 bytes. Never choose a
partition, NAND, `/dev/mtdblock*` or `/dev/mmcblk*`. Preserve restricted device
permissions. Older drivers need not expose the COPR-specific name/JEDEC sysfs
attribute; supply the inspected character node explicitly:

```sh
bash ./bpi-m4-spi prepare 2 /var/tmp/user-spi-install /dev/mtdN
```

This saves two complete matching captures, validates DDR/FSBL and prepares
private target/original images and exact UART instructions without NOR writes.
Use a new persistent SD directory with at least 128 MiB free. Review its
`discovery.txt`, `stage/SPAN`, checksums and recovery instructions, then retain
a verified copy on another device. See the programming/rollback section below;
for this extracted route, use `bash ./bpi-m4-spi apply STAGE /dev/mtdN` and
`bash ./bpi-m4-spi rollback OLD_STAGE NEW_DIR /dev/mtdN`. Apply requires a
native `flashcp` supporting `-p`; preparation does not. Use UART if the older
OS's writer lacks that option or its kernel write path is unqualified.

The [Banana Pi SPI ROM update discussion](https://forum.banana-pi.org/t/spi-rom-update-issue/12264)
reports a 1 GiB board with a 2 GiB banner, the same 16 MiB Winbond chip, a
vendor USB/XHCI reset failure, and an SD-based workaround. Its
`spiloader-1GB.bin` is a vendor self-flashing executable loaded with `go`;
**our RPM's `boot.bin` is a raw boot region and must never be executed that way**.
This guide uses actual-chip backups and bounded manual programming instead.
Confirm physical RAM independently of a possibly wrong old banner. A DDR
mismatch is rejected; correcting incorrectly installed DDR firmware needs its
own reviewed/qualified procedure and is not silently performed here.

## Fedora RPM installation and inspection

The user enables the COPR repository once and installs the package:

```sh
dnf copr enable vorona/bpi-m4
dnf install bpi-m4-spi bpi-m4-spi-tools
rpm -q bpi-m4-spi bpi-m4-spi-tools
rpm -V bpi-m4-spi bpi-m4-spi-tools
cat /usr/lib/bpi-m4/spi/2GB/build-info
cat /usr/share/bpi-m4-spi-tools/build-info
cat /proc/mtd
```

Use `1GB` for a confirmed 1 GiB board. Record the exact successful COPR build,
RPM version and source revision. Installing or upgrading the RPM only stages
files. The package uses distribution `mtd-utils`, not a bundled MTD flasher;
the native image helper only opens regular files. No Python is needed on the
board. The kernel must supply the boot NOR interface; the 40-pin header SPI
controller and Linux eMMC support cannot provide it.

The command discovers the unique whole-chip `bpi-m4-boot-nor` character device
and verifies its controller, JEDEC ID, capacity, erase size and sysfs/device
numbers. Never select `/dev/mtdblock*` or `/dev/mmcblk*`, and never assume an
MTD number. Preserve normal restricted device permissions.

The development board's read-only qualification on 2026-11-30 was:

| Property | Observed value |
| --- | --- |
| Kernel | `7.3.5-bpi_m4_fc_p14_media.r14.55a3836da892` |
| NOR | Winbond W25Q128, JEDEC `ef4018` (vendor `00ef4018`) |
| `/proc/mtd` | `mtd0: 01000000 00001000 "bpi-m4-boot-nor"` |
| Character devices | `/dev/mtd0` 90:0; `/dev/mtd0ro` 90:1 |
| Sysfs | `/sys/devices/platform/soc@0/9801a800.flash-controller/mtd/mtd0` |
| Driver | `rtd1395-sfc` |
| Geometry | 16,777,216 bytes; 4,096-byte erase; writesize 1 |
| Flags and permissions | `0xc00`; root:root `0600` |
| Two complete captures | 16,777,216 bytes each; 22.1623/22.0502 seconds |
| Both SHA256s | `f7ae1a4130351fa77f7828e65b549370ef221135a59a8153ef130429da8ba651` |

Private captures remain on the board at `/var/tmp/bpi-m4-nor-user-r14`.
The [kernel hardware report](https://github.com/BOPOHA/BPI-M4-COPR/blob/main/docs/SPI-NOR.md)
contains the controller audit and boot evidence. The subsequent reboot also
preserved SD root, Ethernet, four CPUs, Media reservations and eMMC RW mount.
HDMI/audio were not requalified. Matching reads establish read support only.
The later successful manual Linux update is recorded below; rollback remains
unqualified.

## Prepare without writing NOR

Both RPMs must already be installed: they supply the Go program, Bash command
and firmware.
Use persistent SD storage with at least 128 MiB free and a new directory. The
user can download the Bash entry point from the exact revision recorded by
the tools RPM, verify it matches the installed copy, then run preparation:

```sh
repository=$(awk -F= '$1 == "repository" {print $2}' /usr/share/bpi-m4-spi-tools/build-info)
revision=$(awk -F= '$1 == "revision" {print $2}' /usr/share/bpi-m4-spi-tools/build-info)
curl -fL "https://raw.githubusercontent.com/${repository}/${revision}/scripts/bpi-m4-spi" -o bpi-m4-spi
cmp bpi-m4-spi /usr/bin/bpi-m4-spi
bash ./bpi-m4-spi prepare 2 /var/lib/bpi-m4-spi/user-update
cat /var/lib/bpi-m4-spi/user-update/discovery.txt
cat /var/lib/bpi-m4-spi/user-update/stage/SPAN
(cd /var/lib/bpi-m4-spi/user-update/stage; sha256sum --check --strict SHA256SUMS)
```

Stop if download or comparison fails. Use `1GB` and `prepare 1` on a confirmed
1 GiB board. Alternatively, run the installed command directly:
`bpi-m4-spi prepare 2 /var/lib/bpi-m4-spi/user-update`.

Preparation verifies both installed RPMs, reads the entire chip twice and
requires matching captures. The helper verifies the encrypted vendor header
and digest, the selected RAM's exact DDR record and retained FSBL. It overlays
only the new header/payload, retaining the installed ROM/parameters below
`0x30800`, all bytes beyond the candidate, and factory data from `0x200000`.
An unsupported header, different DDR/FSBL, truncated input or factory overlap
stops preparation. Full originals/targets are stored privately with mode 0600.

`stage/SPAN` contains decimal offset and byte count rounded to the actual
erase geometry, derived from the actual changed bytes. A larger or smaller
loader has its own range; never reuse a historical span. The first changed
sector can contain parameter bytes before `0x30800`; those bytes are restored
from the original image when that sector is rewritten. There is no atomic
update guarantee if power fails during an erase/program.

Keep the entire private preparation directory and a verified copy on another
device. Do not publish full-chip captures or factory data. Retain a working
SD system, compatible original vendor SD card and the qualified UART recovery
set before beginning write qualification. If the current image is already a
modern loader, it cannot supply the original vendor RAM writer; use the saved
original capture/recovery set. The development board's historical private set
is `~/.local/share/bpi-m4/spi-backups/2026-11-27/modes-update/` on the host.

## Manual programming and rollback

Start hardware write qualification only after reviewing the read-only stage
and verifying recovery access, with stable power and UART connected. The user
runs the exact command printed by preparation:

```sh
bpi-m4-spi apply /var/lib/bpi-m4-spi/user-update/stage
```

It verifies the stage with `sha256sum`, rechecks protected ranges and DDR/FSBL,
reads the complete physical chip twice and requires baseline equality. A chip
already equal to the target is a no-op. A changed baseline stops without
programming. It calls `flashcp -p -v` to program only differing erase blocks,
then reads and compares all 16 MiB. Never use ordinary `flashcp` without `-p`,
`flashcp -A`, or the RPM's partial `boot.bin` directly on a whole chip.

On a detected failure it attempts to restore the complete original with
`flashcp -p` and verifies full readback. Status 2 means the update failed but
restoration verified; status 3 means restoration failed. Keep power on and the
console available after either failure. A restoration attempt cannot protect
against power loss or a kernel crash; it is not automatic failed-boot rollback.
No command reboots the board.

To prepare intentional rollback, retain the original update stage and create
a new directory from fresh complete captures:

```sh
bpi-m4-spi rollback /var/lib/bpi-m4-spi/user-update/stage \
  /var/lib/bpi-m4-spi/user-rollback
bpi-m4-spi apply /var/lib/bpi-m4-spi/user-rollback/stage
```

Review the new stage before apply. It rejects changed ROM/parameter/factory
areas or DDR/FSBL. After complete verification the user shuts down Linux,
disconnects power for at least five seconds and selects the appropriate SD OS:
modern ext4/extlinux for the new loader, compatible vendor SD for restoration.
SW2=0 is normal SPI boot. Record each UART cold boot and Linux checks:

```sh
uname -r
cat /sys/devices/system/cpu/online
free -h
findmnt -no SOURCE,FSTYPE,OPTIONS /
findmnt /mnt/emmc
nmcli device status
```

Require one U-Boot banner containing `BOPOHA/BPI-M4-SPI`, the RPM source revision
and `COPR vorona/bpi-m4`, the expected extlinux bundle, four CPUs, correct RAM,
RW SD root and working DHCP/SSH. Exercise both Server and Media handoff and
preserve the existing Linux eMMC behavior. SPI-side eMMC boot is not implemented.

## UART recovery

If the older Linux image has no boot NOR MTD, stop original U-Boot autoboot
through 115200 8N1 UART and use its SD commands. Inspect `help rtkspi`,
`rtkspi init`, capacity/erase geometry, inactive ACPU and RPC first. For the
confirmed 16 MiB chip, run these individually with caches disabled. Require
all 16,777,216 bytes equal and both reloaded filesizes `1000000`:

```text
base 0
icache off
dcache off
rtkspi read 0x0 0x24000000 0x1000000
rtkspi read 0x0 0x26000000 0x1000000
cmp.b 0x24000000 0x26000000 0x1000000
fatwrite sd 0:1 0x24000000 SPIA.BIN 0x1000000
fatload sd 0:1 0x28000000 SPIA.BIN
printenv filesize
cmp.b 0x24000000 0x28000000 0x1000000
fatwrite sd 0:1 0x26000000 SPIB.BIN 0x1000000
fatload sd 0:1 0x2a000000 SPIB.BIN
printenv filesize
cmp.b 0x26000000 0x2a000000 0x1000000
```

Use the actual legacy FAT partition and unused bare 8.3 filenames; the vendor
FAT writer mishandles leading slashes. Copy both verified captures privately
to an aarch64 Linux system. From the extracted RPM directory prepare files
without needing MTD access or administrator privileges:

```sh
bash ./bpi-m4-spi prepare-files 2 /path/to/SPIA.BIN /path/to/SPIB.BIN \
  4096 /path/to/new-user-stage
```

Use the physically confirmed RAM and measured erase size. This performs the
same bounded header/DDR/FSBL checks and generates `recovery/UART-RAM.txt`,
`RAM-HANDOFF.txt`, available captured writer/handoff and the CRC helper. The
CRC is computed natively, so older coreutils need no new CRC algorithm.
Keep full captures/private stages and follow the UART loading/verification
procedure below. There is no need to execute `usb start` or a self-flashing
vendor image in this route.

Earlier manual UART updates and cold boots succeeded on the 2 GiB development
board; they qualify those historical artifacts, not this RPM or the Linux
updater. Keep the user's private UART logs and verified recovery files.
Use this guide and the fresh stage's generated instructions for current
packages. Do not replace an actual captured writer with an SDK build.

Preparation extracts a recognized original `U-Boot 2015.07`/`rtkspi` component
when available and patches the 76-byte RAM handoff to its exact length.
`recovery/` contains the 88-byte CRC helper, available private writer/handoff,
standard checksums and exact `RAM-HANDOFF.txt`/`UART-RAM.txt` commands for this
stage. No original vendor writer is invented if the current NOR is modern.
Copy the staged chip images and helpers to the actual SD recovery path and
verify every size/hash before entering a writer. The generated erase, blank
check, full readback and restoration commands are instructions, never executed
by preparation.

At original vendor U-Boot, disable caches and load files from the actual legacy
FAT partition; require filesizes `1000000`, `1000000`, `58` respectively:

```text
base 0
icache off
dcache off
fatload sd 0:1 0x24000000 ORIGINAL.BIN
printenv filesize
fatload sd 0:1 0x26000000 TARGET.BIN
printenv filesize
fatload sd 0:1 0x22000000 SPICRC.BIN
printenv filesize
md.l 0x22000000 0x16
```

Require all 22 CRC-helper words:

```text
22000000: d2a44027 b94004e0 b94008e1 12800002
22000010: 52906403 72bdb703 34000181 38401404
22000020: 4a040042 52800105 12000046 53017c42
22000030: 34000046 4a030042 710004a5 54ffff61
22000040: 71000421 54fffec1 2a2203e2 b90000e2
22000050: d2800000 d65f03c0
```

Then follow this stage's `UART-RAM.txt` one command at a time. At modern U-Boot,
use `RAM-HANDOFF.txt` to load writer/handoff/helper at
`0x20000000`/`0x21000000`/`0x22000000` and original/target at
`0x24000000`/`0x26000000`, check sizes/SHA256, disable caches and enter the
vendor writer with `go 0x21000000`. Use the observed SD partition/path.
If extraction found no writer, use the existing privately saved qualified set
and these fresh stage images; verify its hashes against its original report.

Require whole-chip baseline equality before erase, complete blank span before
write, and complete target equality/CRC afterwards. On failure keep power on,
restore the same span from the original RAM image and require full-chip
original equality/CRC before power-off. If neither bootloader console starts,
UART recovery is unavailable. SW2 USB rescue has been observed but SPI
restoration through it remains unqualified; a separately qualified programmer
or ROM rescue route is required for that failure case.

## Qualification record

Verified on 2026-11-30. These latest RPMs build from separate repositories:

| Package | Successful native COPR build | Source revision | RPM |
| --- | --- | --- | --- |
| Firmware, both RAM variants | [11408134](https://copr.fedorainfracloud.org/coprs/build/11408134) | `BPI-M4-SPI` / `93a920c2ec8f` | `bpi-m4-spi-2027.01~rc3-8.git93a920c2ec8f.fc45.aarch64` |
| Independent Go tools | [11408141](https://copr.fedorainfracloud.org/coprs/build/11408141) | `BPI-M4-SPI-tools` / `a613001a66b3` | `bpi-m4-spi-tools-1.0-5.gita613001a66b3.fc45.aarch64` |

Exact artifacts for the first-install commands above:

```sh
firmware_rpm_url='https://download.copr.fedorainfracloud.org/results/vorona/bpi-m4/fedora-45-aarch64/11408134-bpi-m4-spi/bpi-m4-spi-2027.01~rc3-8.git93a920c2ec8f.fc45.aarch64.rpm'
firmware_sha256=54a1bf5b047d62beb82a9bcc7b2e6155b331ead82b58ddbd9949c789a656b27d
tools_rpm_url='https://download.copr.fedorainfracloud.org/results/vorona/bpi-m4/fedora-45-aarch64/11408141-bpi-m4-spi-tools/bpi-m4-spi-tools-1.0-5.gita613001a66b3.fc45.aarch64.rpm'
tools_sha256=cab905927bca3cfd7fb272d26055d01058b0fd07154c1c263a14d88b210e7189
```

Both downloaded RPM hashes, gzip payloads, unpacked firmware/tool manifests and
pinned curl entry point passed verification. Both firmware boot regions are
539,152 bytes. The extracted 2 GiB image contains:

```text
U-Boot 2027.01-rc3 (Nov 30 2026 - 01:43:28 +0000) BOPOHA/BPI-M4-SPI 93a920c2ec8f (COPR vorona/bpi-m4)
```

The tools source RPM is 44,505 bytes and contains only its SPEC, source archive
and revision file. COPR clones `BOPOHA/BPI-M4-SPI-tools`; the firmware package
still clones `BOPOHA/BPI-M4-SPI`. The Go program, Bash command and all 13 update
tests moved byte-for-byte from the previously qualified revision `1428c95`.
Only module/build identities, packaging and documentation changed. The
firmware target uses BPI-M4 board/DT/driver identifiers and packages its
upstream library license texts and original component notices. Vendor ROM/FSBL
redistribution terms remain unresolved; see the firmware repository's
[license record](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/PROVENANCE.md).

Local checks passed all 17 regressions and Go vet. COPR firmware checks passed
both native variants, four board regressions, ELF/entry/mailbox/configuration,
DDR/FSBL preservation, full vendor-binder comparisons, 12 SHA, 8 AES and 3 RSA
references. The independent tools build passed 13 image/update regressions,
Go vet and static AArch64 ELF checks on the actual packaged binary. The
regressions include bounds, protected data, private recovery extraction,
no-op/stale-baseline behavior, simulated programming/readback faults and
restoration through the actual Bash loop with fake native utilities.

Before the repository split, on the development board's r14 kernel, the tools
RPM `1.0-3.git6daa55d55f23.fc45` and firmware RPM
`2027.01~rc3-4.gitf3d560a1ae34.fc45` passed the following tests.
The unpacked Go binary ran without
installation or shared libraries. With synthetic complete images derived
from each actual COPR firmware variant, preparation and `check` passed for
both RAM variants with the expected `196608 8192` erase span. Outputs were
16,777,216 bytes each with mode 0600. The target hashes/CRCs matched host
references: 1 GiB `5f0cd5d026db46ac09c26ae4d56c844413da7311419d60e546c2b09b48796301` /
`8f7141fb`; 2 GiB `0cf6b6f26d25c34817c8f4fabf66c5f4a3ddb56f306c7a6d34361d5bef89d987` /
`add54c7c`. Actual 1 GiB/2 GiB DDR mixing was rejected before output.
These were regular-file tests; they did not read or program physical NOR.
The user then installed those predecessor RPMs with native `mtd-utils` 2.3.1 and
`diffutils` 3.12. Independent SSH inspection confirmed those versions,
clean `rpm -V`, the r14 NOR mapping, SD root and RW eMMC mount.

The user's installed-package `prepare 2` log records a successful read-only
stage at `/var/tmp/user-spi-copr-11408014`: two complete 16,777,216-byte NOR
reads matched; header/DDR/FSBL checks passed; the original SHA256 remains
`f7ae1a4130351fa77f7828e65b549370ef221135a59a8153ef130429da8ba651`.
The full target SHA256 is
`6614de3dc0a18f98d0c35bfd084fc5e3e9eeaea6fda84fa336e8364f6d67c062`.
The reported erase span is decimal `196608 315392`, or offset `0x30000`,
length `0x4d000`, ending at `0x7d000` (77 measured 4 KiB erase blocks).
ROM/parameters and factory data are preserved by preparation; physical NOR
was not erased/programmed and the board was not rebooted.
The current modern loader contains no recognized original vendor RAM writer,
so the user must retain the previously qualified private UART recovery set.

After the split, tools RPM `1.0-4.gitccc9110224b2.fc45` also passed board
compatibility tests with the predecessor firmware RPM. The new Go binary
accepted the existing 1 GiB and 2 GiB synthetic stages. The complete Bash
`prepare-files` workflow passed for both variants, produced byte-identical
targets, and verified stage/recovery checksums. This used only public firmware
and synthetic regular files as the unprivileged user, with no physical NOR
access or package installation. SD root, RW eMMC and the public NOR mapping
remained unchanged. These compatibility checks preceded the manual update below.

The current tools build 11408141 and firmware build 11408134 also passed
unprivileged compatibility tests on the board. The actual static AArch64
binary prepared and checked both variants against complete synthetic images,
with the same target hashes as the host: 1 GiB
`301b222f549b981bbabf7f267c5acfa0fe3c1a1424051f51af2d6debe6d3f5f0`;
2 GiB `8755abe80421304f4b235adaf67a6a0c418936c0d15ffddecaff451097ee15f0`.
Each output was 16,777,216 bytes, mode 0600; the synthetic erase span was
`196608 315392`. RPM hashes and the firmware manifest matched on the board.
These checks used regular files only, with no MTD access or package installation.

### Manual Linux update of the current 2 GiB firmware

The user installed both exact current RPMs and verified them with `rpm -V`.
Fresh preparation at `/var/tmp/user-spi-update-11408134` took two complete
16,777,216-byte captures and validated DDR/FSBL and protected data. Original
and target images were verified on another device. The existing private UART
recovery bundle verified, and the user confirmed a connected UART before apply.

| Complete image | SHA256 |
| --- | --- |
| Original | `f7ae1a4130351fa77f7828e65b549370ef221135a59a8153ef130429da8ba651` |
| Target | `4a1b373eba4051767e9446e6494814bbbd558bcaa5aeb3012f1386fd5fb51dc8` |

The user manually ran `apply-latest` from the board administrator terminal on
Media r14 boot `896b5c56-8ea9-4cb3-bd6e-cbdee6a66afb`. Two complete preflight
reads matched the original. `flashcp -p -v` scanned all 4,096 blocks and reported
72 differing 4 KiB blocks (294,912 bytes). The bounding erase span was
`196608 315392`, or 77 blocks from `0x30000` to `0x7d000`; it is not the number
of blocks actually rewritten. Complete 16 MiB target readback passed byte for
byte. Apply and logging both returned zero, from 02:12:37Z to 02:17:02Z on
2026-11-30 (4 minutes 25 seconds). No reboot was performed by apply.

Immediately afterwards, unprivileged inspection confirmed the same SD root,
RW eMMC, four CPUs, Ethernet/SSH and root:root 0600 MTD permissions. The existing
32 MiB eMMC persistence file retained SHA256
`40ce8343f3029c6d194dde9dfc54e65a138485fbb697634bfe863c1148071702`.
The [kernel hardware record](https://github.com/BOPOHA/BPI-M4-COPR/blob/main/docs/hardware/spi-nor-r14-linux-update-2026-11-30.txt)
contains public metadata only; all captures, stages and recovery binaries remain
private.

### Post-update UART cold boot and NOR persistence

The user then performed the requested power cycle with UART connected. The
UART log shows the exact banner quoted above, 2 GiB DRAM, and the modern
read-only SD loader selecting Media r14 from `/boot/extlinux/extlinux.conf`.
It loads that release's Image and initramfs from SD. Following manual DNF
cleanup, the six menu entries match the remaining three Media kernels
(r12/r13/r14) and three Server kernels (r9/r13/r14). Kernel package removal
regenerates this menu; it does not rewrite SPI firmware.

The manual post-cold-boot check completed on new boot
`50524310-4a79-4c65-aaa6-961d768657e2`. Both complete NOR captures contained
16,777,216 bytes and matched target SHA256
`4a1b373eba4051767e9446e6494814bbbd558bcaa5aeb3012f1386fd5fb51dc8`,
taking 21.2762 and 22.7023 seconds. The same whole-chip character mapping,
JEDEC ID, 4 KiB erase geometry and root:root 0600 permissions persisted. Media
r14, four CPUs, SD root and eMMC RW, the original eMMC persistence hash,
Ethernet/SSH and clean `rpm -V` checks all passed. The selected boot log confirms
four CPUs entering at EL2, Media reserved memory, SFC geometry and eMMC RW.
The same kernel hardware record includes this public post-boot evidence.
The captures remain private under `/var/tmp/bpi-m4-nor-post-spi-11408134`.

The UART `read-only SD` label describes only U-Boot's SD driver; Linux mounts
SD/eMMC RW independently. `Loading Environment from nowhere` is intentional:
U-Boot uses compiled defaults and does not write a persistent SPI environment.
Linux's approximately 1.7 GiB usable RAM is consistent with 2 GiB hardware and
the Media/firmware reserved regions. HDMI/audio playback was not retested;
Wi-Fi/Bluetooth firmware files are missing on this image, so these checks
establish wired Ethernet connectivity only.

This demonstrates one successful physical Linux erase/program/full-readback
path and Media cold boot on the 2 GiB development board. Remaining hardware
work: first-install execution on Ubuntu/Armbian 5.9; explicit erase/page-boundary
and protection tests; physical timeouts/error reporting; manual original
restoration/readback and original-loader boot; Server cold boot with the new
loader; HDMI/audio, wireless and 1 GiB hardware; interrupted-write recovery.
Fault-test simulations are software evidence, not hardware failure-recovery
qualification. Report exact RPM/COPR/source identities and public logs, keeping
captures private.
