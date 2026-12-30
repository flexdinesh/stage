package updates_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const (
	mainSHA  = "1111111111111111111111111111111111111111"
	oldSHA   = "2222222222222222222222222222222222222222"
	newSHA   = "3333333333333333333333333333333333333333"
	forkSHA  = "4444444444444444444444444444444444444444"
	otherSHA = "5555555555555555555555555555555555555555"
)

type fakeGitHub struct {
	mu       sync.Mutex
	compare  map[[2]string]string
	releases []string
	err      error
	calls    int
}

func (g *fakeGitHub) Compare(_ context.Context, base, head string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if g.err != nil {
		return "", g.err
	}
	st, ok := g.compare[[2]string{base, head}]
	if !ok {
		return "", errors.New("unknown commit")
	}
	return st, nil
}

func (g *fakeGitHub) StableReleases(context.Context) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	return g.releases, g.err
}

type fakeHub struct {
	mu    sync.Mutex
	ready map[int64]*workerchan.Ready
	sent  []workerchan.UpdateRequest
	err   error
}

func (h *fakeHub) Advertisement(id int64) (*workerchan.Ready, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.ready[id], "s"
}

func (h *fakeHub) CallRequiringKind(_ context.Context, _ int64, kind, required string, body any, _ time.Duration) (json.RawMessage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if kind != workerchan.KindWorkerUpdate || required != workerchan.KindWorkerUpdate {
		return nil, errors.New("wrong kind")
	}
	req, ok := body.(workerchan.UpdateRequest)
	if !ok {
		return nil, errors.New("wrong body")
	}
	if h.err != nil {
		return nil, h.err
	}
	h.sent = append(h.sent, req)
	return json.RawMessage(`{"target":"` + req.To + `"}`), nil
}

func (h *fakeHub) OnReady(func(int64)) {}

func (h *fakeHub) sentCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sent)
}

func dev(commit string) *workerchan.Build {
	return &workerchan.Build{Channel: workerchan.ChannelDev, Commit: commit, Version: "0.0.0-dev.g" + commit[:12], Updatable: true}
}

func stable(v string) *workerchan.Build {
	return &workerchan.Build{Channel: workerchan.ChannelStable, Version: v, Updatable: true}
}

func TestAssessDev(t *testing.T) {
	gh := &fakeGitHub{compare: map[[2]string]string{
		{oldSHA, mainSHA}:  install.CompareAhead,
		{newSHA, mainSHA}:  install.CompareBehind,
		{forkSHA, mainSHA}: install.CompareDiverged,
	}}
	s := updates.New(updates.Options{Main: updates.Build{Version: "0.0.0-dev.g111111111111", Commit: mainSHA}, GitHub: gh})
	ctx := context.Background()
	cases := []struct {
		b    *workerchan.Build
		want string
	}{
		{dev(mainSHA), updates.StatusUpToDate},
		{dev(oldSHA), updates.StatusBehind},
		{dev(newSHA), updates.StatusAhead},
		{dev(forkSHA), updates.StatusDiverged},
		{dev(mainSHA + "-dirty"), updates.StatusDiverged},
		{dev(otherSHA), updates.StatusUnknown}, // GitHub does not know it
		{nil, updates.StatusUnsupported},
	}
	for _, c := range cases {
		a := s.Assess(ctx, c.b)
		if a.Status != c.want {
			t.Errorf("%+v: %+v, want %s", c.b, a, c.want)
		}
		if c.b != nil && a.Status != updates.StatusUnknown && a.Target != mainSHA {
			t.Errorf("%+v: target %q", c.b, a.Target)
		}
	}
	before := gh.calls
	s.Assess(ctx, dev(oldSHA))
	if gh.calls != before {
		t.Fatal("a known comparison went to GitHub again")
	}
}

