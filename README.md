# BPI-M4-SPI-tools

One static Go executable for the original Banana Pi BPI-M4 / Realtek RTD1395:
`bpi-m4-spi`. It prepares and flashes our SPI bootloader, updates an existing
installation, restores the original vendor loader, and generates manual UART
recovery instructions. Firmware is supplied separately by
[BPI-M4-SPI](https://github.com/BOPOHA/BPI-M4-SPI) and the
[vorona/bpi-m4 COPR project](https://copr.fedorainfracloud.org/coprs/vorona/bpi-m4/).
Installing either RPM only puts files on disk.

Version 2.0 replaces `scripts/bpi-m4-spi` and the separate image helper.
Reads, erase/program operations, SHA256, AES, CRC32, locks and file persistence
are handled in Go. The board needs no Bash, Python, OpenSSL, `mtd-utils` or RPM
command to run the executable. A working whole-chip NOR **MTD character device**
is still required; the executable does not provide a kernel controller driver.

See [installation, original restoration and manual board testing](docs/SPI-INSTALL.md).

## First update from Armbian with the old SPI

Follow [the Armbian first-install guide](docs/ARMBIAN.md) for copy-paste
commands to download and verify both COPR RPMs, extract the static binary and
firmware together, identify the old kernel's whole-chip MTD, prepare a full
original backup, apply, verify and roll back. No build or Fedora package
installation is needed. The installed original is read from the chip; you
do not need to download or restore a vendor loader first.

![Armbian: extract COPR packages, inspect the original SPI, prepare, flash and roll back](docs/demo/armbian-update.svg)

[Copyable transcript](docs/demo/armbian-update.txt). This illustrative
walkthrough requires a working whole-chip NOR MTD driver in the running
Armbian kernel. The guide also covers the UART route when it is unavailable.
Before the first modern boot, use a compatible extlinux SD image: flashing
SPI does not convert the legacy Armbian SD layout.

## Board test: get the original loader, restore it, flash ours

![Animated terminal walkthrough: download and verify the original vendor loader, restore it, flash our SPI and roll back](docs/demo/spi-flash.svg)

[Copyable transcript](docs/demo/spi-flash.txt). The SVG is an illustrative
walkthrough with accelerated timing, not a recording of hardware writes.

The commands below are for a **2 GiB board**, with both COPR packages installed
and tools **2.0 or later**. Run them manually in the board's root terminal,
using the same shell throughout. Keep power on during programming and wait
for each operation to finish successfully before continuing.

First inspect the chip, then download the original vendor U-Boot component
from a pinned BPI-M4 BSP revision and check its pinned hash:

```sh
bpi-m4-spi --version
bpi-m4-spi inspect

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

Require `u-boot-bpi-m4.bin: OK`. The download is a 551,808-byte vendor loader
(U-Boot 2015.07, March 2019). It is packed with your board's retained DDR/FSBL
and factory data by the tool; the resulting full-chip hash is board-specific.
An exact restoration of your own original SPI instead uses your
[private full-chip backup](docs/SPI-INSTALL.md#skip-a-backup-for-a-known-complete-original).

Restore the downloaded vendor loader. This command **writes SPI** and keeps a
full backup of the current chip in the new `restore` stage:

```sh
bpi-m4-spi --original "${spi_test_dir:?}/u-boot-bpi-m4.bin" \
  --original-sha256 "${vendor_sha256:?}" \
  restore-original 2 "$spi_test_dir/restore"
```

Require `Complete 16777216-byte target verified. No reboot performed.`
To test the writing process, keep the current Linux session running and
flash our **2 GiB** firmware next:

```sh
bpi-m4-spi flash 2 "${spi_test_dir:?}/update"
bpi-m4-spi inspect
```

This selects `/usr/lib/bpi-m4/spi/2GB/boot.bin` and assembles/verifies the full
chip image. Reapplying an already installed target performs no writes.
Use `1` only on a physically confirmed 1 GiB board; the two RAM variants have
different DDR settings. Do not program either partial `boot.bin` directly
onto `/dev/mtd0`.

Optional rollback returns to the vendor loader installed earlier in this test:

```sh
bpi-m4-spi rollback "${spi_test_dir:?}/update/stage" "$spi_test_dir/rollback"
bpi-m4-spi apply "${spi_test_dir:?}/rollback/stage"
```

Keep the test directory and a verified copy on another device. To return to
the exact SPI state from before the test, use `restore/stage` as the rollback
source instead. No command reboots. A vendor-loader boot test requires a
manual power cycle with the intended legacy SD image; SPI flashing does not
install or change that SD image's 4.9/5.9 kernel.

## Build and delivery

The following commands are optional local development checks. Use the Git/COPR
workflow below for board RPM delivery.

```sh
make test
make tools
./bin/bpi-m4-spi --help
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath \
  -ldflags='-s -w' -o bin/bpi-m4-spi-linux-arm64 ./cmd/bpi-m4-spi
```

The module uses the Go standard library only. Local checks need Go, Python 3
and OpenSSL; OpenSSL independently constructs/checks vendor-format test inputs.

```sh
make configure
make build
```

These commands register/build this repository's tools RPM independently of the
firmware repository. The registered source is Git `main`, using `make_srpm`.
Commit and push first: `make build` only submits a remote COPR job. COPR runs
[.copr/Makefile](.copr/Makefile) in its source worker to create the SRPM, then
builds/tests the RPM in native `fedora-45-aarch64`. Do not run that source-worker
Makefile locally or build/upload a local SRPM for this workflow.

[The SPEC](packaging/bpi-m4-spi-tools.spec) builds and installs
one executable at `/usr/bin/bpi-m4-spi`, with Go license notices and a checksum
manifest. The firmware RPM's file contract remains unchanged.

[GitHub Actions](.github/workflows/checks.yml) tests pushes/PRs and publishes
static Linux arm64/amd64 archives with checksums on `v*` tags. Release archives
contain the executable and licenses; firmware is obtained separately. The
tools 1.x RPMs use the old Go/Bash layout. Use tools 2.0 or later for the
single Go executable.

## Commands

Run device access manually in the board administrator terminal. `1` and `2`
mean the physically confirmed RAM size in GiB. Inspect the NOR mapping first.

```sh
bpi-m4-spi inspect
bpi-m4-spi prepare 2 /var/tmp/spi-update
bpi-m4-spi apply /var/tmp/spi-update/stage
```

For a complete prepare-and-apply operation:

```sh
bpi-m4-spi flash 2 /var/tmp/spi-update
```

`update` is an alias for `flash`. These commands use a new private directory
and verify two complete chip reads, the selected RAM's DDR record, FSBL,
protected ranges, image headers and erase geometry. Only differing erase
blocks are programmed. Each block is blank-checked after erase and verified
after programming; complete 16 MiB readback is required afterwards. A target
already installed is a no-op. A stale baseline stops before erase/write.

On a detected programming/readback failure the command attempts restoration
and verifies the whole original image. Exit status `2` means restoration
verified; `3` means restoration failed and recovery is required. SIGINT/SIGTERM
are deferred during programming and restoration. No command reboots.

Rollback from a retained update stage:

```sh
bpi-m4-spi rollback /var/tmp/spi-update/stage /var/tmp/spi-rollback
bpi-m4-spi apply /var/tmp/spi-rollback/stage
```

Original restoration also works without an earlier update stage. The
[board test above](#board-test-get-the-original-loader-restore-it-flash-ours)
includes the pinned download, checksum and restoration commands. The original
can be a complete chip image, a raw boot region, or the BSP's recognized
vendor `u-boot-bpi-m4.bin` component. ROM, parameters and factory data are
preserved; see the guide for [original restoration](docs/SPI-INSTALL.md#restore-the-original-spi).

A trusted complete original image can be reused during installation:

```sh
bpi-m4-spi --original /path/original-16MiB.bin --original-sha256 TRUSTED_SHA256 \
  flash 2 /var/tmp/spi-update
```

When both chip reads exactly match that verified reference, no new chip backup
is saved. `stage/ORIGINAL_REF` records its absolute path/hash; apply and rollback
reverify the reference. Keep it available. Other chips get one private
`ORIGINAL.BIN` backup. A loader-component hash cannot establish a whole-chip
match.

`prepare-files`, `rollback-files` and `restore-original-files` use two complete
regular-file captures without privileges or MTD. The low-level image operations
are available through `bpi-m4-spi image ...`.

## Code and checks

- `internal/image`: vendor format, image construction, protected ranges and recovery extraction.
- `internal/board`: commands, firmware/stage verification, private files and UART instructions.
- `internal/mtd`: Linux device selection, geometry/identity checks, locks and block programming.
- `internal/update`: preflight, no-op detection, full verification and failed-update restoration.

Tests exercise the real executable with independent OpenSSL fixtures, extracted
RPM layouts, reference-based backup skipping, rollback and original-loader
packing. Go fault tests cover stale/inconsistent reads, short PIO writes,
erase/blank/program/readback failures, protected blocks and restoration.
[Historical hardware evidence](docs/QUALIFICATION.md) qualifies the named 1.x
artifacts. The new Go MTD backend needs manual read/write and cold-boot tests
on the board; software tests do not establish those results.

`make clean` removes generated `bin/`, `cache/`, `work/`, `out/` and test bytecode.
Keep private original images and stages outside those directories.

## License

GPL-2.0-or-later; see [LICENSE.md](LICENSE.md). Go's BSD-3-Clause license and
PATENTS notice accompany RPM/release binaries. Firmware provenance and retained
vendor terms are documented in the separate firmware repository. Private chip
captures are never included in release archives.
