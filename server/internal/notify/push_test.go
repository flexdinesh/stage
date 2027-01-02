package notify

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// pushRig is a notifier on a fake clock, pushing to two devices of the
// personal owner, a laptop and a phone, on a fake push service.
type pushRig struct {
	*testing.T
	n     *Notifier
	store *db.Store
	srv   *pushServer
	clock time.Time
	task  db.Task
	sent  int // requests already checked
}

func newPushRig(t *testing.T) *pushRig {
	t.Helper()
	r := &pushRig{T: t, store: db.NewStore(testDB.Reset(t)), srv: newPushServer(t),
		clock: time.Now().UTC().Truncate(time.Second)}
	r.restart()
	r.task = seedTask(t, r.store, db.StateNeedsInput)
	subscribe(t, r.store, r.laptop())
	subscribe(t, r.store, r.phone())
	return r
}

func (r *pushRig) laptop() string { return r.srv.URL + "/laptop" }
func (r *pushRig) phone() string  { return r.srv.URL + "/phone" }

// restart replaces the process: a new notifier, with presence empty, over the
// same database.
func (r *pushRig) restart() {
	r.n = New(r.store, subject, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.n.HTTPClient = r.srv.Client()
	now := func() time.Time { return r.clock }
	r.n.now, r.n.Presence.now, r.n.started = now, now, r.clock
}

func (r *pushRig) run(after time.Duration) {
	r.Helper()
	r.clock = r.clock.Add(after)
	runDue(r.T, r.n)
}

// needsInput and finished record a loud and a quiet event.
func (r *pushRig) needsInput() {
	r.Helper()
	record(r.T, r.n, workevent.Notice{Task: &workevent.TaskChange{TaskID: r.task.ID, To: db.StateNeedsInput}})
}

func (r *pushRig) finished() {
	r.Helper()
	record(r.T, r.n, workevent.Notice{Session: &workevent.SessionChange{
		Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "ext-1"}, ProjectID: "proj-1", Title: "External", To: db.StateDone}})
}

func (r *pushRig) laptopActive(active bool) {
	r.n.Presence.Report(db.DefaultUser, "laptop-tab", r.laptop(), active)
}

// want checks the devices requests went to since the last check.
func (r *pushRig) want(when string, laptop, phone int) {
	r.Helper()
	got := map[string]int{}
	reqs := r.srv.requests()
	for _, q := range reqs[r.sent:] {
		got[q.path]++
	}
	r.sent = len(reqs)
	if got["/laptop"] != laptop || got["/phone"] != phone {
		r.Fatalf("%s: pushes %v, want laptop %d, phone %d", when, got, laptop, phone)
	}
}

func (r *pushRig) header(i int, name string) string { return r.srv.requests()[i].header.Get(name) }

// A server that dies right after the commit pushes once it is back, when
// presence is known again, and only once.
func TestPushSurvivesRestart(t *testing.T) {
	r := newPushRig(t)
	r.needsInput()
	r.want("before the restart", 0, 0)
	r.clock = r.clock.Add(time.Minute)
	r.restart()
	r.run(0)
	r.want("presence unknown", 0, 0)
	r.run(presenceSettles)
	r.want("after the restart", 1, 1)
	r.run(time.Hour)
	r.want("later", 0, 0)
}

// A worker that dies while sending leaves a leased job: it runs again once
// the lease ends.
func TestPushRunsAgainAfterCrashedWorker(t *testing.T) {
	r := newPushRig(t)
	r.needsInput()
	if held := pushJobs(t, r.n); len(held) != 1 {
		t.Fatalf("claimed %d jobs, want 1", len(held))
	}
	r.run(time.Minute - time.Second)
	r.want("leased", 0, 0)
	r.run(time.Second)
	r.want("lease over", 1, 1)
}

// A failing push service is retried with growing delays until it answers;
// the device that already got the push is left alone.
func TestPushRetriesOnlyTheFailedDevice(t *testing.T) {
	r := newPushRig(t)
	r.srv.answer("/phone", http.StatusServiceUnavailable, nil)
	r.needsInput()
	r.run(0)
	r.want("first try", 1, 1)
	sub, err := r.store.GetPushSubscription(t.Context(), 0, r.phone())
	if err != nil || sub.LastError == nil || !strings.Contains(*sub.LastError, "503") {
		t.Fatalf("last error %+v %v", sub, err)
	}
	r.run(7 * time.Second)
	r.want("backing off", 0, 0)
	r.run(6 * time.Second) // 10s, give or take a quarter
	r.want("second try", 0, 1)
	r.run(14 * time.Second)
	r.want("backing off longer", 0, 0)
	r.srv.answer("/phone", http.StatusCreated, nil)
	r.run(12 * time.Second) // 20s, give or take a quarter
	r.want("third try", 0, 1)
	if sub, err = r.store.GetPushSubscription(t.Context(), 0, r.phone()); err != nil || sub.LastError != nil || sub.LastSuccessAt == nil {
		t.Fatalf("after recovery %+v %v", sub, err)
	}
	// A retry carries the same topic and the full TTL.
	if first, last := r.header(1, "Topic"), r.header(3, "Topic"); first == "" || first != last {
		t.Fatalf("topics %q and %q", first, last)
	}
	if ttl := r.header(3, "TTL"); ttl != "86400" {
		t.Fatalf("TTL %s, want 24 hours", ttl)
	}
	r.run(time.Hour)
	r.want("delivered", 0, 0)
}

