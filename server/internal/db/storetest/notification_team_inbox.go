package storetest

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("NotificationTeamInbox", caseNotificationTeamInbox)
	register("NotificationTeamUpgrade", caseNotificationTeamUpgrade)
}

// Teams v1 inbox isolation (#903, docs/storage.md "Notification
// receipts"): a team-scoped entry takes its subject's team, visibility and
// owner (private to a session-private recipient, #900) and receipts go to
// the team's active members who see it. A viewer (team, account) reads and
// changes only the entries of its team it sees; Bob, in Red and Blue,
// never mixes them. Unrestricted reads are unchanged.
func caseNotificationTeamInbox(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	ctx := context.Background()
	placeProject(t, w.e, w.blueProject, w.blue)
	redTask := w.task(t, as(w.red, w.alice), "red team", db.VisibilityTeam)
	privTask := w.task(t, as(w.red, w.alice), "alice private", db.VisibilityPrivate)
	blueTask, err := s.CreateTask(as(w.blue, w.bob), db.NewTask{ProjectID: w.blueProject, Title: "blue team", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetNotifyEvents(db.WithUser(ctx, w.carol), []db.NotificationEvent{db.EventFailed, db.EventNeedsInput}); err != nil {
		t.Fatal(err)
	}
	insert := func(ev db.NotificationEvent, task db.Task, recipient *int64) int64 {
		t.Helper()
		id, err := s.InsertNotification(ctx, db.NewNotification{Event: ev, TaskID: &task.ID, Title: task.Title, URL: "/tasks/" + itoa(task.ID),
			Recipient: recipient, TeamScoped: true})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Interleaved Red and Blue events.
	redFailed := insert(db.EventFailed, redTask, nil)
	blueFailed := insert(db.EventFailed, blueTask, nil)
	private := insert(db.EventCompleted, privTask, nil)
	live := insert(db.EventNeedsInput, redTask, &w.bob)
	muted := insert(db.EventReady, redTask, nil)
	blueReady := insert(db.EventReady, blueTask, nil)
	// A session-private event on someone else's private work reaches nobody.
	stray := insert(db.EventNeedsInput, privTask, &w.bob)

	ids := func(rows []db.Notification) []int64 {
		out := []int64{}
		for _, n := range rows {
			out = append(out, n.ID)
		}
		return out
	}
	check := func(label string, ctx context.Context, want []int64, unread int, tags []string) {
		t.Helper()
		list, err := s.ListNotifications(ctx, 20, nil)
		if err != nil || !slices.Equal(ids(list), newestFirst(want)) {
			t.Fatalf("%s list %v, %v; want %v", label, ids(list), err, newestFirst(want))
		}
		after, err := s.NotificationsAfter(ctx, 0, 20, false)
		if err != nil || !slices.Equal(ids(after), want) {
			t.Fatalf("%s replay %v, %v; want %v", label, ids(after), err, want)
		}
		latest, n, err := s.NotificationReadState(ctx)
		wantLatest := int64(0)
		if len(want) > 0 {
			wantLatest = want[len(want)-1]
		}
		if err != nil || latest != wantLatest || n != unread {
			t.Fatalf("%s read state %d, %d, %v; want %d, %d", label, latest, n, err, wantLatest, unread)
		}
		if c, err := s.UnreadNotificationCount(ctx); err != nil || c != unread {
			t.Fatalf("%s unread %d, %v; want %d", label, c, err, unread)
		}
		if got, err := s.UnreadNotificationTags(ctx); err != nil || !slices.Equal(got, tags) {
			t.Fatalf("%s tags %v, %v; want %v", label, got, err, tags)
		}
		groups, err := s.ListNotificationGroups(ctx, 20, nil, wantLatest, false)
		if err != nil {
			t.Fatal(err)
		}
		events := 0
		for _, g := range groups {
			events += g.EventCount
		}
		if events != len(want) {
			t.Fatalf("%s groups %+v cover %d events, want %d", label, groups, events, len(want))
		}
	}
	redTag, blueTag, privTag := "task-"+itoa(redTask.ID), "task-"+itoa(blueTask.ID), "task-"+itoa(privTask.ID)
	check("alice red", as(w.red, w.alice), []int64{redFailed, private, muted}, 2, sorted(redTag, privTag))
	check("bob red", as(w.red, w.bob), []int64{redFailed, live, muted}, 1, []string{redTag})
	check("bob blue", as(w.blue, w.bob), []int64{blueFailed, blueReady}, 1, []string{blueTag})
	// Carol muted ready: her copy reads as read; Tara, Red's team admin,
	// gets no private entry.
	check("carol red", as(w.red, w.carol), []int64{redFailed, muted}, 1, []string{redTag})
	check("tara red", as(w.red, w.tara), []int64{redFailed, muted}, 1, []string{redTag})
	carolRows, err := s.ListNotifications(as(w.red, w.carol), 20, nil)
	if err != nil || carolRows[0].ID != muted || carolRows[0].ReadAt == nil {
		t.Fatalf("carol muted entry %+v, %v", carolRows, err)
	}
	// Outside a team, or another account's team: no inbox at all.
	for label, ctx := range map[string]context.Context{"alice blue": as(w.blue, w.alice), "ivan red": as(w.red, w.ivan), "nora red": as(w.red, w.nora)} {
		if _, err := s.ListNotifications(ctx, 20, nil); !errors.Is(err, db.ErrNoTeamScope) {
			t.Fatalf("%s: %v, want no team scope", label, err)
		}
	}
	// Delivery needs the event's team and a visible, unread receipt.
	delivery := func(label string, ctx context.Context, id int64, want bool) {
		t.Helper()
		_, err := s.NotificationForDelivery(ctx, id)
		if want && err != nil || !want && !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s delivery of %d: %v, want %t", label, id, err, want)
		}
	}
	delivery("bob red blue event", as(w.red, w.bob), blueFailed, false)
	delivery("bob blue blue event", as(w.blue, w.bob), blueFailed, true)
	delivery("bob red live", as(w.red, w.bob), live, true)
	delivery("alice red live", as(w.red, w.alice), live, false)
	delivery("bob stray", as(w.red, w.bob), stray, false)
	push := func(team int64) db.PushSubscription {
		return db.PushSubscription{UserID: w.bob, SessionID: 7, Binding: "b", TeamID: team}
	}
	if _, err := s.NotificationForPush(ctx, push(w.blue), blueFailed); err != nil {
		t.Fatalf("blue device, blue event: %v", err)
	}
	for label, sub := range map[string]db.PushSubscription{"red device": push(w.red), "unbound device": push(0)} {
		if _, err := s.NotificationForPush(ctx, sub, blueFailed); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s, blue event: %v", label, err)
		}
	}

	// Reading in Red leaves Blue untouched, by boundary and by group.
	if err := s.MarkNotificationsRead(as(w.red, w.bob), blueReady); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkNotificationGroupsRead(as(w.red, w.bob), []string{"task:" + itoa(blueTask.ID)}); err != nil {
		t.Fatal(err)
	}
	check("bob red after read", as(w.red, w.bob), []int64{redFailed, live, muted}, 0, []string{})
	check("bob blue after red read", as(w.blue, w.bob), []int64{blueFailed, blueReady}, 1, []string{blueTag})

	// Joining later shows retained visible history as read.
	dave := insertMember(t, s, "dave@example.test")
	putMembership(t, s, w.red, dave, store.TeamMember, store.MembershipActive)
	check("dave red", as(w.red, dave), []int64{redFailed, muted}, 0, []string{})

	// Removal from Red ends Bob's Red inbox at once; Blue survives.
	putMembership(t, s, w.red, w.bob, store.TeamMember, store.MembershipRemoved)
	if _, err := s.ListNotifications(as(w.red, w.bob), 20, nil); !errors.Is(err, db.ErrNoTeamScope) {
		t.Fatalf("removed bob red: %v", err)
	}
	if _, err := s.NotificationForPush(ctx, push(w.red), live); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("removed bob red push: %v", err)
	}
	check("bob blue after removal", as(w.blue, w.bob), []int64{blueFailed, blueReady}, 1, []string{blueTag})

	// Unrestricted reads (legacy servers, background work) see every entry.
	all, err := s.ListNotifications(db.WithUser(ctx, db.DefaultUser), 20, nil)
	if err != nil || len(all) != 7 {
		t.Fatalf("unrestricted list %v, %v", ids(all), err)
	}
}