func TestAssessStable(t *testing.T) {
	ctx := context.Background()
	// Under a stable main the target is main's version: no GitHub.
	s := updates.New(updates.Options{Main: updates.Build{Version: "0.4.0", Commit: mainSHA}})
	for v, want := range map[string]string{"0.3.9": updates.StatusBehind, "0.4.0": updates.StatusUpToDate, "0.5.0": updates.StatusAhead, "0.0.0-dev.gabc": updates.StatusDiverged} {
		if a := s.Assess(ctx, stable(v)); a.Status != want || a.Target != "0.4.0" {
			t.Errorf("%s: %+v, want %s", v, a, want)
		}
	}
	// A dev worker under a stable main tracks main's commit.
	if a := s.Assess(ctx, dev(mainSHA)); a.Status != updates.StatusUpToDate || a.Target != mainSHA {
		t.Errorf("dev under stable: %+v", a)
	}

	// Under a dev main: the newest release main's commit contains.
	gh := &fakeGitHub{releases: []string{"0.5.0", "0.4.0", "0.3.0"}, compare: map[[2]string]string{
		{"v0.5.0", mainSHA}: install.CompareBehind, // released after main's commit
		{"v0.4.0", mainSHA}: install.CompareAhead,
	}}
	s = updates.New(updates.Options{Main: updates.Build{Version: "0.0.0-dev.g111111111111", Commit: mainSHA}, GitHub: gh})
	if a := s.Assess(ctx, stable("0.3.0")); a.Status != updates.StatusBehind || a.Target != "0.4.0" {
		t.Fatalf("dev main: %+v", a)
	}
	calls := gh.calls
	if a := s.Assess(ctx, stable("0.4.0")); a.Status != updates.StatusUpToDate || gh.calls != calls {
		t.Fatalf("resolved once: %+v (%d GitHub calls)", a, gh.calls-calls)
	}

	// No commit stamp: unknown for both channels.
	s = updates.New(updates.Options{Main: updates.Build{Version: "dev"}, GitHub: gh})
	if a := s.Assess(ctx, stable("0.3.0")); a.Status != updates.StatusUnknown || a.Reason == "" {
		t.Fatalf("unstamped stable: %+v", a)
	}
	if a := s.Assess(ctx, dev(oldSHA)); a.Status != updates.StatusUnknown {
		t.Fatalf("unstamped dev: %+v", a)
	}
}

func TestAssessGitHubDown(t *testing.T) {
	now := time.Unix(1000, 0)
	gh := &fakeGitHub{err: errors.New("rate limited")}
	s := updates.New(updates.Options{Main: updates.Build{Version: "0.0.0-dev.g1", Commit: mainSHA}, GitHub: gh, Now: func() time.Time { return now }})
	ctx := context.Background()
	if a := s.Assess(ctx, stable("0.1.0")); a.Status != updates.StatusUnknown || a.Reason == "" {
		t.Fatalf("%+v", a)
	}
	calls := gh.calls
	s.Assess(ctx, stable("0.1.0"))
	if gh.calls != calls {
		t.Fatal("a failed release lookup was retried at once")
	}
	gh.err = nil
	gh.releases = []string{"0.2.0"}
	gh.compare = map[[2]string]string{{"v0.2.0", mainSHA}: install.CompareIdentical}
	now = now.Add(10 * time.Minute)
	if a := s.Assess(ctx, stable("0.1.0")); a.Status != updates.StatusBehind || a.Target != "0.2.0" {
		t.Fatalf("after retry: %+v", a)
	}
}

func TestReconcileAuto(t *testing.T) {
	gh := &fakeGitHub{compare: map[[2]string]string{{oldSHA, mainSHA}: install.CompareAhead}}
	hub := &fakeHub{ready: map[int64]*workerchan.Ready{2: {Build: dev(oldSHA)}}}
	policy := updates.PolicyNotify
	s := updates.New(updates.Options{Main: updates.Build{Version: "0.0.0-dev.g1", Commit: mainSHA}, GitHub: gh, Hub: hub,
		Policy: func(context.Context, int64) (string, error) { return policy, nil }})
	ctx := context.Background()

	s.Reconcile(ctx, 2)
	if hub.sentCount() != 0 {
		t.Fatal("notify sent an update")
	}
	policy = updates.PolicyAuto
	s.Reconcile(ctx, 2)
	if hub.sentCount() != 1 || hub.sent[0].To != mainSHA || hub.sent[0].Check {
		t.Fatalf("auto: %+v", hub.sent)
	}
	// Once per target in this process.
	s.Reconcile(ctx, 2)
	if hub.sentCount() != 1 {
		t.Fatalf("resent: %+v", hub.sent)
	}
}

