// SPDX-License-Identifier: GPL-2.0-or-later
// Package update implements the read, program and restore sequence independently
// of the device backend. Callers must validate image contents and device geometry.
package update

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

// Device reads and writes the complete chip. Write must report an error on any
// failed erase or write, including a partially completed operation.
type Device interface {
	Read() ([]byte, error)
	Write(image []byte) error
}

// ErrRestored means programming failed but the original was restored and verified.
var ErrRestored = errors.New("update failed; original restored and verified")

// ErrRestoreFailed means the chip may be damaged and recovery is required.
var ErrRestoreFailed = errors.New("update and restoration failed; keep power on and use recovery")

// Apply requires a validated complete baseline and target. It reads twice before
// writing, refuses a stale baseline, and attempts restoration on every detected
// write or readback failure. A target already installed is a successful no-op.
func Apply(dev Device, original, target []byte, size int) error {
	return ApplyWithProgress(dev, original, target, size, io.Discard)
}

// ApplyWithProgress reports no-op and restoration transitions to the operator.
func ApplyWithProgress(dev Device, original, target []byte, size int, progress io.Writer) error {
	if size <= 0 || len(original) != size || len(target) != size {
		return errors.New("expected complete original and target images")
	}
	first, err := dev.Read()
	if err != nil {
		return fmt.Errorf("first preflight read: %w", err)
	}
	second, err := dev.Read()
	if err != nil {
		return fmt.Errorf("second preflight read: %w", err)
	}
	if len(first) != size || len(second) != size {
		return errors.New("incomplete preflight read")
	}
	if !bytes.Equal(first, second) {
		return errors.New("preflight reads differ; no erase/write")
	}
	if bytes.Equal(first, target) {
		fmt.Fprintln(progress, "Target already installed; no erase/write.")
		return nil
	}
	if !bytes.Equal(first, original) {
		return errors.New("chip differs from baseline; no erase/write")
	}
	fmt.Fprintln(progress, "Programming target; keep power on until full verification finishes.")
	writeErr := dev.Write(target)
	if writeErr == nil {
		readback, err := dev.Read()
		if err == nil && bytes.Equal(readback, target) {
			return nil
		}
		if err == nil {
			err = errors.New("target readback differs")
		}
		writeErr = err
	}
	fmt.Fprintf(progress, "Programming/verification failed (%v); attempting restoration of the original.\n", writeErr)
	restoreErr := dev.Write(original)
	if restoreErr == nil {
		readback, err := dev.Read()
		if err == nil && bytes.Equal(readback, original) {
			return fmt.Errorf("%w: %v", ErrRestored, writeErr)
		}
		if err == nil {
			err = errors.New("restored readback differs")
		}
		restoreErr = err
	}
	return fmt.Errorf("%w: update: %v; restore: %v", ErrRestoreFailed, writeErr, restoreErr)
}
