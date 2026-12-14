// Package notify sends Web Push notifications for task and external session
// state changes (docs/api.md "Notifications (Web Push)", "Notification rules").
package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Payload is the JSON the service worker shows.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
	Badge int    `json:"badge"`
	// Timestamp is when the event happened (Unix ms); 0 = now.
	Timestamp int64 `json:"timestamp,omitempty"`
	// Tier is how loudly devices alert (TierFor).
	Tier Tier `json:"tier"`
	// TeamID is the team a redeemed Teams v1 push belongs to (#903); its
	// URL then carries the team (/t/<id>/...). Omitted elsewhere.
	TeamID int64 `json:"teamId,omitempty"`
}

// teamPayload scopes p to team: the team's app path and its ID.
func teamPayload(p Payload, team int64) Payload {
	if team == 0 {
		return p
	}
	p.TeamID = team
	p.URL = "/t/" + strconv.FormatInt(team, 10) + p.URL
	return p
}

// Tier is how loudly a device alerts for an event (docs/api.md "Push payload").
type Tier string

const (
	// TierLoud alerts again, with sound, and stays on screen where the
	// platform allows it: work blocked on the user.
	TierLoud Tier = "loud"
	// TierNormal alerts again with sound.
	TierNormal Tier = "normal"
	// TierQuiet replaces silently: news, not a request.
	TierQuiet Tier = "quiet"
)

// TierFor is the fixed tier of each event.
func TierFor(ev db.NotificationEvent) Tier {
	switch ev {
	case db.EventNeedsInput:
		return TierLoud
	case db.EventFailed, db.EventScheduleSkipped:
		return TierNormal
	}
	return TierQuiet
}

// PushReference carries no work details through the push service. The worker
// must redeem it with the browser session that owns Binding.
type PushReference struct {
	Binding string `json:"binding"`
	EventID int64  `json:"eventId"`
}

// PushError: the push service rejected the message or was unreachable
// (API 502). Status 0 = no response.
type PushError struct {
	Status int
	Msg    string
}

func (e *PushError) Error() string { return e.Msg }

// event is a queued notification: exactly one of task / session / ready /
// completed / schedule / saved set.
type event struct {
	task      *workevent.TaskChange
	session   *workevent.SessionChange
	ready     *int64 // a member of a tree run by agent whose needs are completed, or a task a schedule run by agent spawned
	completed *completion
	schedule  *scheduleRun
	saved     *db.NewNotification
	savedID   int64
	// live is saved's one recipient when it is session-private (#900).
	live *db.LiveRecipient
}

// completion is a task accepted by inference or by an agent. AcceptanceID 0
// stands for the task's current acceptance when the event is handled.
type completion struct {
	TaskID, AcceptanceID int64
}

// scheduleRun is a recorded cron fire (db.RunStarted, RunSkipped, RunMissed).
type scheduleRun struct {
	ScheduleID int64
	Outcome    string
}

// direct is the event of a task or session change, and whether it notifies.
func (e event) direct() (db.NotificationEvent, bool) {
	switch {
	case e.task != nil:
		return db.NotificationEvent(e.task.To), workevent.TaskNotifiable(e.task.To)
	case e.session != nil:
		return db.NotificationEvent(e.session.To), workevent.SessionNotifiable(e.session.To)
	}
	return "", false
}

// urgencyFor: high for needs input, normal otherwise.
func urgencyFor(ev db.NotificationEvent) webpush.Urgency {
	if ev == db.EventNeedsInput {
		return webpush.UrgencyHigh
	}
	return webpush.UrgencyNormal
}

const queueSize = 256

// Notifier queues state-change events (hooks never block) and a worker
// (Run) sends them to every subscription.
type Notifier struct {
	store   *db.Store
	log     *slog.Logger
	subject string // VAPID subject (STAGE_PUBLIC_URL, else FallbackSubject)
	events  chan event

	// HTTPClient sends push requests (tests inject).
	HTTPClient webpush.HTTPClient
	// SendTimeout bounds one push request.
	SendTimeout time.Duration
	// Inbox is signalled after each recorded notification (nil = none).
	Inbox *Hub
	// SharedAccess records workspace events even when every recipient mutes them.
	SharedAccess bool
	// Teams is the server's Teams v1 selection: on a shared installation a
	// notification derived from a run's live session reaches only the
	// run's verified initiator (#900).
	Teams rollout.Teams
	// Presence holds or skips pushes while a client of the account is in
	// active use (nil = always push at once).
	Presence *Presence
	// Hold is how long a loud or normal push waits while a client is active.
	Hold time.Duration
	held sync.WaitGroup
}

// DefaultHold is Hold for New.
const DefaultHold = 60 * time.Second

// FallbackSubject is the VAPID subject when STAGE_PUBLIC_URL is not https.
const FallbackSubject = "https://github.com/flexdinesh/stage"

// New returns a Notifier. publicURL (STAGE_PUBLIC_URL) is the VAPID subject
// when it is an https: URL (webpush-go sends anything else as mailto:);
// otherwise FallbackSubject, with a warning.
func New(store *db.Store, publicURL string, log *slog.Logger) *Notifier {
	if log == nil {
		log = slog.Default()
	}
	log = log.With("component", "notify")
	subject := publicURL
	if !strings.HasPrefix(subject, "https:") {
		subject = FallbackSubject
		log.Warn("STAGE_PUBLIC_URL is not an https URL; using the fallback VAPID subject (push and install need HTTPS)", "url", publicURL, "subject", subject)
	}
	return &Notifier{
		store: store, log: log, subject: subject,
		events:      make(chan event, queueSize),
		HTTPClient:  &http.Client{Timeout: 30 * time.Second},
		SendTimeout: 20 * time.Second,
		Presence:    NewPresence(),
		Hold:        DefaultHold,
	}
}

// OnTransition is the sync.Service task hook: transitions into needs_input
// or failed are queued.
func (n *Notifier) OnTransition(_ context.Context, c workevent.TaskChange) {
	if workevent.TaskNotifiable(c.To) {
		n.enqueue(event{task: &c})
	}
}

// OnSessionChange is the sync.Service external session hook.
func (n *Notifier) OnSessionChange(_ context.Context, c workevent.SessionChange) {
	if workevent.SessionNotifiable(c.To) {
		n.enqueue(event{session: &c})
	}
}

// OnReady is the release runner hook: a member of a tree run by agent whose needs are all
// completed (the ready event). A schedule run by agent notifies the task it
// spawns the same way (fire or Run now).
func (n *Notifier) OnReady(_ context.Context, taskID int64) {
	n.enqueue(event{ready: &taskID})
}

// OnCompleted queues a task accepted by inference (harness closure) or by an
// agent; a person's own completion never calls it. acceptanceID 0 = the
// task's current acceptance. It records completed, and tree_completed when
// that acceptance was the last one its open tree needed.
func (n *Notifier) OnCompleted(_ context.Context, taskID, acceptanceID int64) {
	n.enqueue(event{completed: &completion{TaskID: taskID, AcceptanceID: acceptanceID}})
}

// OnScheduleRun is the schedule runner hook for a cron fire's outcome:
// started notifies schedule_started, ready notifies ready on the spawned task
// (work for an agent to pick up, ADR 0024), skipped and missed
// schedule_skipped.
func (n *Notifier) OnScheduleRun(ctx context.Context, scheduleID int64, outcome string, taskID *int64) {
	switch outcome {
	case db.RunReady:
		if taskID != nil {
			n.OnReady(ctx, *taskID)
		}
	case db.RunStarted, db.RunSkipped, db.RunMissed:
		n.enqueue(event{schedule: &scheduleRun{ScheduleID: scheduleID, Outcome: outcome}})
	}
}

func (n *Notifier) enqueue(e event) {
	select {
	case n.events <- e:
	default:
		n.log.Warn("notification queue full; dropping event")
	}
}

// Run sends queued events until ctx is done.
func (n *Notifier) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-n.events:
			n.handle(ctx, e)
		}
	}
}

func (n *Notifier) handle(ctx context.Context, e event) {
	if e.saved != nil {
		if n.SharedAccess {
			n.sendAll(ctx, e.savedID, e.saved.Event, n.payloadOf(ctx, notificationFrom(*e.saved), 0), e.live)
			return
		}
		badge, err := n.store.NeedsInputCount(ctx)
		if err != nil {
			n.log.Warn("build notification", "err", err)
			return
		}
		n.sendAll(ctx, e.savedID, e.saved.Event, n.payloadOf(ctx, notificationFrom(*e.saved), badge), nil)
		return
	}
	recs, err := notificationRecords(ctx, n.store, e)
	if err != nil {
		n.log.Warn("build notification", "err", err)
		return
	}
	for _, rec := range recs {
		live, ok, err := n.private(ctx, n.store, e, &rec)
		if err != nil {
			if ctx.Err() == nil {
				n.log.Warn("build notification", "err", err)
			}
			continue
		}
		if ok {
			n.deliver(ctx, rec, live)
		}
	}
}

// teamScoped reports whether entries are team-scoped: a Teams v1 shared
// installation (#903).
func (n *Notifier) teamScoped() bool { return n.Teams.Enabled() && n.SharedAccess }

// private decides rec's delivery on a Teams v1 shared installation
// (#900): a notification derived from a run's live session (a task's
// needs_input, failed or follow-up; an untracked session's change) gets
// one recipient, the owning attempt's verified initiator while that
// account may read the session live, and is dropped (ok false) without
// one. Other events, legacy servers and personal mode: unchanged (nil,
// true).
func (n *Notifier) private(ctx context.Context, store *db.Store, e event, rec *db.NewNotification) (*db.LiveRecipient, bool, error) {
	rec.TeamScoped = n.teamScoped()
	if !n.teamScoped() || e.task == nil && e.session == nil {
		return nil, true, nil
	}
	var id int64
	var attempt int
	if e.task != nil && rec.Session == nil {
		t, err := store.GetTask(ctx, e.task.TaskID)
		if err != nil {
			return nil, false, fmt.Errorf("task %d: %w", e.task.TaskID, err)
		}
		id, attempt = t.ID, t.LaunchAttempt
	}
	live, restricted, err := store.LiveNotificationRecipient(ctx, id, attempt, rec.Session)
	if err != nil || !restricted {
		return nil, err == nil, err
	}
	if live == nil {
		return nil, false, nil
	}
	rec.Recipient = &live.AccountID
	return live, true, nil
}

// deliver records rec (personal mode: only when the owner's filter allows
// it) and pushes it; live is its one recipient when session-private.
func (n *Notifier) deliver(ctx context.Context, rec db.NewNotification, live *db.LiveRecipient) {
	if !n.SharedAccess && !n.enabled(ctx, rec.Event) {
		return
	}
	badge := 0
	if !n.SharedAccess {
		var err error
		if badge, err = n.store.NeedsInputCount(ctx); err != nil {
			n.log.Warn("build notification", "err", err)
			return
		}
	}
	p := n.payloadOf(ctx, notificationFrom(rec), badge)
	// Shared delivery needs a committed event and receipt to resolve. Personal
	// mode keeps its best-effort direct push if recording fails.
	id, err := n.store.InsertNotification(ctx, rec)
	if err != nil {
		if ctx.Err() == nil {
			n.log.Warn("record notification", "err", err)
		}
		if n.SharedAccess {
			return
		}
	} else {
		n.Inbox.Signal()
	}
	n.sendAll(ctx, id, rec.Event, p, live)
}

// sendAll pushes event id to every eligible subscription, per account
// (docs/api.md "Presence"): with no client of the account active, at once;
// while one is, a quiet event is not pushed (its inbox, stream and badge
// still update) and a loud or normal one is held for Hold, then pushed to
// the account's subscriptions that are not active then, if still unread.
// A session-private event (live set) goes only to its recipient (#900).
func (n *Notifier) sendAll(ctx context.Context, id int64, ev db.NotificationEvent, p Payload, live *db.LiveRecipient) {
	subs, err := n.store.ListPushSubscriptions(ctx)
	if err != nil {
		n.log.Warn("list push subscriptions", "err", err)
		return
	}
	var users []int64
	byUser := map[int64][]db.PushSubscription{}
	for _, sub := range subs {
		if _, ok := byUser[sub.UserID]; !ok {
			users = append(users, sub.UserID)
		}
		byUser[sub.UserID] = append(byUser[sub.UserID], sub)
	}
	for _, user := range users {
		if live != nil && user != live.AccountID {
			continue
		}
		subs := byUser[user]
		if active, _ := n.presence(user); !active {
			n.sendSubs(ctx, id, ev, p, subs, nil, live)
			continue
		}
		if TierFor(ev) == TierQuiet {
			continue
		}
		n.hold(ctx, func() {
			// Teams v1: sendSubs rechecks each device's team, membership,
			// visibility and receipt.
			if id != 0 && !n.teamScoped() {
				if _, err := n.store.NotificationForDelivery(db.WithUser(ctx, user), id); err != nil {
					return // read meanwhile (or gone): nothing to tell
				}
			}
			_, here := n.presence(user)
			n.sendSubs(ctx, id, ev, p, subs, here, live)
		})
	}
}