func TestReconcileSkips(t *testing.T) {
	gh := &fakeGitHub{compare: map[[2]string]string{{oldSHA, mainSHA}: install.CompareAhead, {newSHA, mainSHA}: install.CompareBehind}}
	main := updates.Build{Version: "0.0.0-dev.g1", Commit: mainSHA}
	auto := func(context.Context, int64) (string, error) { return updates.PolicyAuto, nil }
	ctx := context.Background()
	failed := dev(oldSHA)
	failed.LastUpdate = &workerchan.UpdateRecord{Target: mainSHA, State: workerchan.UpdateRolledBack}
	notUpdatable := dev(oldSHA)
	notUpdatable.Updatable = false
	legacy := dev(oldSHA)
	legacy.Mode = install.ModeHeadless
	for name, b := range map[string]*workerchan.Build{
		"legacy worker":   legacy,
		"failed target":   failed,
		"not updatable":   notUpdatable,
		"ahead of main":   dev(newSHA),
		"up to date":      dev(mainSHA),
		"no build report": nil,
	} {
		hub := &fakeHub{ready: map[int64]*workerchan.Ready{2: {Build: b}}}
		s := updates.New(updates.Options{Main: main, GitHub: gh, Hub: hub, Policy: auto})
		s.Reconcile(ctx, 2)
		if hub.sentCount() != 0 {
			t.Errorf("%s: sent %+v", name, hub.sent)
		}
	}

	// Offline: not counted as sent, so the next ready tries again.
	hub := &fakeHub{ready: map[int64]*workerchan.Ready{2: {Build: dev(oldSHA)}}, err: workerchan.ErrOffline}
	s := updates.New(updates.Options{Main: main, GitHub: gh, Hub: hub, Policy: auto})
	s.Reconcile(ctx, 2)
	hub.mu.Lock()
	hub.err = nil
	hub.mu.Unlock()
	s.Reconcile(ctx, 2)
	if hub.sentCount() != 1 {
		t.Fatalf("after offline: %+v", hub.sent)
	}
	// Any other failure counts: not retried in this process.
	hub = &fakeHub{ready: map[int64]*workerchan.Ready{2: {Build: dev(oldSHA)}}, err: &workerchan.RemoteError{Code: workerchan.CodeUpdateUnavailable}}
	s = updates.New(updates.Options{Main: main, GitHub: gh, Hub: hub, Policy: auto})
	s.Reconcile(ctx, 2)
	hub.mu.Lock()
	hub.err = nil
	hub.mu.Unlock()
	s.Reconcile(ctx, 2)
	if hub.sentCount() != 0 {
		t.Fatalf("retried a refused update: %+v", hub.sent)
	}
}

func TestLastUpdateReadsRunningOnceAccepted(t *testing.T) {
	now := time.Unix(1000, 0)
	failed := &workerchan.UpdateRecord{Target: mainSHA, State: workerchan.UpdateFailed, StartedAt: now.Add(-time.Hour)}
	b := dev(oldSHA)
	b.LastUpdate = failed
	hub := &fakeHub{ready: map[int64]*workerchan.Ready{2: {Build: b}}, err: workerchan.ErrOffline}
	s := updates.New(updates.Options{Hub: hub, Now: func() time.Time { return now }})
	ctx := context.Background()

	// A retry the worker never took leaves its last run as reported.
	if err := s.Send(ctx, 2, workerchan.UpdateRequest{To: mainSHA}); err == nil {
		t.Fatal("sent to an offline worker")
	}
	if got := s.LastUpdate(2, failed); got != failed {
		t.Fatalf("refused: %+v", got)
	}
	hub.err = nil
	if err := s.Send(ctx, 2, workerchan.UpdateRequest{To: mainSHA}); err != nil {
		t.Fatal(err)
	}
	if got := s.LastUpdate(2, failed); got == nil || got.State != workerchan.UpdateRunning || got.Target != mainSHA {
		t.Fatalf("accepted: %+v", got)
	}
	if got := s.LastUpdate(3, nil); got != nil {
		t.Fatalf("another machine: %+v", got)
	}
	// The worker's own report wins, also when it failed at once.
	again := &workerchan.UpdateRecord{Target: mainSHA, State: workerchan.UpdateFailed, StartedAt: now}
	if got := s.LastUpdate(2, again); got != again {
		t.Fatalf("reported: %+v", got)
	}
	// Without a report it does not read as running forever.
	if err := s.Send(ctx, 2, workerchan.UpdateRequest{To: mainSHA}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if got := s.LastUpdate(2, failed); got != failed {
		t.Fatalf("unreported: %+v", got)
	}
}

func TestManualTargetChecks(t *testing.T) {
	gh := &fakeGitHub{releases: []string{"0.2.0", "0.1.0"}, compare: map[[2]string]string{{oldSHA, "main"}: install.CompareAhead, {forkSHA, "main"}: install.CompareDiverged}}
	s := updates.New(updates.Options{GitHub: gh})
	ctx := context.Background()
	if ok, err := s.OnMain(ctx, oldSHA); !ok || err != nil {
		t.Fatalf("old commit of main: %v %v", ok, err)
	}
	if ok, err := s.OnMain(ctx, forkSHA); ok || err != nil {
		t.Fatalf("branch commit: %v %v", ok, err)
	}
	if ok, _ := s.IsRelease(ctx, "0.1.0"); !ok {
		t.Fatal("published release refused")
	}
	if ok, _ := s.IsRelease(ctx, "0.3.0"); ok {
		t.Fatal("unpublished release accepted")
	}
	if _, err := updates.New(updates.Options{}).OnMain(ctx, oldSHA); err == nil {
		t.Fatal("no GitHub: accepted")
	}
}
