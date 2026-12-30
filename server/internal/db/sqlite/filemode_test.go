package sqlite

import (
	"os"
	"path/filepath"
	"testing"
)

func wantMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != want {
		t.Errorf("%s mode %v, want %v", filepath.Base(path), got, want)
	}
}

// Other local users cannot read the database: a new one is 0600 with its
// WAL files, and opening one left looser tightens all three.
func TestOpenRestrictsFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFile)
	files := []string{path, path + "-wal", path + "-shm"}
	first, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := first.ExecContext(t.Context(), `CREATE TABLE t(v)`); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		wantMode(t, f, 0o600)
		if err := os.Chmod(f, 0o664); err != nil {
			t.Fatal(err)
		}
	}
	second, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	for _, f := range files {
		wantMode(t, f, 0o600)
	}
}

// A symlinked database still opens, and its target keeps its mode.
func TestOpenLeavesSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target.db"), filepath.Join(dir, DBFile)
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	d, err := Open(t.Context(), link)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	wantMode(t, target, 0o644)
}
