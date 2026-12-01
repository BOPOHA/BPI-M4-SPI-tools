# Download the executable and firmware

Use aarch64 Linux on the BPI-M4. Select firmware for the physical RAM size.
Run installation commands manually in the board root terminal.
Keep the same shell for the commands below.

## Fedora RPM installation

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
Installation does not program SPI.
Use tools 2.1 or later with the loader-only firmware package.
The firmware contains our U-Boot loader and compatibility hashes.
The updater retains the board's required early boot components.
`bpi-m4-spi-devel` is needed only for firmware builds.

## Extract RPMs on Armbian or Ubuntu

Install download and extraction tools:

```sh
uname -m
apt-get update
apt-get install --no-install-recommends ca-certificates curl libarchive-tools
```

Require `aarch64`. RPM files use gzip payloads.
Use `bsdtar`; `unzip` does not extract RPM files.
The extracted static executable does not use Fedora shared libraries.

Download the tools RPM from COPR build 11415333:

```sh
spi_work="$(mktemp -d /var/tmp/bpi-m4-spi.XXXXXX)"
copr_url='https://download.copr.fedorainfracloud.org/results/vorona/bpi-m4'
copr_arch="$copr_url/fedora-45-aarch64"
curl -fL "$copr_arch/11415333-bpi-m4-spi-tools/"\
'bpi-m4-spi-tools-2.1-1.git72db275bd1e8.fc45.aarch64.rpm' \
  -o "${spi_work:?}/tools.rpm" &&
printf '%s  %s\n' \
  7c296594ab0629c1afa7d7fb925fdf1669b41a10dfb5720d5528e39616afabad \
  "$spi_work/tools.rpm" | sha256sum --check --strict
```

Require `tools.rpm: OK`. Download firmware from COPR build 11415679:

```sh
curl -fL "$copr_arch/11415679-bpi-m4-spi/"\
'bpi-m4-spi-2027.01~rc3-11.git834d4a6ccb98.fc45.aarch64.rpm' \
  -o "${spi_work:?}/firmware.rpm" &&
printf '%s  %s\n' \
  359cf651add98d66e3051f0bf501d94d6d262bdebcc69e58f28a2f37971cd865 \
  "$spi_work/firmware.rpm" | sha256sum --check --strict
```

Require `firmware.rpm: OK`. Extract both RPMs into one root:

```sh
spi_root="${spi_work:?}/root"
mkdir -m 0700 "$spi_root"
bsdtar -xf "$spi_work/firmware.rpm" -C "$spi_root" &&
bsdtar -xf "$spi_work/tools.rpm" -C "$spi_root" &&
(cd "$spi_root" &&
  sha256sum --check --strict usr/lib/bpi-m4/spi/SHA256SUMS \
    usr/share/bpi-m4-spi-tools/SHA256SUMS)
spi_tool="$spi_root/usr/bin/bpi-m4-spi"
"$spi_tool" --version
```

Require every checksum to report `OK`.
The pinned tools version is `2.1-1.git72db275bd1e8.fc45`.
Extraction keeps executable mode and hard links. Do not use `chmod`.
The executable finds firmware and manifests in the same root.

Continue with [SPI installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/SPI-INSTALL.md)
or [Armbian installation](https://github.com/BOPOHA/BPI-M4-SPI/blob/main/docs/ARMBIAN.md).
Keep `spi_work`, `spi_root`, and `spi_tool` available in that shell.

## GitHub Actions release archives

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
