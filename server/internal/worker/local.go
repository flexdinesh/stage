package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/flexdinesh/stage/server/internal/filelock"
	"github.com/flexdinesh/stage/server/internal/workerstate"
)

type Holder = workerstate.Holder
type LockedError = workerstate.LockedError
type State = workerstate.State

const (
	StateConnecting  = workerstate.StateConnecting
	StateOnline      = workerstate.StateOnline
	StateNeedsUpdate = workerstate.StateNeedsUpdate
	StateRevoked     = workerstate.StateRevoked
	StateStopped     = workerstate.StateStopped
	StateSchema      = workerstate.StateSchema
)

func ReadHolder(dir string) (bool, *Holder, error) { return workerstate.ReadHolder(dir) }
func ReadState(dir string) (*State, error)         { return workerstate.ReadState(dir) }

// lock owns a worker directory for the process lifetime.
type lock struct{ l *filelock.Lock }

// acquire locks dir/worker.lock and records h.
func acquire(dir string, h Holder) (*lock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("worker dir: %w", err)
	}
	path := filepath.Join(dir, LockFile)
	l, err := filelock.Acquire(path, 0o600)
	if errors.Is(err, filelock.ErrLocked) {
		_, holder, _ := ReadHolder(dir)
		return nil, &LockedError{Dir: dir, Holder: holder}
	}
	if err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(h, "", "  ")
	if err == nil {
		f := l.File()
		if err = f.Truncate(0); err == nil {
			if _, err = f.WriteAt(append(b, '\n'), 0); err == nil {
				err = f.Sync()
			}
		}
	}
	if err != nil {
		l.Release()
		return nil, err
	}
	return &lock{l: l}, nil
}

func (l *lock) release() { l.l.Release() }

func writeState(dir string, s State) error {
	s.Schema = StateSchema
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, StateFile), append(b, '\n'), 0o600)
}
