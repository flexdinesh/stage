//go:build unix && !linux

package elevate

import (
	"os"

	"golang.org/x/sys/unix"
)

const getTermios = unix.TIOCGETA

// awaitOutput returns once f has something to read. A Read would hold the
// terminal open against a Close from elsewhere, so a stopped command would
// never be hung up on.
func awaitOutput(f *os.File) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	for ready := false; !ready; {
		err := c.Control(func(fd uintptr) {
			if fd >= unix.FD_SETSIZE {
				ready = true
				return
			}
			var in unix.FdSet
			in.Set(int(fd))
			n, err := unix.Select(int(fd)+1, &in, nil, nil, &unix.Timeval{Usec: 200_000})
			ready = n > 0 || err != nil && err != unix.EINTR
		})
		if err != nil {
			return err
		}
	}
	return nil
}