// Retry-After is respected; other 4xx answers are final.
func TestPushErrorClasses(t *testing.T) {
	r := newPushRig(t)
	r.srv.answer("/phone", http.StatusTooManyRequests, http.Header{"Retry-After": {"300"}})
	r.srv.answer("/laptop", http.StatusBadRequest, nil)
	r.needsInput()
	r.run(0)
	r.want("first try", 1, 1)
	r.run(299 * time.Second)
	r.want("before Retry-After", 0, 0)
	r.srv.answer("/phone", http.StatusGone, nil)
	r.run(time.Second)
	r.want("after Retry-After", 0, 1)
	if _, err := r.store.GetPushSubscription(t.Context(), 0, r.phone()); err == nil {
		t.Fatal("410 kept the subscription")
	}
	r.run(time.Hour)
	r.want("both final", 0, 0)
}

// An event's push ends with its age: retries stop, a job found after an
// outage is dropped, and an event reported late is never pushed.
func TestPushExpires(t *testing.T) {
	r := newPushRig(t)
	r.srv.answer("/phone", http.StatusServiceUnavailable, nil)
	r.needsInput()
	r.run(0)
	r.want("first try", 1, 1)
	r.srv.answer("/phone", http.StatusCreated, nil)
	r.clock = r.clock.Add(time.Hour)
	r.restart()
	r.run(presenceSettles)
	r.want("back after an hour", 0, 0)

	r.finished()
	r.run(MaxAge(db.EventDone))
	r.want("quiet event after its age", 0, 0)

	record(t, r.n, workevent.Notice{At: r.clock.Add(-2 * time.Hour),
		Task: &workevent.TaskChange{TaskID: r.task.ID, To: db.StateNeedsInput}})
	r.run(0)
	r.want("event reported two hours late", 0, 0)
	if rows := recorded(t, r.store, 0); len(rows) != 3 {
		t.Fatalf("inbox entries %d, want all 3", len(rows))
	}
}

