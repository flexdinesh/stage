package agentfiles

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenthome"
	"github.com/flexdinesh/stage/server/internal/filelock"
)

// lockWait bounds the wait for another process that changes the same files:
// a worker and its `leave` or `uninstall`.
const lockWait = 5 * time.Second

// openRecord locks the record at path and reads it. A record that is not JSON
// counts as lost.
func openRecord[T any](path string) (rec T, unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return rec, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), lockWait)
	defer cancel()
	lock, err := filelock.AcquireContext(ctx, path+".lock", 0o600)
	if err != nil {
		return rec, nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		lock.Release()
		return rec, nil, err
	}
	var read T
	if json.Unmarshal(b, &read) == nil {
		rec = read
	}
	return rec, lock.Release, nil
}

// recordError is a record Stage could not write, not the agent's file.
type recordError struct{ error }

func (e recordError) Unwrap() error { return e.error }

// saveRecord replaces the record at path with v, or removes it when empty.
func saveRecord(path string, empty bool, v any) error {
	if empty {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return recordError{err}
		}
		return nil
	}
	b, err := json.Marshal(v)
	if err == nil {
		err = agenthome.WriteFile(path, string(b)+"\n", 0o600)
	}
	if err != nil {
		return recordError{err}
	}
	return nil
}
