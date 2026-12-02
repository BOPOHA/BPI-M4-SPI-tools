package tests

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

const (
	headerSize    = 0x30800
	factoryOffset = 0x200000
	capacity      = 0x1000000
)

var zeroKey = make([]byte, 16)

var toolPath string

func TestMain(m *testing.M) {
	if tool := os.Getenv("SPI_TOOL"); tool != "" {
		toolPath = tool
		os.Exit(m.Run())
	}
	root := repoRoot()
	dir, err := os.MkdirTemp("", "bpi-m4-spi-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	toolPath = filepath.Join(dir, "bpi-m4-spi")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-trimpath",
		"-ldflags=-s -w", "-o", toolPath, "./cmd/bpi-m4-spi")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local")
	if output, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build bpi-m4-spi: %v\n%s", err, output)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

func sha256hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func replace(data []byte, start, end int, replacement []byte) []byte {
	out := make([]byte, 0, len(data)-(end-start)+len(replacement))
	out = append(out, data[:start]...)
	out = append(out, replacement...)
	return append(out, data[end:]...)
}

func bootRecord(raw []byte) []byte {
	zeros := ((55-len(raw))%64 + 64) % 64
	out := append([]byte{}, raw...)
	out = append(out, 0x80)
	out = append(out, make([]byte, zeros)...)
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(raw)*8))
	out = append(out, size[:]...)
	sum := sha256.Sum256(raw)
	return append(out, sum[:]...)
}

func ecbEncrypt(block cipher.Block, src []byte) []byte {
	dst := make([]byte, len(src))
	for offset := 0; offset < len(src); offset += aes.BlockSize {
		block.Encrypt(dst[offset:offset+aes.BlockSize], src[offset:offset+aes.BlockSize])
	}
	return dst
}

func ecbDecrypt(block cipher.Block, src []byte) []byte {
	dst := make([]byte, len(src))
	for offset := 0; offset < len(src); offset += aes.BlockSize {
		block.Decrypt(dst[offset:offset+aes.BlockSize], src[offset:offset+aes.BlockSize])
	}
	return dst
}

func region(ubSize int, vendor bool) []byte {
	raw := bytes.Repeat([]byte{'U'}, ubSize)
	if vendor {
		copy(raw, []byte("U-Boot 2015.07 rtkspi"))
	}
	ub := bootRecord(raw)
	plain := make([]byte, 0, 96)
	var sizes [12]byte
	binary.LittleEndian.PutUint32(sizes[0:], uint32(600-520))
	binary.LittleEndian.PutUint32(sizes[4:], uint32(len(ub)-520))
	binary.LittleEndian.PutUint32(sizes[8:], uint32(600-520))
	plain = append(plain, sizes[:]...)
	plain = append(plain, make([]byte, 52)...)
	sum := sha256.Sum256(plain)
	plain = append(plain, sum[:]...)
	block, err := aes.NewCipher(zeroKey)
	if err != nil {
		panic(err)
	}
	out := make([]byte, 0, headerSize+len(plain)+600+len(ub)+600)
	out = append(out, make([]byte, headerSize)...)
	out = append(out, ecbEncrypt(block, plain)...)
	out = append(out, bytes.Repeat([]byte{'H'}, 600)...)
	out = append(out, ub...)
	out = append(out, bytes.Repeat([]byte{'F'}, 600)...)
	return out
}

type result struct {
	stdout string
	stderr string
	code   int
}

type suite struct {
	t        *testing.T
	dir      string
	original []byte
	stage    string
}

func newSuite(t *testing.T) *suite {
	t.Helper()
	s := &suite{t: t, dir: t.TempDir()}
	old := region(9000, false)
	s.original = make([]byte, 0, capacity)
	s.original = append(s.original, bytes.Repeat([]byte{0xff}, 0x30000)...)
	s.original = append(s.original, bytes.Repeat([]byte{'P'}, 0x800)...)
	s.original = append(s.original, old[headerSize:]...)
	s.original = append(s.original, bytes.Repeat([]byte{0xa5}, capacity-len(s.original))...)
	for _, name := range []string{"a", "b"} {
		writeFile(t, filepath.Join(s.dir, name), s.original)
	}
	writeFile(t, filepath.Join(s.dir, "candidate"), region(3000, false))
	writeFile(t, filepath.Join(s.dir, "key"), make([]byte, 16))
	s.stage = filepath.Join(s.dir, "stage")
	if err := os.Mkdir(s.stage, 0o700); err != nil {
		t.Fatal(err)
	}
	return s
}

