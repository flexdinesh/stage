package store

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	SessionRef        = contract.SessionRef
	NotificationEvent = contract.NotificationEvent
)

const (
	// EventNeedsInput: a task or untracked session waits on the user.
	EventNeedsInput NotificationEvent = "needs_input"
	// EventFailed: a task's or untracked session's run failed.
	EventFailed NotificationEvent = "failed"
	// EventReady: a member of a tree run by agent whose needs are all completed,
	// or a task a schedule run by agent spawned (ADR 0024).
	EventReady NotificationEvent = "ready"
	// EventCompleted: a task was accepted by inference or by an agent
	// (never a user's own completion).
	EventCompleted NotificationEvent = "completed"
	// EventTreeCompleted: the last member of an open tree was accepted by
	// inference or by an agent.
	EventTreeCompleted NotificationEvent = "tree_completed"
	// EventScheduleStarted: a cron fire spawned a task.
	EventScheduleStarted NotificationEvent = "schedule_started"
	// EventScheduleSkipped: a cron fire was skipped or missed.
	EventScheduleSkipped NotificationEvent = "schedule_skipped"
	// EventDone: an untracked session's run finished ("Session finished").
	// Older task rows also carry it ("Run finished").
	EventDone NotificationEvent = "done"
	// EventUpdateBlocked: a worker on the auto policy cannot update until the
	// user fixes something (ADR 0045).
	EventUpdateBlocked NotificationEvent = "update_blocked"
	// EventAgentMessage: an agent told the user something from its task
	// (docs/reference/notify.md).
	EventAgentMessage NotificationEvent = "agent_message"
)

// NotificationEvents: every event, in display order.
var NotificationEvents = []NotificationEvent{
	EventNeedsInput, EventFailed, EventReady, EventCompleted, EventAgentMessage,
	EventTreeCompleted, EventScheduleStarted, EventScheduleSkipped, EventDone,
	EventUpdateBlocked,
}

// DefaultNotifyEvents: the filter of an account that never saved one
// (every event but schedule_started).
var DefaultNotifyEvents = []NotificationEvent{
	EventNeedsInput, EventFailed, EventReady, EventCompleted, EventAgentMessage,
	EventTreeCompleted, EventScheduleSkipped, EventDone, EventUpdateBlocked,
}

// Notification is an inbox entry (docs/api.md "Notifications inbox").
type Notification struct {
	ConnectionID int64             `json:"connectionId"`
	ID           int64             `json:"id"`
	Event        NotificationEvent `json:"event"`
	TaskID       *int64            `json:"taskId"`
	// TreeID and ScheduleID name a tree_completed or schedule_* entry's
	// subject (nil otherwise, or once it is deleted).
	TreeID            *int64  `json:"treeId"`
	ScheduleID        *int64  `json:"scheduleId"`
	ExternalSessionID *string `json:"externalSessionId"` // the session's external id: the task's, else the notification's
	Title             string  `json:"title"`
	// Text is an agent_message's plain text (nil otherwise).
	Text         *string `json:"text"`
	ProjectTitle *string `json:"projectTitle"`
	// ProjectID is the subject's one project now (nil for several, none or a
	// deleted subject), so a row can show the project's icon and link to it.
	ProjectID *int64     `json:"projectId"`
	URL       string     `json:"url"`
	CreatedAt time.Time  `json:"createdAt"`
	ReadAt    *time.Time `json:"readAt"`
	// CurrentState: the task's state or an external session's observed state. nil = unknown (deleted/unobserved).
	CurrentState *TaskState `json:"currentState"`
	// AgentRun: the task has an open agent claim now (ADR 0016); false for
	// other entries.
	AgentRun bool `json:"agentRun"`
}

// NewNotification is what the notifier records.
type NewNotification struct {
	Session    *SessionRef
	Event      NotificationEvent
	TaskID     *int64
	TreeID     *int64
	ScheduleID *int64
	// MachineID is a machine event's subject, for its scope. It is not
	// stored: the entry's URL keeps the machine.
	MachineID *int64
	Title     string
	// Text and RequestID are an agent_message's text and idempotency key,
	// unique per task.
	Text, RequestID *string
	ProjectTitle    *string
	URL             string
	ObservedAt      *time.Time // observation time for created_at
	// Recipient, when set, is the one account that may receive the entry:
	// a notification derived from a run's live session on a Teams v1
	// server (#900). nil: every account the installation's mode selects.
	Recipient *int64
	// TeamScoped: a Teams v1 shared server (#903). The entry takes its
	// subject's team, visibility and owner (private to Recipient when set)
	// in the insert transaction, and receipts go to the team's active
	// members who see it.
	TeamScoped bool
}

// MessageAlert sets an agent_message's alert apart from its task's: one never
// replaces a request for input on the user's devices.
const MessageAlert = "-message"

// NotificationScope is an entry's delivery scope (notification_scopes):
// its team, and its visibility and private owner.
type NotificationScope struct {
	TeamID      int64
	Visibility  Visibility
	OwnerUserID *int64
}

