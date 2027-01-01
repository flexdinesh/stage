package elevate

import (
	"os"

	"golang.org/x/sys/unix"
)

const getTermios = unix.TCGETS

// awaitOutput does nothing: Close ends a Read here.
func awaitOutput(*os.File) error { return nil }
