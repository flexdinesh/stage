// Package gitmeta reads checkout metadata without running Git.
package gitmeta

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

// maxConfig bounds each metadata read.
const maxConfig = 1 << 20

// Info describes the nearest Git checkout, including linked worktrees and
// submodules. A checkout can have a common directory without a remote.
type Info struct {
	Top       string
	CommonDir string
	Remote    string
	Subpath   string
}

// Inspect reads Git metadata for a canonical absolute workspace directory.
// The first .git entry governs the workspace, even if it is unreadable.
func Inspect(ctx context.Context, dir string) Info {
	if !filepath.IsAbs(dir) {
		return Info{}
	}
	for top := dir; ; top = filepath.Dir(top) {
		dotGit := filepath.Join(top, ".git")
		fi, err := stat(ctx, dotGit)
		if err == nil {
			common := commonDir(ctx, dotGit, fi)
			if common == "" {
				return Info{}
			}
			rel, err := filepath.Rel(top, dir)
			if err != nil {
				return Info{}
			}
			b, _ := read(ctx, filepath.Join(common, "config"))
			return Info{Top: top, CommonDir: common, Remote: RemoteIdentity(originURL(b)), Subpath: filepath.ToSlash(rel)}
		}
		if !errors.Is(err, os.ErrNotExist) || top == filepath.Dir(top) {
			return Info{}
		}
		// A dangling .git symlink still shadows any outer checkout.
		if _, err := lstat(ctx, dotGit); !errors.Is(err, os.ErrNotExist) {
			return Info{}
		}
	}
}

// read accepts small regular metadata files.
func read(ctx context.Context, path string) ([]byte, error) {
	fi, err := stat(ctx, path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxConfig {
		return nil, errors.New("invalid Git metadata file")
	}
	op := startuptrace.Begin(ctx, "discovery", "gitmeta.Open", path)
	f, err := os.Open(path)
	op.End(err, "")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	op = startuptrace.Begin(ctx, "discovery", "gitmeta.Read", path)
	b, err := io.ReadAll(io.LimitReader(f, maxConfig))
	op.End(err, "")
	return b, err
}

func commonDir(ctx context.Context, dotGit string, info os.FileInfo) string {
	gitDir := dotGit
	if !info.IsDir() {
		b, err := read(ctx, dotGit)
		if err != nil {
			return ""
		}
		target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
		target = strings.TrimSpace(target)
		if !ok || target == "" {
			return ""
		}
		gitDir = resolve(filepath.Dir(dotGit), target)
	}
	// Resolve the gitdir first so that a relative commondir is interpreted
	// on the same filesystem path as the rest of its metadata.
	gitDir = canonicalDirectory(ctx, gitDir)
	if gitDir == "" {
		return ""
	}
	b, err := read(ctx, filepath.Join(gitDir, "commondir"))
	if errors.Is(err, os.ErrNotExist) {
		return gitDir
	}
	target := strings.TrimSpace(string(b))
	if err != nil || target == "" {
		return ""
	}
	return canonicalDirectory(ctx, resolve(gitDir, target))
}

// Main is the main root of the checkout whose top is top: the main working
// tree of a linked worktree, the common directory of a bare repository's
// linked worktree, else top itself. Like Claude Code, it trusts a linked
// worktree only when its admin directory sits under the common directory's
// worktrees and points back at this checkout.
func Main(ctx context.Context, top string) string {
	b, err := read(ctx, filepath.Join(top, ".git"))
	if err != nil {
		return top
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	target = strings.TrimSpace(target)
	if !ok || target == "" {
		return top
	}
	admin := resolve(top, target)
	b, err = read(ctx, filepath.Join(admin, "commondir"))
	common := strings.TrimSpace(string(b))
	if err != nil || common == "" {
		return top
	}
	common = resolve(admin, common)
	if filepath.Dir(admin) != filepath.Join(common, "worktrees") {
		return top
	}
	b, err = read(ctx, filepath.Join(admin, "gitdir"))
	back := strings.TrimSpace(string(b))
	if err != nil || back == "" {
		return top
	}
	self, err := evalSymlinks(ctx, top)
	if err != nil {
		return top
	}
	if p, err := evalSymlinks(ctx, resolve(admin, back)); err != nil || p != filepath.Join(self, ".git") {
		return top
	}
	main := filepath.Dir(common)
	if filepath.Base(common) != ".git" {
		if _, err := lstat(ctx, filepath.Join(common, ".git")); err == nil {
			return top
		}
		main = common
	}
	if p, err := evalSymlinks(ctx, main); err == nil {
		return p
	}
	return main
}

func canonicalDirectory(ctx context.Context, dir string) string {
	p, err := evalSymlinks(ctx, dir)
	if err != nil {
		return ""
	}
	if fi, err := stat(ctx, p); err != nil || !fi.IsDir() {
		return ""
	}
	return p
}

func stat(ctx context.Context, path string) (os.FileInfo, error) {
	op := startuptrace.Begin(ctx, "discovery", "gitmeta.Stat", path)
	fi, err := os.Stat(path)
	op.End(err, "")
	return fi, err
}

func lstat(ctx context.Context, path string) (os.FileInfo, error) {
	op := startuptrace.Begin(ctx, "discovery", "gitmeta.Lstat", path)
	fi, err := os.Lstat(path)
	op.End(err, "")
	return fi, err
}

func evalSymlinks(ctx context.Context, path string) (string, error) {
	op := startuptrace.Begin(ctx, "discovery", "gitmeta.EvalSymlinks", path)
	resolved, err := filepath.EvalSymlinks(path)
	op.End(err, resolved)
	return resolved, err
}

func resolve(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}

// originURL is remote "origin"'s url in a git config file. Includes and
// insteadOf rewrites are ignored: an unresolved remote just yields less
// metadata.
func originURL(config []byte) string {
	in := false
	sc := bufio.NewScanner(bytes.NewReader(config))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			in = isOrigin(line)
			continue
		}
		if !in {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "url") {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}

func isOrigin(header string) bool {
	h, ok := strings.CutSuffix(strings.TrimPrefix(header, "["), "]")
	if !ok {
		return false
	}
	section, sub, ok := strings.Cut(strings.TrimSpace(h), " ")
	return ok && strings.EqualFold(section, "remote") && strings.TrimSpace(sub) == `"origin"`
}
