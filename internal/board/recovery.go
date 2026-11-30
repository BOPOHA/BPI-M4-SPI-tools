// SPDX-License-Identifier: GPL-2.0-or-later
package board

import (
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"

	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/image"
)

func recoveryInstructions(work string, plan image.Plan, originalPath string) error {
	dir := filepath.Join(work, "recovery")
	var uart strings.Builder
	fmt.Fprintln(&uart, "Run ONE command at a time. Stop after any failed check; keep power on.")
	fmt.Fprintln(&uart, "Require rtkspi ID 00ef4018, 16 MiB, the measured erase size, ACPU bit 0x10 clear and RPC zero.")
	uart.WriteString("base 0\nicache off\ndcache off\nrtkspi init\nmd.l 0x98000010 1\nmd.l 0x9801a108 1\n")
	uart.WriteString("rtkspi read 0x0 0x28000000 0x1000000\ncmp.b 0x24000000 0x28000000 0x1000000\nRequire all 16777216 bytes equal to ORIGINAL.BIN.\n")
	uart.WriteString("mw.l 0x22010000 0\nmw.l 0x22010004 0x26000000\nmw.l 0x22010008 0x1000000\ngo 0x22000000\nmd.l 0x22010000 3\n")
	fmt.Fprintf(&uart, "Require target RAM CRC32 %08x, source 26000000, size 01000000.\n", crc32.ChecksumIEEE(plan.Target))
	uart.WriteString("cmp.b 0x26000000 0x28000000 0x1000000\nIf target matches already, STOP: no programming.\n")
	start, count := plan.Start, plan.Count
	if count == 0 {
		uart.WriteString("Prepared images already match; no erase/write commands.\n")
	} else {
		fmt.Fprintf(&uart, "mw.l 0x2b000000 0xffffffff 0x%x\nrtkspi erase 0x%x 0x%x\n", count/4, start, count)
		fmt.Fprintf(&uart, "rtkspi read 0x%x 0x2a000000 0x%x\ncmp.b 0x2a000000 0x2b000000 0x%x\n", start, count, count)
		uart.WriteString("Require the complete span blank before continuing.\n")
		fmt.Fprintf(&uart, "rtkspi write 0x%x 0x%x 0x%x\n", start, 0x26000000+start, count)
		uart.WriteString("rtkspi read 0x0 0x2a000000 0x1000000\ncmp.b 0x26000000 0x2a000000 0x1000000\n")
		uart.WriteString("mw.l 0x22010000 0\nmw.l 0x22010004 0x2a000000\nmw.l 0x22010008 0x1000000\ngo 0x22000000\nmd.l 0x22010000 3\n")
		fmt.Fprintf(&uart, "Require ALL bytes equal and readback CRC32 %08x before power-off.\n", crc32.ChecksumIEEE(plan.Target))
		uart.WriteString("ON FAILURE: keep power on. Erase and blank-check the SAME span above, then:\n")
		fmt.Fprintf(&uart, "rtkspi write 0x%x 0x%x 0x%x\n", start, 0x24000000+start, count)
		uart.WriteString("rtkspi read 0x0 0x2a000000 0x1000000\ncmp.b 0x24000000 0x2a000000 0x1000000\n")
		uart.WriteString("mw.l 0x22010000 0\nmw.l 0x22010004 0x2a000000\nmw.l 0x22010008 0x1000000\ngo 0x22000000\nmd.l 0x22010000 3\n")
		fmt.Fprintf(&uart, "Require ALL bytes equal and restored CRC32 %08x before power-off.\n", crc32.ChecksumIEEE(plan.Original))
	}
	if e := save(dir, "UART-RAM.txt", []byte(uart.String())); e != nil {
		return e
	}
	var handoff strings.Builder
	handoff.WriteString("At modern U-Boot: substitute the actual SD ext4 partition and paths.\nRun each load/size/hash separately and require the exact result.\n")
	fmt.Fprintf(&handoff, "Copy %s to the SD recovery directory as ORIGINAL.BIN.\n", originalPath)
	fmt.Fprintf(&handoff, "Copy %s to the SD recovery directory as TARGET.BIN.\n", filepath.Join(work, "stage/TARGET.BIN"))
	if _, e := os.Lstat(filepath.Join(dir, "SPIWR.BIN")); e == nil {
		for i, name := range []string{"SPIWR.BIN", "SPIHAND.BIN", "SPICRC.BIN", "ORIGINAL.BIN", "TARGET.BIN"} {
			addr := []int{0x20000000, 0x21000000, 0x22000000, 0x24000000, 0x26000000}[i]
			var data []byte
			if name == "ORIGINAL.BIN" {
				data = plan.Original
			} else if name == "TARGET.BIN" {
				data = plan.Target
			} else {
				var e error
				data, e = image.Load(filepath.Join(dir, name), image.Capacity)
				if e != nil {
					return e
				}
			}
			fmt.Fprintf(&handoff, "ext4load mmc 0:1 0x%x /spi-recovery/%s\nprintenv filesize\nRequire filesize %x.\nhash sha256 0x%x 0x%x\nRequire SHA256 %s\n", addr, name, len(data), addr, len(data), digest(data))
		}
		handoff.WriteString("base 0\nicache off\ndcache off\ngo 0x21000000\nWait for vendor console, then follow UART-RAM.txt with files already in RAM.\n")
	} else if !os.IsNotExist(e) {
		return e
	} else {
		handoff.WriteString("No vendor writer extracted. Use the existing privately saved qualified UART recovery set.\nLoad its writer/handoff/CRC helper at 20000000/21000000/22000000.\nLoad this stage ORIGINAL.BIN/TARGET.BIN at 24000000/26000000; verify full sizes/hashes.\nFollow SPI-INSTALL.md; do not substitute an SDK-built writer.\n")
	}
	if e := save(dir, "RAM-HANDOFF.txt", []byte(handoff.String())); e != nil {
		return e
	}
	return recoveryManifest(dir)
}
