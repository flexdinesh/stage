package notify

import (
	"context"
	"fmt"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

func reviewURL(task int64, marker string) string {
	return fmt.Sprintf("/tasks/%d/session#review-%s", task, marker)
}

func IsReview(row db.Notification) bool {
	return row.Event == db.EventNeedsInput && row.TaskID != nil && strings.HasPrefix(row.URL, reviewURL(*row.TaskID, ""))
}

func (n *Notifier) ReviewPending(row db.Notification) bool {
	if n == nil || n.ReviewID == nil || !IsReview(row) {
		return false
	}
	id := n.ReviewID(*row.TaskID, 0)
	return id != "" && row.URL == reviewURL(*row.TaskID, id)
}

// Review records a best-effort alert after the request commits. Notification
// failures cannot roll back a receipt or trigger a second proposal.
func (n *Notifier) Review(ctx context.Context, task int64, attempt int, id string) {
	err := workevent.Recorder(n.Record).Write(ctx, n.store, func(*db.Store) ([]workevent.Notice, error) {
		return []workevent.Notice{{Review: &workevent.PrivateReview{TaskID: task, Attempt: attempt, ID: id}}}, nil
	})
	if err != nil {
		n.log.Warn("could not record private review notification")
	}
}
