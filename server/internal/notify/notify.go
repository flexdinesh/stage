// Package notify records inbox entries for task, tree, schedule and external
// session changes, and sends them as Web Push (docs/api.md "Notifications
// (Web Push)", "Notification rules").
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
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/flexdinesh/stage/server/internal/db"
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
	// TeamID is the team a redeemed shared push belongs to (#903); its
	// URL then carries the team (/t/<id>/...). Omitted elsewhere.
	TeamID int64 `json:"teamId,omitempty"`
	// ProjectID is the one project the event is about; devices with a place
	// for content art fetch its icon (GET /api/projects/{id}/icon.png).
	// Omitted for several or none.
	ProjectID int64 `json:"projectId,omitempty"`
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
	case db.EventFailed, db.EventScheduleSkipped, db.EventUpdateBlocked, db.EventAgentMessage:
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
	// Msg reaches API callers and the stored last error, so it says nothing
	// of what the endpoint answered but the status.
	Msg string
	// RetryAfter is how long the push service asked to wait (0: unsaid).
	RetryAfter time.Duration
}

func (e *PushError) Error() string { return e.Msg }

// gone: the subscription no longer exists.
func (e *PushError) gone() bool {
	return e.Status == http.StatusNotFound || e.Status == http.StatusGone
}

// temporary: the same push may succeed later.
func (e *PushError) temporary() bool {
	return e.Status == 0 || e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// retryAfter reads a Retry-After header: seconds or an HTTP date.
func retryAfter(v string, now time.Time) time.Duration {
	if s, err := strconv.Atoi(v); err == nil {
		return time.Duration(min(max(s, 0), 86400)) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}

// urgencyFor: high for needs input, normal otherwise.
func urgencyFor(ev db.NotificationEvent) webpush.Urgency {
	if ev == db.EventNeedsInput {
		return webpush.UrgencyHigh
	}
	return webpush.UrgencyNormal
}

// Notifier saves inbox entries in the transactions of the changes they
// notify (Record), with the job that pushes each to its devices (push.go).
type Notifier struct {
	store   *db.Store
	log     *slog.Logger
	subject string // VAPID subject (STAGE_PUBLIC_URL, else FallbackSubject)
	// started is when this process began, to the microsecond like the job
	// times it is compared with. Presence was empty then.
	started time.Time
	now     func() time.Time
	hosts   hostSlots

	// HTTPClient sends push requests: newHTTPClient's, to public endpoints
	// only (tests inject).
	HTTPClient webpush.HTTPClient
	// SendTimeout bounds one push request.
	SendTimeout time.Duration
	// Kick wakes the job runner after an entry commits (nil: its poll finds
	// the job).
	Kick func()
	// Inbox is signalled after each recorded notification (nil = none).
	Inbox *Hub
	// SharedAccess records workspace events even when every recipient
	// mutes them, scopes entries to their team (#903), and sends a
	// notification derived from a run's live session only to the run's
	// verified initiator (#900).
	SharedAccess bool
	// ReviewID supplies the public marker for suppressing superseded alerts.
	ReviewID func(int64, int) string
	// CommandID is ReviewID for elevated commands.
	CommandID func(int64, int) string
	// Presence holds or skips pushes while a client of the account is in
	// active use (nil = always push at once).
	Presence *Presence
	// Hold is how long a loud or normal push waits while a client is active.
	Hold time.Duration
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
		started: time.Now().Truncate(time.Microsecond), now: time.Now,
		HTTPClient:  newHTTPClient(http.ProxyFromEnvironment),
		SendTimeout: 20 * time.Second,
		Presence:    NewPresence(),
		Hold:        DefaultHold,
	}
}

// Record is the workevent.Recorder of every producer: it saves the inbox
// entries of notices, with their scopes and unread receipts, through tx, the
// unit of work that makes the changes, each with its push job. It only reads
// and writes tx, so the engine may rerun it. The returned callback (nil: no
// entry) signals the inbox and wakes the job runner after commit.
func (n *Notifier) Record(ctx context.Context, tx *db.Store, notices ...workevent.Notice) (func(), error) {
	notices = slices.DeleteFunc(slices.Clone(notices), func(e workevent.Notice) bool { return !notifiable(e) })
	if len(notices) == 0 {
		return nil, nil
	}
	ctx = db.ServerWork(ctx) // whoever's request made the change
	enabled := db.NotificationEvents
	if !n.SharedAccess {
		prefs, err := tx.GetPreferences(db.WithUser(ctx, db.DefaultUser))
		if err != nil {
			return nil, err
		}
		enabled = prefs.NotifyEvents
	}
	// Build every entry before inserting any: building can lock a tree, and
	// an insert holds the entry ID order until commit.
	type entry struct {
		rec  db.NewNotification
		live *db.LiveRecipient // rec's one recipient when session-private (#900)
	}
	var entries []entry
	for _, e := range notices {
		recs, err := notificationRecords(ctx, tx, e)
		if err != nil {
			return nil, err
		}
		for _, rec := range recs {
			if !slices.Contains(enabled, rec.Event) {
				continue
			}
			live, ok, err := n.private(ctx, tx, e, &rec)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			if !e.At.IsZero() {
				rec.ObservedAt = &e.At
			}
			entries = append(entries, entry{rec, live})
		}
	}
	if len(entries) == 0 {
		return nil, nil
	}
	for _, e := range entries {
		id, err := tx.InsertNotification(ctx, e.rec)
		if err != nil {
			return nil, err
		}
		if err := n.enqueuePush(ctx, tx, id, e.rec, e.live); err != nil {
			return nil, err
		}
	}
	return func() {
		n.Inbox.Signal()
		if n.Kick != nil {
			n.Kick()
		}
	}, nil
}

// notifiable: a completion or readiness always notifies; a transition or
// fire only with some outcomes.
func notifiable(e workevent.Notice) bool {
	switch {
	case e.Task != nil:
		return workevent.TaskNotifiable(e.Task.To)
	case e.Session != nil:
		return workevent.SessionNotifiable(e.Session.To)
	case e.Schedule != nil:
		return scheduleEvent(*e.Schedule) != ""
	}
	return e.Review != nil || e.Ready != 0 || e.Completed != 0 || e.Update != nil || e.Message != nil
}

// scheduleEvent is a cron fire's event ("": none): ready is on the spawned
// task, work for an agent to pick up (ADR 0024).
func scheduleEvent(r workevent.ScheduleRun) db.NotificationEvent {
	switch r.Outcome {
	case db.RunReady:
		if r.TaskID != nil {
			return db.EventReady
		}
	case db.RunStarted:
		return db.EventScheduleStarted
	case db.RunSkipped, db.RunMissed:
		return db.EventScheduleSkipped
	}
	return ""
}

// private decides rec's delivery on a shared installation
// (#900): a notification derived from a run's live session (a task's
// needs_input, failed or follow-up; an untracked session's change) gets
// one recipient, the owning attempt's verified initiator while that
// account may read the session live, and is dropped (ok false) without
// one. Other events and personal mode: unchanged (nil, true).
func (n *Notifier) private(ctx context.Context, tx *db.Store, e workevent.Notice, rec *db.NewNotification) (*db.LiveRecipient, bool, error) {
	rec.TeamScoped = n.SharedAccess
	if !n.SharedAccess || e.Task == nil && e.Session == nil && e.Review == nil {
		return nil, true, nil
	}
	var id int64
	var attempt int
	if e.Review != nil {
		id, attempt = e.Review.TaskID, e.Review.Attempt
	} else if e.Task != nil && rec.Session == nil {
		t, err := tx.GetTask(ctx, e.Task.TaskID)
		if err != nil {
			return nil, false, fmt.Errorf("task %d: %w", e.Task.TaskID, err)
		}
		id, attempt = t.ID, t.LaunchAttempt
	}
	live, restricted, err := tx.LiveNotificationRecipient(ctx, id, attempt, rec.Session)
	if e.Review != nil && !restricted {
		return nil, false, err
	}
	if err != nil || !restricted {
		return nil, err == nil, err
	}
	if live == nil {
		return nil, false, nil
	}
	rec.Recipient = &live.AccountID
	return live, true, nil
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
	db.EventUpdateBlocked:   "Update needs you",
	db.EventAgentMessage:    "Agent message",
}

// PayloadFor is the notification shown for a stored inbox row (Web Push and
// GET /api/notifications/stream): task rows with a session open the task,
// tree, schedule and machine rows their page, session rows the inbox. The title is
// the row's subject (task, tree, schedule or session title); the body is the
// event label, then the project, then "on <machine>" when machine is set
// (MachineNames). A row without a title takes the label as its title. An agent
// message's body is its text alone.
func PayloadFor(n db.Notification, badge int, machine string) Payload {
	key := db.NotificationKey(n)
	kind, id, _ := strings.Cut(key, ":")
	label := titles[n.Event]
	if kind == "task" && n.Event == db.EventDone {
		label = "Run finished"
	}
	p := Payload{Title: n.Title, URL: n.URL, Tag: db.AlertTag(n), Badge: badge, Tier: TierFor(n.Event)}
	if !n.CreatedAt.IsZero() {
		p.Timestamp = n.CreatedAt.UnixMilli()
	}
	if IsReview(n) {
		p.Title, p.Body = reviewTitle, "Needs input · Review in Stage"
		if isCommand(n) {
			p.Title = commandTitle
		}
		return p
	}
	if n.ProjectID != nil {
		p.ProjectID = *n.ProjectID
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
	if n.Text != nil {
		p.Body = *n.Text
	}
	switch kind {
	case "task":
		if n.Event == db.EventNeedsInput || n.ExternalSessionID != nil {
			p.URL = taskURL(id, n.Event)
		}
	case "tree":
		p.URL = "/trees/" + id
	case "schedule":
		p.URL = "/schedules/" + id
	case "machine":
		p.URL = "/machines/" + id + "/settings"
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
		machine, err := store.ConnectionMachine(connectionID)
		if err != nil || machine == db.LocalMachine {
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

// payloadOf is PayloadFor with the machine of n's connection.
func (n *Notifier) payloadOf(ctx context.Context, row db.Notification, badge int) Payload {
	return PayloadFor(row, badge, MachineNames(ctx, n.store)(row.ConnectionID))
}

// notificationRecords builds e's inbox records: one, or two when a
// completion finished its tree.
func notificationRecords(ctx context.Context, tx *db.Store, e workevent.Notice) ([]db.NewNotification, error) {
	switch {
	case e.Task != nil:
		t, err := tx.GetTask(ctx, e.Task.TaskID)
		if err != nil {
			return nil, fmt.Errorf("task %d: %w", e.Task.TaskID, err)
		}
		// Retain task identity across restarts and ON DELETE SET NULL. Push
		// navigation can open the current session without changing this key.
		return []db.NewNotification{taskRecord(db.NotificationEvent(e.Task.To), t, t.Session)}, nil
	case e.Review != nil:
		r := e.Review
		t, err := tx.GetTask(ctx, r.TaskID)
		if err != nil {
			return nil, err
		}
		if t.LaunchAttempt != r.Attempt || t.Session == nil {
			return nil, nil
		}
		if r.Command {
			// Its agent may have ended the turn to wait for it.
			return []db.NewNotification{{Event: db.EventNeedsInput, TaskID: &t.ID, Title: commandTitle, URL: commandURL(t.ID, r.ID)}}, nil
		}
		if t.State != db.StateRunning && t.State != db.StateNeedsInput {
			return nil, nil
		}
		return []db.NewNotification{{Event: db.EventNeedsInput, TaskID: &t.ID, Title: reviewTitle, URL: reviewURL(t.ID, r.ID)}}, nil
	case e.Message != nil:
		t, err := tx.GetTask(ctx, e.Message.TaskID)
		if err != nil {
			return nil, fmt.Errorf("task %d: %w", e.Message.TaskID, err)
		}
		rec := taskRecord(db.EventAgentMessage, t, t.Session)
		rec.Text, rec.RequestID = &e.Message.Text, &e.Message.RequestID
		return []db.NewNotification{rec}, nil
	case e.Ready != 0:
		return readyRecords(ctx, tx, e.Ready)
	case e.Completed != 0:
		return completionRecords(ctx, tx, e.Completed)
	case e.Schedule != nil:
		ev := scheduleEvent(*e.Schedule)
		if ev == db.EventReady {
			return readyRecords(ctx, tx, *e.Schedule.TaskID)
		}
		sc, err := tx.GetSchedule(ctx, e.Schedule.ScheduleID)
		if err != nil {
			return nil, fmt.Errorf("schedule %d: %w", e.Schedule.ScheduleID, err)
		}
		project := sc.ProjectTitle
		return []db.NewNotification{{Event: ev, ScheduleID: &sc.ID, Title: sc.Title, ProjectTitle: &project,
			URL: "/schedules/" + strconv.FormatInt(sc.ID, 10)}}, nil
	case e.Update != nil:
		m, err := tx.GetMachineInfo(ctx, e.Update.MachineID)
		if err != nil {
			return nil, fmt.Errorf("machine %d: %w", e.Update.MachineID, err)
		}
		label := m.Label
		if label == "" {
			label = "A machine"
		}
		return []db.NewNotification{{Event: db.EventUpdateBlocked, MachineID: &m.ID, Title: label + " can't update: " + e.Update.Summary,
			URL: "/machines/" + strconv.FormatInt(m.ID, 10) + "/settings"}}, nil
	case e.Session != nil:
		// A session no task owns: its observed title and, when its harness
		// project is bound to one Stage project, that project's title.
		c := e.Session
		project := c.ProjectID
		if c.Session != nil {
			title, ok, err := tx.BoundProjectTitle(ctx, c.Session.ConnectionID, c.ProjectID)
			if err != nil {
				return nil, fmt.Errorf("session %s: %w", c.Session.ExternalSessionID, err)
			}
			if ok {
				project = title
			}
		}
		return []db.NewNotification{{Event: db.NotificationEvent(c.To), Session: c.Session, Title: c.Title, ProjectTitle: &project, URL: "/?inbox"}}, nil
	}
	return nil, errors.New("empty notice")
}

// readyRecords: a backlog task (no session yet), so the payload opens the
// task.
func readyRecords(ctx context.Context, tx *db.Store, id int64) ([]db.NewNotification, error) {
	t, err := tx.GetTask(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("task %d: %w", id, err)
	}
	return []db.NewNotification{taskRecord(db.EventReady, t, nil)}, nil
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

// completionRecords: completed for task id, accepted in this unit of work,
// plus tree_completed when that finished its open tree (db.FinishedTree).
func completionRecords(ctx context.Context, tx *db.Store, id int64) ([]db.NewNotification, error) {
	t, err := tx.GetTask(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("task %d: %w", id, err)
	}
	if t.AcceptanceID == nil {
		return nil, nil
	}
	recs := []db.NewNotification{taskRecord(db.EventCompleted, t, t.Session)}
	tree, err := tx.FinishedTree(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("finished tree of task %d: %w", id, err)
	}
	if tree != nil {
		detail, err := tx.GetTree(ctx, tree.ID)
		if err != nil {
			return nil, fmt.Errorf("tree %d: %w", tree.ID, err)
		}
		recs = append(recs, db.NewNotification{Event: db.EventTreeCompleted, TreeID: &tree.ID, Title: tree.Title,
			ProjectTitle: treeProject(detail.Tasks), URL: "/trees/" + strconv.FormatInt(tree.ID, 10)})
	}
	return recs, nil
}

// treeProject is a tree's project as its notification names it: the title of
// its members' one project, else how many they span ("2 projects").
func treeProject(members []db.Task) *string {
	titles := map[int64]string{}
	for _, m := range members {
		titles[m.ProjectID] = m.ProjectTitle
	}
	if len(titles) == 0 {
		return nil
	}
	name := fmt.Sprintf("%d projects", len(titles))
	if len(titles) == 1 {
		name = members[0].ProjectTitle
	}
	return &name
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
	var message any = PushReference{Binding: sub.Binding}
	if sub.Binding == "" {
		badge, err := n.store.NeedsInputCount(ctx)
		if err != nil {
			return err
		}
		message = testPayload(badge)
	}
	sent := n.send(ctx, sub, message, "test", webpush.UrgencyNormal, testTTL)
	if err := n.saveResult(ctx, n.store, sub, sent); err != nil {
		if sent == nil {
			return err
		}
		n.log.Warn("record push result", "subscription", sub.ID, "err", err)
	}
	return sent
}

func testPayload(badge int) Payload {
	return Payload{Title: "stage", Body: "Test notification", URL: "/settings", Tag: "test", Badge: badge, Tier: TierNormal}
}

// ResolvePush redeems a shared push reference for the browser session that
// owns its binding. On a shared server it resolves only in the binding's
// team and scopes the payload to it (#903).
func (n *Notifier) ResolvePush(ctx context.Context, sessionID int64, ref PushReference) (Payload, error) {
	row, badge, team, err := n.store.PushDelivery(ctx, sessionID, ref.Binding, ref.EventID, n.SharedAccess)
	if err != nil {
		return Payload{}, err
	}
	if ref.EventID == 0 {
		return teamPayload(testPayload(badge), team), nil
	}
	if IsReview(row) && !n.ReviewPending(row) {
		return Payload{}, db.ErrNotFound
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

// send posts message to sub's push service, which keeps it for a device that
// is offline for up to ttl. A push that was rejected or got no answer is a
// *PushError.
func (n *Notifier) send(ctx context.Context, sub db.PushSubscription, message any, tag string, urgency webpush.Urgency, ttl time.Duration) error {
	keys, err := n.store.VAPIDKeys(ctx)
	if err != nil {
		return err
	}
	// Unescaped: a push has room for 4 KB, and an agent message of "<" alone
	// would take most of it as \u003c.
	var msg bytes.Buffer
	enc := json.NewEncoder(&msg)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(message); err != nil {
		return err
	}
	opts := &webpush.Options{
		HTTPClient: n.HTTPClient, Subscriber: n.subject, TTL: max(1, int(ttl.Round(time.Second)/time.Second)), Urgency: urgency,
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
	resp, err := webpush.SendNotificationWithContext(callCtx, msg.Bytes(), &webpush.Subscription{
		Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, opts)
	if err != nil {
		cause := err
		var uerr *url.Error
		if errors.As(err, &uerr) {
			cause = uerr.Err // without the endpoint
		}
		n.log.Info("push request failed", "subscription", sub.ID, "err", cause)
		return &PushError{Msg: "push request failed"}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	n.log.Debug("push rejected", "subscription", sub.ID, "status", resp.StatusCode, "body", string(bytes.TrimSpace(body)))
	return &PushError{Status: resp.StatusCode, RetryAfter: retryAfter(resp.Header.Get("Retry-After"), n.now()),
		Msg: fmt.Sprintf("push service returned %d", resp.StatusCode)}
}

// saveResult records what send returned for sub through tx: a delivery, the
// last error, or for an expired subscription (404, 410) its removal.
func (n *Notifier) saveResult(ctx context.Context, tx *db.Store, sub db.PushSubscription, sent error) error {
	var perr *PushError
	switch {
	case sent == nil:
		return tx.RecordPushResult(ctx, sub, nil)
	case !errors.As(sent, &perr):
		return nil // nothing was sent
	case perr.gone():
		n.log.Info("push subscription expired; deleting", "subscription", sub.ID, "status", perr.Status)
		return tx.DeleteExpiredPushSubscription(ctx, sub)
	}
	return tx.RecordPushResult(ctx, sub, &perr.Msg)
}
