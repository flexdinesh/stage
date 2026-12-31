package updates_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// recovery drives one auto worker on a stable main (1.1.0) through failed
// updates with a clock and timers the test moves.
type recovery struct {
	t   *testing.T
	s   *updates.Service
	hub *sessionHub
	now time.Time

	mu     sync.Mutex
	policy string
	due    time.Time // the pending timer (zero: none)
	fire   func()
	alerts []string // "target: summary", "clear"
	build  *workerchan.Build
	runs   int
}

type sessionHub struct {
	fakeHub
	session string
}

func (h *sessionHub) Advertisement(id int64) (*workerchan.Ready, string) {
	r, _ := h.fakeHub.Advertisement(id)
	return r, h.session
}

func newRecovery(t *testing.T) *recovery {
	r := &recovery{t: t, now: time.Unix(100000, 0), policy: updates.PolicyAuto, build: stable("1.0.0")}
	r.build.Identity = "stage"
	r.hub = &sessionHub{session: "one"}
	r.publish()
	r.s = updates.New(updates.Options{
		Main: updates.Build{Version: "1.1.0"}, Hub: r.hub,
		Policy: func(context.Context, int64) (string, error) { return r.policy, nil },
		Now:    func() time.Time { return r.now },
		After: func(d time.Duration, fn func()) func() {
			r.due, r.fire = r.now.Add(d), fn
			return func() { r.due, r.fire = time.Time{}, nil }
		},
		Alert: func(_ context.Context, _ int64, target string, why *workerchan.Blocker) error {
			if why == nil {
				r.alerts = append(r.alerts, "clear")
			} else {
				r.alerts = append(r.alerts, target+": "+why.Summary)
			}
			return nil
		},
	})
	return r
}

func (r *recovery) publish() {
	b := *r.build
	r.hub.mu.Lock()
	r.hub.ready = map[int64]*workerchan.Ready{2: {Build: &b}}
	r.hub.mu.Unlock()
}

func (r *recovery) reconcile() { r.s.Reconcile(context.Background(), 2) }

// fails reports a failed run of 1.1.0 and reconciles, as a ready does.
func (r *recovery) fails(exit int, state, message, fix string) {
	r.runs++
	r.build.LastUpdate = &workerchan.UpdateRecord{Target: "1.1.0", State: state, Exit: exit, Message: message, Fix: fix,
		StartedAt: time.Unix(int64(r.runs), 0)} // a skewed worker clock
	r.publish()
	r.reconcile()
}

// elapse moves the clock to the pending retry and runs it.
func (r *recovery) elapse() time.Duration {
	r.t.Helper()
	if r.fire == nil {
		r.t.Fatal("no retry is pending")
	}
	d := r.due.Sub(r.now)
	r.now = r.due
	fire := r.fire
	r.due, r.fire = time.Time{}, nil
	fire()
	return d
}

func (r *recovery) outlook() updates.Outlook {
	ready, _ := r.hub.Advertisement(2)
	a := r.s.Assess(context.Background(), ready.Build)
	return r.s.Outlook(2, ready.Build, a, r.policy)
}

func (r *recovery) wantSent(n int) {
	r.t.Helper()
	if got := r.hub.sentCount(); got != n {
		r.t.Fatalf("sent %d updates, want %d", got, n)
	}
}

func TestTransientFailureRetriesThenAsks(t *testing.T) {
	r := newRecovery(t)
	r.reconcile()
	r.wantSent(1)
	want := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour}
	for i, delay := range want {
		r.fails(install.CodeNetwork, workerchan.UpdateFailed, "cannot reach GitHub", "")
		o := r.outlook()
		if o.Retry == nil || !o.Retry.At.Equal(r.now.Add(delay)) || o.Retry.Attempt != i+2 || o.Retry.Attempts != 6 || o.Problem == nil {
			t.Fatalf("failure %d: %+v", i+1, o.Retry)
		}
		// Another ready of the same failure does not hurry or repeat it.
		r.reconcile()
		r.wantSent(i + 1)
		if d := r.elapse(); d != delay {
			t.Fatalf("retry %d after %s, want %s", i+1, d, delay)
		}
		r.wantSent(i + 2)
		// The old report is still up while the retry starts.
		r.now = r.now.Add(time.Minute)
		r.reconcile()
		r.wantSent(i + 2)
		if len(r.alerts) != 0 {
			t.Fatalf("asked while retrying: %v", r.alerts)
		}
	}
	r.fails(install.CodeNetwork, workerchan.UpdateFailed, "cannot reach GitHub", "log in with `gh auth login`")
	o := r.outlook()
	if o.Retry != nil || o.Problem == nil || o.Problem.Command != "gh auth login" || o.Problem.Message != "Cannot reach GitHub." {
		t.Fatalf("exhausted: %+v %+v", o.Problem, o.Retry)
	}
	if len(r.alerts) != 1 || !strings.HasPrefix(r.alerts[0], "1.1.0: ") || r.fire != nil {
		t.Fatalf("alerts %v, pending %v", r.alerts, r.fire != nil)
	}
	// A reconnect tries again, but not right after the failure.
	r.hub.session = "two"
	r.reconcile()
	r.wantSent(6)
	r.now = r.now.Add(time.Hour)
	r.reconcile()
	r.wantSent(7)
	r.now = r.now.Add(2 * time.Hour)
	r.reconcile()
	r.wantSent(7)
	// Up to date: a later problem is told again.
	r.build.Version = "1.1.0"
	r.publish()
	r.reconcile()
	if r.alerts[len(r.alerts)-1] != "clear" {
		t.Fatalf("alerts %v", r.alerts)
	}
}

