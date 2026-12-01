// SPDX-License-Identifier: GPL-2.0-or-later
package board

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/BOPOHA/BPI-M4-SPI-tools/internal/image"
)

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func realDirectory(path string) error {
	st, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return errors.New("stage must be a real directory")
	}
	return nil
}
func freeSpace(path string) error {
	var st syscall.Statfs_t
	if e := syscall.Statfs(path, &st); e != nil {
		return e
	}
	if st.Bavail < uint64((128*1024*1024+st.Bsize-1)/st.Bsize) {
		return errors.New("at least 128 MiB free space is required")
	}
	return nil
}
func newDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return errors.New("use a new absolute directory under an existing parent")
	}
	parent := filepath.Dir(path)
	if e := realDirectory(parent); e != nil {
		return e
	}
	if e := freeSpace(parent); e != nil {
		return e
	}
	if e := os.Mkdir(path, 0700); e != nil {
		return e
	}
	return os.Mkdir(filepath.Join(path, "stage"), 0700)
}
func save(path, name string, b []byte) error {
	return image.SaveFiles(path, []string{name}, [][]byte{b})
}

// Manifest entries use the standard sha256sum text format. The parser refuses
// duplicate names and path traversal; callers select the allowed file set.
func readManifest(path string) (map[string]string, error) {
	b, e := image.Load(path, 1024*1024)
	if e != nil {
		return nil, e
	}
	if !strings.HasSuffix(string(b), "\n") {
		return nil, errors.New("checksum manifest must end with a newline")
	}
	result := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if len(line) < 67 || line[64:66] != "  " {
			return nil, errors.New("invalid checksum line")
		}
		hash, name := line[:64], strings.TrimPrefix(line[66:], "./")
		if _, e := hex.DecodeString(hash); e != nil || strings.ToLower(hash) != hash {
			return nil, errors.New("invalid SHA256")
		}
		if name == "" || filepath.IsAbs(name) || filepath.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\r\n\\") {
			return nil, errors.New("invalid checksum path")
		}
		if _, ok := result[name]; ok {
			return nil, errors.New("duplicate checksum path")
		}
		result[name] = hash
	}
	return result, nil
}
func writeManifest(dir string, names []string) error {
	var out strings.Builder
	for _, name := range names {
		b, e := image.Load(filepath.Join(dir, name), image.Capacity)
		if e != nil {
			return e
		}
		fmt.Fprintf(&out, "%s  %s\n", digest(b), name)
	}
	return save(dir, "SHA256SUMS", []byte(out.String()))
}
func verifyFirmware(dir, ram string) error {
	sums, e := readManifest(filepath.Join(dir, "SHA256SUMS"))
	if e != nil {
		return fmt.Errorf("firmware manifest: %w", e)
	}
	prefix := "usr/lib/bpi-m4/spi/"
	required := []string{ram + "GB/uboot.bin", ram + "GB/compatibility.json", ram + "GB/header-key.bin", ram + "GB/build-info", "SPICRC.BIN", "handoff-template.bin"}
	verified := map[string]bool{}
	for name, hash := range sums {
		if !strings.HasPrefix(name, prefix) {
			return fmt.Errorf("unexpected firmware manifest path %s", name)
		}
		rel := strings.TrimPrefix(name, prefix)
		b, e := image.Load(filepath.Join(dir, rel), image.Capacity)
		if e != nil {
			return e
		}
		if digest(b) != hash {
			return fmt.Errorf("firmware checksum failure: %s", rel)
		}
		verified[rel] = true
	}
	for _, name := range required {
		if !verified[name] {
			return fmt.Errorf("missing firmware checksum: %s", name)
		}
	}
	return nil
}

func loaderMetadata(dir, ram string) (image.LoaderMetadata, error) {
	data, err := image.Load(filepath.Join(dir, ram+"GB/compatibility.json"), 1024*1024)
	if err != nil {
		return image.LoaderMetadata{}, err
	}
	return image.ParseLoaderMetadata(data, ram)
}

