// Package startuptrace records one managed server startup in a private local file.
package startuptrace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/filelock"
)

const (
	requestFile = "next-startup"
	reportFile  = "latest.jsonl"
	requestAge  = 24 * time.Hour
)

var ErrNoReport = errors.New("no startup trace recorded. Arm a trace before the next service start")

// Store addresses the same installation identity from the service and its CLI.
// It uses HOME directly so the two agree even when their XDG settings differ.
type Store struct{ dir string }

func ForHome(home, goos string) (Store, error) {
	if !filepath.IsAbs(home) {
		return Store{}, errors.New("startup trace needs an absolute home directory")
	}
	switch goos {
	case "darwin":
		return Store{dir: filepath.Join(home, "Library", "Logs", buildinfo.Identity, "startup-trace")}, nil
	case "linux":
		return Store{dir: filepath.Join(home, ".local", "state", buildinfo.Identity, "startup-trace")}, nil
	default:
		return Store{}, fmt.Errorf("startup tracing is unavailable on %s", goos)
	}
}

func (s Store) Arm() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Release()
	f, err := os.CreateTemp(s.dir, ".arm-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, requestFile))
}

// Cancel disarms a pending capture, if any.
func (s Store) Cancel() (bool, error) {
	lock, err := s.lock()
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer lock.Release()
	err = os.Remove(filepath.Join(s.dir, requestFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// WriteReport reads a snapshot of the latest capture, including while it runs.
func (s Store) WriteReport(w io.Writer) error {
	if err := s.checkDir(); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNoReport
		}
		return err
	}
	path := filepath.Join(s.dir, reportFile)
	if _, err := privateFile(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNoReport
		}
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return err
	}
	end := bytes.LastIndexByte(b, '\n')
	if end < 0 {
		return ErrNoReport
	}
	_, err = w.Write(b[:end+1])
	return err
}

// Start claims the next startup before any managed configuration is loaded.
// A missing or expired request is idle. The caller owns Close on success.
func (s Store) Start() (*Capture, error) {
	path := filepath.Join(s.dir, requestFile)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	lock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	info, err := privateFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil {
		return nil, err
	}
	if time.Since(info.ModTime()) >= requestAge {
		return nil, nil
	}
	return newCapture(s.dir, filepath.Join(s.dir, reportFile), maxDuration)
}

func (s Store) checkDir() error {
	info, err := os.Lstat(s.dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("startup trace directory must be private: %s", s.dir)
	}
	return nil
}

func (s Store) lock() (*filelock.Lock, error) {
	if err := s.checkDir(); err != nil {
		return nil, err
	}
	return filelock.Acquire(filepath.Join(s.dir, "trace.lock"), 0o600)
}

func privateFile(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("startup trace file must be private: %s", path)
	}
	return info, nil
}
