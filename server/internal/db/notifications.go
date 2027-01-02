package db

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type (
	Notification       = store.Notification
	NewNotification    = store.NewNotification
	NotificationGroup  = store.NotificationGroup
	NotificationCursor = store.NotificationCursor
	WaitingSession     = store.WaitingSession
	NotificationEvent  = store.NotificationEvent
)

const (
	EventNeedsInput      = store.EventNeedsInput
	EventFailed          = store.EventFailed
	EventReady           = store.EventReady
	EventCompleted       = store.EventCompleted
	EventTreeCompleted   = store.EventTreeCompleted
	EventScheduleStarted = store.EventScheduleStarted
	EventScheduleSkipped = store.EventScheduleSkipped
	EventDone            = store.EventDone
	EventUpdateBlocked   = store.EventUpdateBlocked
	EventAgentMessage    = store.EventAgentMessage
)

// NotificationEvents: the events that can notify, in display order.
var NotificationEvents = store.NotificationEvents

// DefaultNotifyEvents: the filter of an account that never saved one.
var DefaultNotifyEvents = store.DefaultNotifyEvents

// NotificationKey is a loaded row's group key (the adapter computes the
// same key in SQL). n.ExternalSessionID is the task's current session only when
// TaskID is set, where the task key wins.
func NotificationKey(n Notification) string {
	switch {
	case n.TaskID != nil:
		return "task:" + strconv.FormatInt(*n.TaskID, 10)
	case n.TreeID != nil:
		return "tree:" + strconv.FormatInt(*n.TreeID, 10)
	case n.ScheduleID != nil:
		return "schedule:" + strconv.FormatInt(*n.ScheduleID, 10)
	}
	for _, kind := range []string{"task", "tree", "schedule", "machine"} {
		if id, ok := subjectURL(n.URL, kind); ok {
			return kind + ":" + id
		}
	}
	if n.ExternalSessionID != nil {
		return "session:" + strconv.FormatInt(n.ConnectionID, 10) + ":" + *n.ExternalSessionID
	}
	return "notification:" + strconv.FormatInt(n.ID, 10)
}

