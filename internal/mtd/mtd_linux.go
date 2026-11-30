// SPDX-License-Identifier: GPL-2.0-or-later
// Package mtd implements whole-chip NOR access through Linux's stable MTD ABI.
package mtd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/image"
)

const memGetInfo = 0x80204d01 // _IOR('M', 1, struct mtd_info_user), 32 bytes
const memErase = 0x40084d02   // _IOW('M', 2, struct erase_info_user), 8 bytes

type info struct {
	Type                                       uint8
	Padding                                    [3]byte
	Flags, Size, EraseSize, WriteSize, OOBSize uint32
	Padding64                                  uint64
}
type eraseRequest struct{ Start, Length uint32 }

// Device keeps the same character device open and locked throughout an operation.
type Device struct {
	file              *os.File
	Path, Sysfs, Name string
	Erase             int
	start, count      int
	progress          io.Writer
}

var devicePattern = regexp.MustCompile(`^/dev/mtd[0-9]+$`)

func readText(path string) (string, error) {
	b, e := os.ReadFile(path)
	return strings.TrimSpace(string(b)), e
}
func ioctl(fd uintptr, request uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(arg))
	runtime.KeepAlive(arg)
	if errno != 0 {
		return errno
	}
	return nil
}

// Open discovers the qualified controller by default. An explicit /dev/mtdN
// supports older inspected kernels which do not expose the modern name/JEDEC.
func Open(requested string, writable bool, progress io.Writer) (*Device, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("run MTD access manually from the board administrator terminal")
	}
	selected := requested
	if selected == "" {
		matches, _ := filepath.Glob("/sys/class/mtd/mtd[0-9]*")
		for _, p := range matches {
			if !devicePattern.MatchString("/dev/" + filepath.Base(p)) {
				continue
			}
			name, e := readText(filepath.Join(p, "name"))
			if e == nil && name == "bpi-m4-boot-nor" {
				if selected != "" {
					return nil, errors.New("multiple boot NOR devices; select the inspected whole-chip /dev/mtdN")
				}
				selected = "/dev/" + filepath.Base(p)
			}
		}
		if selected == "" {
			return nil, errors.New("no qualified boot NOR found; inspect and supply a whole-chip /dev/mtdN, or use prepare-files/UART")
		}
	}
	if !devicePattern.MatchString(selected) {
		return nil, errors.New("select /dev/mtdN, a whole-chip MTD character device")
	}
	sys := filepath.Join("/sys/class/mtd", filepath.Base(selected))
	real, e := filepath.EvalSymlinks(sys)
	if e != nil {
		return nil, e
	}
	if requested == "" {
		controller := strings.Split(real, "/mtd/")[0]
		if filepath.Base(controller) != "9801a800.flash-controller" {
			return nil, errors.New("wrong NOR controller")
		}
		id, e := readText(filepath.Join(controller, "jedec_id"))
		if e != nil || id != "ef4018" {
			return nil, errors.New("unexpected or unreadable JEDEC ID")
		}
	}
	typ, e := readText(filepath.Join(sys, "type"))
	if e != nil || typ != "nor" {
		return nil, errors.New("selected device is not NOR")
	}
	size, e := readText(filepath.Join(sys, "size"))
	if e != nil || size != strconv.Itoa(image.Capacity) {
		return nil, errors.New("expected a complete 16777216-byte NOR")
	}
	eraseText, e := readText(filepath.Join(sys, "erasesize"))
	if e != nil {
		return nil, e
	}
	erase, e := strconv.Atoi(eraseText)
	if e != nil || erase < 4096 || erase > 65536 || erase&(erase-1) != 0 {
		return nil, errors.New("unsupported erase geometry")
	}
	flags := syscall.O_RDONLY
	if writable {
		flags = syscall.O_RDWR
	}
	fd, e := syscall.Open(selected, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), selected)
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	var stat syscall.Stat_t
	if e = syscall.Fstat(fd, &stat); e != nil {
		return nil, e
	}
	if stat.Mode&syscall.S_IFMT != syscall.S_IFCHR {
		return nil, errors.New("expected an MTD character device")
	}
	major := ((stat.Rdev >> 8) & 0xfff) | ((stat.Rdev >> 32) & 0xfffff000)
	minor := (stat.Rdev & 0xff) | ((stat.Rdev >> 12) & 0xffffff00)
	dev, e := readText(filepath.Join(sys, "dev"))
	if e != nil || dev != fmt.Sprintf("%d:%d", major, minor) {
		return nil, errors.New("device/sysfs numbers differ")
	}
	if e = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return nil, fmt.Errorf("another process holds the NOR lock: %w", e)
	}
	var geometry info
	if e = ioctl(f.Fd(), memGetInfo, unsafe.Pointer(&geometry)); e != nil {
		return nil, fmt.Errorf("MEMGETINFO: %w", e)
	}
	if geometry.Type != 3 || geometry.Size != image.Capacity || int(geometry.EraseSize) != erase || geometry.WriteSize != 1 {
		return nil, errors.New("MTD ioctl/sysfs geometry differs or unsupported NOR writesize")
	}
	if writable && geometry.Flags&0x400 == 0 {
		return nil, errors.New("NOR is read-only")
	}
	name, e := readText(filepath.Join(sys, "name"))
	if e != nil {
		return nil, e
	}
	ok = true
	return &Device{file: f, Path: selected, Sysfs: real, Name: name, Erase: erase, progress: progress}, nil
}

func (d *Device) Close() error { return d.file.Close() }
func (d *Device) SetSpan(start, count int) error {
	if start < 0 || count < 0 || start%d.Erase != 0 || count%d.Erase != 0 || start > image.Capacity-count {
		return errors.New("invalid programming span")
	}
	d.start, d.count = start, count
	return nil
}
func (d *Device) Read() ([]byte, error) {
	data := make([]byte, image.Capacity)
	_, e := d.file.ReadAt(data, 0)
	if e != nil {
		return nil, fmt.Errorf("complete NOR read: %w", e)
	}
	return data, nil
}

// Write programs only differing erase blocks in the previously validated span.
// Every erased block is blank-checked and every programmed block is read back.
func (d *Device) Write(target []byte) error {
	return program(d.file, func(start, length int) error {
		request := eraseRequest{uint32(start), uint32(length)}
		return ioctl(d.file.Fd(), memErase, unsafe.Pointer(&request))
	}, target, image.Capacity, d.Erase, d.start, d.count, d.progress)
}