// presence reports user's active clients; none without a tracker.
func (n *Notifier) presence(user int64) (bool, map[string]bool) {
	if n.Presence == nil {
		return false, nil
	}
	return n.Presence.Active(user)
}

// hold runs f after Hold unless ctx ends first.
func (n *Notifier) hold(ctx context.Context, f func()) {
	n.held.Add(1)
	go func() {
		defer n.held.Done()
		t := time.NewTimer(n.Hold)
		defer t.Stop()
		select {
		case <-ctx.Done():
		case <-t.C:
			f()
		}
	}()
}

// sendSubs pushes to subs (one account's), skipping those whose endpoint is
// in skip. A session-private event (live set) is pushed only while its
// recipient may still read the session live.
func (n *Notifier) sendSubs(ctx context.Context, id int64, ev db.NotificationEvent, p Payload, subs []db.PushSubscription, skip map[string]bool, live *db.LiveRecipient) {
	if live != nil {
		ok, err := n.store.LiveRecipientReadable(ctx, *live)
		if err != nil && ctx.Err() == nil {
			n.log.Warn("check push recipient", "err", err)
		}
		if !ok {
			return
		}
	}
	for _, sub := range subs {
		if skip[sub.Endpoint] {
			continue
		}
		var message any = p
		if sub.Binding != "" {
			var err error
			if n.teamScoped() {
				// Only a device bound to the event's team whose account is
				// still an active member that sees it, unread (#903).
				_, err = n.store.NotificationForPush(ctx, sub, id)
			} else {
				_, err = n.store.NotificationForDelivery(db.WithUser(ctx, sub.UserID), id)
			}
			if err != nil {
				if !errors.Is(err, db.ErrNotFound) && ctx.Err() == nil {
					n.log.Warn("check push recipient", "subscription", sub.ID, "err", err)
				}
				continue
			}
			message = PushReference{Binding: sub.Binding, EventID: id}
		} else if n.SharedAccess {
			continue
		}
		if err := n.send(ctx, sub, message, p.Tag, urgencyFor(ev)); err != nil && ctx.Err() == nil {
			n.log.Warn("push failed", "subscription", sub.ID)
		}
	}
}

// RecordObservation saves an inbox entry inside the observation transaction.
// The returned callback signals the inbox and queues Web Push after commit.
func (n *Notifier) RecordObservation(ctx context.Context, tx *db.Store, change workevent.ObservationChange) (func(), error) {
	e := event{task: change.Task, session: change.Session}
	ev, ok := e.direct()
	if !ok {
		return nil, nil
	}
	if !n.SharedAccess {
		prefs, err := tx.GetPreferences(db.WithUser(ctx, db.DefaultUser))
		if err != nil || !slices.Contains(prefs.NotifyEvents, ev) {
			return nil, err
		}
	}
	recs, err := notificationRecords(ctx, tx, e)
	if err != nil || len(recs) != 1 {
		return nil, err
	}
	rec := recs[0]
	live, ok, err := n.private(ctx, tx, e, &rec)
	if err != nil || !ok {
		return nil, err
	}
	rec.ObservedAt = &change.At
	id, err := tx.InsertNotification(ctx, rec)
	if err != nil {
		return nil, err
	}
	return func() {
		n.Inbox.Signal()
		n.enqueue(event{saved: &rec, savedID: id, live: live})
	}, nil
}

// enabled checks the personal-mode filter.
// Read at send time; a failed read notifies (a missed event costs more).
func (n *Notifier) enabled(ctx context.Context, ev db.NotificationEvent) bool {
	p, err := n.store.GetPreferences(db.WithUser(ctx, db.DefaultUser))
	if err != nil {
		if ctx.Err() == nil {
			n.log.Warn("read notification filter; notifying", "err", err)
		}
		return true
	}
	return slices.Contains(p.NotifyEvents, ev)
}

