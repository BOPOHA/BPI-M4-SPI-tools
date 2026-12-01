# BPI-M4-SPI-tools

One static Go executable: `bpi-m4-spi`.
Use it to inspect, update, or restore the boot NOR on the Banana Pi BPI-M4
(RTD1395, 1 GiB or 2 GiB RAM).

The executable uses the Linux MTD API. It also prepares images from files.
It does not need Python, OpenSSL, Bash, or `mtd-utils` at runtime.
Firmware comes from [BPI-M4-SPI](https://github.com/BOPOHA/BPI-M4-SPI).
Tools version 2.1 or later uses the loader-only firmware package.
The package contains our U-Boot loader and compatibility hashes.
The updater reads and retains the board's ROM, DDR, FSBL, and factory data.
It rejects DDR or FSBL data that does not match the selected RAM variant.
`bpi-m4-spi-devel` is a firmware build dependency. Board users do not need it.

## Download

On Fedora, run these commands in the board root terminal:

```sh
dnf copr enable vorona/bpi-m4
dnf install bpi-m4-spi bpi-m4-spi-tools
bpi-m4-spi --version
```

For Armbian or Ubuntu, [download and extract both RPMs](docs/DOWNLOADS.md).
The same guide covers GitHub Actions release archives.
Use `bsdtar` for RPM files and `tar` for release archives.
Extraction keeps the executable file mode. No `chmod` command is needed.

Installation writes files to the filesystem. It does not write SPI.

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

See the SPI repository for [flashing and vendor restoration](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md),
[Armbian installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/ARMBIAN.md),
and [UART recovery](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/RECOVERY.md).

## Results and recovery

The tool checks RAM settings, FSBL, protected data, and erase geometry.
It programs only changed blocks and verifies the complete chip.
An installed target causes no writes. A changed baseline stops the operation.

| Exit status | Result |
| --- | --- |
| `0` | Operation completed, including an unchanged target. |
| `1` | Validation or another command error. |
| `2` | Update failed; the original image was restored and verified. |
| `3` | Restoration failed; recovery is required. |

Keep power on during programming and restoration.
Interrupt and termination signals are deferred during these operations.
A power failure can interrupt programming.
Keep the private stage and a verified copy on another device.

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
Update download URLs and hashes after a release completes.
`make clean` removes `bin/`, `cache/`, `work/`, `out/`, and test bytecode.
Keep private captures outside these directories.

## License

See [LICENSE.md](LICENSE.md) and the [GPL license](https://github.com/BOPOHA/BPI-M4-SPI-tools/blob/main/licenses/GPL-2.0.txt).
Go license and PATENTS notices are included in RPMs and release archives.
