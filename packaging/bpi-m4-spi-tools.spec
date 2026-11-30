%global debug_package %{nil}
%global _build_id_links none
%global _binary_payload w9.gzdio
%global _buildshell /bin/bash

Name: bpi-m4-spi-tools
Version: 1.0
Source99: source-revision
%global source_revision %(cat %{SOURCE99} 2>/dev/null || printf unknown)
Release: 5.git%{source_revision}%{?dist}
Summary: Private NOR image preparation and explicit BPI-M4 MTD updates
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
Requires: bash
Requires: coreutils
Requires: diffutils
Requires: grep
Requires: gawk
Requires: rpm
Requires: util-linux-core
Requires: mtd-utils

%description
Independent, statically built Go regular-file image preparation program and
one Bash board command using native mtd-utils. Requires firmware from the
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
    -o bpi-m4-spi-image ./cmd/bpi-m4-spi-image
cp %{_licensedir}/golang/LICENSE Go-LICENSE
cp %{_licensedir}/golang/PATENTS Go-PATENTS
printf 'repository=BOPOHA/BPI-M4-SPI-tools\nrevision=%%s\ncopr=vorona/bpi-m4\nversion=%%s\n' \
    %{source_revision} %{version}-%{release} >tools-build-info

%install
install -Dpm0755 bpi-m4-spi-image "%{buildroot}%{_libexecdir}/bpi-m4-spi-image"
install -Dpm0755 scripts/bpi-m4-spi "%{buildroot}%{_bindir}/bpi-m4-spi"
install -Dpm0644 tools-build-info "%{buildroot}%{_datadir}/bpi-m4-spi-tools/build-info"
install -dm0755 "%{buildroot}%{_localstatedir}/lib/bpi-m4-spi"

%check
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
export PYTHONDONTWRITEBYTECODE=1
# Verify the actual packaged binary, including after RPM stripping.
tool="%{buildroot}%{_libexecdir}/bpi-m4-spi-image"
readelf -h "$tool" | grep -Eq 'Machine:.*AArch64'
! readelf -l "$tool" | grep -q INTERP
! readelf -d "$tool" | grep -q NEEDED
"$tool" --version
SPI_IMAGE_TOOL="$tool" make test
(cd "%{buildroot}"; sha256sum ./usr/libexec/bpi-m4-spi-image ./usr/bin/bpi-m4-spi \
    ./usr/share/bpi-m4-spi-tools/build-info >usr/share/bpi-m4-spi-tools/SHA256SUMS)
printf 'PASS: static Go binary; vet; 13 image/update regressions; no firmware build required.\n'

%files
%license licenses/GPL-2.0.txt Go-LICENSE Go-PATENTS
%doc README.md LICENSE.md docs/SPI-INSTALL.md
%{_libexecdir}/bpi-m4-spi-image
%{_bindir}/bpi-m4-spi
%{_datadir}/bpi-m4-spi-tools
%dir %{_localstatedir}/lib/bpi-m4-spi

%changelog
* Mon Nov 30 2026 user <user@localhost> - 1.0-5
- Remove development repository references from installed documentation.

* Mon Nov 30 2026 user <user@localhost> - 1.0-4
- Move portable tools into the independent BPI-M4-SPI-tools Git repository.

* Mon Nov 30 2026 user <user@localhost> - 1.0-1
- Build static standard-library-only Go tools independently of SPI firmware.