// Nothing is sent that the user has seen or that no longer holds.
func TestPushSkipsStaleEntries(t *testing.T) {
	for name, change := range map[string]func(r *pushRig){
		"read": func(r *pushRig) {
			latest, _, err := r.store.NotificationReadState(r.Context())
			if err == nil {
				err = r.store.MarkNotificationsRead(r.Context(), latest)
			}
			if err != nil {
				r.Fatal(err)
			}
		},
		"answered": func(r *pushRig) {
			if _, err := r.store.TransitionTask(r.Context(), db.Transition{TaskID: r.task.ID, To: db.StateRunning}); err != nil {
				r.Fatal(err)
			}
		},
		"unsubscribed": func(r *pushRig) {
			for _, endpoint := range []string{r.laptop(), r.phone()} {
				if err := r.store.DeletePushSubscription(r.Context(), 0, endpoint); err != nil {
					r.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			// While held, and while waiting for a retry.
			r := newPushRig(t)
			r.laptopActive(true)
			r.needsInput()
			r.run(0)
			change(r)
			r.run(r.n.Hold)
			r.want("after the hold", 0, 0)

			r = newPushRig(t)
			r.srv.setStatus(http.StatusServiceUnavailable)
			r.needsInput()
			r.run(0)
			r.want("first try", 1, 1)
			change(r)
			r.run(time.Minute)
			r.want("retry", 0, 0)
		})
	}
	// Two events of one task alert once, for the newer.
	r := newPushRig(t)
	r.needsInput()
	r.needsInput()
	r.run(0)
	r.want("superseded", 1, 1)
	// A later agent message alerts beside them, under its own tag and topic.
	r.needsInput()
	record(r.T, r.n, workevent.Notice{Message: &workevent.AgentMessage{TaskID: r.task.ID, Text: "Tests pass.", RequestID: "n-1"}})
	r.run(0)
	r.want("needs input and a message", 2, 2)
	topics := map[string]bool{}
	for i := range 4 {
		topics[r.header(len(r.srv.requests())-1-i, "Topic")] = true
	}
	tags, err := r.store.UnreadNotificationTags(r.Context())
	if want := []string{fmt.Sprintf("task-%d", r.task.ID), fmt.Sprintf("task-%d-message", r.task.ID)}; err != nil || !slices.Equal(tags, want) || len(topics) != 2 {
		t.Fatalf("tags %v, want %v; %d topics, want 2; %v", tags, want, len(topics), err)
	}
}

// A client active: a quiet event is not pushed; a loud one waits for the
// hold, then goes to the devices not active then.
func TestPresenceHoldsAndSkips(t *testing.T) {
	r := newPushRig(t)
	r.laptopActive(true)
	r.finished()
	r.run(0)
	r.needsInput()
	r.run(0)
	r.run(r.n.Hold - time.Second)
	r.want("during the hold", 0, 0)
	r.laptopActive(true)
	r.run(time.Second)
	r.want("after the hold", 0, 1)

	// A client that left meanwhile gets it too.
	r.needsInput()
	r.run(0)
	r.want("held again", 0, 0)
	r.laptopActive(false)
	r.run(r.n.Hold)
	r.want("the laptop left", 1, 1)

	r.finished()
	r.run(0)
	r.want("nobody active", 1, 1)
}

// A restart during a hold keeps the push, and does not take the empty
// presence for nobody being there.
func TestPresenceHoldSurvivesRestart(t *testing.T) {
	r := newPushRig(t)
	r.laptopActive(true)
	r.needsInput()
	r.run(0)
	r.clock = r.clock.Add(r.n.Hold)
	r.restart()
	r.run(0)
	r.want("right after the restart", 0, 0)
	r.laptopActive(true)
	r.run(presenceSettles)
	r.want("presence known again", 0, 1)
}

// A stop during a send keeps the job; the next start sends it.
func TestPushStoppedMidSend(t *testing.T) {
	r := newPushRig(t)
	if err := r.store.DeletePushSubscription(t.Context(), 0, r.laptop()); err != nil {
		t.Fatal(err)
	}
	sending := make(chan struct{})
	r.n.HTTPClient = doFunc(func(q *http.Request) (*http.Response, error) {
		close(sending)
		<-q.Context().Done()
		return nil, q.Context().Err()
	})
	r.needsInput()
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		runnerFor(r.n).Run(ctx)
	}()
	<-sending
	stop()
	<-stopped
	if sub, err := r.store.GetPushSubscription(t.Context(), 0, r.phone()); err != nil || sub.LastError != nil {
		t.Fatalf("a stop was recorded as a push failure: %+v %v", sub, err)
	}
	r.restart()
	r.run(presenceSettles)
	r.want("after the restart", 0, 1)
}

// One push service that hangs does not delay another's pushes.
func TestSlowPushServiceDelaysOnlyItself(t *testing.T) {
	r := newPushRig(t)
	const slow = 30 // more than there are workers
	for i := range slow {
		subscribe(t, r.store, "https://slow.example/"+strings.Repeat("x", i+1))
	}
	fast := make(chan string, 2)
	ctx, stop := context.WithCancel(t.Context())
	r.n.HTTPClient = doFunc(func(q *http.Request) (*http.Response, error) {
		if q.URL.Host != "slow.example" {
			fast <- q.URL.Path
			return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
		}
		<-q.Context().Done()
		return nil, q.Context().Err()
	})
	// Subscribed last, the working service's jobs queue behind the slow one's.
	for _, endpoint := range []string{r.laptop(), r.phone()} {
		if err := r.store.DeletePushSubscription(ctx, 0, endpoint); err != nil {
			t.Fatal(err)
		}
		subscribe(t, r.store, endpoint)
	}
	r.needsInput()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		runnerFor(r.n).Run(ctx)
	}()
	for range 2 {
		select {
		case <-fast:
		case <-time.After(r.n.SendTimeout / 2):
			t.Error("the working push service waited for the slow one")
		}
	}
	stop()
	<-stopped
}

// Job arguments are ids: no titles, endpoints or keys, also in the error.
func TestPushJobsHoldNoContent(t *testing.T) {
	r := newPushRig(t)
	r.srv.setStatus(http.StatusServiceUnavailable)
	r.needsInput()
	r.run(0)
	r.clock = r.clock.Add(time.Minute)
	retries := pushJobs(t, r.n)
	if len(retries) != 2 {
		t.Fatalf("waiting retries %d, want 2", len(retries))
	}
	for _, j := range retries {
		if j.LastError == nil {
			t.Fatalf("no error on %+v", j)
		}
		for _, private := range []string{"Say OK", "stage", r.srv.URL, "127.0.0.1", "nope"} {
			if text := string(j.Args) + *j.LastError; strings.Contains(text, private) {
				t.Errorf("job %s holds %q", text, private)
			}
		}
	}
}

type doFunc func(*http.Request) (*http.Response, error)

func (f doFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }
