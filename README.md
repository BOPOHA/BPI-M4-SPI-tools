# BPI-M4-SPI-tools

Portable Linux tools for the original Banana Pi BPI-M4 (Realtek RTD1395).
The `bpi-m4-spi-tools` RPM contains a static Go image preparation program and
one Bash command for complete private NOR captures and explicit user updates.
Firmware is built separately in [BPI-M4-SPI](https://github.com/BOPOHA/BPI-M4-SPI).
Installing either package only places files on disk.

[Installation, first install on Ubuntu/Armbian, rollback and qualification](docs/SPI-INSTALL.md)
uses directly downloaded/unpacked COPR RPMs or Fedora DNF. Preparation performs
no erase/program or reboot; the user performs privileged operations manually.

`make clean` removes the generated Go `bin/`, any `cache/`, `work/`, `out/`
and Python bytecode caches in `tests/`. Personal configuration and local
settings are preserved.

## Build

The user needs Git, Make and an already configured `copr-cli`:

```sh
make configure
make build
```

`make configure` registers this repository as the `bpi-m4-spi-tools` SCM package
in [vorona/bpi-m4](https://copr.fedorainfracloud.org/coprs/vorona/bpi-m4/).
`make build` starts a native `fedora-45-aarch64` COPR build from committed Git.
Push changes before building. The [SPEC](packaging/bpi-m4-spi-tools.spec) owns
package definitions, build commands, installed files and checks.
[.copr/Makefile](.copr/Makefile) creates the source RPM from this repository;
it downloads no U-Boot or BSP archives.

Local userspace development follows [hamsterd](https://github.com/BOPOHA/hamsterd)'s
Go module, `cmd/` and static build pattern:

```sh
make tools
make test
```

Use Go >= 1.26; Go 1.27.4 is verified. `CGO_ENABLED=0` and `GOTOOLCHAIN=local`
produce a Linux binary using only the Go standard library, with no downloaded
modules or OpenSSL/glibc runtime dependency. Go AES, SHA256 and CRC32 handle
regular image files. The Bash command uses native `mtd_debug`/`flashcp -p` for
MTD access and standard `rpm -V`/`sha256sum` for verification.
Test dependencies are Go, Python 3, OpenSSL CLI, coreutils and diffutils;
Python/OpenSSL are used for test fixtures and are not board runtime dependencies.

## Firmware interface

The tool uses the independently installed or unpacked `bpi-m4-spi` firmware
files under `/usr/lib/bpi-m4/spi`, documented by
[the firmware repository](https://github.com/BOPOHA/BPI-M4-SPI#firmware-files).
Both 1 GiB and 2 GiB variants remain in that firmware RPM. Each RPM's
`build-info` records its own repository/revision; the guide uses those fields
for the pinned downloadable Bash command, including older reviewed RPMs.

Package names, command paths and the private stage format remain compatible
with the previously tested RPMs. A stage contains complete 16 MiB
`ORIGINAL.BIN`/`TARGET.BIN`, decimal erase offset/count in `SPAN`, RAM choice
in `RAM`, and four standard checksums. The tool validates the actual header,
DDR/FSBL, complete captures, protected ROM/parameters/factory data and measured
erase geometry before preparing or applying a stage. Keep existing private
backups and the qualified original UART recovery set.

## Checks and qualification

`make test` runs Go vet and 13 image/update regressions: malformed inputs,
DDR/FSBL mismatches, bounds/alignment, protected data, private recovery,
extracted RPM preparation, no-op/stale baselines and simulated programming/
readback/restoration failures. COPR runs these checks on the packaged static
AArch64 binary. The firmware repository runs its own four board
regressions and vendor-format comparisons.

Native COPR [tools build 11408141](https://copr.fedorainfracloud.org/coprs/build/11408141)
passed all 13 regressions, Go vet and static AArch64 checks from this repository.
The source RPM is 44,505 bytes and contains no firmware/BSP source dependencies.
The independent [firmware build 11408134](https://copr.fedorainfracloud.org/coprs/build/11408134)
passed both variants and all board/vendor-format checks.

The new tools RPM passed board compatibility tests with both current firmware
variants and synthetic stages. On 2026-11-30 the user installed the current
RPMs, prepared a fresh 2 GiB stage from matching complete NOR captures, and
manually applied it through Linux MTD. The updater rewrote 72 differing 4 KiB
blocks and verified all 16 MiB against the target. SD root, RW eMMC, four CPUs,
Ethernet/SSH and restricted MTD permissions remained intact before reboot.
Exact RPM URLs/hashes and hardware evidence are in [SPI-INSTALL.md](docs/SPI-INSTALL.md).
The subsequent UART-observed cold boot into Media r14 passed, including the
new firmware banner, two complete target-matching NOR captures, four CPUs,
SD/eMMC RW, eMMC persistence and Ethernet/SSH. Server cold boot with this loader,
1 GiB hardware, Ubuntu/Armbian 5.9, original restoration and physical failure
recovery remain pending; HDMI/audio playback was not retested. These successful
checks and simulated faults do not establish safe rollback in failure cases.

## Planned Go CLI

The next refactor will use one Go module with separate packages for SPI image
handling and the Linux MTD/update workflow, exposing one `bpi-m4-spi` binary.
Native MTD utilities can initially remain behind the MTD interface. Preserve
the existing commands, firmware/stage formats, restricted permissions and
recovery/fault tests before replacing the Bash command. This repository split
retains the previously tested Go/Bash update logic unchanged.

## Source and license

The Go program, Bash command and tests were moved from
[BPI-M4-SPI at 1428c95](https://github.com/BOPOHA/BPI-M4-SPI/tree/1428c95).
Their GPL-2.0-or-later notices remain. See [LICENSE.md](LICENSE.md).
The Go standard library's BSD-3-Clause license and PATENTS notice are included
in the RPM. This repository ships no vendor firmware or custom MTD driver.