func verifyTools(root string) error {
	manifest := filepath.Join(root, "usr/share/bpi-m4-spi-tools/SHA256SUMS")
	if _, e := os.Lstat(manifest); os.IsNotExist(e) {
		return nil
	} // standalone release binary
	sums, e := readManifest(manifest)
	if e != nil {
		return e
	}
	for name, hash := range sums {
		if !strings.HasPrefix(name, "usr/bin/") && !strings.HasPrefix(name, "usr/libexec/") && !strings.HasPrefix(name, "usr/share/bpi-m4-spi-tools/") {
			return errors.New("unexpected tools manifest path")
		}
		b, e := image.Load(filepath.Join(root, name), 64*1024*1024)
		if e != nil {
			return e
		}
		if digest(b) != hash {
			return fmt.Errorf("tools checksum failure: %s", name)
		}
	}
	return nil
}

type originalReference struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type stage struct {
	dir, ram         string
	original, target []byte
	reference        *originalReference
}

func loadStage(dir string) (stage, error) {
	s := stage{dir: dir}
	if e := realDirectory(dir); e != nil {
		return s, e
	}
	sums, e := readManifest(filepath.Join(dir, "SHA256SUMS"))
	if e != nil {
		return s, e
	}
	originalName := "ORIGINAL.BIN"
	if _, ok := sums["ORIGINAL_REF"]; ok {
		originalName = "ORIGINAL_REF"
	}
	required := []string{originalName, "TARGET.BIN", "SPAN", "RAM"}
	if len(sums) != len(required) {
		return s, errors.New("expected four stage checksums")
	}
	files := map[string][]byte{}
	for _, name := range required {
		hash, ok := sums[name]
		if !ok {
			return s, fmt.Errorf("missing checksum for %s", name)
		}
		limit := image.Capacity
		if name == "RAM" || name == "SPAN" || name == "ORIGINAL_REF" {
			limit = 64 * 1024
		}
		b, e := image.Load(filepath.Join(dir, name), limit)
		if e != nil {
			return s, e
		}
		if digest(b) != hash {
			return s, fmt.Errorf("stage checksum failure: %s", name)
		}
		files[name] = b
	}
	s.ram = strings.TrimSpace(string(files["RAM"]))
	if s.ram != "1" && s.ram != "2" {
		return s, errors.New("invalid RAM selection")
	}
	s.target = files["TARGET.BIN"]
	s.original = files[originalName]
	if originalName == "ORIGINAL_REF" {
		var ref originalReference
		if e := json.Unmarshal(s.original, &ref); e != nil {
			return s, e
		}
		if !filepath.IsAbs(ref.Path) {
			return s, errors.New("original reference must be absolute")
		}
		b, e := image.Load(ref.Path, image.Capacity)
		if e != nil {
			return s, e
		}
		if len(b) != image.Capacity || digest(b) != ref.SHA256 {
			return s, errors.New("original reference checksum/size failure")
		}
		s.original = b
		s.reference = &ref
	}
	return s, nil
}
func saveStage(s stage, plan image.Plan) error {
	originalName := "ORIGINAL.BIN"
	if s.reference != nil {
		b, e := json.Marshal(s.reference)
		if e != nil {
			return e
		}
		originalName = "ORIGINAL_REF"
		if e = save(s.dir, originalName, append(b, '\n')); e != nil {
			return e
		}
	} else if e := save(s.dir, originalName, plan.Original); e != nil {
		return e
	}
	if e := image.SaveFiles(s.dir, []string{"TARGET.BIN", "SPAN", "RAM"}, [][]byte{plan.Target, []byte(fmt.Sprintf("%d %d\n", plan.Start, plan.Count)), []byte(s.ram + "\n")}); e != nil {
		return e
	}
	return writeManifest(s.dir, []string{originalName, "TARGET.BIN", "SPAN", "RAM"})
}
func recoveryManifest(dir string) error {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".BIN") || strings.HasSuffix(entry.Name(), ".txt") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return writeManifest(dir, names)
}

func persistStage(s stage) error {
	names := []string{"TARGET.BIN", "SPAN", "RAM", "SHA256SUMS"}
	if s.reference == nil {
		names = append(names, "ORIGINAL.BIN")
	} else {
		names = append(names, "ORIGINAL_REF")
	}
	paths := []string{s.dir}
	for _, name := range names {
		paths = append(paths, filepath.Join(s.dir, name))
	}
	if s.reference != nil {
		paths = append(paths, s.reference.Path, filepath.Dir(s.reference.Path))
	}
	for _, path := range paths {
		fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
		if e != nil {
			return e
		}
		f := os.NewFile(uintptr(fd), path)
		e = errors.Join(f.Sync(), f.Close())
		if e != nil {
			return fmt.Errorf("persist stage: %w", e)
		}
	}
	return nil
}
