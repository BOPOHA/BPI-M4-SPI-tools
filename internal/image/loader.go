// SPDX-License-Identifier: GPL-2.0-or-later
package image

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Record identifies one component without distributing its contents.
type Record struct {
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// LoaderMetadata identifies the loader and the board components it requires.
type LoaderMetadata struct {
	Format string `json:"format"`
	RAMGiB int    `json:"ram_gib"`
	DDR    Record `json:"ddr"`
	FSBL   Record `json:"fsbl"`
	Loader Record `json:"loader"`
}

func validRecord(r Record, limit int) bool {
	hash, err := hex.DecodeString(r.SHA256)
	return err == nil && len(hash) == sha256.Size && strings.ToLower(r.SHA256) == r.SHA256 && r.Bytes > trailer && r.Bytes <= limit
}

// ParseLoaderMetadata rejects unknown fields, invalid records, and a wrong RAM size.
func ParseLoaderMetadata(data []byte, ram string) (LoaderMetadata, error) {
	var m LoaderMetadata
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return m, fmt.Errorf("loader metadata: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return m, errors.New("loader metadata must contain one JSON object")
	}
	if m.Format != "bpi-m4-spi-loader-v1" || (m.RAMGiB != 1 && m.RAMGiB != 2) || fmt.Sprint(m.RAMGiB) != ram ||
		!validRecord(m.DDR, factory) || !validRecord(m.FSBL, factory) || !validRecord(m.Loader, 0xc0000) {
		return m, errors.New("unsupported loader metadata or selected RAM size")
	}
	return m, nil
}

func matchRecord(data []byte, record Record) bool {
	return len(data) == record.Bytes && fmt.Sprintf("%x", sha256.Sum256(data)) == record.SHA256
}

// CheckCompatibility verifies the DDR and FSBL read from the board.
func CheckCompatibility(before, key []byte, metadata LoaderMetadata) error {
	if len(before) != capacity {
		return errors.New("expected a complete 16 MiB chip image")
	}
	p, err := decode(before, key)
	if err != nil {
		return err
	}
	if !matchRecord(before[p.hw:p.hw+p.size[0]], metadata.DDR) {
		return errors.New("DDR settings do not match the selected RAM variant")
	}
	if !matchRecord(before[p.fsbl:p.fsbl+p.size[2]], metadata.FSBL) {
		return errors.New("retained FSBL does not match the supported component")
	}
	return nil
}

// InstallLoader builds a target with our loader and the board's retained components.
func InstallLoader(before, second, loader, key []byte, metadata LoaderMetadata, erase int) (Plan, error) {
	if err := CheckCompatibility(before, key, metadata); err != nil {
		return Plan{}, err
	}
	if !matchRecord(loader, metadata.Loader) || len(loader) < 4 || binary.LittleEndian.Uint32(loader[:4])&0xfc000000 != 0x14000000 ||
		!bytes.Contains(loader, []byte("BOPOHA/BPI-M4-SPI")) || !bytes.Contains(loader, []byte("BPI_M4_SPI_BOOT")) {
		return Plan{}, errors.New("loader bytes do not match the supported firmware")
	}
	return packLoader(before, second, loader, key, erase)
}