func runBinary(t *testing.T, path string, ok bool, env []string, args ...string) result {
	t.Helper()
	cmd := exec.Command(path, args...)
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			t.Fatalf("run %s: %v", path, err)
		}
	}
	if ok && code != 0 {
		t.Fatalf("%s %s failed with %d: %s", path, strings.Join(args, " "), code, stderr.String())
	}
	if !ok && code == 0 {
		t.Fatalf("%s %s unexpectedly succeeded: %s", path, strings.Join(args, " "), stdout.String())
	}
	return result{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

func (s *suite) runTool(ok bool, args ...string) result {
	s.t.Helper()
	return runBinary(s.t, toolPath, ok, nil, append([]string{"image"}, args...)...)
}

func (s *suite) prepare(erase string, ok bool) result {
	s.t.Helper()
	return s.runTool(ok, "prepare", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "b"),
		filepath.Join(s.dir, "candidate"), filepath.Join(s.dir, "key"), erase, s.stage)
}

func (s *suite) boardCommand(bundle string, ok bool, args ...string) result {
	s.t.Helper()
	env := []string{}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "PATH=") {
			env = append(env, entry)
		}
	}
	env = append(env, "PATH=/nonexistent")
	return runBinary(s.t, filepath.Join(bundle, "usr", "bin", "bpi-m4-spi"), ok, env, args...)
}

func (s *suite) prepareBoard(bundle, work string, options ...string) result {
	s.t.Helper()
	args := append([]string{}, options...)
	args = append(args, "prepare-files", "2", filepath.Join(s.dir, "a"),
		filepath.Join(s.dir, "b"), "4096", work)
	return s.boardCommand(bundle, true, args...)
}

func writeSHA256Sums(t *testing.T, bundle, dir, namesRoot string) {
	t.Helper()
	var names []string
	err := filepath.WalkDir(namesRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() == "SHA256SUMS" {
			return nil
		}
		name, err := filepath.Rel(bundle, path)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(name))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	var sums bytes.Buffer
	for _, name := range names {
		data := readFile(t, filepath.Join(bundle, filepath.FromSlash(name)))
		fmt.Fprintf(&sums, "%s  %s\n", sha256hex(data), name)
	}
	writeFile(t, filepath.Join(dir, "SHA256SUMS"), sums.Bytes())
}

func checkSHA256Sums(t *testing.T, dir string) {
	t.Helper()
	data := readFile(t, filepath.Join(dir, "SHA256SUMS"))
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			t.Fatalf("invalid checksum line in %s: %q", dir, line)
		}
		actual := sha256hex(readFile(t, filepath.Join(dir, parts[1])))
		if actual != parts[0] {
			t.Fatalf("checksum mismatch in %s for %s", dir, parts[1])
		}
	}
}

func (s *suite) extractedBundle() string {
	s.t.Helper()
	bundle := filepath.Join(s.dir, "bundle")
	fw := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi", "2GB")
	if err := os.MkdirAll(fw, 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bundle, "usr", "bin"), 0o755); err != nil {
		s.t.Fatal(err)
	}
	binaryPath := filepath.Join(bundle, "usr", "bin", "bpi-m4-spi")
	writeFile(s.t, binaryPath, readFile(s.t, toolPath))
	if err := os.Chmod(binaryPath, fileMode(s.t, toolPath)); err != nil {
		s.t.Fatal(err)
	}
	loader := bytes.Repeat([]byte{'U'}, 3000)
	binary.LittleEndian.PutUint32(loader[0:], 0x1400000a)
	marker := []byte("U-Boot 2027.01-rc3 BOPOHA/BPI-M4-SPI BPI_M4_SPI_BOOT")
	copy(loader[100:], marker)
	loader = bootRecord(loader)
	writeFile(s.t, filepath.Join(fw, "uboot.bin"), loader)
	record := func(data []byte) map[string]any {
		return map[string]any{"bytes": len(data), "sha256": sha256hex(data)}
	}
	metadata := map[string]any{
		"format":  "bpi-m4-spi-loader-v1",
		"ram_gib": 2,
		"ddr":     record(bytes.Repeat([]byte{'H'}, 600)),
		"fsbl":    record(bytes.Repeat([]byte{'F'}, 600)),
		"loader":  record(loader),
	}
	writeJSON(s.t, filepath.Join(fw, "compatibility.json"), metadata)
	writeFile(s.t, filepath.Join(fw, "header-key.bin"), make([]byte, 16))
	writeFile(s.t, filepath.Join(fw, "build-info"),
		[]byte("repository=BOPOHA/BPI-M4-SPI\nrevision=fixture\nram_gib=2\n"))
	writeFile(s.t, filepath.Join(fw, "..", "SPICRC.BIN"), make([]byte, 88))
	template := make([]byte, 76)
	binary.LittleEndian.PutUint32(template[12:], 0xd2800002)
	binary.LittleEndian.PutUint32(template[16:], 0xf2a00002)
	writeFile(s.t, filepath.Join(fw, "..", "handoff-template.bin"), template)
	spiDir := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi")
	writeSHA256Sums(s.t, bundle, spiDir, spiDir)
	toolsDir := filepath.Join(bundle, "usr", "share", "bpi-m4-spi-tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		s.t.Fatal(err)
	}
	writeSHA256Sums(s.t, bundle, toolsDir, filepath.Join(bundle, "usr", "bin"))
	return bundle
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, append(data, '\n'))
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func parseSpan(t *testing.T, output string) (int, int) {
	t.Helper()
	fields := strings.Fields(output)
	if len(fields) != 2 {
		t.Fatalf("invalid span output %q", output)
	}
	start, err := strconv.Atoi(fields[0])
	if err != nil {
		t.Fatal(err)
	}
	count, err := strconv.Atoi(fields[1])
	if err != nil {
		t.Fatal(err)
	}
	return start, count
}

