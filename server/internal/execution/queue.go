package execution

import (
	"context"
	"slices"
	"time"
)

// QueuedMessage is a preview of a pending message in the harness's queue.
type QueuedMessage struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Delivery  Delivery  `json:"delivery"` // queue or steer
	CreatedAt time.Time `json:"createdAt"`
	Source    string    `json:"source"` // stage, harness, or empty when unknown
	// Truncated reports that Text is a prefix of the queued message, cut by
	// the harness or by BoundQueuedMessages.
	Truncated bool `json:"truncated,omitempty"`
}

// QueueManager reads and changes a session's native queue (OpQueueManage).
// Reads return native queue order. Writes return ErrNotFound if the message
// was consumed or removed before the action could take effect.
type QueueManager interface {
	Queued(context.Context, SessionRef) ([]QueuedMessage, error)
	CancelQueued(context.Context, SessionRef, string) error
	PromoteQueued(context.Context, SessionRef, string) error
}

// QueueEditor replaces a queued message's text in place (OpQueueEdit). The
// message keeps its ID and position. It returns ErrNotFound once the message
// has left the queue, and Invalid for text the harness refuses.
type QueueEditor interface {
	EditQueued(ctx context.Context, ref SessionRef, id, text string) error
}

// QueueReorderer moves a queued message before another queued message, or
// to the end of the queue when before is empty (OpQueueReorder). It returns
// ErrNotFound once the moved message has left the queue and Busy when
// before is no longer queued. Moving a message to its current position
// succeeds.
type QueueReorderer interface {
	MoveQueued(ctx context.Context, ref SessionRef, id, before string) error
}

// BoundQueuedMessages caps previews before returning them to clients or
// sending them across the worker channel, without modifying adapter data.
func BoundQueuedMessages(messages []QueuedMessage) []QueuedMessage {
	if messages == nil {
		return []QueuedMessage{}
	}
	out := slices.Clone(messages)
	for i := range out {
		text := runePrefix(out[i].Text, 2000)
		out[i].Truncated = out[i].Truncated || len(text) < len(out[i].Text)
		out[i].Text = text
	}
	return out
}
