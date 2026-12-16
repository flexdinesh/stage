package distro

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when, distro string) {
		t.Helper()
		if got := read(root); got != distro {
			t.Fatalf("%s = %q, want %q", when, got, distro)
		}
	}
	want("no os-release", "")
	write("usr/lib/os-release", "ID=debian\n")
	want("only the vendor's", "debian")
	write("etc/os-release", "ID=ubuntu\n")
	want("both", "ubuntu")
	write(".dockerenv", "")
	want("a container names its image, not the machine", "")
}