func dirEmpty(t *testing.T, path string) bool {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries) == 0
}

func TestForwardRestoreAndRealEraseBounds(t *testing.T) {
	s := newSuite(t)
	res := s.prepare("4096", true)
	target := readFile(t, filepath.Join(s.stage, "TARGET.BIN"))
	end := len(region(3000, false))
	if !bytes.Equal(target[:headerSize], s.original[:headerSize]) {
		t.Fatal("header changed")
	}
	if !bytes.Equal(target[end:], s.original[end:]) {
		t.Fatal("data after the loader changed")
	}
	start, count := parseSpan(t, res.stdout)
	if start != 0x30000 || start+count != (end+4095)/4096*4096 {
		t.Fatalf("unexpected erase span %d %d", start, count)
	}
	restore := filepath.Join(s.dir, "restore")
	if err := os.Mkdir(restore, 0o700); err != nil {
		t.Fatal(err)
	}
	s.runTool(true, "restore", filepath.Join(s.stage, "TARGET.BIN"),
		filepath.Join(s.stage, "TARGET.BIN"), filepath.Join(s.stage, "ORIGINAL.BIN"),
		filepath.Join(s.dir, "key"), "4096", restore)
	if !bytes.Equal(readFile(t, filepath.Join(restore, "TARGET.BIN")), s.original) {
		t.Fatal("restored target differs from original")
	}
	if !bytes.Equal(readFile(t, filepath.Join(restore, "ORIGINAL.BIN")), target) {
		t.Fatal("restored original differs from target")
	}
	if fileMode(t, filepath.Join(s.stage, "ORIGINAL.BIN")) != 0o600 {
		t.Fatal("ORIGINAL.BIN mode is not 0600")
	}
}

func TestLargerPayloadNoopAnd64kGeometry(t *testing.T) {
	s := newSuite(t)
	writeFile(t, filepath.Join(s.dir, "candidate"), region(18000, false))
	res := s.prepare("65536", true)
	start, count := parseSpan(t, res.stdout)
	if start != 0x30000 || (start+count)%65536 != 0 || start+count < len(region(18000, false)) {
		t.Fatalf("unexpected 64K span %d %d", start, count)
	}
	res = s.runTool(true, "check", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "a"),
		filepath.Join(s.dir, "key"), "4096")
	if res.stdout != "196608 0\n" {
		t.Fatalf("unexpected no-op output %q", res.stdout)
	}
}

