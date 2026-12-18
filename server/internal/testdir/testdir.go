// Package testdir makes short temp dirs for tests that bind unix sockets.
package testdir

import (
	"os"
	"path/filepath"
	"testing"
)

// Short returns a canonical temp dir, removed after the test. t.TempDir is
// too long for socket paths on macOS, whose limit is 103 bytes.
func Short(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "st")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// macOS: /tmp is a symlink to /private/tmp.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}
