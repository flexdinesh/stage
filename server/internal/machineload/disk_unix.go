//go:build linux || darwin

package machineload

import "syscall"

func diskAt(path string) (Disk, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, false
	}
	size := blockSize(&st)
	// Used plus what an unprivileged user can still write, as df counts it:
	// the reserved blocks are neither.
	used := st.Blocks - st.Bfree
	return Disk{TotalBytes: (used + st.Bavail) * size, FreeBytes: st.Bavail * size}, true
}
