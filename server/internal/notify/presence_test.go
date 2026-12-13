package notify

import (
	"context"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

func TestPresenceTTL(t *testing.T) {
	p := NewPresence()
	now := time.Unix(1000, 0)
	p.now = func() time.Time { return now }
	if active, _ := p.Active(db.DefaultUser); active {
		t.Fatal("active with no reports")
	}
	p.Report(db.DefaultUser, "tab-1", "https://push/a", true)
	p.Report(db.DefaultUser, "desktop", "", true)
	active, here := p.Active(db.DefaultUser)
	if !active || !here["https://push/a"] || len(here) != 1 {
		t.Fatalf("active %v endpoints %v", active, here)
	}
	if active, _ := p.Active(db.DefaultUser + 1); active {
		t.Fatal("another account counts as active")
	}
	p.Report(db.DefaultUser, "tab-1", "", false)
	if active, here := p.Active(db.DefaultUser); !active || len(here) != 0 {
		t.Fatalf("after tab-1 left: %v %v", active, here)
	}
	now = now.Add(PresenceTTL + time.Second)
	if active, _ := p.Active(db.DefaultUser); active {
		t.Fatal("stale heartbeat still active")
	}
}

// presenceNotifier is a notifier pushing to two subscriptions of the
// personal owner: a laptop and a phone.
func presenceNotifier(t *testing.T) (*Notifier, *db.Store, *pushServer, string, string) {
	t.Helper()
	n, store := newNotifier(t)
	srv := newPushServer(t)
	n.HTTPClient = srv.Client()
	n.Hold = 50 * time.Millisecond
	laptop, phone := srv.URL+"/push/laptop", srv.URL+"/push/phone"
	subscribe(t, store, laptop)
	subscribe(t, store, phone)
	return n, store, srv, laptop, phone
}

func paths(reqs []pushReq) map[string]int {
	got := map[string]int{}
	for _, r := range reqs {
		got[r.path]++
	}
	return got
}

// No client active: every subscription at once (today's behavior).
func TestPresenceIdlePushesAtOnce(t *testing.T) {
	n, store, srv, _, _ := presenceNotifier(t)
	task := seedTask(t, store, db.StateNeedsInput)
	n.handle(context.Background(), event{ready: &task.ID})
	if got := paths(srv.requests()); got["/push/laptop"] != 1 || got["/push/phone"] != 1 {
		t.Fatalf("pushes %v", got)
	}
}

// A client active: quiet events are not pushed; loud ones wait, then go to
// the subscriptions not active then.
func TestPresenceHoldsAndSkips(t *testing.T) {
	n, store, srv, laptop, _ := presenceNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateNeedsInput)
	n.Presence.Report(db.DefaultUser, "laptop-tab", laptop, true)

	n.handle(ctx, event{ready: &task.ID})
	n.held.Wait()
	if got := srv.requests(); len(got) != 0 {
		t.Fatalf("quiet event pushed while active: %v", paths(got))
	}

	n.handle(ctx, event{task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	if got := srv.requests(); len(got) != 0 {
		t.Fatalf("loud event pushed before the hold: %v", paths(got))
	}
	n.held.Wait()
	if got := paths(srv.requests()); got["/push/phone"] != 1 || got["/push/laptop"] != 0 {
		t.Fatalf("after hold: %v, want the phone only", got)
	}
}

// A held push read meanwhile (on any device) is dropped.
func TestPresenceHeldReadIsDropped(t *testing.T) {
	n, store, srv, laptop, _ := presenceNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateNeedsInput)
	n.Presence.Report(db.DefaultUser, "laptop-tab", laptop, true)
	n.Hold = 300 * time.Millisecond
	n.handle(ctx, event{task: &workevent.TaskChange{TaskID: task.ID, To: db.StateFailed}})
	latest, _, err := store.NotificationReadState(ctx)
	if err != nil || latest == 0 {
		t.Fatalf("latest %d %v", latest, err)
	}
	if err := store.MarkNotificationsRead(ctx, latest); err != nil {
		t.Fatal(err)
	}
	n.held.Wait()
	if got := srv.requests(); len(got) != 0 {
		t.Fatalf("read event still pushed: %v", paths(got))
	}
}

// The active client leaving before the hold ends gets the push too.
func TestPresenceHeldReachesClientThatLeft(t *testing.T) {
	n, store, srv, laptop, _ := presenceNotifier(t)
	ctx := context.Background()
	task := seedTask(t, store, db.StateNeedsInput)
	n.Presence.Report(db.DefaultUser, "laptop-tab", laptop, true)
	n.handle(ctx, event{task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	n.Presence.Report(db.DefaultUser, "laptop-tab", laptop, false)
	n.held.Wait()
	if got := paths(srv.requests()); got["/push/phone"] != 1 || got["/push/laptop"] != 1 {
		t.Fatalf("after hold: %v, want both", got)
	}
}

// A held push stops with the notifier.
func TestPresenceHoldStopsWithContext(t *testing.T) {
	n, store, srv, laptop, _ := presenceNotifier(t)
	ctx, cancel := context.WithCancel(context.Background())
	task := seedTask(t, store, db.StateNeedsInput)
	n.Presence.Report(db.DefaultUser, "laptop-tab", laptop, true)
	n.Hold = time.Hour
	n.handle(ctx, event{task: &workevent.TaskChange{TaskID: task.ID, To: db.StateNeedsInput}})
	cancel()
	n.held.Wait()
	if got := srv.requests(); len(got) != 0 {
		t.Fatalf("pushed after stop: %v", paths(got))
	}
}