// Upgrade (#903): entries recorded before Teams keep their receipts and
// read state once reconciliation scopes them to the default team; a
// legacy entry of a session no task owns stays hidden from Teams reads.
func caseNotificationTeamUpgrade(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	ctx := context.Background()
	task := w.task(t, ctx, "legacy", db.VisibilityTeam)
	read, err := s.InsertNotification(ctx, db.NewNotification{Event: db.EventFailed, TaskID: &task.ID, Title: "legacy", URL: "/tasks/" + itoa(task.ID)})
	if err != nil {
		t.Fatal(err)
	}
	unread, err := s.InsertNotification(ctx, db.NewNotification{Event: db.EventCompleted, TaskID: &task.ID, Title: "legacy", URL: "/tasks/" + itoa(task.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertNotification(ctx, db.NewNotification{Event: db.EventNeedsInput, Title: "secret session title", URL: "/?inbox",
		Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "unowned"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkNotificationsRead(db.WithUser(ctx, w.alice), read); err != nil {
		t.Fatal(err)
	}
	// Until reconciliation scopes them, legacy rows stay out of Teams reads.
	if rows, err := s.ListNotifications(as(w.red, w.alice), 20, nil); err != nil || len(rows) != 0 {
		t.Fatalf("unscoped legacy rows %+v, %v", rows, err)
	}
	if _, err := s.ReconcileTeamScopes(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListNotifications(as(w.red, w.alice), 20, nil)
	if err != nil || len(rows) != 2 || rows[0].ID != unread || rows[0].ReadAt != nil || rows[1].ID != read || rows[1].ReadAt == nil {
		t.Fatalf("reconciled rows %+v, %v", rows, err)
	}
	if n, err := s.UnreadNotificationCount(as(w.red, w.alice)); err != nil || n != 1 {
		t.Fatalf("reconciled unread %d, %v", n, err)
	}
	if all, err := s.ListNotifications(db.WithUser(ctx, w.alice), 20, nil); err != nil || len(all) != 3 {
		t.Fatalf("unrestricted rows %d, %v", len(all), err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}

func newestFirst(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Reverse(out)
	return out
}
