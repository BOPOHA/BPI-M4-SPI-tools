// SPDX-License-Identifier: GPL-2.0-or-later
// Prepare regular images only. Linux MTD operations belong to mtd-utils.
package main

import (
	"bytes"
	"crypto/aes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strconv"
	"syscall"
)

const (
	capacity = 0x1000000
	header   = 0x30800
	factory  = 0x200000
	trailer  = 520
)

var version = "dev"

type parts struct {
	hw, ub, fsbl, end int
	size              [3]int
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintf(stdout, "bpi-m4-spi-image %s\n", version)
		return 0
	}
	code, err := command(args, stdout)
	if err != nil {
		fmt.Fprintln(stderr, "SPI image:", err)
		return 1
	}
	if code == 4 {
		fmt.Fprintln(stderr, "No original vendor writer in this image; retain an existing UART recovery set.")
	}
	return code
}

// O_NONBLOCK avoids blocking on a FIFO before its type can be rejected.
func load(path string, limit int) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > int64(limit) {
		return nil, errors.New("input must be a nonempty bounded regular file")
	}
	data := make([]byte, int(st.Size()))
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, fmt.Errorf("short input read: %w", err)
	}
	var extra [1]byte
	if n, err := f.Read(extra[:]); n != 0 || err != io.EOF {
		return nil, errors.New("input size changed")
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return data, nil
}

func decode(image, key []byte) (parts, error) {
	var p parts
	if len(image) < header+96 || len(key) != 16 {
		return p, errors.New("invalid header/key size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return p, err
	}
	plain := make([]byte, 96)
	for i := 0; i < len(plain); i += aes.BlockSize {
		block.Decrypt(plain[i:i+aes.BlockSize], image[header+i:header+i+aes.BlockSize])
	}
	digest := sha256.Sum256(plain[:64])
	if !bytes.Equal(digest[:], plain[64:]) {
		return p, errors.New("header digest failed")
	}
	for _, b := range plain[12:64] {
		if b != 0 {
			return p, errors.New("unsupported header fields")
		}
	}
	p.end = header + 96
	for i := range p.size {
		raw := binary.LittleEndian.Uint32(plain[i*4:])
		if raw == 0 || raw > factory-trailer || int(raw)+trailer > factory-p.end {
			return p, errors.New("header overlaps factory data")
		}
		p.size[i] = int(raw) + trailer
		p.end += p.size[i]
	}
	if p.end > len(image) {
		return p, errors.New("truncated header payload")
	}
	p.hw = header + 96
	p.ub = p.hw + p.size[0]
	p.fsbl = p.ub + p.size[1]
	return p, nil
}

func sameFirmware(a []byte, x parts, b []byte, y parts) error {
	if !bytes.Equal(a[x.hw:x.hw+x.size[0]], b[y.hw:y.hw+y.size[0]]) {
		return errors.New("DDR settings do not match the selected RAM variant")
	}
	if !bytes.Equal(a[x.fsbl:x.fsbl+x.size[2]], b[y.fsbl:y.fsbl+y.size[2]]) {
		return errors.New("retained FSBL differs")
	}
	return nil
}

func eraseSize(text string) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < 4096 || n > 65536 || n&(n-1) != 0 {
		return 0, errors.New("unsupported erase geometry")
	}
	return n, nil
}

func bounds(before, target []byte, erase int) (int, int, error) {
	if len(before) != capacity || len(target) != capacity {
		return 0, 0, errors.New("expected complete 16 MiB images")
	}
	if !bytes.Equal(before[:header], target[:header]) || !bytes.Equal(before[factory:], target[factory:]) {
		return 0, 0, errors.New("target changes ROM, parameters or factory data")
	}
	end := header
	for i := header; i < factory; i++ {
		if before[i] != target[i] {
			end = i + 1
		}
	}
	start := header & ^(erase - 1)
	count := 0
	if end != header {
		count = (end+erase-1) & ^(erase-1) - start
	}
	if start+count > factory {
		return 0, 0, errors.New("erase rounding overlaps factory data")
	}
	return start, count, nil
}