func TestBlockedFailureAsksAtOnce(t *testing.T) {
	for _, c := range []struct {
		name          string
		exit          int
		state         string
		message, fix  string
		summary       string
		retryOnReconn bool
	}{
		{"disk", install.CodeFailed, workerchan.UpdateFailed, "not enough disk space at /x: 1 MiB free", "free some disk space", "not enough disk space", true},
		{"tool", install.CodeUnsupported, workerchan.UpdateFailed, "mise is required", "install mise with `curl x | sh`", "mise is missing", true},
		{"rolled back", install.CodeRolledBack, workerchan.UpdateRolledBack, "", "", "1.1.0 didn't start", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRecovery(t)
			r.reconcile()
			r.fails(c.exit, c.state, c.message, c.fix)
			o := r.outlook()
			if o.Retry != nil || o.Problem == nil || o.Problem.Summary != c.summary {
				t.Fatalf("%+v %+v", o.Problem, o.Retry)
			}
			if len(r.alerts) != 1 || r.alerts[0] != "1.1.0: "+c.summary {
				t.Fatalf("alerts %v", r.alerts)
			}
			r.wantSent(1)
			r.now = r.now.Add(2 * time.Hour)
			r.hub.session = "two"
			r.reconcile()
			if want := 1; c.retryOnReconn {
				r.wantSent(want + 1)
			} else {
				r.wantSent(want)
			}
		})
	}
}

func TestUnknownFailureRetriesOnce(t *testing.T) {
	r := newRecovery(t)
	r.reconcile()
	r.fails(install.CodeFailed, workerchan.UpdateFailed, "the update exited 1", "")
	if o := r.outlook(); o.Retry == nil || o.Retry.Attempt != 2 || o.Retry.Attempts != 2 {
		t.Fatalf("%+v", o.Retry)
	}
	r.elapse()
	r.wantSent(2)
	r.fails(install.CodeFailed, workerchan.UpdateFailed, "the update exited 1", "")
	if o := r.outlook(); o.Retry != nil || o.Problem == nil || o.Problem.Command != "stage worker update" {
		t.Fatalf("%+v %+v", o.Problem, o.Retry)
	}
	if len(r.alerts) != 1 {
		t.Fatalf("alerts %v", r.alerts)
	}
}

// An interrupted run has no exit code of its own.
func TestInterruptedUpdateRetries(t *testing.T) {
	r := newRecovery(t)
	r.reconcile()
	r.fails(0, workerchan.UpdateFailed, "the update process ended without recording a result", "")
	r.elapse()
	r.wantSent(2)
}

func TestNotifyExplainsButNeverRetries(t *testing.T) {
	r := newRecovery(t)
	r.policy = updates.PolicyNotify
	r.fails(install.CodeNetwork, workerchan.UpdateFailed, "cannot reach GitHub", "")
	if o := r.outlook(); o.Retry != nil || o.Problem == nil {
		t.Fatalf("%+v %+v", o.Problem, o.Retry)
	}
	if r.fire != nil || len(r.alerts) != 0 {
		t.Fatalf("pending %v, alerts %v", r.fire != nil, r.alerts)
	}
	r.wantSent(0)
	// Switching to auto picks the failed update up.
	r.policy = updates.PolicyAuto
	r.reconcile()
	r.elapse()
	r.wantSent(1)
	// Switching away drops the pending retry.
	r.fails(install.CodeNetwork, workerchan.UpdateFailed, "cannot reach GitHub", "")
	r.policy = updates.PolicyOff
	r.reconcile()
	if r.fire != nil {
		t.Fatal("a retry stayed pending with updates off")
	}
}

func TestWorkerBlockerAsksThenUpdatesOnceFixed(t *testing.T) {
	r := newRecovery(t)
	r.build.Block(workerchan.NewBlocker("mise is missing", "Needs mise.", "Install mise with `curl x | sh`"))
	r.publish()
	r.reconcile()
	r.wantSent(0)
	o := r.outlook()
	if o.Problem == nil || o.Problem.Command != "curl x | sh" || o.Problem.Fix != "Install mise with" {
		t.Fatalf("%+v", o.Problem)
	}
	if len(r.alerts) != 1 || r.alerts[0] != "1.1.0: mise is missing" {
		t.Fatalf("alerts %v", r.alerts)
	}
	r.build.Updatable, r.build.Reason, r.build.Blocker = true, "", nil
	r.publish()
	r.reconcile()
	r.wantSent(1)
	r.reconcile()
	r.wantSent(1)
}

// A machine that became able to update does not get a version it already
// rolled back.
func TestFixedBlockerKeepsBadVersionAway(t *testing.T) {
	r := newRecovery(t)
	r.fails(install.CodeRolledBack, workerchan.UpdateRolledBack, "", "")
	r.build.Block(workerchan.NewBlocker("not enough disk space", "Full.", "Free some disk space"))
	r.publish()
	r.reconcile()
	r.build.Updatable, r.build.Reason, r.build.Blocker = true, "", nil
	r.publish()
	r.reconcile()
	r.wantSent(0)
}

// An update the user starts while a retry waits replaces that retry.
func TestManualUpdateReplacesPendingRetry(t *testing.T) {
	r := newRecovery(t)
	r.reconcile()
	r.fails(install.CodeNetwork, workerchan.UpdateFailed, "cannot reach GitHub", "")
	if err := r.s.Send(context.Background(), 2, workerchan.UpdateRequest{To: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	r.build.LastUpdate = &workerchan.UpdateRecord{Target: "1.1.0", State: workerchan.UpdateRunning, StartedAt: time.Unix(50, 0)}
	r.publish()
	r.reconcile()
	r.wantSent(2)
	if o := r.outlook(); r.fire != nil || o.Problem != nil || o.Retry != nil {
		t.Fatalf("pending %v, outlook %+v", r.fire != nil, o)
	}
}
