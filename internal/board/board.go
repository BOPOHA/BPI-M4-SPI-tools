// SPDX-License-Identifier: GPL-2.0-or-later
package board

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/image"
	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/mtd"
	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/update"
)

const usage = `Usage: bpi-m4-spi [OPTIONS] COMMAND
  inspect [MTD]                         read and identify the complete chip
  prepare 1|2 NEW_DIR [MTD]              prepare an update without writing NOR
  flash 1|2 NEW_DIR [MTD]                prepare and apply an update
  apply STAGE [MTD]                     apply a verified stage
  rollback OLD_STAGE NEW_DIR [MTD]      prepare rollback from fresh reads
  restore-original 1|2 NEW_DIR [MTD]    prepare and apply --original
  prepare-files 1|2 FIRST SECOND ERASE NEW_DIR
  rollback-files OLD_STAGE FIRST SECOND ERASE NEW_DIR
  restore-original-files 1|2 FIRST SECOND ERASE NEW_DIR
  image prepare|restore|check|recovery|crc ...
Options (before COMMAND):
  --root DIR              extracted RPM root (auto-detected beside executable)
  --firmware DIR          firmware directory (default ROOT/usr/lib/bpi-m4/spi)
  --original FILE         trusted full-chip image, boot region, or vendor loader
  --original-sha256 HASH  trusted SHA256 of --original
  --version
No command reboots. Installation only puts files on disk.
`

type options struct{ root, firmware, original, originalHash string }

func defaultRoot() string {
	exe, e := os.Executable()
	if e != nil {
		return "/"
	}
	dir := filepath.Dir(exe)
	if strings.HasSuffix(dir, "/usr/bin") {
		return strings.TrimSuffix(dir, "/usr/bin") + "/"
	}
	if _, e := os.Stat(filepath.Join(dir, "usr/lib/bpi-m4/spi")); e == nil {
		return dir
	}
	return "/"
}

