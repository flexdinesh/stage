package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// BackupsDir is the backups directory inside the data directory (beside
// the database file).
const BackupsDir = "backups"

// keepBackups is the number of automatic pre-migration backups to retain.
const keepBackups = 3

// backupTime is the UTC timestamp in a backup's name.
const backupTime = "20060102T150405Z"

// Backup provides automatic pre-migration backups beside the database file.
func (d *DB) Backup() store.Backup { return backup{d: d, prune: pruneBackups} }

type backup struct {
	d     *DB
	prune func(string) error
}

func (b backup) Backup(ctx context.Context, version int64, now time.Time) (string, error) {
	dir := filepath.Join(filepath.Dir(b.d.path), BackupsDir)
	path, err := Backup(ctx, b.d, dir, version, now)
	if err != nil {
		return "", err
	}
	if err := b.prune(dir); err != nil {
		b.d.log.Warn("prune database backups", "err", err)
	}
	return path, nil
}

// Backup copies the database (VACUUM INTO) to
// dir/stage-schema<version>-<UTC time>.db, mode 0600 in a 0700 dir. A
// failed copy leaves no file behind. It returns the backup's path without
// pruning other backups.
func Backup(ctx context.Context, d *DB, dir string, version int64, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("stage-schema%d-%s.db", version, now.UTC().Format(backupTime)))
	tmp := path + ".tmp"
	// VACUUM INTO accepts an existing empty file, which keeps mode 0600.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	_ = f.Close()
	if err := vacuumInto(ctx, d, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("backup %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("backup: %w", err)
	}
	return path, nil
}

// vacuumInto writes a consistent copy of the database to path and syncs it.
func vacuumInto(ctx context.Context, d *DB, path string) error {
	if _, err := d.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// pruneBackups keeps the newest stage-schema*.db backups by the timestamp
// in the name. Other files are left alone.
func pruneBackups(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("prune backups: %w", err)
	}
	type backup struct{ name, stamp string }
	var backups []backup
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(name, "stage-schema") || !strings.HasSuffix(name, ".db") {
			continue
		}
		i := strings.LastIndexByte(name, '-')
		stamp := strings.TrimSuffix(name[i+1:], ".db")
		if _, err := time.Parse(backupTime, stamp); err != nil {
			continue
		}
		backups = append(backups, backup{name, stamp})
	}
	slices.SortFunc(backups, func(a, b backup) int {
		if c := strings.Compare(b.stamp, a.stamp); c != 0 {
			return c
		}
		return strings.Compare(b.name, a.name)
	})
	for _, b := range backups[min(keepBackups, len(backups)):] {
		if err := os.Remove(filepath.Join(dir, b.name)); err != nil {
			return fmt.Errorf("prune backups: %w", err)
		}
	}
	return nil
}
