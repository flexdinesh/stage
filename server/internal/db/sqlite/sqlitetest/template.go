package sqlitetest

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
)

// Template is a migrated database file, built once per test binary: running
// every migration for each test dominated the suites' time.
var Template = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "stage-dbtest")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, sqlite.DBFile)
	pool, err := sqlite.Open(context.Background(), path)
	if err != nil {
		return nil, err
	}
	err = sqlite.Migrate(context.Background(), pool)
	if err == nil {
		// The copy takes the main file only: empty the WAL into it.
		_, err = pool.ExecContext(context.Background(), "PRAGMA wal_checkpoint(TRUNCATE)")
	}
	if cerr := pool.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})
