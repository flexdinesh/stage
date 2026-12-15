package distro

import (
	"os"
	"path/filepath"

	"github.com/flexdinesh/stage/server/internal/formfactor"
)

func detect() string { return read("/") }

// read detects the distribution under root ("/"; a fixture in tests).
func read(root string) string {
	if formfactor.Contained(root) {
		return ""
	}
	// /etc/os-release wins over the vendor's (os-release(5)).
	for _, path := range []string{"etc/os-release", "usr/lib/os-release"} {
		if b, err := os.ReadFile(filepath.Join(root, path)); err == nil {
			return id(string(b))
		}
	}
	return ""
}
