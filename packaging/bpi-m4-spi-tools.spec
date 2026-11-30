%global debug_package %{nil}
%global _build_id_links none
%global _binary_payload w9.gzdio
%global _buildshell /bin/bash

Name: bpi-m4-spi-tools
Version: 2.0
Source99: source-revision
%global source_revision %(cat %{SOURCE99} 2>/dev/null || printf unknown)
Release: 1.git%{source_revision}%{?dist}
Summary: BPI-M4 SPI updates and original-loader restoration
License: GPL-2.0-or-later AND BSD-3-Clause
URL: https://github.com/BOPOHA/BPI-M4-SPI-tools
Source0: bpi-m4-spi-tools.tar.gz
ExclusiveArch: aarch64
BuildRequires: golang >= 1.26
BuildRequires: make
BuildRequires: binutils
BuildRequires: python3
BuildRequires: openssl
BuildRequires: coreutils
BuildRequires: diffutils
BuildRequires: bash
Requires: bpi-m4-spi

%description
One statically built Go command for image preparation, explicit Linux MTD
updates, original-loader restoration and UART recovery. Requires firmware from the
separate bpi-m4-spi package. Both gzip RPMs can also be unpacked together on
older aarch64 Ubuntu/Armbian without installing Fedora shared libraries.
Only explicit user apply commands program NOR. Installation never does.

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
install -dm0755 "%{buildroot}%{_localstatedir}/lib/bpi-m4-spi"

%check
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
export PYTHONDONTWRITEBYTECODE=1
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
%doc README.md LICENSE.md docs
%{_bindir}/bpi-m4-spi
%{_datadir}/bpi-m4-spi-tools
%dir %{_localstatedir}/lib/bpi-m4-spi

%changelog
* Mon Nov 30 2026 user <user@localhost> - 2.0-1
- Replace Bash and the image helper with one static Go command using Linux MTD.
- Add hash-verified original references, original-loader restoration and fault tests.

* Mon Nov 30 2026 user <user@localhost> - 1.0-5
- Remove development repository references from installed documentation.

* Mon Nov 30 2026 user <user@localhost> - 1.0-4
- Move portable tools into the independent BPI-M4-SPI-tools Git repository.

* Mon Nov 30 2026 user <user@localhost> - 1.0-1
- Build static standard-library-only Go tools independently of SPI firmware.
