package worker

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

func updateEnvelope(t *testing.T, req workerchan.UpdateRequest) workerchan.Envelope {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return workerchan.Envelope{ID: "r1", Kind: workerchan.KindWorkerUpdate, Body: b}
}

func remoteCode(err error) string {
	var re *workerchan.RemoteError
	if errors.As(err, &re) {
		return re.Code
	}
	return ""
}

func TestUpdateHandler(t *testing.T) {
	dir := t.TempDir()
	build := workerchan.Build{Channel: workerchan.ChannelDev, Updatable: true}
	var started []workerchan.UpdateRequest
	startErr := error(nil)
	busy := true
	h := updateHandler(dir, Updater{
		Build: func() workerchan.Build { return build },
		Start: func(_ context.Context, req workerchan.UpdateRequest) error {
			started = append(started, req)
			return startErr
		},
	}, func() bool { return busy })
	ctx := context.Background()

	if _, err := h(ctx, updateEnvelope(t, workerchan.UpdateRequest{To: "1.2.3"}), nil); remoteCode(err) != workerchan.CodeInvalidTarget {
		t.Fatalf("version on dev: %v", err)
	}
	// A restart would end the command that runs.
	if _, err := h(ctx, updateEnvelope(t, workerchan.UpdateRequest{To: sha}), nil); remoteCode(err) != workerchan.CodeUpdateRunning || len(started) != 0 {
		t.Fatalf("busy: %v", err)
	}
	busy = false
	out, err := h(ctx, updateEnvelope(t, workerchan.UpdateRequest{To: sha}), nil)
	if err != nil || out != (workerchan.UpdateAccepted{Target: sha}) || len(started) != 1 {
		t.Fatalf("accept: %v %v %v", out, err, started)
	}
	r, _ := ReadUpdate(dir)
	if r == nil || r.State != workerchan.UpdateRunning || r.Target != sha {
		t.Fatalf("record %+v", r)
	}
	// The detached updater has not recorded its pid yet: still running.
	if _, err := h(ctx, updateEnvelope(t, workerchan.UpdateRequest{To: sha}), nil); remoteCode(err) != workerchan.CodeUpdateRunning {
		t.Fatalf("second: %v", err)
	}

	// A start failure is recorded as failed.
	if err := os.Remove(dir + "/" + UpdateFile); err != nil {
		t.Fatal(err)
	}
	startErr = errors.New("no systemd-run")
	if _, err := h(ctx, updateEnvelope(t, workerchan.UpdateRequest{To: sha}), nil); err == nil {
		t.Fatal("start failure accepted")
	}
	if r, _ := ReadUpdate(dir); r == nil || r.State != workerchan.UpdateFailed || r.FinishedAt == nil {
		t.Fatalf("record %+v", r)
	}

	build = workerchan.Build{Channel: workerchan.ChannelStable, Reason: "foreground"}
	if _, err := h(ctx, updateEnvelope(t, workerchan.UpdateRequest{To: "1.2.3"}), nil); remoteCode(err) != workerchan.CodeUpdateUnavailable {
		t.Fatalf("not updatable: %v", err)
	}
}

func TestReadUpdateInterrupted(t *testing.T) {
	dir := t.TempDir()
	if r, err := ReadUpdate(dir); r != nil || err != nil {
		t.Fatalf("none: %v %v", r, err)
	}
	// A pid that cannot exist.
	if err := WriteUpdate(dir, workerchan.UpdateRecord{Target: sha, State: workerchan.UpdateRunning, PID: 1 << 30, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if r, _ := ReadUpdate(dir); r == nil || r.State != workerchan.UpdateFailed {
		t.Fatalf("dead pid: %+v", r)
	}
	// Started but never recorded its process.
	if err := WriteUpdate(dir, workerchan.UpdateRecord{Target: sha, State: workerchan.UpdateRunning, StartedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if r, _ := ReadUpdate(dir); r == nil || r.State != workerchan.UpdateFailed {
		t.Fatalf("stale start: %+v", r)
	}
	st, err := os.Stat(dir + "/" + UpdateFile)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", st, err)
	}
}

func TestDetachRunsOutsideCaller(t *testing.T) {
	dir := t.TempDir()
	log := dir + "/" + UpdateLog
	if err := Detach("/bin/sh", []string{"-c", "echo $STAGE_TEST_DETACH"}, append(os.Environ(), "STAGE_TEST_DETACH=detached"), log); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if LogTail(dir, 1024) == "detached\n" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("log %q", LogTail(dir, 1024))
}
