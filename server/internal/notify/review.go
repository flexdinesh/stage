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

// commandURL opens an elevated command that waits for the user (ADR 0048).
func commandURL(task int64, marker string) string {
	return fmt.Sprintf("/tasks/%d/session#command-%s", task, marker)
}

// IsReview: the row names something only its owner may see, so its alert
// says no more than that.
func IsReview(row db.Notification) bool {
	return row.Event == db.EventNeedsInput && row.TaskID != nil &&
		(strings.HasPrefix(row.URL, reviewURL(*row.TaskID, "")) || isCommand(row))
}

func isCommand(row db.Notification) bool {
	return row.TaskID != nil && strings.HasPrefix(row.URL, commandURL(*row.TaskID, ""))
}

const (
	reviewTitle  = "Private request"
	commandTitle = "Command needs you"
)

func (n *Notifier) ReviewPending(row db.Notification) bool {
	if n == nil || !IsReview(row) {
		return false
	}
	if isCommand(row) {
		if n.CommandID == nil {
			return false
		}
		id := n.CommandID(*row.TaskID, 0)
		return id != "" && row.URL == commandURL(*row.TaskID, id)
	}
	if n.ReviewID == nil {
		return false
	}
	id := n.ReviewID(*row.TaskID, 0)
	return id != "" && row.URL == reviewURL(*row.TaskID, id)
}

// ReviewWaits: something private of task waits for its owner.
func (n *Notifier) ReviewWaits(task int64) bool {
	return n != nil && (n.ReviewID != nil && n.ReviewID(task, 0) != "" || n.CommandID != nil && n.CommandID(task, 0) != "")
}

// Review records a best-effort alert after the request commits. Notification
// failures cannot roll back a receipt or trigger a second proposal.
func (n *Notifier) Review(ctx context.Context, task int64, attempt int, id string) {
	n.review(ctx, workevent.PrivateReview{TaskID: task, Attempt: attempt, ID: id})
}

// Command is Review for an elevated command.
func (n *Notifier) Command(ctx context.Context, task int64, attempt int, id string) {
	n.review(ctx, workevent.PrivateReview{Command: true, TaskID: task, Attempt: attempt, ID: id})
}

func (n *Notifier) review(ctx context.Context, r workevent.PrivateReview) {
	err := workevent.Recorder(n.Record).Write(ctx, n.store, func(*db.Store) ([]workevent.Notice, error) {
		return []workevent.Notice{{Review: &r}}, nil
	})
	if err != nil {
		n.log.Warn("could not record private review notification")
	}
}
