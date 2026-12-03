# BPI-M4-SPI-tools

One static Go executable: `bpi-m4-spi`.
Use it to inspect, update, or restore the boot NOR on the Banana Pi BPI-M4
(RTD1395, 1 GiB or 2 GiB RAM).

The executable uses the Linux MTD API. It also prepares images from files.
It does not need Python, OpenSSL, Bash, or `mtd-utils` at runtime.
Firmware comes from [BPI-M4-SPI](https://github.com/BOPOHA/BPI-M4-SPI).
Use tools version 2.2 or later. This version checks the U-Boot SHA256
record before a write and packs raw BPI-SINOVOIP loader components correctly.
Versions 2.1 and earlier must not be used for original-loader restoration.
Read [how the SPI update works](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-UPDATE.md)
for build inputs, retained board data, and NOR programming.
The complete image layout is specified in
[SPI image format](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-IMAGE-FORMAT.md).

## USB installation and updates from a computer

Use [BPI-M4-SPI-recovery](https://github.com/BOPOHA/BPI-M4-SPI-recovery)
for the USB transport. Its RPM is `bpi-m4-spi-recovery` and its host command
is `bpi-m4-usb-recovery`. It can install BOPOHA SPI, update it, or restore
an image without Linux or an SD card in the board during programming.
USB writes support only 2 GiB DDR4 boards and need a complete image.
Enter forced USB rescue with SW2 at 1 and UBOOT KEY held during power-on.
UART is optional. The new public-file `install` path
in the USB repository needs no board backup and erases factory settings.
Use USB CLI version 1.1.2 or later. The public-file BOPOHA USB write and SPI loader boot check passed.
The stock profile board boot is untested. `restore`
keeps its same-board backup requirement.
USB SPI readback is not available.

This repository supplies backup-based image preparation for that tool.
`prepare` reads the chip through Linux MTD. `prepare-files` prepares from
saved full-chip data on a Linux computer. Both produce `TARGET.BIN` and
save or reference the original image. Pass the target, backup, and trusted
hashes to the USB tool. Do not pass the firmware component `uboot.bin`.

The tools RPM is for aarch64 boards. For file preparation on an x86_64
computer, build the command for that host with `make tools` or use a
published Linux amd64 release archive. A file preparation command does
not access the board. It still needs the extracted firmware files.
See [USB SPI installation, updates, and recovery](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/USB-SPI-INSTALL.md)
for latest firmware downloads and the complete procedure.

SW2 at 1 exposes USB rescue, and a descriptor probe passed in that mode.
SPI programming at SW2 position 1 has not been confirmed. The tested SPI
write used rescue after a failed boot, with SW2 at 0.
Use the Linux MTD procedure below if SPI USB rescue is unavailable.

## Download

Use aarch64 Linux on the BPI-M4. Select firmware for the physical RAM size.
Run installation commands manually in the board root terminal.
Keep the same shell for the commands below.
Installation writes files to the filesystem. It does not program SPI.

### Fedora RPM installation

```sh
dnf copr enable vorona/bpi-m4
dnf install bpi-m4-spi bpi-m4-spi-tools
bpi-m4-spi --version
```

To update installed packages, run:

```sh
dnf upgrade --refresh bpi-m4-spi bpi-m4-spi-tools
```

The RPM installs `/usr/bin/bpi-m4-spi` with executable mode 0755.
Firmware is in `/usr/lib/bpi-m4/spi`.
`bpi-m4-spi-devel` is needed only for firmware builds.

### Extract RPMs on Armbian or Ubuntu

Run these installation commands manually in the board root terminal:

```sh
uname -m
apt-get update
apt-get install --no-install-recommends \
  ca-certificates curl dnf dnf-plugins-core rpm rpm2cpio cpio
```

Require `aarch64`. DNF downloads the Fedora RPMs. It does not install them
on Armbian or Ubuntu. The extracted static command does not use Fedora shared
libraries. DNF and its plugins are needed only for package downloads.
Use `rpm2cpio` and `cpio` to extract the RPM files. `unzip` cannot extract them.
Keep the same shell for the commands below.

Download the latest published firmware and tools together:

```sh
set -e
spi_work="$(mktemp -d /var/tmp/bpi-m4-spi.XXXXXX)"
mkdir "$spi_work/rpms" "$spi_work/rpmdb"
copr_url='https://download.copr.fedorainfracloud.org/results/vorona/bpi-m4'
copr_arch="$copr_url/fedora-45-aarch64"
dnf --releasever=45 --forcearch=aarch64 --refresh \
  --repofrompath="bpi-m4,$copr_arch" --repo=bpi-m4 \
  download --arch=aarch64 --destdir "$spi_work/rpms" \
  bpi-m4-spi bpi-m4-spi-tools
```

This command works with DNF4 or DNF5 and the download plugin.
It uses COPR metadata to select the latest available published packages.
It does not need a saved COPR repository configuration or a build ID.
Do not add `--resolve`: the Fedora runtime dependencies are not needed for
file extraction. You can also download the RPMs on a Fedora computer and copy
them to the board. Use a new work directory for each download.

Get the COPR signing key and check both RPMs with a private RPM key database:

```sh
curl -fL "$copr_url/pubkey.gpg" -o "$spi_work/copr-key.gpg"
rpm --dbpath "$spi_work/rpmdb" --import "$spi_work/copr-key.gpg"
set -- "$spi_work/rpms"/bpi-m4-spi-*.aarch64.rpm
[ "$#" -eq 2 ]
for spi_rpm do
  rpmkeys --dbpath "$spi_work/rpmdb" --checksig "$spi_rpm"
done
sha256sum "$@" > "$spi_work/RPM-SHA256SUMS"
```

Require the signatures and digests to report `OK` for both RPMs.
Stop on `NOKEY` or any failed check. The key database is in the work directory;
the import does not change the system RPM database.
The saved hashes record the downloaded files. The RPM signatures establish
that the files use the COPR signing key.

Extract both checked RPMs into one root:

```sh
spi_root="${spi_work:?}/root"
mkdir -m 0700 "$spi_root"
for spi_rpm do
  rpm2cpio "$spi_rpm" > "$spi_work/package.cpio"
  (cd "$spi_root" && cpio -idm --quiet < "$spi_work/package.cpio")
done
(cd "$spi_root" &&
  sha256sum --check --strict usr/lib/bpi-m4/spi/SHA256SUMS \
    usr/share/bpi-m4-spi-tools/SHA256SUMS)
spi_tool="$spi_root/usr/bin/bpi-m4-spi"
"$spi_tool" --version
```

Require every checksum to report `OK`. Require tools version 2.2 or later.
Extraction keeps executable mode and hard links. Do not use `chmod`.
The executable finds firmware and manifests in the same root.
Keep the RPMs, `RPM-SHA256SUMS`, and extracted `build-info` files with your
private update records. These identify the exact versions used for the update.

Continue with [SPI installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md)
or [Armbian installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/ARMBIAN.md).
Keep `spi_work`, `spi_root`, and `spi_tool` available in that shell.

### GitHub Actions release archives

Choose a completed `v*` release from
[Releases](https://github.com/BOPOHA/BPI-M4-SPI-tools/releases).
Use the COPR RPM route if no release archive is published.

Download the arm64 archive and checksums with the GitHub CLI:

```sh
mkdir -m 0700 bpi-m4-release
gh release download --repo BOPOHA/BPI-M4-SPI-tools \
  --pattern 'bpi-m4-spi-linux-arm64.tar.gz' --pattern SHA256SUMS \
  --dir bpi-m4-release
(cd bpi-m4-release &&
  sha256sum --ignore-missing --check --strict SHA256SUMS &&
  tar -xzf bpi-m4-spi-linux-arm64.tar.gz)
```

Require the archive checksum to report `OK`.
The archive contains the executable in `bpi-m4-spi-linux-arm64/`.
Download and extract the firmware RPM with the preceding instructions.
Use `--root` before the command when the executable is outside the RPM root:

```sh
./bpi-m4-release/bpi-m4-spi-linux-arm64/bpi-m4-spi \
  --root "${spi_root:?}" --help
```

The archive has one executable. It does not contain firmware.

## Arguments

```text
bpi-m4-spi [OPTIONS] COMMAND
```

Put options before the command. `RAM` is `1` or `2`, in GiB.
Use the physical RAM size of the board.
`MTD` is the confirmed whole-chip character device, such as `/dev/mtd0`.
Commands that access MTD require the board root terminal.
`NEW_DIR` must be a new absolute directory with at least 128 MiB free.

| Command | Operation |
| --- | --- |
| `inspect [MTD]` | Read the chip twice. Report the device and SHA256. |
| `prepare RAM NEW_DIR [MTD]` | Prepare an update and save the original image. |
| `flash RAM NEW_DIR [MTD]` | Prepare and apply an update. |
| `update RAM NEW_DIR [MTD]` | Same operation as `flash`. |
| `apply STAGE [MTD]` | Apply a verified stage. |
| `rollback STAGE NEW_DIR [MTD]` | Prepare restoration of the stage's original image. |
| `restore-original RAM NEW_DIR [MTD]` | Prepare and apply the `--original` image. |
| `prepare-files RAM FIRST SECOND ERASE NEW_DIR` | Prepare from two complete captures. |
| `rollback-files STAGE FIRST SECOND ERASE NEW_DIR` | Prepare restoration from fresh captures. |
| `restore-original-files RAM FIRST SECOND ERASE NEW_DIR` | Prepare the `--original` image from captures. |
| `image prepare\|restore\|check\|recovery\|crc ...` | Run image-format operations without MTD. |
| `--help` | Show command syntax. |
| `--version` | Show the executable version. |

`FIRST` and `SECOND` must be matching 16 MiB files.
`ERASE` is the confirmed erase size in bytes.
`rollback` prepares a stage; use `apply` to write it.
No command reboots the board.

| Option | Input |
| --- | --- |
| `--root DIR` | Root of the extracted RPM files. |
| `--firmware DIR` | Firmware directory; default: `ROOT/usr/lib/bpi-m4/spi`. |
| `--original FILE` | Trusted full-chip image, boot region, or vendor loader component. |
| `--original-sha256 HASH` | Trusted SHA256 of the original file. |

The executable finds an extracted root when it is in `ROOT/usr/bin`.
Keep firmware and tools checksum files in that root.

See the SPI repository for [SPI updates and BPI-SINOVOIP restoration](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md),
[Armbian installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/ARMBIAN.md),
[UART recovery](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/RECOVERY.md),
and [USB SPI programming](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/USB-SPI-INSTALL.md).

## Results and recovery

| Exit status | Result |
| --- | --- |
| `0` | Operation completed, including an unchanged target. |
| `1` | Validation or another command error. |
| `2` | Update failed; the original image was restored and verified. |
| `3` | Restoration failed; recovery is required. |

The executable checks the encrypted header and the U-Boot code, padding,
and digest before preparation, apply, or rollback. A whole-file checksum
does not replace this boot record check. Raw BPI-SINOVOIP loader components
receive the required padding and digest. Packaged BOPOHA loaders retain
their existing valid record. ROM, DDR, FSBL, and factory data remain protected.

Follow the [SPI update and recovery instructions](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md).
Keep power on during programming and restoration.

## Build and maintain

COPR builds the RPM from Git `main`:

```sh
make configure
make build
```

Commit and push changes before `make build`.
The command submits a job to `vorona/bpi-m4`, chroot `fedora-45-aarch64`.
COPR uses `packaging/bpi-m4-spi-tools.spec` and source method `make_srpm`.
The source worker creates the SRPM with `.copr/Makefile`.
Do not run that Makefile on the host or upload a local SRPM.

GitHub Actions checks pushes and pull requests.
A `v*` tag publishes static Linux arm64 and amd64 archives with `SHA256SUMS`.
Each archive contains one executable, documentation, and license files.
Firmware has a separate release.

Go 1.26 or later is required for development.
`make test` runs Go checks and independent image-format tests.
`make tools` builds the executable for the development host.
Run release builds in COPR or GitHub Actions.

| Path | Purpose |
| --- | --- |
| `cmd/bpi-m4-spi` | Command entry point. |
| `internal/board` | Arguments, stages, checksums, and recovery files. |
| `internal/image` | Vendor image format and protected ranges. |
| `internal/mtd` | Linux NOR access and block programming. |
| `internal/update` | Preflight, verification, and error restoration. |
| `tests` | Image and package-layout checks. |

Run checks after changes to image format, programming, or package layout.
Increment the SPEC `Release` for package changes.
Check that the download instructions select the latest published packages.
Keep fixed revisions and hashes for vendor recovery inputs.
`make clean` removes `bin/`, `cache/`, `work/`, `out/`, and `.pytest_cache`.
Keep private captures outside these directories.

## Repositories

| Repository | Product |
| --- | --- |
| [COPR](https://github.com/BOPOHA/BPI-M4-COPR) | Kernel, initramfs, board support, and optional Media packages. |
| [IMAGE](https://github.com/BOPOHA/BPI-M4-IMAGE) | Fedora SD image from published RPMs. |
| [SPI](https://github.com/BOPOHA/BPI-M4-SPI) | SPI firmware and programming instructions. |
| [SPI-tools](https://github.com/BOPOHA/BPI-M4-SPI-tools) | Linux MTD updates and image preparation from files. |
| [SPI-recovery](https://github.com/BOPOHA/BPI-M4-SPI-recovery) | SPI installation, updates, and recovery through USB. |
| [binaries](https://github.com/BOPOHA/BPI-M4-binaries) | Vendor recovery inputs and source records. |

## License

See [LICENSE.md](LICENSE.md) and the [GPL license](https://github.com/BOPOHA/BPI-M4-SPI-tools/blob/main/licenses/GPL-2.0.txt).
Go license and PATENTS notices are included in RPMs and release archives.
