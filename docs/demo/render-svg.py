#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-or-later
"""Render the documentation transcript as a standalone animated SVG.

Uses only Python's standard library. Does not execute transcript commands.
"""
from argparse import ArgumentParser
from html import escape
from pathlib import Path

HERE = Path(__file__).resolve().parent
WIDTH, HEIGHT, LINE_HEIGHT = 1140, 638, 23


def parse_frames(text):
    frames = []
    for line in text.splitlines():
        if line.startswith('# frame: '):
            frames.append((line.removeprefix('# frame: '), []))
        elif frames:
            frames[-1][1].append(line)
    for _, lines in frames:
        while lines and not lines[-1]:
            lines.pop()
        if len(lines) > 21:
            raise ValueError('Frame is too tall for the terminal viewport')
    return frames


def style(line):
    if line.startswith('# '):
        return 'note'
    if line.startswith(('bpi-m4-spi ', 'spi_test_dir=', 'bsp_revision=',
                        'bsp_url=', 'vendor_sha256=', 'curl ', 'printf ',
                        '"configs/', '  ', 'spi_armbian_dir=', 'copr_base=',
                        'copr_arch=', "'bpi-m4-spi", 'mkdir ', 'bsdtar ',
                        '(cd ', 'sha256sum ', 'spi_tool=', '"$spi_tool"',
                        'uname ', 'cat ', 'spi_mtd=', 'spi_ram=')):
        return 'command'
    if line.startswith(('Complete ', 'Preparation performed', 'Prepared:')):
        return 'success'
    if line.startswith(('Programming ', 'Erase/program', 'Applying ')):
        return 'operation'
    return 'output'


def line_elements(lines):
    return '\n'.join(
        f'<text class="{style(line)}" x="24" y="{80 + index * LINE_HEIGHT}" xml:space="preserve">'
        f'{escape(line)}</text>'
        for index, line in enumerate(lines)
    )


