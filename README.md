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

Original restoration also works without an earlier update stage:

```sh
bpi-m4-spi --original /path/original.bin --original-sha256 TRUSTED_SHA256 \
  restore-original 2 /var/tmp/spi-original
```

The original can be a complete chip image, a raw boot region, or the BSP's
recognized vendor `u-boot-bpi-m4.bin` component. The vendor component is packed
with the installed DDR/FSBL records. ROM, parameters and factory data are
preserved. See the guide for the pinned vendor URL/hash and the distinction
between restoring a loader and reproducing a complete chip image.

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