// subjectURL reads the numeric identity from a stored subject destination.
func subjectURL(u, kind string) (string, bool) {
	id, ok := strings.CutPrefix(u, "/"+kind+"s/")
	switch kind {
	case "task":
		id = strings.TrimSuffix(id, "/session")
	case "machine":
		id = strings.TrimSuffix(id, "/settings")
	}
	if !ok || id == "" {
		return "", false
	}
	for _, c := range []byte(id) {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	return id, true
}

// AlertTag is n's push tag: its group's, or for an agent_message one of its
// own (`task-<id>-message`).
func AlertTag(n Notification) string {
	key := NotificationKey(n)
	if n.Event == EventAgentMessage {
		key += store.MessageAlert
	}
	return TagForKey(key)
}

// TagForKey is an alert key's push tag (`task:<id>` → `task-<id>`, likewise
// tree, schedule, machine and session); identity-less keys have none ("").
func TagForKey(key string) string {
	if kind, id, ok := strings.Cut(key, ":"); ok && (kind == "task" || kind == "tree" || kind == "schedule" || kind == "machine" || kind == "session") {
		return kind + "-" + id
	}
	return ""
}

// InboxViewer is a verified inbox scope (#903).
type InboxViewer = store.InboxViewer

// inboxViewer is ctx's inbox scope: on a Teams v1 request on a shared
// installation, the request's team and account, verified as an active
// member in tx (ErrNoTeamScope otherwise). Every inbox read and write then
// covers only the entries scoped to that team that the account sees now:
// Team entries, its own private ones (#900's session-private deliveries
// included), never another team's. Legacy servers, background work and
// personal mode are unrestricted (nil).
func inboxViewer(ctx context.Context, tx store.Tx) (*InboxViewer, error) {
	v, scoped, err := liveScoped(ctx, tx)
	if err != nil || !scoped {
		return nil, err
	}
	return verifiedInbox(ctx, tx, v)
}

// inboxUser is whose receipts an inbox read or write uses: the viewer's
// account, else the acting user.
func inboxUser(ctx context.Context, v *InboxViewer) int64 {
	if v != nil {
		return v.AccountID
	}
	return ActingUser(ctx)
}

// verifiedInbox verifies v's account and active membership in tx.
func verifiedInbox(ctx context.Context, tx store.Tx, v WorkViewer) (*InboxViewer, error) {
	if v.AccountID == 0 {
		return nil, ErrNoTeamScope
	}
	if _, err := currentScope(ctx, tx, v); err != nil {
		return nil, err
	}
	return &InboxViewer{TeamID: v.TeamID, AccountID: v.AccountID}, nil
}

// InboxScope is a verified notification stream scope (#903): the
// installation, account and team, and the membership generation, which
// changes with every removal, re-add or role change.
type InboxScope struct {
	Installation string
	TeamID       int64
	AccountID    int64
	Generation   int64
}

// CurrentInboxScope verifies ctx's inbox viewer and returns its stream
// scope; ok false when ctx is unrestricted (legacy, personal, background).
func (s *Store) CurrentInboxScope(ctx context.Context) (scope InboxScope, ok bool, err error) {
	err = s.e.Read(ctx, func(tx store.Tx) error {
		v, err := inboxViewer(ctx, tx)
		if err != nil || v == nil {
			return err
		}
		state, err := tx.Access().Installation(ctx)
		if err != nil {
			return err
		}
		memberships, err := tx.Access().AccountMemberships(ctx, v.AccountID)
		if err != nil {
			return err
		}
		for _, m := range memberships {
			if m.TeamID == v.TeamID {
				scope, ok = InboxScope{Installation: state.ID, TeamID: v.TeamID, AccountID: v.AccountID, Generation: m.Generation}, true
				return nil
			}
		}
		return ErrNoTeamScope
	})
	return
}

// notificationScope is n's delivery scope on a Teams v1 server: its
// subject's team, visibility and owner, private to n.Recipient when set
// (a session-private event, #900). ok false when the subject has no scope
// yet (quarantined until reconciliation, docs/storage.md "Team scopes").
func notificationScope(ctx context.Context, tx store.Tx, n NewNotification) (store.NotificationScope, bool, error) {
	var kind WorkKind
	var id int64
	switch {
	case n.TaskID != nil:
		kind, id = WorkTask, *n.TaskID
	case n.TreeID != nil:
		kind, id = WorkTree, *n.TreeID
	case n.ScheduleID != nil:
		kind, id = WorkSchedule, *n.ScheduleID
	case n.MachineID != nil:
		return machineNoticeScope(ctx, tx, *n.MachineID)
	case n.Session != nil && n.Recipient != nil:
		// A session an earlier attempt owns: its task's scope, private to
		// that attempt's initiator.
		owner, err := tx.Tasks().SessionOwner(ctx, *n.Session)
		if errors.Is(err, store.ErrNotFound) {
			return store.NotificationScope{}, false, nil
		}
		if err != nil {
			return store.NotificationScope{}, false, err
		}
		kind, id = WorkTask, owner.TaskID
	default:
		return store.NotificationScope{}, false, nil
	}
	w, err := tx.Scopes().WorkScope(ctx, kind, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.NotificationScope{}, false, nil
	}
	if err != nil {
		return store.NotificationScope{}, false, err
	}
	scope := store.NotificationScope{TeamID: w.TeamID, Visibility: w.Visibility, OwnerUserID: w.OwnerUserID}
	if n.Recipient != nil {
		if w.Visibility == VisibilityPrivate && (w.OwnerUserID == nil || *w.OwnerUserID != *n.Recipient) {
			// Private work reaches nobody but its owner.
			return store.NotificationScope{}, false, nil
		}
		scope.Visibility, scope.OwnerUserID = VisibilityPrivate, n.Recipient
	}
	return scope, true, nil
}

// machineNoticeScope: a machine's events are private to its owner, who can
// fix it (a legacy registration's owner is the machine's creator).
func machineNoticeScope(ctx context.Context, tx store.Tx, id int64) (store.NotificationScope, bool, error) {
	reg, err := tx.Scopes().Registration(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.NotificationScope{}, false, nil
	}
	if err != nil {
		return store.NotificationScope{}, false, err
	}
	owner := reg.OwnerUserID
	if reg.Origin == store.RegistrationLegacy {
		m, err := tx.Machines().Get(ctx, id)
		if err != nil {
			return store.NotificationScope{}, false, err
		}
		owner = m.CreatedBy
	}
	return store.NotificationScope{TeamID: reg.TeamID, Visibility: VisibilityPrivate, OwnerUserID: &owner}, true, nil
}

// InsertNotification stores n and its unread receipts (n.Recipient's only,
// when set), and returns the event ID. A TeamScoped entry (Teams v1 shared
// servers, #903) records its scope and its team's eligible receipts in the
// same transaction.
func (s *Store) InsertNotification(ctx context.Context, n NewNotification) (int64, error) {
	return write(ctx, s, func(tx store.Tx) (int64, error) {
		var sid *int64
		if ref := n.Session; ref != nil {
			value, err := ensureSession(ctx, tx, *ref)
			if err != nil {
				return 0, err
			}
			sid = &value
		}
		notifications := tx.Notifications()
		id, err := notifications.Insert(ctx, n, sid)
		if err != nil {
			return 0, err
		}
		if n.TeamScoped {
			scope, ok, err := notificationScope(ctx, tx, n)
			if err != nil || !ok {
				return id, err
			}
			if err := notifications.InsertScope(ctx, id, scope); err != nil {
				return 0, err
			}
			return id, notifications.InsertTeamRecipients(ctx, id)
		}
		if err := notifications.InsertRecipients(ctx, id, DefaultUser, n.Recipient); err != nil {
			return 0, err
		}
		return id, nil
	})
}

// NotificationForDelivery returns the acting user's unread event, or
// ErrNotFound (inboxViewer: only a visible one).
func (s *Store) NotificationForDelivery(ctx context.Context, id int64) (Notification, error) {
	return read(ctx, s, func(tx store.Tx) (Notification, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return Notification{}, err
		}
		return tx.Notifications().ForDelivery(ctx, inboxUser(ctx, v), id, v)
	})
}