func TestRejectBadCapturesAndNonregularFiles(t *testing.T) {
	s := newSuite(t)
	for _, data := range [][]byte{s.original[:len(s.original)-1], bytes.Repeat([]byte{'X'}, capacity)} {
		writeFile(t, filepath.Join(s.dir, "b"), data)
		s.prepare("4096", false)
	}
	if err := os.Remove(filepath.Join(s.dir, "b")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(s.dir, "a"), filepath.Join(s.dir, "b")); err != nil {
		t.Fatal(err)
	}
	s.prepare("4096", false)
	s.runTool(false, "check", "/dev/null", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "key"), "4096")
	if err := os.Remove(filepath.Join(s.dir, "b")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(s.dir, "b"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.prepare("4096", false)
}

func TestRejectWrongDDRFSBLCorruptHeaderAndFactoryOverlap(t *testing.T) {
	s := newSuite(t)
	for _, test := range []struct {
		offset int
		reason string
	}{
		{headerSize + 10, "digest"},
		{headerSize + 96, "DDR"},
		{len(region(9000, false)) - 1, "FSBL"},
	} {
		damaged := append([]byte{}, s.original...)
		damaged[test.offset] ^= 1
		for _, name := range []string{"a", "b"} {
			writeFile(t, filepath.Join(s.dir, name), damaged)
		}
		res := s.prepare("4096", false)
		if !strings.Contains(res.stderr, test.reason) {
			t.Fatalf("missing %q in %q", test.reason, res.stderr)
		}
	}
	for _, name := range []string{"a", "b"} {
		writeFile(t, filepath.Join(s.dir, name), s.original)
	}
	writeFile(t, filepath.Join(s.dir, "candidate"), region(factoryOffset, false))
	s.prepare("4096", false)
	candidate := region(3000, false)
	writeFile(t, filepath.Join(s.dir, "candidate"), candidate[:len(candidate)-1])
	s.prepare("4096", false)
}

func TestCheckRejectsProtectedChangesBadGeometryAndOutputReuse(t *testing.T) {
	s := newSuite(t)
	s.prepare("4096", true)
	target := readFile(t, filepath.Join(s.stage, "TARGET.BIN"))
	for _, offset := range []int{0, 0x30000, factoryOffset, capacity - 1} {
		damaged := append([]byte{}, target...)
		damaged[offset] ^= 1
		writeFile(t, filepath.Join(s.dir, "bad"), damaged)
		s.runTool(false, "check", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "bad"),
			filepath.Join(s.dir, "key"), "4096")
	}
	for _, erase := range []string{"0", "2048", "5000", "131072", "4096junk", "-4096"} {
		s.runTool(false, "check", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "a"),
			filepath.Join(s.dir, "key"), erase)
	}
	s.prepare("4096", false)
}

func TestPrivateVendorWriterAndBoundedHandoff(t *testing.T) {
	s := newSuite(t)
	vendor := region(9000, true)
	writeFile(t, filepath.Join(s.dir, "vendor"),
		append(append([]byte{}, vendor...), bytes.Repeat([]byte{0xa5}, capacity-len(vendor))...))
	template := make([]byte, 76)
	binary.LittleEndian.PutUint32(template[12:], 0xd2800002)
	binary.LittleEndian.PutUint32(template[16:], 0xf2a00002)
	writeFile(t, filepath.Join(s.dir, "template"), template)
	s.runTool(true, "recovery", filepath.Join(s.dir, "vendor"), filepath.Join(s.dir, "key"),
		filepath.Join(s.dir, "template"), s.stage)
	writer := readFile(t, filepath.Join(s.stage, "SPIWR.BIN"))
	if !bytes.Equal(writer, vendor[headerSize+96+600:len(vendor)-600]) {
		t.Fatal("unexpected SPI writer")
	}
	handoff := readFile(t, filepath.Join(s.stage, "SPIHAND.BIN"))
	first := binary.LittleEndian.Uint32(handoff[12:])
	second := binary.LittleEndian.Uint32(handoff[16:])
	if first != 0xd2800002|uint32(len(writer)<<5) || second != 0xf2a00002 {
		t.Fatalf("unexpected handoff words %#x %#x", first, second)
	}
	other := filepath.Join(s.dir, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	res := s.runTool(false, "recovery", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "key"),
		filepath.Join(s.dir, "template"), other)
	if res.code != 4 || !dirEmpty(t, other) {
		t.Fatalf("unexpected recovery result %d", res.code)
	}
	invalid := []byte(strings.Replace(string(vendor), "U-Boot 2015.07", "U-Boot 2015.0X", 1))
	bootStart := headerSize + 96 + 600
	digest := sha256.Sum256(invalid[bootStart : bootStart+9000])
	copy(invalid[len(invalid)-632:len(invalid)-600], digest[:])
	writeFile(t, filepath.Join(s.dir, "vendor"),
		append(append([]byte{}, invalid...), bytes.Repeat([]byte{0xa5}, capacity-len(invalid))...))
	res = s.runTool(false, "recovery", filepath.Join(s.dir, "vendor"), filepath.Join(s.dir, "key"),
		filepath.Join(s.dir, "template"), other)
	if res.code != 4 || !dirEmpty(t, other) {
		t.Fatalf("unexpected invalid recovery result %d", res.code)
	}
}