// titles name each event with its subject. A done row is a session's
// ("Session finished"), or an older task row's ("Run finished").
var titles = map[db.NotificationEvent]string{
	db.EventNeedsInput:      "Needs input",
	db.EventFailed:          "Failed",
	db.EventReady:           "Ready to start",
	db.EventCompleted:       "Task completed",
	db.EventTreeCompleted:   "Tree completed",
	db.EventScheduleStarted: "Schedule started",
	db.EventScheduleSkipped: "Schedule skipped",
	db.EventDone:            "Session finished",
}

// PayloadFor is the notification shown for a stored inbox row (Web Push and
// GET /api/notifications/stream): task rows with a session open the task,
// tree and schedule rows their page, session rows the inbox. The title is
// the row's subject (task, tree, schedule or session title); the body is the
// event label, then the project, then "on <machine>" when machine is set
// (MachineNames). A row without a title takes the label as its title.
func PayloadFor(n db.Notification, badge int, machine string) Payload {
	key := db.NotificationKey(n)
	kind, id, _ := strings.Cut(key, ":")
	label := titles[n.Event]
	if kind == "task" && n.Event == db.EventDone {
		label = "Run finished"
	}
	p := Payload{Title: n.Title, URL: n.URL, Tag: db.TagForKey(key), Badge: badge, Tier: TierFor(n.Event)}
	if !n.CreatedAt.IsZero() {
		p.Timestamp = n.CreatedAt.UnixMilli()
	}
	parts := []string{label}
	if strings.TrimSpace(n.Title) == "" {
		p.Title, parts = label, nil
	}
	if n.ProjectTitle != nil && *n.ProjectTitle != "" {
		parts = append(parts, *n.ProjectTitle)
	}
	if machine != "" {
		parts = append(parts, "on "+machine)
	}
	p.Body = strings.Join(parts, " · ")
	switch kind {
	case "task":
		if n.Event == db.EventNeedsInput || n.ExternalSessionID != nil {
			p.URL = taskURL(id, n.Event)
		}
	case "tree":
		p.URL = "/trees/" + id
	case "schedule":
		p.URL = "/schedules/" + id
	default:
		p.URL = "/?inbox"
	}
	return p
}

// MachineNames reads the machines once and names the machine a
// notification's connection runs on, for its push body: "" while Stage has a
// single machine (nothing to tell apart), for the main machine (the server's
// own: unnamed means here, and only other machines need naming), for no
// connection (tree and schedule rows, a task with no session yet), a
// removed machine, or when the machines can't be read.
func MachineNames(ctx context.Context, store *db.Store) func(connectionID int64) string {
	ms, err := store.ListMachines(ctx)
	if err != nil || len(ms) < 2 {
		return func(int64) string { return "" }
	}
	return func(connectionID int64) string {
		if connectionID == 0 {
			return ""
		}
		machine := store.ConnectionMachine(connectionID)
		if machine == db.LocalMachine {
			return ""
		}
		for _, m := range ms {
			if m.ID == machine {
				return m.Label
			}
		}
		return ""
	}
}

// payloadOf is PayloadFor with the machine of n's connection. A row not
// stored yet is stamped now.
func (n *Notifier) payloadOf(ctx context.Context, row db.Notification, badge int) Payload {
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now()
	}
	return PayloadFor(row, badge, MachineNames(ctx, n.store)(row.ConnectionID))
}

// notificationFrom is the row rec will be stored as (no id or timestamps).
func notificationFrom(rec db.NewNotification) db.Notification {
	n := db.Notification{Event: rec.Event, TaskID: rec.TaskID, TreeID: rec.TreeID, ScheduleID: rec.ScheduleID,
		Title: rec.Title, ProjectTitle: rec.ProjectTitle, URL: rec.URL}
	if rec.Session != nil {
		n.ConnectionID = rec.Session.ConnectionID
		n.ExternalSessionID = &rec.Session.ExternalSessionID
	}
	return n
}

