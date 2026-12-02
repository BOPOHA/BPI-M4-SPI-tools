// SPDX-License-Identifier: GPL-2.0-or-later
package image

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// bootRecord adds standard SHA256 padding and the digest of the raw code.
// The header's 520-byte size adjustment does not describe this padding.
func bootRecord(raw []byte) []byte {
	zeros := (56 - (len(raw)+1)%64 + 64) % 64
	record := make([]byte, len(raw)+1+zeros+8+sha256.Size)
	copy(record, raw)
	record[len(raw)] = 0x80
	binary.BigEndian.PutUint64(record[len(record)-40:], uint64(len(raw))*8)
	digest := sha256.Sum256(raw)
	copy(record[len(record)-sha256.Size:], digest[:])
	return record
}

// checkBootRecord checks the code, length, padding, and digest used by FSBL.
// Run this check for captures and targets, including saved rollback stages.
func checkBootRecord(record []byte) error {
	if len(record) < 41 {
		return errors.New("U-Boot SHA256 record is too short")
	}
	bits := binary.BigEndian.Uint64(record[len(record)-40:])
	length := bits / 8
	if bits%8 != 0 || length == 0 || length >= uint64(len(record)-40) {
		return errors.New("U-Boot SHA256 padding length is invalid")
	}
	n := int(length)
	zeros := (56 - (n+1)%64 + 64) % 64
	padding := make([]byte, 1+zeros+8)
	padding[0] = 0x80
	binary.BigEndian.PutUint64(padding[len(padding)-8:], bits)
	if !bytes.Equal(record[n:len(record)-sha256.Size], padding) {
		return errors.New("U-Boot SHA256 padding is invalid")
	}
	digest := sha256.Sum256(record[:n])
	if !bytes.Equal(digest[:], record[len(record)-sha256.Size:]) {
		return errors.New("U-Boot SHA256 digest failed")
	}
	return nil
}