func TestFirstInstallUnpackedRPMAndNativeUARTInstructions(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	work := filepath.Join(s.dir, "first-install")
	s.prepareBoard(bundle, work)
	if !bytes.Equal(readFile(t, filepath.Join(work, "stage", "ORIGINAL.BIN")), s.original) {
		t.Fatal("original backup differs")
	}
	if info, err := os.Stat(filepath.Join(work, "stage", "TARGET.BIN")); err != nil || info.Size() != capacity {
		t.Fatalf("unexpected target size: %v", err)
	}
	if fileMode(t, work) != 0o700 || fileMode(t, filepath.Join(work, "stage", "TARGET.BIN")) != 0o600 {
		t.Fatal("unexpected work or target mode")
	}
	start, count := parseSpan(t, string(readFile(t, filepath.Join(work, "stage", "SPAN"))))
	commands := string(readFile(t, filepath.Join(work, "recovery", "UART-RAM.txt")))
	if !strings.Contains(commands, fmt.Sprintf("rtkspi erase 0x%x 0x%x", start, count)) {
		t.Fatal("missing erase command")
	}
	if !strings.Contains(commands, fmt.Sprintf("rtkspi write 0x%x 0x%x 0x%x", start, 0x24000000+start, count)) {
		t.Fatal("missing write command")
	}
	crc := crc32.ChecksumIEEE(readFile(t, filepath.Join(work, "stage", "TARGET.BIN")))
	if !strings.Contains(commands, fmt.Sprintf("CRC32 %08x", crc)) {
		t.Fatal("missing CRC32")
	}
	for _, dir := range []string{work, filepath.Join(work, "stage"), filepath.Join(work, "recovery")} {
		checkSHA256Sums(t, dir)
	}
	for _, file := range []string{
		filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi", "2GB", "uboot.bin"),
		filepath.Join(bundle, "usr", "bin", "bpi-m4-spi"),
	} {
		saved := readFile(t, file)
		mode := fileMode(t, file)
		writeFile(t, file, append(append([]byte{}, saved...), []byte("changed")...))
		bad := filepath.Join(s.dir, "rejected")
		s.boardCommand(bundle, false, "prepare-files", "2", filepath.Join(s.dir, "a"),
			filepath.Join(s.dir, "b"), "4096", bad)
		if _, err := os.Stat(bad); !os.IsNotExist(err) {
			t.Fatalf("%s exists after rejected preparation", bad)
		}
		restored := file + ".restored"
		writeFile(t, restored, saved)
		if err := os.Chmod(restored, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(restored, file); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoaderOnlyPackageRetainsBoardComponents(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	fw := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi", "2GB")
	if _, err := os.Stat(filepath.Join(fw, "boot.bin")); !os.IsNotExist(err) {
		t.Fatal("boot.bin must not be present")
	}
	loader := readFile(t, filepath.Join(fw, "uboot.bin"))
	if bytes.Contains(loader, bytes.Repeat([]byte{'H'}, 600)) ||
		bytes.Contains(loader, bytes.Repeat([]byte{'F'}, 600)) {
		t.Fatal("loader contains DDR or FSBL data")
	}
	work := filepath.Join(s.dir, "loader-only")
	s.prepareBoard(bundle, work)
	target := readFile(t, filepath.Join(work, "stage", "TARGET.BIN"))
	start := headerSize + 96
	if !bytes.Equal(target[:headerSize], s.original[:headerSize]) {
		t.Fatal("header changed")
	}
	if !bytes.Equal(target[start:start+600], bytes.Repeat([]byte{'H'}, 600)) {
		t.Fatal("DDR data was not retained")
	}
	if !bytes.Equal(target[start+600:start+600+len(loader)], loader) {
		t.Fatal("loader was not installed")
	}
	if !bytes.Equal(target[start+600+len(loader):start+1200+len(loader)], bytes.Repeat([]byte{'F'}, 600)) {
		t.Fatal("FSBL data was not retained")
	}
	if !bytes.Equal(target[factoryOffset:], s.original[factoryOffset:]) {
		t.Fatal("factory data changed")
	}
}

func TestBoardMetadataRejectsWrongRAMDDRFSBLAndFormat(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	fw := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi", "2GB")
	path := filepath.Join(fw, "compatibility.json")
	original := readJSON(t, path)
	for _, field := range []string{"ram_gib", "ddr", "fsbl", "loader", "format", "unknown"} {
		metadata := map[string]any{}
		for key, value := range original {
			metadata[key] = value
		}
		switch field {
		case "ram_gib":
			metadata[field] = 1
		case "format":
			metadata[field] = "unsupported"
		case "unknown":
			metadata[field] = true
		default:
			entry := original[field].(map[string]any)
			metadata[field] = map[string]any{"bytes": entry["bytes"], "sha256": strings.Repeat("0", 64)}
		}
		writeJSON(t, path, metadata)
		spiDir := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi")
		writeSHA256Sums(t, bundle, spiDir, spiDir)
		work := filepath.Join(s.dir, "bad-"+field)
		s.boardCommand(bundle, false, "prepare-files", "2", filepath.Join(s.dir, "a"),
			filepath.Join(s.dir, "b"), "4096", work)
		if _, err := os.Stat(work); !os.IsNotExist(err) {
			t.Fatalf("%s exists after invalid metadata", work)
		}
	}
}

func TestKnownOriginalSkipsBackupAndRollbackUsesReference(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	work := filepath.Join(s.dir, "known")
	res := s.prepareBoard(bundle, work, "--original", filepath.Join(s.dir, "a"),
		"--original-sha256", sha256hex(s.original))
	if !strings.Contains(res.stdout, "no new chip backup") {
		t.Fatalf("missing backup message in %q", res.stdout)
	}
	if _, err := os.Stat(filepath.Join(work, "stage", "ORIGINAL.BIN")); !os.IsNotExist(err) {
		t.Fatal("unexpected new backup")
	}
	if _, err := os.Stat(filepath.Join(work, "stage", "ORIGINAL_REF")); err != nil {
		t.Fatal("missing ORIGINAL_REF")
	}
	target := filepath.Join(work, "stage", "TARGET.BIN")
	back := filepath.Join(s.dir, "rollback")
	s.boardCommand(bundle, true, "rollback-files", filepath.Join(work, "stage"), target, target, "4096", back)
	if !bytes.Equal(readFile(t, filepath.Join(back, "stage", "TARGET.BIN")), s.original) {
		t.Fatal("rollback target differs from original")
	}
	writeFile(t, filepath.Join(s.dir, "a"), append([]byte{'X'}, s.original[1:]...))
	bad := filepath.Join(s.dir, "bad-reference")
	s.boardCommand(bundle, false, "rollback-files", filepath.Join(work, "stage"), target, target, "4096", bad)
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("rollback used a changed reference")
	}
}

func TestUnknownOriginalKeepsBackupAndWrongHashRejects(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	changed := append([]byte{}, s.original...)
	changed[len(changed)-1] ^= 1
	ref := filepath.Join(s.dir, "other-original")
	writeFile(t, ref, changed)
	work := filepath.Join(s.dir, "unknown")
	s.prepareBoard(bundle, work, "--original", ref, "--original-sha256", sha256hex(changed))
	if !bytes.Equal(readFile(t, filepath.Join(work, "stage", "ORIGINAL.BIN")), s.original) {
		t.Fatal("original backup differs")
	}
	if _, err := os.Stat(filepath.Join(work, "stage", "ORIGINAL_REF")); !os.IsNotExist(err) {
		t.Fatal("unexpected ORIGINAL_REF")
	}
	bad := filepath.Join(s.dir, "bad-hash")
	s.boardCommand(bundle, false, "--original", ref, "--original-sha256", strings.Repeat("0", 64),
		"prepare-files", "2", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "b"), "4096", bad)
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("bad hash produced output")
	}
}

