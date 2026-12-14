package db

import (
	"context"
	"errors"
	"fmt"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Handoff statuses: sent or skipped.
const (
	HandoffSent    = store.HandoffSent
	HandoffSkipped = store.HandoffSkipped
)

type (
	Handoff       = store.Handoff
	HandoffSource = store.HandoffSource
)

// RecordHandoff stores attempt's handoff for one source (replacing an
// earlier record of the same attempt and source) and a launching task event
// describing it, in one transaction.
func (s *Store) RecordHandoff(ctx context.Context, taskID int64, h Handoff) error {
	detail := fmt.Sprintf("handoff from %s appended (%d chars)", sourceLabel(h), len([]rune(h.Text)))
	if h.Status == HandoffSkipped {
		reason := ""
		if h.Reason != nil {
			reason = *h.Reason
		}
		detail = fmt.Sprintf("handoff from %s skipped: %s", sourceLabel(h), reason)
	}
	return s.e.Write(ctx, func(tx store.Tx) error {
		a, err := tx.Attempts().Get(ctx, taskID, h.Attempt)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if h.SourceTaskID != nil {
			// The source is revalidated against the target in this write.
			e, err := OpenEvidence(ctx, tx, WorkTask, taskID)
			if err != nil {
				return err
			}
			if err := e.CheckSource(ctx, *h.SourceTaskID); err != nil {
				return err
			}
		}
		if err := recordHandoff(ctx, tx, taskID, h); err != nil {
			return err
		}
		from := StateLaunching
		cause := Cause{Kind: "handoff", Attempt: h.Attempt, Session: h.Session}
		if h.SourceTaskID != nil {
			cause.TaskID = *h.SourceTaskID
		}
		return addTaskEvent(AutomatedWork(ctx, "system", cause, a.Attribution), tx, taskID, &from, StateLaunching, detail)
	})
}

func sourceLabel(h Handoff) string {
	return HandoffSource{TaskID: h.SourceTaskID, Title: h.SourceTitle}.Label()
}
