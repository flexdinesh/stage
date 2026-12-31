package worker_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/worker"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const (
	mainCommit = "1111111111111111111111111111111111111111"
	oldCommit  = "2222222222222222222222222222222222222222"
	forkCommit = "4444444444444444444444444444444444444444"
)

type repoStub struct{}

func (repoStub) Compare(_ context.Context, base, head string) (string, error) {
	switch [2]string{base, head} {
	case [2]string{oldCommit, mainCommit}, [2]string{oldCommit, "main"}:
		return install.CompareAhead, nil
	case [2]string{forkCommit, "main"}:
		return install.CompareDiverged, nil
	}
	return "", errors.New("unknown commit")
}

func (repoStub) StableReleases(context.Context) ([]string, error) { return []string{}, nil }

// stubUpdater is a dev worker at commit whose updates the test finishes.
type stubUpdater struct {
	mu      sync.Mutex
	commit  string
	started []workerchan.UpdateRequest
}

func (u *stubUpdater) updater(mode string) *worker.Updater {
	return &worker.Updater{
		Build: func() workerchan.Build {
			u.mu.Lock()
			defer u.mu.Unlock()
			return workerchan.Build{Identity: "stage-dev", Version: "0.0.0-dev.g" + u.commit[:12], Commit: u.commit, Channel: workerchan.ChannelDev, Mode: mode, Updatable: true}
		},
		Start: func(_ context.Context, req workerchan.UpdateRequest) error {
			u.mu.Lock()
			defer u.mu.Unlock()
			u.started = append(u.started, req)
			return nil
		},
	}
}

func (u *stubUpdater) starts() []workerchan.UpdateRequest {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]workerchan.UpdateRequest(nil), u.started...)
}

func startUpdateWorker(t *testing.T, mode string) (*mainServer, worker.Config, string, *stubUpdater) {
	t.Helper()
	short := isolate(t)
	m := newMainWith(t, short, func(o *serve.Options) {
		o.UpdateMain = updates.Build{Version: "0.0.0-dev.g111111111111", Commit: mainCommit}
		o.UpdateSource = repoStub{}
	})
	ctx := context.Background()
	cl := m.client()
	p, err := cl.PairMachine(ctx, "box")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "w", worker.DirName, worker.ConfigFile)
	c, err := worker.Join(ctx, worker.JoinOptions{Link: p.Link, ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if joined := m.machine(c.MachineID); joined.Update == nil || joined.Update.Policy != updates.PolicyAuto {
		t.Fatalf("a new machine does not update itself: %+v", joined.Update)
	}
	// The tests turn auto on once they looked at the worker.
	if _, err := cl.SetMachineUpdatePolicy(ctx, c.MachineID, updates.PolicyNotify); err != nil {
		t.Fatal(err)
	}
	u := &stubUpdater{commit: oldCommit}
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- worker.Run(runCtx, worker.RunOptions{ConfigPath: cfgPath, Logger: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond, Updater: u.updater(mode)})
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})
	return m, c, cfgPath, u
}

func TestCombinedWorkerRequiresManualMigration(t *testing.T) {
	m, c, _, u := startUpdateWorker(t, install.ModeHeadless)
	eventually(t, "legacy worker online", func() bool { return m.machine(c.MachineID).Online })
	got := m.machine(c.MachineID)
	if got.Build == nil || got.Build.Updatable || got.Update == nil || got.Update.Status != updates.StatusUnsupported || !strings.Contains(got.Update.Reason, "install-dev.sh --worker") {
		t.Fatalf("build %+v update %+v", got.Build, got.Update)
	}
	for _, target := range []string{"", oldCommit} {
		_, err := m.client().UpdateMachine(t.Context(), c.MachineID, target, false)
		var apiErr *client.Error
		if !errors.As(err, &apiErr) || apiErr.Status != 409 || apiErr.Code != workerchan.CodeUpdateUnavailable || apiErr.Msg != got.Update.Reason {
			t.Fatalf("target %q: %v", target, err)
		}
	}
	if len(u.starts()) != 0 {
		t.Fatal("manual update reached the legacy worker")
	}
}