// ListNotifications returns up to limit entries, newest first, with id <
// beforeID when beforeID is set (inboxViewer: only visible ones).
func (s *Store) ListNotifications(ctx context.Context, limit int, beforeID *int64) ([]Notification, error) {
	return read(ctx, s, func(tx store.Tx) ([]Notification, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return nil, err
		}
		return tx.Notifications().List(ctx, inboxUser(ctx, v), limit, beforeID, nil, v)
	})
}

// ListNotificationHistory pages only events belonging to key.
func (s *Store) ListNotificationHistory(ctx context.Context, key string, limit int, beforeID *int64) ([]Notification, error) {
	return read(ctx, s, func(tx store.Tx) ([]Notification, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return nil, err
		}
		return tx.Notifications().List(ctx, inboxUser(ctx, v), limit, beforeID, &key, v)
	})
}

// NotificationsAfter returns up to limit entries with id > after in ascending
// order: the oldest ones, or with newest the newest ones (only visible
// ones: inboxViewer).
func (s *Store) NotificationsAfter(ctx context.Context, after int64, limit int, newest bool) ([]Notification, error) {
	return read(ctx, s, func(tx store.Tx) ([]Notification, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return nil, err
		}
		return tx.Notifications().After(ctx, inboxUser(ctx, v), after, limit, newest, v)
	})
}

// NotificationReadState captures the read boundary before listing groups:
// the newest entry, or under inboxViewer the newest visible one.
func (s *Store) NotificationReadState(ctx context.Context) (latestID int64, unread int, err error) {
	err = s.e.Read(ctx, func(tx store.Tx) error {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return err
		}
		latestID, unread, err = tx.Notifications().ReadState(ctx, inboxUser(ctx, v), v)
		return err
	})
	return
}

