// SPDX-License-Identifier: GPL-2.0-or-later
package update

import (
	"bytes"
	"errors"
	"testing"
)

type fakeDevice struct {
	chip                []byte
	reads, writes       int
	mismatch            bool
	failWrites          int
	corruptRead         int
	failRead, shortRead int
}

func (d *fakeDevice) Read() ([]byte, error) {
	d.reads++
	if d.reads == d.failRead {
		return nil, errors.New("read failed")
	}
	b := bytes.Clone(d.chip)
	if d.reads == d.shortRead {
		return b[:len(b)-1], nil
	}
	if d.mismatch && d.reads == 2 || d.corruptRead == d.reads {
		b[0] ^= 1
	}
	return b, nil
}
func (d *fakeDevice) Write(b []byte) error {
	d.writes++
	d.chip = bytes.Clone(b)
	if d.writes <= d.failWrites {
		d.chip[0] ^= 1
		return errors.New("write failed")
	}
	return nil
}
func TestApply(t *testing.T) {
	original, target := []byte("original"), []byte("target!!")
	tests := []struct {
		name   string
		dev    fakeDevice
		want   error
		writes int
		result []byte
	}{
		{"success", fakeDevice{chip: bytes.Clone(original)}, nil, 1, target},
		{"already installed", fakeDevice{chip: bytes.Clone(target)}, nil, 0, target},
		{"different baseline", fakeDevice{chip: []byte("unknown!")}, errors.New("baseline"), 0, []byte("unknown!")},
		{"inconsistent reads", fakeDevice{chip: bytes.Clone(original), mismatch: true}, errors.New("preflight"), 0, original},
		{"first read failure", fakeDevice{chip: bytes.Clone(original), failRead: 1}, errors.New("read"), 0, original},
		{"second read failure", fakeDevice{chip: bytes.Clone(original), failRead: 2}, errors.New("read"), 0, original},
		{"short preflight", fakeDevice{chip: bytes.Clone(original), shortRead: 1}, errors.New("short"), 0, original},
		{"write failure restored", fakeDevice{chip: bytes.Clone(original), failWrites: 1}, ErrRestored, 2, original},
		{"readback failure restored", fakeDevice{chip: bytes.Clone(original), corruptRead: 3}, ErrRestored, 2, original},
		{"readback error restored", fakeDevice{chip: bytes.Clone(original), failRead: 3}, ErrRestored, 2, original},
		{"restore readback error", fakeDevice{chip: bytes.Clone(original), corruptRead: 3, failRead: 4}, ErrRestoreFailed, 2, original},
		{"restore failure", fakeDevice{chip: bytes.Clone(original), failWrites: 2}, ErrRestoreFailed, 2, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Apply(&tt.dev, original, target, len(original))
			if tt.want == nil && err != nil || tt.want != nil && err == nil {
				t.Fatalf("error = %v", err)
			}
			if tt.want == ErrRestored || tt.want == ErrRestoreFailed {
				if !errors.Is(err, tt.want) {
					t.Fatalf("error = %v", err)
				}
			}
			if tt.dev.writes != tt.writes {
				t.Fatalf("writes = %d, want %d", tt.dev.writes, tt.writes)
			}
			if tt.result != nil && !bytes.Equal(tt.dev.chip, tt.result) {
				t.Fatalf("unexpected chip contents %q", tt.dev.chip)
			}
		})
	}
}