// TestWorkerUpdate: a dev worker behind main is recommended main's commit,
// auto sends it once, a manual request may name an older commit of main
// but not a branch commit, and the recorded result reaches the main
// server.
func TestWorkerUpdate(t *testing.T) {
	m, c, cfgPath, u := startUpdateWorker(t, install.ModeWorker)
	ctx := context.Background()
	cl := m.client()

	var got client.Machine
	eventually(t, "behind, notify", func() bool {
		got = m.machine(c.MachineID)
		return got.Online && got.Build != nil && got.Update != nil && got.Update.Status == updates.StatusBehind
	})
	if got.Build.Commit != oldCommit || !got.Build.Updatable || got.Update.Policy != updates.PolicyNotify || got.Update.Target == nil || *got.Update.Target != mainCommit || got.Update.Last != nil {
		t.Fatalf("machine: %+v build %+v update %+v", got, got.Build, got.Update)
	}
	if len(u.starts()) != 0 {
		t.Fatal("notify started an update")
	}
	local := m.machine(1)
	if local.Update != nil || local.Build == nil || local.Build.Commit != mainCommit || local.Build.Channel != workerchan.ChannelDev {
		t.Fatalf("local: %+v %+v", local.Update, local.Build)
	}
	if _, err := cl.SetMachineUpdatePolicy(ctx, 1, updates.PolicyAuto); err == nil {
		t.Fatal("local machine took a policy")
	}

	// Auto: main's commit, once.
	if _, err := cl.SetMachineUpdatePolicy(ctx, c.MachineID, updates.PolicyAuto); err != nil {
		t.Fatal(err)
	}
	eventually(t, "auto update", func() bool { return len(u.starts()) == 1 })
	if s := u.starts()[0]; s.To != mainCommit || s.Check {
		t.Fatalf("auto sent %+v", s)
	}
	eventually(t, "running reported", func() bool {
		got = m.machine(c.MachineID)
		return got.Update.Last != nil && got.Update.Last.State == workerchan.UpdateRunning
	})
	if n := len(u.starts()); n != 1 {
		t.Fatalf("auto resent: %d starts", n)
	}

	// Manual: a branch commit is refused before the worker; an older
	// commit of main is sent (with checks). The worker refuses while the
	// first update runs.
	if _, err := cl.UpdateMachine(ctx, c.MachineID, forkCommit, false); err == nil {
		t.Fatal("branch commit accepted")
	}
	if _, err := cl.UpdateMachine(ctx, c.MachineID, oldCommit, true); err == nil {
		t.Fatal("second update while one runs")
	}
	dir := worker.Dir(cfgPath)
	r, err := worker.ReadUpdate(dir)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	finished := time.Now().UTC()
	r.State, r.FinishedAt = workerchan.UpdateSucceeded, &finished
	// A failure only the user can fix is explained and notified once.
	failed := *r
	failed.State, failed.Exit, failed.Message, failed.Fix = workerchan.UpdateFailed, 7, "mise is required", "install mise with `curl https://mise.run | sh`"
	if err := worker.WriteUpdate(dir, failed); err != nil {
		t.Fatal(err)
	}
	var inbox struct {
		Notifications []struct{ Event, Title, URL string }
	}
	eventually(t, "blocked update reported", func() bool {
		got = m.machine(c.MachineID)
		res, err := http.Get(m.url + "/api/notifications")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if err := json.NewDecoder(res.Body).Decode(&inbox); err != nil {
			t.Fatal(err)
		}
		return got.Update.Problem != nil && len(inbox.Notifications) > 0
	})
	if p := got.Update.Problem; got.Update.Retry != nil || p.Summary != "mise is missing" || p.Command != "curl https://mise.run | sh" {
		t.Fatalf("problem %+v retry %+v", p, got.Update.Retry)
	}
	if n := inbox.Notifications; len(n) != 1 || n[0].Event != "update_blocked" || n[0].Title != "box can't update: mise is missing" ||
		n[0].URL != fmt.Sprintf("/machines/%d/settings", c.MachineID) {
		t.Fatalf("inbox %+v", n)
	}
	u.mu.Lock()
	u.commit = mainCommit
	u.mu.Unlock()
	if err := worker.WriteUpdate(dir, *r); err != nil {
		t.Fatal(err)
	}
	eventually(t, "up to date", func() bool {
		got = m.machine(c.MachineID)
		return got.Update.Status == updates.StatusUpToDate && got.Update.Last != nil && got.Update.Last.State == workerchan.UpdateSucceeded
	})
	if got.Build.Commit != mainCommit {
		t.Fatalf("build %+v", got.Build)
	}
	target, err := cl.UpdateMachine(ctx, c.MachineID, oldCommit, true)
	if err != nil || target != oldCommit {
		t.Fatalf("manual older commit: %q %v", target, err)
	}
	if s := u.starts(); len(s) != 2 || s[1].To != oldCommit || !s[1].Check {
		t.Fatalf("manual sent %+v", s)
	}
}
