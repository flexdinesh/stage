package consumer

import (
	"os"

	"golang.org/x/sys/unix"
)

func nativeProgram(f *os.File) bool {
	var magic [4]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil || string(magic[:]) != "\x7fELF" {
		return false
	}
	// File capabilities can elevate an otherwise ordinary executable.
	_, err := unix.Fgetxattr(int(f.Fd()), "security.capability", nil)
	return err == unix.ENODATA || err == unix.ENOTSUP
}