func TestStageCorruptionAndDuplicateChecksumsRejectRollback(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	work := filepath.Join(s.dir, "stage-validation")
	s.prepareBoard(bundle, work)
	target := filepath.Join(work, "stage", "TARGET.BIN")
	sums := filepath.Join(work, "stage", "SHA256SUMS")
	saved := readFile(t, sums)
	firstLine := saved[:bytes.IndexByte(saved, '\n')+1]
	for _, damaged := range [][]byte{firstLine, append(append([]byte{}, saved...), firstLine...)} {
		writeFile(t, sums, damaged)
		s.boardCommand(bundle, false, "rollback-files", filepath.Join(work, "stage"), target, target,
			"4096", filepath.Join(s.dir, "bad-stage"))
	}
	writeFile(t, sums, saved)
	writeFile(t, target, []byte("changed"))
	bad := filepath.Join(s.dir, "bad-stage")
	s.boardCommand(bundle, false, "rollback-files", filepath.Join(work, "stage"), target, target, "4096", bad)
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("corrupt stage produced output")
	}
}

func TestHashVerifiedOriginalFullImageRestore(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	work := filepath.Join(s.dir, "forward")
	s.prepareBoard(bundle, work)
	target := filepath.Join(work, "stage", "TARGET.BIN")
	back := filepath.Join(s.dir, "original-restore")
	s.boardCommand(bundle, true, "--original", filepath.Join(s.dir, "a"),
		"--original-sha256", sha256hex(s.original), "restore-original-files", "2",
		target, target, "4096", back)
	if !bytes.Equal(readFile(t, filepath.Join(back, "stage", "TARGET.BIN")), s.original) {
		t.Fatal("restored original differs")
	}
}