// ListNotificationGroups aggregates before applying the cursor/limit. upToID
// prevents a racing insert from being included in the initial read boundary.
// unreadOnly keeps unread groups and groups currently needing input.
// Under inboxViewer only visible entries group.
func (s *Store) ListNotificationGroups(ctx context.Context, limit int, cursor *NotificationCursor, upToID int64, unreadOnly bool) ([]NotificationGroup, error) {
	return read(ctx, s, func(tx store.Tx) ([]NotificationGroup, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return nil, err
		}
		return tx.Notifications().Groups(ctx, inboxUser(ctx, v), limit, cursor, upToID, unreadOnly, v)
	})
}

// UnreadNotificationCount counts groups with entries never read.
func (s *Store) UnreadNotificationCount(ctx context.Context) (int, error) {
	return read(ctx, s, func(tx store.Tx) (int, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return 0, err
		}
		return tx.Notifications().UnreadCount(ctx, inboxUser(ctx, v), v)
	})
}

// MarkNotificationsRead marks every unread entry with id <= upTo as read.
func (s *Store) MarkNotificationsRead(ctx context.Context, upTo int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return err
		}
		return tx.Notifications().MarkRead(ctx, inboxUser(ctx, v), upTo, v)
	})
}

// MarkNotificationGroupsRead marks every unread entry in the given groups read.
func (s *Store) MarkNotificationGroupsRead(ctx context.Context, groupKeys []string) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return err
		}
		return tx.Notifications().MarkGroupsRead(ctx, inboxUser(ctx, v), groupKeys, v)
	})
}

// UnreadNotificationTags returns the push tags (`task-<id>`, `session-<id>`) of
// groups with unread entries (AlertTag). Identity-less groups have no tag.
func (s *Store) UnreadNotificationTags(ctx context.Context) ([]string, error) {
	return read(ctx, s, func(tx store.Tx) ([]string, error) {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return nil, err
		}
		return unreadTags(ctx, tx, v)
	})
}

// NotificationSnapshot keeps a concurrent dismissal from leaving stale
// tags beside the stream's new unread count.
func (s *Store) NotificationSnapshot(ctx context.Context) (latestID int64, unread int, tags []string, err error) {
	err = s.e.Read(ctx, func(tx store.Tx) error {
		v, err := inboxViewer(ctx, tx)
		if err != nil {
			return err
		}
		latestID, unread, err = tx.Notifications().ReadState(ctx, inboxUser(ctx, v), v)
		if err != nil {
			return err
		}
		tags, err = unreadTags(ctx, tx, v)
		return err
	})
	return
}

func unreadTags(ctx context.Context, tx store.Tx, v *InboxViewer) ([]string, error) {
	keys, err := tx.Notifications().UnreadKeys(ctx, inboxUser(ctx, v), v)
	if err != nil {
		return nil, err
	}
	tags := []string{}
	for _, key := range keys {
		if tag := TagForKey(key); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

// PruneNotifications deletes entries older than age.
func (s *Store) PruneNotifications(ctx context.Context, age time.Duration) (int64, error) {
	return write(ctx, s, func(tx store.Tx) (int64, error) { return tx.Notifications().Prune(ctx, time.Now().Add(-age)) })
}

// WaitingWithoutNotifications lists untracked sessions needing input with
// no entry <= upToID. Under inboxViewer none: a session no attempt owns is
// closed (#900).
func (s *Store) WaitingWithoutNotifications(ctx context.Context, upToID int64) ([]WaitingSession, error) {
	return read(ctx, s, func(tx store.Tx) ([]WaitingSession, error) {
		if v, err := inboxViewer(ctx, tx); err != nil || v != nil {
			return []WaitingSession{}, err
		}
		return tx.Notifications().Waiting(ctx, upToID)
	})
}
