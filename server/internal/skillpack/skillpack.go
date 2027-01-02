// Package skillpack is a skill's folder as Stage stores and sends it
// (docs/adr/0052-shared-instructions.md): its files, their hash, the packed
// bytes, and the rules its names follow on every disk. Nothing here trusts
// where the bytes come from.
package skillpack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Limits of one skill.
const (
	// MaxBytes is all its files together, unpacked.
	MaxBytes = 5 << 20
	MaxFiles = 1000
	// MaxPath is the longest path in its folder, in bytes.
	MaxPath = 256
)

// MainFile is the file that makes a folder a skill.
const MainFile = "SKILL.md"

// File is one file of a skill. Path is relative, with slashes.
type File struct {
	Path string
	// Exec is all that is kept of its mode.
	Exec bool
	Data []byte
}

// Entry is what identifies a file's contents.
type Entry struct {
	Exec bool   `json:"x,omitempty"`
	Size int64  `json:"n"`
	SHA  string `json:"sha256"`
}

// EntryOf is the Entry of a file with these contents.
func EntryOf(exec bool, data []byte) Entry {
	sum := sha256.Sum256(data)
	return Entry{Exec: exec, Size: int64(len(data)), SHA: hex.EncodeToString(sum[:])}
}

// Manifest is a skill's files by path.
type Manifest map[string]Entry

// ManifestOf lists files.
func ManifestOf(files []File) Manifest {
	m := Manifest{}
	for _, f := range files {
		m[f.Path] = EntryOf(f.Exec, f.Data)
	}
	return m
}

// Hash identifies the files: their paths, contents and executable bits.
func (m Manifest) Hash() string {
	h := sha256.New()
	for _, p := range slices.Sorted(maps.Keys(m)) {
		_, _ = fmt.Fprintf(h, "%t %s %s\n", m[p].Exec, m[p].SHA, p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Dirs are the folders the files are in, a parent before what is in it.
func (m Manifest) Dirs() []string {
	dirs := map[string]bool{}
	for p := range m {
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	return slices.Sorted(maps.Keys(dirs))
}

var validName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reserved are the names of Stage's own skill (ADR 0047).
var reserved = []string{"stage", "stage-dev"}

// Reserved reports whether name is one of Stage's own skills.
func Reserved(name string) bool { return slices.Contains(reserved, name) }

// CheckName checks a skill's name before it becomes a folder's.
func CheckName(name string) error {
	switch {
	case len(name) > 64 || !validName.MatchString(name):
		return errors.New("a skill's name is at most 64 lowercase letters, digits and single hyphens")
	case Reserved(name):
		return fmt.Errorf("%s is the name of Stage's own skill", name)
	}
	return nil
}

// CheckPaths refuses paths that leave the folder, that some disk cannot hold,
// or that are one file on a disk that ignores case.
func CheckPaths(paths []string) error {
	for _, p := range paths {
		switch {
		case !fs.ValidPath(p) || p == ".":
			return fmt.Errorf("%q is not a path inside the skill", p)
		case strings.ContainsFunc(p, unicode.IsControl):
			return fmt.Errorf("%q has control characters in its name", p)
		case len(p) > MaxPath:
			return fmt.Errorf("a path is longer than %d bytes: %s", MaxPath, p)
		}
	}
	if a, b := Clash(paths); a != "" {
		return fmt.Errorf("%s and %s are the same name on a disk that ignores case", a, b)
	}
	return nil
}

// Clash finds two files that can't be in one folder on a disk that ignores
// case and how letters are composed ("": none).
func Clash(files []string) (a, b string) {
	type name struct {
		path string
		file bool
	}
	fold := cases.Fold()
	seen := map[string]name{}
	for _, f := range files {
		for p := f; p != "." && p != "/"; p = path.Dir(p) {
			key := norm.NFC.String(fold.String(norm.NFD.String(p)))
			n := name{path: p, file: p == f}
			if other, ok := seen[key]; ok && (other.path != p || other.file || n.file) {
				return other.path, p
			}
			seen[key] = n
		}
	}
	return "", ""
}

// Check refuses files that are no skill folder within the limits.
func Check(files []File) error {
	paths, size := make([]string, len(files)), 0
	for i, f := range files {
		paths[i] = f.Path
		size += len(f.Data)
	}
	switch {
	case !slices.Contains(paths, MainFile):
		return errors.New("the skill has no " + MainFile)
	case len(files) > MaxFiles:
		return fmt.Errorf("the skill has more than %d files", MaxFiles)
	case size > MaxBytes:
		return fmt.Errorf("the skill is larger than %d MB", MaxBytes>>20)
	}
	return CheckPaths(paths)
}

// Pack is files as one compressed archive.
func Pack(files []File) ([]byte, error) {
	if err := Check(files); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, f := range files {
		mode := int64(0o644)
		if f.Exec {
			mode = 0o755
		}
		if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: f.Path, Mode: mode, Size: int64(len(f.Data))}); err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// maxTar is above the largest archive Pack makes: the files and their headers.
const maxTar = MaxBytes + MaxFiles*4<<10

// Unpack reads what Pack wrote, in memory, and refuses anything else.
func Unpack(pack []byte) ([]File, error) {
	z, err := gzip.NewReader(bytes.NewReader(pack))
	if err != nil {
		return nil, err
	}
	r := tar.NewReader(io.LimitReader(z, maxTar))
	var files []File
	size := int64(0)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		size += h.Size
		if h.Typeflag != tar.TypeReg || size > MaxBytes || len(files) == MaxFiles {
			return nil, fmt.Errorf("%q does not belong in a packed skill", h.Name)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Path: h.Name, Exec: h.Mode&0o100 != 0, Data: data})
	}
	return files, Check(files)
}
