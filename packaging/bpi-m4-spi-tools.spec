%global debug_package %{nil}
%global _build_id_links none
%global _binary_payload w9.gzdio
%global _buildshell /bin/bash

Name: bpi-m4-spi-tools
Version: 2.2
Source99: source-revision
%global source_revision %(cat %{SOURCE99} 2>/dev/null || printf unknown)
Release: 2.git%{source_revision}%{?dist}
Summary: BPI-M4 SPI updates and original-loader restoration
License: GPL-2.0-or-later AND BSD-3-Clause
URL: https://github.com/BOPOHA/BPI-M4-SPI-tools
Source0: bpi-m4-spi-tools.tar.gz
ExclusiveArch: aarch64
BuildRequires: golang >= 1.26
BuildRequires: make
BuildRequires: binutils
BuildRequires: coreutils
BuildRequires: bash
Requires: bpi-m4-spi >= 2027.01~rc3-11

%description
One static Go command for image preparation, Linux MTD updates,
original-loader restoration, and UART recovery. Firmware comes from the
separate bpi-m4-spi package. Extract both gzip RPMs into one root on
aarch64 Ubuntu or Armbian. The executable does not use Fedora shared libraries.
The user must request NOR programming. RPM installation does not program NOR.

%prep
%setup -q -n bpi-m4-spi-tools
[[ %{source_revision} =~ ^[0-9a-f]{12}$ ]]

%build
export CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
# Standard-library-only build; no downloaded Go dependencies or C libraries.
go build -buildvcs=false -trimpath -ldflags='-s -w -X main.version=%{version}-%{release}' \
    -o bpi-m4-spi ./cmd/bpi-m4-spi
cp %{_licensedir}/golang/LICENSE Go-LICENSE
cp %{_licensedir}/golang/PATENTS Go-PATENTS
printf 'repository=BOPOHA/BPI-M4-SPI-tools\nrevision=%%s\ncopr=vorona/bpi-m4\nversion=%%s\n' \
    %{source_revision} %{version}-%{release} >tools-build-info

%install
install -Dpm0755 bpi-m4-spi "%{buildroot}%{_bindir}/bpi-m4-spi"
install -Dpm0644 tools-build-info "%{buildroot}%{_datadir}/bpi-m4-spi-tools/build-info"

%check
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
# Verify the actual packaged binary, including after RPM stripping.
tool="%{buildroot}%{_bindir}/bpi-m4-spi"
readelf -h "$tool" | grep -Eq 'Machine:.*AArch64'
! readelf -l "$tool" | grep -q INTERP
! readelf -d "$tool" | grep -q NEEDED
"$tool" --version
SPI_TOOL="$tool" make test
(cd "%{buildroot}"; sha256sum ./usr/bin/bpi-m4-spi \
    ./usr/share/bpi-m4-spi-tools/build-info >usr/share/bpi-m4-spi-tools/SHA256SUMS)
printf 'PASS: single static Go binary; vet; image, stage, MTD fault and rollback regressions.\n'

%files
%license licenses/GPL-2.0.txt Go-LICENSE Go-PATENTS
%doc README.md LICENSE.md
%{_bindir}/bpi-m4-spi
%{_datadir}/bpi-m4-spi-tools

%changelog
* Wed Dec 02 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.2-2
- Port the integration suite to Go and remove Python build dependencies.
- Remove the unused state directory and document the update alias.

* Wed Dec 02 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.2-1
- Add SHA256 padding and digest when restoring a raw original loader.
- Reject invalid U-Boot records before preparation, apply, or rollback.

* Tue Dec 01 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.1-4
- Keep download instructions in README.md.
- Remove the separate download guide from packages and release archives.

* Tue Dec 01 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.1-3
- Link the SPI guide for retained board data and NOR update behavior.

* Tue Dec 01 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.1-2
- Include verified loader-only firmware and updater download commands.

* Tue Dec 01 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.1-1
- Install our loader with early boot components retained from the board.
- Check compatibility hashes before preparation or programming.

* Mon Nov 30 2026 Anatolii Vorona <vorona.tolik@gmail.com> - 2.0-2
- Keep command, download, build, and support information in this package.
- Include current guides and licenses in release archives.
