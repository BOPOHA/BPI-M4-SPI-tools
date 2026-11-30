# Historical qualification

These records describe tools 1.x (the former Go image helper and Bash command)
and the firmware/kernel versions named below. They do not qualify the new
2.0 Go MTD backend on hardware. Full images and UART logs remain private.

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
