package workevent

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Recorder saves the inbox entries of notices through tx, the unit of work
// that makes the changes (notify.Notifier.Record). The returned callback
// (nil: nothing saved) signals and queues delivery; the caller runs it once,
// after commit. The engine may rerun a unit of work, so a Recorder has no
// effect outside tx. A nil Recorder records nothing.
type Recorder func(ctx context.Context, tx *db.Store, notices ...Notice) (committed func(), err error)

// NoticeError: the change was made but its inbox entry could not be saved.
type NoticeError struct{ Err error }

func (e *NoticeError) Error() string { return "record notification: " + e.Err.Error() }
func (e *NoticeError) Unwrap() error { return e.Err }

// Save runs r inside the caller's unit of work. Its failure is a
// *NoticeError; the callback is never nil without one.
func (r Recorder) Save(ctx context.Context, tx *db.Store, notices ...Notice) (committed func(), err error) {
	if r != nil && len(notices) > 0 {
		if committed, err = r(ctx, tx, notices...); err != nil {
			return nil, &NoticeError{err}
		}
	}
	if committed == nil {
		committed = func() {}
	}
	return committed, nil
}

// Write commits change and the inbox entries of the notices it returns in
// one transaction, then delivers them. change may run more than once: it
// works on tx only and starts from scratch each time.
func (r Recorder) Write(ctx context.Context, store *db.Store, change func(tx *db.Store) ([]Notice, error)) error {
	var committed func()
	err := store.WriteUnit(ctx, func(tx *db.Store) error {
		notices, err := change(tx)
		if err != nil {
			return err
		}
		committed, err = r.Save(ctx, tx, notices...)
		return err
	})
	if err != nil {
		return err
	}
	committed()
	return nil
}