// Run executes a board command and returns documented exit codes. Image-only
// commands never open devices or need installed firmware.
func Run(args []string, stdout, stderr io.Writer, version string) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintf(stdout, "bpi-m4-spi %s\n", version)
		return 0
	}
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "help" || args[0] == "-h") {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if args[0] == "image" {
		return image.Run(args[1:], stdout, stderr, version)
	}
	fs := flag.NewFlagSet("bpi-m4-spi", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	var opts options
	fs.StringVar(&opts.root, "root", defaultRoot(), "extracted RPM root")
	fs.StringVar(&opts.firmware, "firmware", "", "firmware directory")
	fs.StringVar(&opts.original, "original", "", "trusted original image")
	fs.StringVar(&opts.originalHash, "original-sha256", "", "trusted original SHA256")
	if e := fs.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if opts.firmware == "" {
		opts.firmware = filepath.Join(opts.root, "usr/lib/bpi-m4/spi")
	}
	e := command(fs.Args(), opts, stdout, stderr)
	if e == nil {
		return 0
	}
	fmt.Fprintln(stderr, "bpi-m4-spi:", e)
	if errors.Is(e, update.ErrRestored) {
		return 2
	}
	if errors.Is(e, update.ErrRestoreFailed) {
		return 3
	}
	return 1
}

func reference(opts options) (*originalReference, []byte, error) {
	if opts.original == "" && opts.originalHash == "" {
		return nil, nil, nil
	}
	if opts.original == "" || len(opts.originalHash) != 64 {
		return nil, nil, errors.New("supply both --original FILE and --original-sha256 HASH")
	}
	path, e := filepath.Abs(opts.original)
	if e != nil {
		return nil, nil, e
	}
	b, e := image.Load(path, image.Capacity)
	if e != nil {
		return nil, nil, e
	}
	if digest(b) != opts.originalHash {
		return nil, nil, errors.New("original image checksum failure")
	}
	return &originalReference{path, opts.originalHash}, b, nil
}
func ramValid(ram string) bool { return ram == "1" || ram == "2" }
func command(args []string, opts options, out, errout io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	mode := args[0]
	a := args[1:]
	var ram, work, requested, first, second, oldPath string
	var erase int
	var e error
	var candidate []byte
	overlay := true
	isFiles := strings.HasSuffix(mode, "-files")
	var old stage
	switch mode {
	case "inspect":
		if len(a) > 1 {
			return errors.New("usage: inspect [MTD]")
		}
		if len(a) == 1 {
			requested = a[0]
		}
		d, e := mtd.Open(requested, false, out)
		if e != nil {
			return e
		}
		defer d.Close()
		showDevice(out, d)
		x, e := d.Read()
		if e != nil {
			return e
		}
		y, e := d.Read()
		if e != nil {
			return e
		}
		if !bytes.Equal(x, y) {
			return errors.New("complete chip reads differ")
		}
		fmt.Fprintf(out, "SHA256 %s\n", digest(x))
		ref, b, e := reference(opts)
		if e != nil {
			return e
		}
		if ref != nil {
			fmt.Fprintf(out, "Original reference matches complete chip: %t\n", bytes.Equal(x, b))
		}
		return nil
	case "prepare", "flash", "update", "restore-original":
		if len(a) < 2 || len(a) > 3 || !ramValid(a[0]) {
			return fmt.Errorf("usage: %s 1|2 NEW_DIR [MTD]", mode)
		}
		ram, work = a[0], a[1]
		if len(a) == 3 {
			requested = a[2]
		}
	case "apply":
		if len(a) < 1 || len(a) > 2 {
			return errors.New("usage: apply STAGE [MTD]")
		}
		s, e := loadStage(a[0])
		if e != nil {
			return e
		}
		if e = verifyFirmware(opts.firmware, s.ram); e != nil {
			return e
		}
		if e = verifyTools(opts.root); e != nil {
			return e
		}
		if len(a) == 2 {
			requested = a[1]
		}
		d, e := mtd.Open(requested, true, out)
		if e != nil {
			return e
		}
		defer d.Close()
		showDevice(out, d)
		return apply(d, s, opts.firmware, out, errout)
	case "rollback":
		if len(a) < 2 || len(a) > 3 {
			return errors.New("usage: rollback OLD_STAGE NEW_DIR [MTD]")
		}
		oldPath, work = a[0], a[1]
		if len(a) == 3 {
			requested = a[2]
		}
	case "prepare-files", "restore-original-files":
		if len(a) != 5 || !ramValid(a[0]) {
			return fmt.Errorf("usage: %s 1|2 FIRST SECOND ERASE NEW_DIR", mode)
		}
		ram, first, second, work = a[0], a[1], a[2], a[4]
		erase, e = strconv.Atoi(a[3])
		if e != nil {
			return errors.New("invalid erase size")
		}
	case "rollback-files":
		if len(a) != 5 {
			return errors.New("usage: rollback-files OLD_STAGE FIRST SECOND ERASE NEW_DIR")
		}
		oldPath, first, second, work = a[0], a[1], a[2], a[4]
		erase, e = strconv.Atoi(a[3])
		if e != nil {
			return errors.New("invalid erase size")
		}
	default:
		return fmt.Errorf("unknown command %q; run bpi-m4-spi --help", mode)
	}
	if oldPath != "" {
		old, e = loadStage(oldPath)
		if e != nil {
			return e
		}
		ram = old.ram
		candidate = old.original
		overlay = false
	}
	if e = verifyFirmware(opts.firmware, ram); e != nil {
		return e
	}
	if e = verifyTools(opts.root); e != nil {
		return e
	}
	ref, original, e := reference(opts)
	if e != nil {
		return e
	}
	if strings.HasPrefix(mode, "restore-original") {
		if ref == nil {
			return errors.New("restore-original requires --original and --original-sha256")
		}
		candidate = original
		overlay = len(original) != image.Capacity
	}
	if candidate == nil {
		candidate, e = image.Load(filepath.Join(opts.firmware, ram+"GB/boot.bin"), 0x200000)
		if e != nil {
			return e
		}
	}
	key, e := image.Load(filepath.Join(opts.firmware, ram+"GB/header-key.bin"), 16)
	if e != nil {
		return e
	}
	var d *mtd.Device
	var x, y []byte
	if isFiles {
		x, e = image.Load(first, image.Capacity)
		if e != nil {
			return e
		}
		y, e = image.Load(second, image.Capacity)
		if e != nil {
			return e
		}
	} else {
		writeNow := mode == "flash" || mode == "update" || mode == "restore-original"
		d, e = mtd.Open(requested, writeNow, out)
		if e != nil {
			return e
		}
		defer d.Close()
		erase = d.Erase
		showDevice(out, d)
		x, e = d.Read()
		if e != nil {
			return e
		}
		y, e = d.Read()
		if e != nil {
			return e
		}
	}
	var plan image.Plan
	if oldPath != "" || strings.HasPrefix(mode, "restore-original") {
		selected, err := image.Load(filepath.Join(opts.firmware, ram+"GB/boot.bin"), 0x200000)
		if err != nil {
			return err
		}
		if _, err = image.Build(x, y, selected, key, erase, true); err != nil {
			return fmt.Errorf("selected RAM firmware: %w", err)
		}
	}
	if strings.HasPrefix(mode, "restore-original") && len(candidate) != image.Capacity && len(candidate) >= 4 && binary.LittleEndian.Uint32(candidate[:4]) == 0x1400000a {
		plan, e = image.ReplaceLoader(x, y, candidate, key, erase)
	} else {
		plan, e = image.Build(x, y, candidate, key, erase, overlay)
	}
	if e != nil {
		return e
	}
	if e = newDirectory(work); e != nil {
		return e
	}
	s := stage{dir: filepath.Join(work, "stage"), ram: ram, original: plan.Original, target: plan.Target}
	backupSource := "new full-chip backup"
	if ref != nil && len(original) == image.Capacity && bytes.Equal(plan.Original, original) {
		s.reference = ref
		backupSource = "verified original reference; no new chip backup"
	}
	if e = saveStage(s, plan); e != nil {
		return e
	}
	info, e := image.Load(filepath.Join(opts.firmware, ram+"GB/build-info"), 1024*1024)
	if e != nil {
		return e
	}
	device := "none (files)"
	sys := "none"
	if d != nil {
		device = d.Path
		sys = d.Sysfs
	}
	var uname syscall.Utsname
	if e = syscall.Uname(&uname); e != nil {
		return e
	}
	discovery := fmt.Sprintf("kernel_release=%s\nmachine=%s\ndevice=%s\nsysfs=%s\nerase_bytes=%d\nram_gib=%s\noriginal_sha256=%s\ntarget_sha256=%s\nbackup_source=%s\n%s", utsString(uname.Release[:]), utsString(uname.Machine[:]), device, sys, erase, ram, digest(plan.Original), digest(plan.Target), backupSource, info)
	if d != nil {
		proc, err := os.ReadFile("/proc/mtd")
		if err != nil {
			return err
		}
		discovery += "\n/proc/mtd:\n" + string(proc)
	}
	if e = save(work, "discovery.txt", []byte(discovery)); e != nil {
		return e
	}
	if e = writeManifest(work, []string{"discovery.txt"}); e != nil {
		return e
	}
	recoveryDir := filepath.Join(work, "recovery")
	if e = os.Mkdir(recoveryDir, 0700); e != nil {
		return e
	}
	originalPath := filepath.Join(s.dir, "ORIGINAL.BIN")
	if s.reference != nil {
		originalPath = s.reference.Path
	}
	recoveryImage := originalPath
	if oldPath != "" {
		recoveryImage = filepath.Join(old.dir, "ORIGINAL.BIN")
		if old.reference != nil {
			recoveryImage = old.reference.Path
		}
	}
	if strings.HasPrefix(mode, "restore-original") {
		recoveryImage = filepath.Join(s.dir, "TARGET.BIN")
	}
	code, e := image.Execute([]string{"recovery", recoveryImage, filepath.Join(opts.firmware, ram+"GB/header-key.bin"), filepath.Join(opts.firmware, "handoff-template.bin"), recoveryDir}, io.Discard)
	if e != nil {
		return fmt.Errorf("recovery extraction: %w", e)
	}
	if code == 4 {
		fmt.Fprintln(out, "No original vendor writer found; retain the existing qualified UART recovery set.")
	}
	crc, e := image.Load(filepath.Join(opts.firmware, "SPICRC.BIN"), 88)
	if e != nil {
		return e
	}
	if len(crc) != 88 {
		return errors.New("invalid CRC helper size")
	}
	if e = save(recoveryDir, "SPICRC.BIN", crc); e != nil {
		return e
	}
	if e = recoveryInstructions(work, plan, originalPath); e != nil {
		return e
	}
	fmt.Fprintf(out, "Changed erase span (offset bytes): %d %d\nOriginal SHA256 %s\nTarget SHA256 %s\nPrepared: %s\n%s\nPreparation performed no erase/write or reboot.\n", plan.Start, plan.Count, digest(plan.Original), digest(plan.Target), work, backupSource)
	if mode == "flash" || mode == "update" || mode == "restore-original" {
		saved, e := loadStage(s.dir)
		if e != nil {
			return e
		}
		return apply(d, saved, opts.firmware, out, errout)
	}
	if !isFiles {
		executable, err := os.Executable()
		if err != nil {
			executable = "bpi-m4-spi"
		}
		fmt.Fprintf(out, "After reviewing the stage, run manually: %s --root %s --firmware %s apply %s", shellQuote(executable), shellQuote(opts.root), shellQuote(opts.firmware), shellQuote(s.dir))
		if requested != "" {
			fmt.Fprintf(out, " %s", shellQuote(requested))
		}
		fmt.Fprintln(out)
	}
	return nil
}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

func utsString(chars []int8) string {
	var b []byte
	for _, c := range chars {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}
func showDevice(out io.Writer, d *mtd.Device) {
	fmt.Fprintf(out, "NOR: %s (%s), %d bytes, erase %d bytes\nSysfs: %s\n", d.Path, d.Name, image.Capacity, d.Erase, d.Sysfs)
}

func apply(d *mtd.Device, s stage, firmware string, out, errout io.Writer) error {
	key, e := image.Load(filepath.Join(firmware, s.ram+"GB/header-key.bin"), 16)
	if e != nil {
		return e
	}
	plan, e := image.Validate(s.original, s.target, key, d.Erase)
	if e != nil {
		return e
	}
	selected, e := image.Load(filepath.Join(firmware, s.ram+"GB/boot.bin"), 0x200000)
	if e != nil {
		return e
	}
	if _, e = image.Build(s.original, s.original, selected, key, d.Erase, true); e != nil {
		return fmt.Errorf("selected RAM firmware: %w", e)
	}
	recorded, e := image.Load(filepath.Join(s.dir, "SPAN"), 1024)
	if e != nil {
		return e
	}
	if strings.TrimSpace(string(recorded)) != fmt.Sprintf("%d %d", plan.Start, plan.Count) {
		return errors.New("stage span differs from validated image/geometry")
	}
	if e = d.SetSpan(plan.Start, plan.Count); e != nil {
		return e
	}
	// Persist the verified stage before the first destructive operation.
	if e = freeSpace(s.dir); e != nil {
		return e
	}
	if e = persistStage(s); e != nil {
		return e
	}
	signals := make(chan os.Signal, 4)
	done := make(chan struct{})
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	defer close(done)
	go func() {
		for {
			select {
			case <-signals:
				fmt.Fprintln(errout, "Interrupt deferred until programming/verification or restoration finishes; keep power on.")
			case <-done:
				return
			}
		}
	}()
	fmt.Fprintf(out, "Applying validated erase span: %d %d\n", plan.Start, plan.Count)
	if e = update.ApplyWithProgress(d, plan.Original, plan.Target, image.Capacity, out); e != nil {
		return e
	}
	fmt.Fprintln(out, "Complete 16777216-byte target verified. No reboot performed.")
	return nil
}
