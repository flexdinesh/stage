package skills

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/skillpack"
)

const (
	// maxMain is the largest SKILL.md read.
	maxMain = 1 << 20
	// maxDescription is how much of a description agents take, in characters.
	maxDescription = 1024
)

// archive is a repository at one commit, as GitHub packed it. Nothing of it is
// trusted or unpacked to disk.
type archive struct {
	commit  string
	file    *os.File
	release func()
	// entries are in the order of their paths.
	entries []archived
	// mains are the valid SKILL.md files, by their folder ("": the root).
	mains map[string]meta
}

// archived is a file or link in the archive.
type archived struct {
	path    string
	regular bool
	size    int64
}

func (a *archive) Close() {
	_ = a.file.Close()
	_ = os.Remove(a.file.Name())
	a.release()
}

// each runs fn for every file, link and device in the archive, with its path
// below the archive's only top folder.
func (a *archive) each(ctx context.Context, fn func(name string, h *tar.Header, r io.Reader) error) error {
	if _, err := a.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	bad := func(format string, args ...any) error {
		return db.Invalid("Stage doesn't take this repository: %s.", fmt.Sprintf(format, args...))
	}
	z, err := gzip.NewReader(a.file)
	if err != nil {
		return bad("its archive can't be read")
	}
	limited := &io.LimitedReader{R: z, N: maxUnpacked}
	r := tar.NewReader(limited)
	top, n := "", 0
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) && limited.N > 0 {
			return nil
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case limited.N <= 0:
			return bad("it is larger than %d MB", maxUnpacked>>20)
		case err != nil:
			return bad("its archive can't be read")
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			if c := h.PAXRecords["comment"]; commitSHA.MatchString(c) && c != a.commit {
				return bad("GitHub sent another commit than %.7s", a.commit)
			}
			continue
		}
		if n++; n > maxEntries {
			return bad("it has more than %d files", maxEntries)
		}
		name := strings.TrimSuffix(h.Name, "/")
		if !fs.ValidPath(name) || name == "." {
			return bad("its archive has the path %q", h.Name)
		}
		root, rest, _ := strings.Cut(name, "/")
		if top == "" {
			top = root
		}
		if root != top {
			return bad("its archive has more than one top folder")
		}
		if h.Typeflag == tar.TypeDir || rest == "" {
			continue
		}
		if err := fn(rest, h, r); err != nil {
			return err
		}
	}
}

// scan lists the files and reads each SKILL.md.
func (a *archive) scan(ctx context.Context) error {
	a.mains = map[string]meta{}
	err := a.each(ctx, func(name string, h *tar.Header, r io.Reader) error {
		regular := h.Typeflag == tar.TypeReg
		a.entries = append(a.entries, archived{path: name, regular: regular, size: h.Size})
		if path.Base(name) != skillpack.MainFile || !regular || h.Size > maxMain {
			return nil
		}
		b, err := io.ReadAll(io.LimitReader(r, maxMain))
		if err != nil {
			return err
		}
		if m, err := readMeta(b); err == nil {
			a.mains[dirOf(name)] = m
		}
		return nil
	})
	slices.SortFunc(a.entries, func(x, y archived) int { return strings.Compare(x.path, y.path) })
	return err
}

func dirOf(name string) string {
	if dir := path.Dir(name); dir != "." {
		return dir
	}
	return ""
}

func below(name, folder string) (string, bool) {
	if folder == "" {
		return name, true
	}
	return strings.CutPrefix(name, folder+"/")
}

// Found is a skill in a repository.
type Found struct {
	Folder      string `json:"folder"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Files       int    `json:"files"`
	Size        int64  `json:"size"`
	// Problem says why it can't be added ("": it can).
	Problem string `json:"problem,omitempty"`
}

// skills are the skills in folder and below, by folder.
func (a *archive) skills(folder string) []Found {
	out := []Found{}
	for dir := range a.mains {
		if _, ok := below(dir+"/", folder); ok {
			out = append(out, *a.skill(dir))
		}
	}
	slices.SortFunc(out, func(x, y Found) int { return strings.Compare(x.Folder, y.Folder) })
	return out
}

// skill is the one in folder (nil: none).
func (a *archive) skill(folder string) *Found {
	m, ok := a.mains[folder]
	if !ok {
		return nil
	}
	f := &Found{Folder: folder, Name: m.Name, Description: m.Description}
	var paths []string
	link := ""
	first := 0
	if folder != "" {
		first, _ = slices.BinarySearchFunc(a.entries, folder+"/", func(e archived, p string) int { return strings.Compare(e.path, p) })
	}
	for _, e := range a.entries[first:] {
		rest, ok := below(e.path, folder)
		if !ok {
			break
		}
		if !e.regular && link == "" {
			link = rest
		}
		f.Files++
		f.Size += e.size
		paths = append(paths, rest)
	}
	switch {
	case skillpack.Reserved(m.Name):
		f.Problem = skillpack.CheckName(m.Name).Error()
	case f.Size > skillpack.MaxBytes:
		f.Problem = fmt.Sprintf("larger than %d MB", skillpack.MaxBytes>>20)
	case f.Files > skillpack.MaxFiles:
		f.Problem = fmt.Sprintf("more than %d files", skillpack.MaxFiles)
	case link != "":
		f.Problem = fmt.Sprintf("%s is a link, and Stage takes only files", link)
	default:
		if err := skillpack.CheckPaths(paths); err != nil {
			f.Problem = err.Error()
		}
	}
	return f
}

// load reads the files of the skills in folders, which have no Problem.
func (a *archive) load(ctx context.Context, folders []string) (map[string][]skillpack.File, error) {
	out := map[string][]skillpack.File{}
	err := a.each(ctx, func(name string, h *tar.Header, r io.Reader) error {
		var data []byte
		for _, folder := range folders {
			rest, ok := below(name, folder)
			if !ok {
				continue
			}
			if h.Typeflag != tar.TypeReg || h.Size > skillpack.MaxBytes {
				return fmt.Errorf("%s is not a file of a skill", name)
			}
			if data == nil {
				var err error
				if data, err = io.ReadAll(r); err != nil {
					return err
				}
			}
			out[folder] = append(out[folder], skillpack.File{Path: rest, Exec: h.Mode&0o100 != 0, Data: data})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, files := range out {
		if err := skillpack.Check(files); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// meta is what SKILL.md says about its skill.
type meta struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// readMeta reads the YAML block SKILL.md starts with.
func readMeta(text []byte) (meta, error) {
	var m meta
	if !utf8.Valid(text) {
		return m, errors.New("not text")
	}
	s := strings.ReplaceAll(strings.TrimPrefix(string(text), "\ufeff"), "\r\n", "\n")
	head, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return m, errors.New("no front matter")
	}
	head, _, ok = strings.Cut(head, "\n---")
	if !ok {
		return m, errors.New("the front matter does not end")
	}
	if err := yaml.Unmarshal([]byte(head), &m); err != nil {
		return m, err
	}
	m.Description = strings.Join(strings.Fields(m.Description), " ")
	if m.Description == "" {
		return m, errors.New("no description")
	}
	if r := []rune(m.Description); len(r) > maxDescription {
		m.Description = string(r[:maxDescription])
	}
	if err := skillpack.CheckName(m.Name); err != nil && !skillpack.Reserved(m.Name) {
		return m, err
	}
	return m, nil
}
