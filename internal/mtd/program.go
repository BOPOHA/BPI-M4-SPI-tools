// SPDX-License-Identifier: GPL-2.0-or-later
package mtd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

type flashIO interface {
	io.ReaderAt
	io.WriterAt
}

// program is shared by the Linux device and the fault harness. The harness
// models a NOR device rather than allowing regular-file flashing in the CLI.
func program(f flashIO, eraseBlock func(int, int) error, target []byte, size, erase, start, count int, progress io.Writer) error {
	if len(target) != size || erase <= 0 || size%erase != 0 || start < 0 || count < 0 || start%erase != 0 || count%erase != 0 || start > size-count {
		return errors.New("invalid complete NOR target or erase span")
	}
	current := make([]byte, size)
	if _, e := f.ReadAt(current, 0); e != nil {
		return fmt.Errorf("complete NOR read: %w", e)
	}
	for off := 0; off < len(target); off += erase {
		if bytes.Equal(current[off:off+erase], target[off:off+erase]) {
			continue
		}
		if off < start || off+erase > start+count {
			return fmt.Errorf("changed block outside validated span at 0x%x", off)
		}
	}
	blank := bytes.Repeat([]byte{0xff}, erase)
	readback := make([]byte, erase)
	for off := start; off < start+count; off += erase {
		block := target[off : off+erase]
		if bytes.Equal(current[off:off+erase], block) {
			continue
		}
		if progress != nil {
			fmt.Fprintf(progress, "Erase/program block 0x%x (%d bytes)\n", off, erase)
		}
		if e := eraseBlock(off, erase); e != nil {
			return fmt.Errorf("erase at 0x%x: %w", off, e)
		}
		if _, e := f.ReadAt(readback, int64(off)); e != nil {
			return fmt.Errorf("blank read at 0x%x: %w", off, e)
		}
		if !bytes.Equal(readback, blank) {
			return fmt.Errorf("erase did not blank the complete block at 0x%x", off)
		}
		for done := 0; done < len(block); {
			n, e := f.WriteAt(block[done:], int64(off+done))
			done += n
			if e != nil {
				return fmt.Errorf("program at 0x%x: %w", off+done, e)
			}
			if n == 0 {
				return io.ErrShortWrite
			}
		}
		if _, e := f.ReadAt(readback, int64(off)); e != nil {
			return fmt.Errorf("verify read at 0x%x: %w", off, e)
		}
		if !bytes.Equal(readback, block) {
			return fmt.Errorf("programmed block differs at 0x%x", off)
		}
	}
	return nil
}
