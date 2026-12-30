package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/config"
)

// BuildInfo is `stage version --json`.
type BuildInfo struct {
	Product      string `json:"product"`
	Identity     string `json:"identity"`
	Version      string `json:"version"`
	Commit       string `json:"commit"`
	APIVersion   int    `json:"apiVersion"`
	ServiceLabel string `json:"serviceLabel"`
	ServiceUnit  string `json:"serviceUnit"`
	// Schema is the highest database schema this binary knows.
	Schema int64 `json:"schema,omitempty"`
	// Engines are the storage engines built in: sqlite, plus postgres
	// with the postgres build tag (the Docker image).
	Engines []string `json:"engines,omitempty"`
	// Build is the release build stamp (buildinfo.Stamp), absent when
	// unstamped.
	Build string `json:"build,omitempty"`
}

// Product identifies the binary that can run this role's service.
func (r Role) Product() string {
	if r == RoleWorker {
		return "worker"
	}
	return "stage"
}

// ThisBuild describes the executable. The Stage entry point supplies its
// schema version so the worker never links the database migration catalog.
func ThisBuild(role Role, schema int64) BuildInfo {
	b := BuildInfo{
		Product: role.Product(), Identity: buildinfo.Identity, Version: buildinfo.Version, Commit: buildinfo.Revision(),
		APIVersion: buildinfo.APIVersion, ServiceLabel: LabelFor(role), ServiceUnit: UnitNameFor(role),
		Build: buildinfo.Stamp,
	}
	if role == RoleServer {
		b.Schema, b.Engines = schema, config.Engines()
	}
	return b
}

// SelfPath is this binary's path to record in a definition: the absolute
// os.Args[0] (looked up in PATH when bare) when it is the same file as
// os.Executable(), so a stable symlink such as /usr/bin/stage or a
// Homebrew link is kept (Linux's os.Executable is already resolved);
// otherwise os.Executable().
func SelfPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	cand := os.Args[0]
	if !strings.Contains(cand, "/") {
		lp, err := exec.LookPath(cand)
		if err != nil {
			return exe
		}
		cand = lp
	}
	abs, err := filepath.Abs(cand)
	if err != nil {
		return exe
	}
	a, err1 := os.Stat(abs)
	b, err2 := os.Stat(exe)
	if err1 == nil && err2 == nil && os.SameFile(a, b) {
		return abs
	}
	return exe
}

// DefaultTempDirs are refused as the location of a service executable.
func DefaultTempDirs() []string {
	return []string{os.TempDir(), "/tmp", "/var/tmp", "/private/tmp", "/private/var/folders", "/var/folders"}
}

// ValidateExe refuses executables a service must not point at: relative
// paths, temporary or build-cache locations, macOS App Translocation and
// the Trash, and anything that is not an executable regular file.
func ValidateExe(p string, tempDirs []string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("executable %q must be an absolute path", p)
	}
	if strings.ContainsAny(p, "\n\r\x00") {
		return fmt.Errorf("executable %q contains control characters", p)
	}
	clean := filepath.Clean(p)
	for _, d := range tempDirs {
		d = filepath.Clean(d)
		if d != "." && d != "/" && (clean == d || strings.HasPrefix(clean, d+"/")) {
			return fmt.Errorf("executable %s is in a temporary directory (%s); install stage at a stable path or pass --exe", clean, d)
		}
	}
	for _, seg := range []string{"/go-build", "/AppTranslocation/", "/.Trash/"} {
		if strings.Contains(clean, seg) {
			return fmt.Errorf("executable %s is in a transient location (%s); install stage at a stable path or pass --exe", clean, strings.Trim(seg, "/"))
		}
	}
	st, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("executable %s: %w", clean, err)
	}
	if !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return fmt.Errorf("executable %s is not an executable file", clean)
	}
	return nil
}

// ProbeExe runs `<exe> version --json`.
func ProbeExe(ctx context.Context, exe string) (BuildInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version", "--json").Output()
	if err != nil {
		return BuildInfo{}, fmt.Errorf("%s version --json: %w (is it a stage binary from this release?)", exe, err)
	}
	var bi BuildInfo
	if err := json.Unmarshal(out, &bi); err != nil || bi.Identity == "" {
		return BuildInfo{}, fmt.Errorf("%s version --json: not a stage binary", exe)
	}
	return bi, nil
}