def main():
    parser = ArgumentParser(description=__doc__)
    parser.add_argument('demo', nargs='?', default='spi-flash',
                        choices=('spi-flash', 'armbian-update'))
    args = parser.parse_args()
    source = HERE / f'{args.demo}.txt'
    output = HERE / f'{args.demo}.svg'
    frames = parse_frames(source.read_text())
    duration = len(frames) * 7
    visible_percent = 100 / len(frames)
    styles = '\n'.join(
        f'#frame-{i} {{animation-delay:{i * 7}s}}' for i in range(len(frames))
    )
    groups = []
    for index, (title, lines) in enumerate(frames):
        cursor_y = min(80 + (len(lines) + 1) * LINE_HEIGHT, 563)
        groups.append(f'''<g id="frame-{index}" class="frame">
  <text class="phase" x="1116" y="29" text-anchor="end">{escape(title)}</text>
  {line_elements(lines)}
  <rect class="cursor" x="24" y="{cursor_y - 15}" width="9" height="17"/>
</g>''')
    overview = [
        'bpi-m4-spi inspect',
        '# Download the pinned BSP loader and verify its SHA256 first.',
        '# spi-flash.txt and README contain the copy-paste download commands.',
        '',
        'bpi-m4-spi --original "${spi_test_dir:?}/u-boot-bpi-m4.bin" \\',
        '  --original-sha256 "${vendor_sha256:?}" \\',
        '  restore-original 2 "$spi_test_dir/restore"',
        'bpi-m4-spi flash 2 "${spi_test_dir:?}/update"',
        '',
        'bpi-m4-spi rollback "${spi_test_dir:?}/update/stage" "$spi_test_dir/rollback"',
        'bpi-m4-spi apply "${spi_test_dir:?}/rollback/stage"',
        '',
        '# Run manually in the same board root shell; confirmed 2 GiB RAM.',
        '# Keep Linux running between writes for a process-only test.',
        '# Require complete 16 MiB verification after each write.',
        '# No automatic reboot; legacy boot needs its own 4.9/5.9 SD image.',
        '',
        '# Public vendor loader is not an exact full-chip factory image.',
    ]
    heading = 'BPI-M4-SPI / ORIGINAL + FLASH + ROLLBACK'
    title = 'BPI-M4 SPI: download the original vendor loader, restore, flash and rollback'
    scenario = '''2 GiB board: inspect, download and SHA256-check the pinned public vendor loader,
restore it, flash our firmware, and optionally roll back. Not a hardware recording.'''
    if args.demo == 'armbian-update':
        heading = 'BPI-M4-SPI / ARMBIAN FIRST UPDATE'
        title = 'BPI-M4 SPI: first installation from Armbian with the original vendor SPI'
        scenario = '''2 GiB board running aarch64 Armbian: download and verify both COPR RPMs,
extract the static binary and firmware, inspect the old kernel's whole-chip NOR,
prepare a full backup, apply, verify, and optionally roll back. Requires a working
MTD driver and a compatible SD image for modern boot. Not a hardware recording.'''
        overview = [
            '# Download both pinned COPR RPMs; require SHA256 checks to say OK.',
            '# Extract both to the same root using bsdtar; no build or chmod.',
            '# ARMBIAN.md and armbian-update.txt contain all download commands.',
            '',
            '# Confirm the old kernel exposes the full 16 MiB boot NOR.',
            '"$spi_tool" inspect "$spi_mtd"',
            '"$spi_tool" prepare "$spi_ram" "${spi_armbian_dir:?}/update" "$spi_mtd"',
            '# Copy and verify the private original stage before applying.',
            '"$spi_tool" apply "${spi_armbian_dir:?}/update/stage" "$spi_mtd"',
            '',
            '# Keep Armbian running for an optional exact rollback:',
            '"$spi_tool" rollback "${spi_armbian_dir:?}/update/stage" \\',
            '  "$spi_armbian_dir/rollback" "$spi_mtd"',
            '"$spi_tool" apply "${spi_armbian_dir:?}/rollback/stage" "$spi_mtd"',
            '',
            '# Modern SPI needs a compatible extlinux SD image for boot.',
            '# Original SPI restored: use the original Armbian SD card.',
            '# No whole-chip MTD: use vendor UART capture and prepare-files.',
        ]
    svg = f'''<svg xmlns="http://www.w3.org/2000/svg" width="{WIDTH}" height="{HEIGHT}"
 viewBox="0 0 {WIDTH} {HEIGHT}" role="img" aria-labelledby="title description">
<title id="title">{escape(title)}</title>
<desc id="description">Illustrative terminal walkthrough of the Go SPI tool on a
{escape(scenario)}
Timing is accelerated. The SVG executes no commands. Reduced-motion preferences
show a static workflow overview. The adjacent transcript contains all text.</desc>
<style>
  svg {{background:#101820}}
  text {{font-family:'DejaVu Sans Mono',ui-monospace,monospace;font-size:16px;fill:#d5dfe8}}
  .heading {{font-size:16px}}
  .phase,.footer {{font-size:12px;fill:#99aec0}}
  .command,.success {{fill:#83e3b7}}
  .note {{fill:#99aec0}}
  .operation {{fill:#f3c778}}
  .cursor {{fill:#83e3b7;animation:blink 1.2s steps(1,end) infinite}}
  .frame {{opacity:0;animation:show {duration}s steps(1,end) infinite}}
  svg:hover .frame,svg:hover .cursor {{animation-play-state:paused}}
  #frame-0 {{opacity:1}}
  {styles}
  #overview {{display:none}}
  @keyframes show {{0%{{opacity:1}} {visible_percent:g}%,100%{{opacity:0}}}}
  @keyframes blink {{0%,50%{{opacity:1}} 51%,100%{{opacity:0}}}}
  @media (prefers-reduced-motion:reduce) {{
    .frame {{display:none;animation:none}}
    #overview {{display:inline}}
    .cursor {{animation:none}}
  }}
</style>
<rect width="1140" height="638" rx="10" fill="#101820"/>
<path d="M10 0H1130Q1140 0 1140 10V48H0V10Q0 0 10 0" fill="#1f2830"/>
<circle cx="23" cy="24" r="5.5" fill="#fa777b"/>
<circle cx="44" cy="24" r="5.5" fill="#f6ca7b"/>
<circle cx="65" cy="24" r="5.5" fill="#83dcb3"/>
<text class="heading" x="87" y="29">{escape(heading)}</text>
{chr(10).join(groups)}
<g id="overview">
  <text class="phase" x="1116" y="29" text-anchor="end">Workflow overview</text>
  {line_elements(overview)}
</g>
<path d="M24 599H1116" stroke="#26333e"/>
<text class="footer" x="24" y="625">Illustrative workflow · accelerated timing · commands are run manually · no automatic reboot</text>
</svg>
'''
    output.write_text(svg)
    print(f'{output.name}: {len(frames)} frames, {duration}s loop, {len(svg.encode())} bytes')


if __name__ == '__main__':
    main()