// notificationRecords builds the inbox records for e (lookups at send
// time): one, or none when its subject no longer qualifies; a completion
// may add tree_completed.
func notificationRecords(ctx context.Context, store *db.Store, e event) ([]db.NewNotification, error) {
	switch {
	case e.task != nil:
		t, err := store.GetTask(ctx, e.task.TaskID)
		if err != nil {
			return nil, fmt.Errorf("task %d: %w", e.task.TaskID, err)
		}
		// Retain task identity across restarts and ON DELETE SET NULL. Push
		// navigation can open the current session without changing this key.
		return []db.NewNotification{taskRecord(db.NotificationEvent(e.task.To), t, t.Session)}, nil
	case e.ready != nil:
		t, err := store.GetTask(ctx, *e.ready)
		if err != nil {
			return nil, fmt.Errorf("task %d: %w", *e.ready, err)
		}
		// A backlog task (no session yet): the payload opens the task.
		return []db.NewNotification{taskRecord(db.EventReady, t, nil)}, nil
	case e.completed != nil:
		return completionRecords(ctx, store, *e.completed)
	case e.schedule != nil:
		sc, err := store.GetSchedule(ctx, e.schedule.ScheduleID)
		if err != nil {
			return nil, fmt.Errorf("schedule %d: %w", e.schedule.ScheduleID, err)
		}
		ev := db.EventScheduleSkipped
		if e.schedule.Outcome == db.RunStarted {
			ev = db.EventScheduleStarted
		}
		project := sc.ProjectTitle
		return []db.NewNotification{{Event: ev, ScheduleID: &sc.ID, Title: sc.Title, ProjectTitle: &project,
			URL: "/schedules/" + strconv.FormatInt(sc.ID, 10)}}, nil
	case e.session != nil:
		// A session no task owns: its observed title and, when its harness
		// project is bound to one Stage project, that project's title.
		c := e.session
		project := c.ProjectID
		if c.Session != nil {
			title, ok, err := store.BoundProjectTitle(ctx, c.Session.ConnectionID, c.ProjectID)
			if err != nil {
				return nil, fmt.Errorf("session %s: %w", c.Session.ExternalSessionID, err)
			}
			if ok {
				project = title
			}
		}
		return []db.NewNotification{{Event: db.NotificationEvent(c.To), Session: c.Session, Title: c.Title, ProjectTitle: &project, URL: "/?inbox"}}, nil
	}
	return nil, errors.New("empty event")
}

func taskRecord(ev db.NotificationEvent, t db.Task, session *db.SessionRef) db.NewNotification {
	project := t.ProjectTitle
	return db.NewNotification{Event: ev, TaskID: &t.ID, Session: session, Title: t.Title, ProjectTitle: &project,
		URL: taskURL(strconv.FormatInt(t.ID, 10), ev)}
}

func taskURL(id string, event db.NotificationEvent) string {
	url := "/tasks/" + id
	if event == db.EventNeedsInput {
		return url + "/session"
	}
	return url
}

// completionRecords: completed while c's acceptance is still the task's
// current one, plus tree_completed when every member of its open tree is
// completed or closed and c's acceptance is the newest of them (so concurrent last
// completions record the tree once; a reopen starts a new episode).
func completionRecords(ctx context.Context, store *db.Store, c completion) ([]db.NewNotification, error) {
	t, err := store.GetTask(ctx, c.TaskID)
	if err != nil {
		return nil, fmt.Errorf("task %d: %w", c.TaskID, err)
	}
	if t.AcceptanceID == nil || c.AcceptanceID != 0 && *t.AcceptanceID != c.AcceptanceID {
		return nil, nil // reopened or replaced since
	}
	accepted := *t.AcceptanceID
	recs := []db.NewNotification{taskRecord(db.EventCompleted, t, t.Session)}
	if t.TreeID == nil {
		return recs, nil
	}
	tree, err := store.GetTree(ctx, *t.TreeID)
	if err != nil {
		return nil, fmt.Errorf("tree %d: %w", *t.TreeID, err)
	}
	if tree.Status != db.TreeOpen {
		return recs, nil
	}
	// Every member completed or closed (ADR 0031), with c's acceptance the
	// newest; a tree with every member closed records no tree_completed.
	for _, m := range tree.Tasks {
		if m.ClosedAt != nil {
			continue
		}
		if m.AcceptanceID == nil || *m.AcceptanceID > accepted {
			return recs, nil
		}
	}
	return append(recs, db.NewNotification{Event: db.EventTreeCompleted, TreeID: &tree.ID, Title: tree.Title,
		URL: "/trees/" + strconv.FormatInt(tree.ID, 10)}), nil
}

