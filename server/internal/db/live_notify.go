package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// LiveRecipient is the one account a notification derived from a run's
// live session reaches on a Teams v1 shared installation (#900): the
// verified initiator of the attempt that owns the session, while that
// account may read it live. It holds ids only: push jobs store it.
type LiveRecipient struct {
	TaskID  int64 `json:"task"`
	Attempt int   `json:"attempt"`
	// ConnectionID is the session's connection (0: the attempt's pinned
	// destination).
	ConnectionID int64 `json:"connection,omitempty"`
	AccountID    int64 `json:"account"`
}

// LiveNotificationRecipient decides who receives a notification derived
// from a run's live session: the attempt that owns ref (past attempts
// included), else attempt n of task id. restricted is false on a personal
// installation, where delivery is unchanged. Restricted, r is nil when
// nobody may receive it: no attempt owns the session, the attempt carries
// no trustworthy initiator (legacy rows), or the initiator may not read
// the session live (LiveRead) now. The caller selects Teams v1.
func (s *Store) LiveNotificationRecipient(ctx context.Context, id int64, n int, ref *SessionRef) (r *LiveRecipient, restricted bool, err error) {
	err = s.e.Read(ctx, func(tx store.Tx) error {
		f, err := loadStartFacts(ctx, tx, false)
		if err != nil || f.personal {
			return err
		}
		restricted = true
		c := LiveRecipient{TaskID: id, Attempt: n}
		if ref != nil {
			owner, err := tx.Tasks().SessionOwner(ctx, *ref)
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			c = LiveRecipient{TaskID: owner.TaskID, Attempt: owner.Attempt, ConnectionID: ref.ConnectionID}
		}
		r, err = liveRecipient(ctx, tx, c)
		return err
	})
	return r, restricted, err
}

// LiveRecipientReadable reports whether r's account is still the
// initiator of r's attempt and may still read its session live, at push
// time (#900).
func (s *Store) LiveRecipientReadable(ctx context.Context, r LiveRecipient) (bool, error) {
	return read(ctx, s, func(tx store.Tx) (bool, error) {
		now, err := liveRecipient(ctx, tx, r)
		return err == nil && now != nil && now.AccountID == r.AccountID, err
	})
}

// liveRecipient is c with its attempt's verified initiator as AccountID
// when that account may read the session live; nil otherwise.
func liveRecipient(ctx context.Context, tx store.Tx, c LiveRecipient) (*LiveRecipient, error) {
	if c.Attempt <= 0 {
		return nil, nil
	}
	a, err := tx.Attempts().Get(ctx, c.TaskID, c.Attempt)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	who := a.LiveIdentity()
	if who == nil {
		return nil, nil
	}
	// The initiator in person, whichever credential started the run.
	viewer := WorkViewer{TeamID: who.TeamID, AccountID: who.InitiatorUserID}
	err = newLiveChecker(tx, viewer).decide(ctx, c.TaskID, c.Attempt, c.ConnectionID, LiveRead)
	var gone *UnavailableError
	if errors.As(err, &gone) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.AccountID = who.InitiatorUserID
	return &c, nil
}