func TestVendorLoaderRepackedWithRetainedDDRFSBL(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	loader := bytes.Repeat([]byte{'V'}, 10000)
	binary.LittleEndian.PutUint32(loader[0:], 0x1400000a)
	loader = replace(loader, 100, 119, []byte("U-Boot 2015.07 rtkspi"))
	ref := filepath.Join(s.dir, "vendor-loader")
	writeFile(t, ref, loader)
	work := filepath.Join(s.dir, "vendor-restore")
	s.boardCommand(bundle, true, "--original", ref, "--original-sha256", sha256hex(loader),
		"restore-original-files", "2", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "b"), "4096", work)
	loader = bootRecord(loader)
	target := readFile(t, filepath.Join(work, "stage", "TARGET.BIN"))
	start := headerSize + 96 + 600
	if !bytes.Equal(target[start:start+len(loader)], loader) {
		t.Fatal("vendor loader was not repacked")
	}
	if !bytes.Equal(target[:headerSize], s.original[:headerSize]) {
		t.Fatal("header changed")
	}
	if !bytes.Equal(target[factoryOffset:], s.original[factoryOffset:]) {
		t.Fatal("factory data changed")
	}
	if !bytes.Equal(target[start+len(loader):start+len(loader)+600], bytes.Repeat([]byte{'F'}, 600)) {
		t.Fatal("FSBL data was not retained")
	}
	block, err := aes.NewCipher(zeroKey)
	if err != nil {
		t.Fatal(err)
	}
	hdr := ecbDecrypt(block, target[headerSize:headerSize+96])
	if binary.LittleEndian.Uint32(hdr[0:]) != 80 ||
		binary.LittleEndian.Uint32(hdr[4:]) != uint32(len(loader)-520) ||
		binary.LittleEndian.Uint32(hdr[8:]) != 80 {
		t.Fatal("unexpected header sizes")
	}
	sum := sha256.Sum256(hdr[:64])
	if !bytes.Equal(hdr[64:], sum[:]) {
		t.Fatal("unexpected header digest")
	}
	if !bytes.Equal(readFile(t, filepath.Join(work, "recovery", "SPIWR.BIN")), loader) {
		t.Fatal("unexpected SPI writer")
	}
}

func TestRejectsBootRecordCorruptionBeforeStaging(t *testing.T) {
	s := newSuite(t)
	valid := readFile(t, filepath.Join(s.dir, "candidate"))
	start := headerSize + 96 + 600
	for _, offset := range []int{start + 10, start + 3000, len(valid) - 601, len(valid) - 640} {
		damaged := append([]byte{}, valid...)
		damaged[offset] ^= 1
		writeFile(t, filepath.Join(s.dir, "candidate"), damaged)
		res := s.prepare("4096", false)
		if !strings.Contains(res.stderr, "U-Boot SHA256") {
			t.Fatalf("missing boot record error in %q", res.stderr)
		}
		if !dirEmpty(t, s.stage) {
			t.Fatal("stage is not empty")
		}
	}
	writeFile(t, filepath.Join(s.dir, "candidate"), valid)
	s.prepare("4096", true)
	target := append([]byte{}, readFile(t, filepath.Join(s.stage, "TARGET.BIN"))...)
	target[start+10] ^= 1
	writeFile(t, filepath.Join(s.dir, "bad"), target)
	res := s.runTool(false, "check", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "bad"),
		filepath.Join(s.dir, "key"), "4096")
	if !strings.Contains(res.stderr, "U-Boot SHA256") {
		t.Fatalf("missing image check error in %q", res.stderr)
	}
	s.runTool(false, "check", filepath.Join(s.dir, "bad"), filepath.Join(s.dir, "bad"),
		filepath.Join(s.dir, "key"), "4096")
}