// PublicKey is the VAPID public key (generated on first use).
func (n *Notifier) PublicKey(ctx context.Context) (string, error) {
	k, err := n.store.VAPIDKeys(ctx)
	return k.PublicKey, err
}

// SendTest sends a test notification to one subscription synchronously.
// db.ErrNotFound for an unknown endpoint, *PushError when rejected.
func (n *Notifier) SendTest(ctx context.Context, sessionID int64, endpoint string) error {
	sub, err := n.store.GetPushSubscription(ctx, sessionID, endpoint)
	if err != nil {
		return err
	}
	if sub.Binding != "" {
		return n.send(ctx, sub, PushReference{Binding: sub.Binding}, "test", webpush.UrgencyNormal)
	}
	badge, err := n.store.NeedsInputCount(ctx)
	if err != nil {
		return err
	}
	return n.send(ctx, sub, testPayload(badge), "test", webpush.UrgencyNormal)
}

func testPayload(badge int) Payload {
	return Payload{Title: "stage", Body: "Test notification", URL: "/settings", Tag: "test", Badge: badge, Tier: TierNormal}
}

// ResolvePush redeems a shared push reference for the browser session that
// owns its binding. On a Teams v1 server it resolves only in the binding's
// team and scopes the payload to it (#903).
func (n *Notifier) ResolvePush(ctx context.Context, sessionID int64, ref PushReference) (Payload, error) {
	row, badge, team, err := n.store.PushDelivery(ctx, sessionID, ref.Binding, ref.EventID, n.teamScoped())
	if err != nil {
		return Payload{}, err
	}
	if ref.EventID == 0 {
		return teamPayload(testPayload(badge), team), nil
	}
	return teamPayload(n.payloadOf(ctx, row, badge), team), nil
}

// topicFor is the Web Push Topic for tag: the push service keeps only the
// latest pending message per topic. Topic allows at most 32 URL-safe base64
// chars, so the tag is hashed (session tags exceed it).
func topicFor(tag string) string {
	sum := sha256.Sum256([]byte(tag))
	return base64.RawURLEncoding.EncodeToString(sum[:])[:32]
}

// send pushes p to sub and records the outcome: 2xx → last_success_at;
// 404/410 → subscription deleted; otherwise last_error. Failures return
// *PushError.
func (n *Notifier) send(ctx context.Context, sub db.PushSubscription, message any, tag string, urgency webpush.Urgency) error {
	keys, err := n.store.VAPIDKeys(ctx)
	if err != nil {
		return err
	}
	msg, err := json.Marshal(message)
	if err != nil {
		return err
	}
	opts := &webpush.Options{
		HTTPClient: n.HTTPClient, Subscriber: n.subject, TTL: 86400, Urgency: urgency,
		VAPIDPublicKey: keys.PublicKey, VAPIDPrivateKey: keys.PrivateKey,
	}
	if tag != "" {
		if sub.Binding != "" {
			tag = sub.Binding + ":" + tag
		}
		opts.Topic = topicFor(tag)
	}
	callCtx, cancel := context.WithTimeout(ctx, n.SendTimeout)
	defer cancel()
	resp, err := webpush.SendNotificationWithContext(callCtx, msg, &webpush.Subscription{
		Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, opts)
	if err != nil {
		return n.fail(ctx, sub, &PushError{Msg: "push request failed: " + err.Error()})
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return n.store.RecordPushResult(ctx, sub, nil)
	}
	perr := &PushError{Status: resp.StatusCode,
		Msg: fmt.Sprintf("push service returned %d: %s", resp.StatusCode, bytes.TrimSpace(body))}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		if err := n.store.DeleteExpiredPushSubscription(ctx, sub); err != nil {
			return err
		}
		n.log.Info("push subscription expired; deleted", "subscription", sub.ID, "status", resp.StatusCode)
		return perr
	}
	return n.fail(ctx, sub, perr)
}

func (n *Notifier) fail(ctx context.Context, sub db.PushSubscription, perr *PushError) error {
	msg := perr.Msg
	if err := n.store.RecordPushResult(ctx, sub, &msg); err != nil {
		n.log.Warn("record push error", "subscription", sub.ID, "err", err)
	}
	return perr
}