func saveFiles(path string, names []string, data [][]byte) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("output directory must already exist: %w", err)
	}
	dir := os.NewFile(uintptr(fd), path)
	defer dir.Close()
	for i, name := range names {
		out, err := syscall.Openat(fd, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
		if err != nil {
			return fmt.Errorf("output must be new: %w", err)
		}
		f := os.NewFile(uintptr(out), name)
		_, writeErr := f.Write(data[i])
		syncErr := f.Sync()
		closeErr := f.Close()
		if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
			return fmt.Errorf("output persistence: %w", err)
		}
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func recovery(args []string) (int, error) {
	image, err := load(args[1], capacity)
	if err != nil {
		return 0, err
	}
	key, err := load(args[2], 16)
	if err != nil {
		return 0, err
	}
	template, err := load(args[3], 76)
	if err != nil {
		return 0, err
	}
	p, err := decode(image, key)
	if err != nil {
		return 0, err
	}
	if len(image) != capacity || len(template) != 76 ||
		binary.LittleEndian.Uint32(template[12:]) != 0xd2800002 ||
		binary.LittleEndian.Uint32(template[16:]) != 0xf2a00002 {
		return 0, errors.New("unsupported recovery template")
	}
	if p.size[1] > 0xc0000 {
		return 0, errors.New("writer exceeds bounded handoff")
	}
	writer := image[p.ub : p.ub+p.size[1]]
	if !bytes.Contains(writer, []byte("U-Boot 2015.07")) || !bytes.Contains(writer, []byte("rtkspi")) {
		return 4, nil
	}
	binary.LittleEndian.PutUint32(template[12:], 0xd2800002|uint32(p.size[1]&65535)<<5)
	binary.LittleEndian.PutUint32(template[16:], 0xf2a00002|uint32(p.size[1]>>16)<<5)
	return 0, saveFiles(args[4], []string{"SPIWR.BIN", "SPIHAND.BIN"}, [][]byte{writer, template})
}

func command(args []string, stdout io.Writer) (int, error) {
	if len(args) == 2 && args[0] == "crc" {
		data, err := load(args[1], capacity)
		if err != nil {
			return 0, err
		}
		_, err = fmt.Fprintf(stdout, "%08x\n", crc32.ChecksumIEEE(data))
		return 0, err
	}
	if len(args) == 5 && args[0] == "recovery" {
		return recovery(args)
	}
	prepare := len(args) == 7 && args[0] == "prepare"
	restore := len(args) == 7 && args[0] == "restore"
	check := len(args) == 5 && args[0] == "check"
	if !prepare && !restore && !check {
		return 0, errors.New("usage: prepare|restore BEFORE SECOND CANDIDATE KEY ERASE OUTDIR | check BEFORE TARGET KEY ERASE | recovery IMAGE KEY TEMPLATE OUTDIR | crc FILE | --version")
	}
	before, err := load(args[1], capacity)
	if err != nil {
		return 0, err
	}
	other, err := load(args[2], capacity)
	if err != nil {
		return 0, err
	}
	keyIndex := 4
	if check {
		keyIndex = 3
	}
	key, err := load(args[keyIndex], 16)
	if err != nil {
		return 0, err
	}
	erase, err := eraseSize(args[keyIndex+1])
	if err != nil {
		return 0, err
	}
	old, err := decode(before, key)
	if err != nil {
		return 0, err
	}
	if len(before) != capacity {
		return 0, errors.New("expected a complete 16 MiB baseline")
	}
	target := other
	if !check {
		if !bytes.Equal(before, other) {
			return 0, errors.New("complete chip captures differ")
		}
		limit := capacity
		if prepare {
			limit = factory
		}
		target, err = load(args[3], limit)
		if err != nil {
			return 0, err
		}
	}
	next, err := decode(target, key)
	if err != nil {
		return 0, err
	}
	if err := sameFirmware(before, old, target, next); err != nil {
		return 0, err
	}
	if prepare {
		if len(target) != next.end {
			return 0, errors.New("candidate/header size differs")
		}
		full := bytes.Clone(before)
		copy(full[header:], target[header:])
		target = full
	}
	start, count, err := bounds(before, target, erase)
	if err != nil {
		return 0, err
	}
	if !check {
		if err := saveFiles(args[6], []string{"ORIGINAL.BIN", "TARGET.BIN"}, [][]byte{before, target}); err != nil {
			return 0, err
		}
	}
	_, err = fmt.Fprintf(stdout, "%d %d\n", start, count)
	return 0, err
}