func TestPackageChecksumsCannotReplaceBootRecordValidation(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	fw := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi", "2GB")
	valid := readFile(t, filepath.Join(fw, "uboot.bin"))
	raw := valid[:3000]
	damaged := append([]byte{}, valid...)
	damaged[200] ^= 1
	for index, loader := range [][]byte{raw, damaged} {
		writeFile(t, filepath.Join(fw, "uboot.bin"), loader)
		metadata := readJSON(t, filepath.Join(fw, "compatibility.json"))
		metadata["loader"] = map[string]any{"bytes": len(loader), "sha256": sha256hex(loader)}
		writeJSON(t, filepath.Join(fw, "compatibility.json"), metadata)
		spiDir := filepath.Join(bundle, "usr", "lib", "bpi-m4", "spi")
		writeSHA256Sums(t, bundle, spiDir, spiDir)
		work := filepath.Join(s.dir, fmt.Sprintf("invalid-record-%d", index))
		res := s.boardCommand(bundle, false, "prepare-files", "2", filepath.Join(s.dir, "a"),
			filepath.Join(s.dir, "b"), "4096", work)
		if !strings.Contains(res.stderr, "U-Boot SHA256") {
			t.Fatalf("missing boot record error in %q", res.stderr)
		}
		if _, err := os.Stat(work); !os.IsNotExist(err) {
			t.Fatal("invalid loader produced output")
		}
	}
}

func TestRollbackRejectsInvalidBootRecordWithMatchingManifest(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	work := filepath.Join(s.dir, "rollback-validation")
	s.prepareBoard(bundle, work)
	stage := filepath.Join(work, "stage")
	original := append([]byte{}, readFile(t, filepath.Join(stage, "ORIGINAL.BIN"))...)
	original[headerSize+96+600+100] ^= 1
	writeFile(t, filepath.Join(stage, "ORIGINAL.BIN"), original)
	var sums bytes.Buffer
	for _, name := range []string{"ORIGINAL.BIN", "TARGET.BIN", "SPAN", "RAM"} {
		fmt.Fprintf(&sums, "%s  %s\n", sha256hex(readFile(t, filepath.Join(stage, name))), name)
	}
	writeFile(t, filepath.Join(stage, "SHA256SUMS"), sums.Bytes())
	rejected := filepath.Join(s.dir, "invalid-rollback")
	res := s.boardCommand(bundle, false, "rollback-files", stage, filepath.Join(stage, "TARGET.BIN"),
		filepath.Join(stage, "TARGET.BIN"), "4096", rejected)
	if !strings.Contains(res.stderr, "U-Boot SHA256") {
		t.Fatalf("missing boot record error in %q", res.stderr)
	}
	if _, err := os.Stat(rejected); !os.IsNotExist(err) {
		t.Fatal("invalid rollback produced output")
	}
}

func TestVendorPackedRecordIsNotPackedTwice(t *testing.T) {
	s := newSuite(t)
	bundle := s.extractedBundle()
	raw := bytes.Repeat([]byte{'V'}, 551808)
	binary.LittleEndian.PutUint32(raw[0:], 0x1400000a)
	raw = replace(raw, 100, 119, []byte("U-Boot 2015.07 rtkspi"))
	loader := bootRecord(raw)
	if len(loader) != 551904 {
		t.Fatalf("unexpected loader size %d", len(loader))
	}
	ref := filepath.Join(s.dir, "packed-vendor")
	writeFile(t, ref, loader)
	work := filepath.Join(s.dir, "packed-vendor-restore")
	s.boardCommand(bundle, true, "--original", ref, "--original-sha256", sha256hex(loader),
		"restore-original-files", "2", filepath.Join(s.dir, "a"), filepath.Join(s.dir, "b"), "4096", work)
	target := readFile(t, filepath.Join(work, "stage", "TARGET.BIN"))
	start := headerSize + 96 + 600
	if !bytes.Equal(target[start:start+len(loader)], loader) {
		t.Fatal("packed vendor loader changed")
	}
	if !bytes.Equal(target[start+len(loader):start+len(loader)+600], bytes.Repeat([]byte{'F'}, 600)) {
		t.Fatal("FSBL data was not retained")
	}
}

func TestNativeCRCWithoutNewCoreutilsAlgorithm(t *testing.T) {
	s := newSuite(t)
	res := s.runTool(true, "crc", filepath.Join(s.dir, "a"))
	expected := fmt.Sprintf("%08x", crc32.ChecksumIEEE(s.original))
	if strings.TrimSpace(res.stdout) != expected {
		t.Fatalf("unexpected CRC %q, expected %s", res.stdout, expected)
	}
	s.runTool(false, "crc", "/dev/null")
}
