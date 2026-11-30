// SPDX-License-Identifier: GPL-2.0-or-later
package mtd

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"unsafe"

	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/update"
)

type fakeNOR struct {
	data                                                    []byte
	erases                                                  []int
	writes                                                  int
	failErase, notBlank, failWrite, corruptWrite, zeroWrite bool
	shortWrite                                              int
}

func (f *fakeNOR) ReadAt(b []byte, off int64) (int, error) {
	if off < 0 || int(off)+len(b) > len(f.data) {
		return 0, io.EOF
	}
	return copy(b, f.data[off:]), nil
}
func (f *fakeNOR) WriteAt(b []byte, off int64) (int, error) {
	f.writes++
	if f.zeroWrite {
		return 0, nil
	}
	if f.failWrite {
		return 0, errors.New("program failed")
	}
	n := len(b)
	if f.shortWrite > 0 && n > f.shortWrite {
		n = f.shortWrite
	}
	for i := 0; i < n; i++ {
		f.data[int(off)+i] &= b[i]
	}
	if f.corruptWrite {
		f.data[off] ^= 1
	}
	return n, nil
}
func (f *fakeNOR) erase(start, count int) error {
	f.erases = append(f.erases, start)
	if f.failErase {
		return errors.New("erase failed")
	}
	for i := start; i < start+count; i++ {
		f.data[i] = 0xff
	}
	if f.notBlank {
		f.data[start] = 0
	}
	return nil
}
func TestOnlyDifferingBlocksAndShortPIOWrites(t *testing.T) {
	before := bytes.Repeat([]byte{0xaa}, 4*4096)
	target := bytes.Clone(before)
	copy(target[4096:8192], bytes.Repeat([]byte{0x55}, 4096))
	f := &fakeNOR{data: bytes.Clone(before), shortWrite: 1}
	if e := program(f, f.erase, target, len(target), 4096, 4096, 8192, nil); e != nil {
		t.Fatal(e)
	}
	if len(f.erases) != 1 || f.erases[0] != 4096 {
		t.Fatalf("erases: %v", f.erases)
	}
	if !bytes.Equal(f.data, target) {
		t.Fatal("target differs")
	}
	if e := program(f, f.erase, target, len(target), 4096, 4096, 8192, nil); e != nil {
		t.Fatal(e)
	}
	if len(f.erases) != 1 {
		t.Fatal("no-op performed an erase")
	}
}
func TestProtectedBlockRejectedBeforeErase(t *testing.T) {
	before := bytes.Repeat([]byte{0xaa}, 3*4096)
	target := bytes.Clone(before)
	target[4096] = 0x55
	target[0] = 0x55
	f := &fakeNOR{data: before}
	if e := program(f, f.erase, target, len(target), 4096, 4096, 4096, nil); e == nil {
		t.Fatal("accepted protected change")
	}
	if len(f.erases) != 0 || f.writes != 0 {
		t.Fatal("performed destructive I/O")
	}
}
func TestEraseBlankAndReadbackFailures(t *testing.T) {
	tests := []struct {
		name       string
		f          fakeNOR
		wantWrites bool
	}{
		{"erase", fakeNOR{failErase: true}, false},
		{"blank", fakeNOR{notBlank: true}, false},
		{"write", fakeNOR{failWrite: true}, true},
		{"zero write", fakeNOR{zeroWrite: true}, true},
		{"readback", fakeNOR{corruptWrite: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.f.data = bytes.Repeat([]byte{0xaa}, 4096)
			target := bytes.Repeat([]byte{0x55}, 4096)
			if e := program(&tt.f, tt.f.erase, target, 4096, 4096, 0, 4096, nil); e == nil {
				t.Fatal("accepted fault")
			}
			if (tt.f.writes > 0) != tt.wantWrites {
				t.Fatalf("writes: %d", tt.f.writes)
			}
		})
	}
}
func TestLinuxABILayout(t *testing.T) {
	if unsafe.Sizeof(info{}) != 32 || unsafe.Offsetof(info{}.Flags) != 4 || unsafe.Offsetof(info{}.Padding64) != 24 || unsafe.Sizeof(eraseRequest{}) != 8 {
		t.Fatal("MTD ABI layout mismatch")
	}
}

// Exercise the production block algorithm through the update/restore state
// machine, including a failure after erasing a block (not just an atomic fake
// whole-chip write).
type simulatedDevice struct {
	nor      *fakeNOR
	attempts int
	fault    string
}

func (d *simulatedDevice) Read() ([]byte, error) { return bytes.Clone(d.nor.data), nil }
func (d *simulatedDevice) Write(b []byte) error {
	d.attempts++
	d.nor.failWrite = d.fault == "always" || d.fault == "once" && d.attempts == 1
	d.nor.corruptWrite = d.fault == "verify" && d.attempts == 1
	return program(d.nor, d.nor.erase, b, len(b), 4096, 4096, 4096, nil)
}
func TestUpdateRestoresAfterPartialBlockFailures(t *testing.T) {
	before := bytes.Repeat([]byte{0xaa}, 3*4096)
	target := bytes.Clone(before)
	copy(target[4096:8192], bytes.Repeat([]byte{0x55}, 4096))
	for _, fault := range []string{"once", "verify", "always"} {
		t.Run(fault, func(t *testing.T) {
			d := &simulatedDevice{nor: &fakeNOR{data: bytes.Clone(before)}, fault: fault}
			err := update.Apply(d, before, target, len(before))
			want := update.ErrRestored
			if fault == "always" {
				want = update.ErrRestoreFailed
			}
			if !errors.Is(err, want) {
				t.Fatalf("error: %v", err)
			}
			if fault != "always" && !bytes.Equal(d.nor.data, before) {
				t.Fatal("original not restored")
			}
			if !bytes.Equal(d.nor.data[:4096], before[:4096]) || !bytes.Equal(d.nor.data[8192:], before[8192:]) {
				t.Fatal("protected blocks changed")
			}
		})
	}
}