// InboxViewer restricts inbox reads and writes to one verified team and
// account (#903): entries scoped to the team that the account sees now.
// nil: unrestricted (legacy servers, personal mode, background work).
type InboxViewer struct {
	TeamID    int64
	AccountID int64
}

// NotificationGroup summarizes all retained notifications for one task or session.
type NotificationGroup struct {
	Notification
	Key         string `json:"key"`
	EventCount  int    `json:"eventCount"`
	UnreadCount int    `json:"unreadCount"`
}

// NotificationCursor follows priority (currently waiting first), then newest ID.
type NotificationCursor struct {
	Waiting bool
	ID      int64
}

// WaitingSession is current external attention without a recorded inbox event.
// It has no event ID or read state: reading it cannot manufacture a notification.
type WaitingSession struct {
	ConnectionID      int64   `json:"connectionId"`
	ExternalSessionID string  `json:"externalSessionId"`
	Title             string  `json:"title"`
	ProjectTitle      *string `json:"projectTitle"`
	ProjectID         *int64  `json:"projectId"`
	// Directory is the session's working folder when the harness reports
	// one.
	Directory *string `json:"directory"`
}

// Notifications is the inbox repository. A group key is task:<id> |
// tree:<id> | schedule:<id> | machine:<id> | session:<connection>:<external id> |
// notification:<id>.
type Notifications interface {
	// Insert stores n with its resolved session identity and returns its id.
	Insert(ctx context.Context, n NewNotification, sessionID *int64) (int64, error)
	// AgentMessage returns the text of taskID's agent_message of requestID, or
	// ErrNotFound.
	AgentMessage(ctx context.Context, taskID int64, requestID string) (string, error)
	// AgentMessageTimes returns when taskID's agent_messages after since were
	// created, oldest first.
	AgentMessageTimes(ctx context.Context, taskID int64, since time.Time) ([]time.Time, error)
	// InsertRecipients records unread receipts for an event in the same
	// write transaction; only, when set, limits a shared installation's
	// receipts to that account. Legacy servers and personal mode.
	InsertRecipients(ctx context.Context, id, ownerID int64, only *int64) error
	// InsertScope records id's delivery scope.
	InsertScope(ctx context.Context, id int64, scope NotificationScope) error
	// InsertTeamRecipients records unread receipts for a scoped event: its
	// team's active human members who see it (Team, or its private owner)
	// and whose filter allows the event.
	InsertTeamRecipients(ctx context.Context, id int64) error
	// ForDelivery returns ErrNotFound when the user has no unread receipt for
	// id (or, with v, id is not visible to v).
	ForDelivery(ctx context.Context, userID, id int64, v *InboxViewer) (Notification, error)
	// List returns up to limit entries, newest first, with id < beforeID
	// when set, only of group key when set. v keeps only the entries
	// visible to that viewer in every read and write below.
	List(ctx context.Context, userID int64, limit int, beforeID *int64, key *string, v *InboxViewer) ([]Notification, error)
	// After returns up to limit entries with id > after, ascending; newest
	// takes the newest ones in the same order.
	After(ctx context.Context, userID, after int64, limit int, newest bool, v *InboxViewer) ([]Notification, error)
	// ReadState returns the newest (visible) event id and UnreadCount.
	ReadState(ctx context.Context, userID int64, v *InboxViewer) (latestID int64, unread int, err error)
	// Groups aggregates entries with id <= upToID before the cursor/limit.
	// unreadOnly keeps groups with unread entries and groups currently
	// needing input.
	Groups(ctx context.Context, userID int64, limit int, cursor *NotificationCursor, upToID int64, unreadOnly bool, v *InboxViewer) ([]NotificationGroup, error)
	// UnreadCount counts groups (not entries) with unread entries.
	UnreadCount(ctx context.Context, userID int64, v *InboxViewer) (int, error)
	MarkRead(ctx context.Context, userID, upTo int64, v *InboxViewer) error
	MarkGroupsRead(ctx context.Context, userID int64, groupKeys []string, v *InboxViewer) error
	// UnreadKeys returns the distinct alert keys with unread entries, sorted:
	// the group key, with MessageAlert appended for agent_messages.
	UnreadKeys(ctx context.Context, userID int64, v *InboxViewer) ([]string, error)
	// Prune deletes entries created before t.
	Prune(ctx context.Context, before time.Time) (int64, error)
	// Waiting lists external sessions needing input with no entry <= upToID.
	Waiting(ctx context.Context, upToID int64) ([]WaitingSession, error)
}

// Sessions is the session identity repository (observations and session
// identities grow here).
type Sessions interface {
	// Ensure returns the identity of (connection, external id), creating it.
	Ensure(ctx context.Context, connectionID int64, externalID string) (int64, error)
	// Ref reads an identity (ErrNotFound when unknown).
	Ref(ctx context.Context, id int64) (SessionRef, error)
}
