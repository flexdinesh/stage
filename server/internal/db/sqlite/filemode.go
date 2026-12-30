package sqlite

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"syscall"
)

// restrictFiles keeps the database at path from other local users: it
// creates a missing file 0600 and drops group and other access from an
// existing one and its -wal and -shm (SQLite creates those with the
// database's mode). It never blocks opening: what it cannot restrict is
// logged, and SQLite reports a path it cannot open.
//
// It never opens an existing file. Closing any descriptor of a database
// drops this process's fcntl locks on it, including another pool's.
func restrictFiles(path string, log *slog.Logger) {
	if path == "" || path == ":memory:" {
		return
	}
	// O_EXCL: only a file created here, never one behind a symlink.
	if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		_ = f.Close()
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := restrictFile(p); err != nil {
			log.Warn("database file is accessible to other users of this machine", "path", p, "err", err)
		}
	}
}

// restrictFile drops group and other access from this user's regular file.
// SQLite follows a symlink, but its target may be anyone's to share, so its
// mode is only reported.
func restrictFile(path string) error {
	st, err := os.Lstat(path)
	link := err == nil && st.Mode()&fs.ModeSymlink != 0
	if link {
		st, err = os.Stat(path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	mode := st.Mode().Perm()
	if !st.Mode().IsRegular() || mode&0o077 == 0 {
		return nil
	}
	if link {
		return fmt.Errorf("mode %v left as is: it is a symlink", mode)
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) != os.Geteuid() {
		return fmt.Errorf("mode %v left as is: it is owned by uid %d", mode, sys.Uid)
	}
	// Never add access: a file its owner made read-only stays so.
	return os.Chmod(path, mode&0o600)
}
