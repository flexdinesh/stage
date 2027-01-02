// Package worker is the remote-machine side of Stage (`stage worker
// join|run|status|leave`, docs/runtime.md "Worker process", ADR 0002): a
// thin process with no database that dials out to the main server and
// answers its calls over the worker channel (internal/workerchan).
//
// Everything it keeps lives in one directory, by default worker/ in the
// identity's data dir: worker.json (the config and machine token, 0600),
// worker.lock (one worker per directory, with its holder record) and
// worker.state.json (what the running worker last reported).
package worker

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/workerstate"
)

// The service reads the same records for readiness and diagnostics.
const (
	ConfigFile   = workerstate.ConfigFile
	LockFile     = workerstate.LockFile
	StateFile    = workerstate.StateFile
	DirName      = workerstate.DirName
	ConfigSchema = workerstate.ConfigSchema
)

type Config = workerstate.Config

func cacheIdentity(c Config) string {
	input := fmt.Sprintf("%q %d %s %q", c.URL, c.MachineID, c.JoinedAt.UTC().Format(time.RFC3339Nano), c.Token)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(input)))
}

var ErrNotJoined = workerstate.ErrNotJoined

func DefaultConfigPath(getenv func(string) string) (string, error) {
	return workerstate.DefaultConfigPath(getenv)
}

func ManagedConfigPath(getenv func(string) string, goos string, workerEnv map[string]string) (string, error) {
	return workerstate.ManagedConfigPath(getenv, goos, workerEnv)
}

func ResolveConfigPath(flag string, getenv func(string) string) (string, error) {
	return workerstate.ResolveConfigPath(flag, getenv)
}

func Dir(configPath string) string { return workerstate.Dir(configPath) }

func LoadConfig(path string) (Config, error) { return workerstate.LoadConfig(path) }

// SaveConfig writes worker.json atomically (0600, directory 0700).
func SaveConfig(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'), 0o600)
}

// ParseLink splits a pairing link (<server>/join#<code>, docs/api.md) into
// the server's base URL and the code.
func ParseLink(link string) (base, code string, err error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return "", "", fmt.Errorf("pairing link: %w", err)
	}
	code = u.Fragment
	if code == "" {
		return "", "", errors.New("pairing link has no code: want <server>/join#<code> from Settings > Machines or `stage machine pair`")
	}
	if u.Hostname() == "" {
		return "", "", errors.New("pairing link has no host")
	}
	path := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(path, "/join") {
		return "", "", errors.New("pairing link must end in /join#<code>")
	}
	u.Path, u.RawPath, u.Fragment, u.RawFragment, u.RawQuery, u.ForceQuery = strings.TrimSuffix(path, "/join"), "", "", "", "", false
	base, err = baseURL(u.String())
	return base, code, err
}

func baseURL(raw string) (string, error) { return workerstate.BaseURL(raw) }

// writeFileAtomic writes b to path (mode perm) via a temp file and rename,
// creating the directory 0700.
func writeFileAtomic(path string, b []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	if werr == nil {
		werr = f.Chmod(perm)
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		_ = os.Remove(tmp)
	}
	return werr
}
