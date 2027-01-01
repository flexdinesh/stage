package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Worker self-update (docs/adr/0015-worker-updates.md). The main server
// sends workerchan.KindWorkerUpdate; the worker starts `stage worker update`
// outside its service (a restart of the service must not kill it) and
// reports the outcome from update.json in its next ready.

// UpdateFile and UpdateLog are the update record and the detached
// updater's output, in the worker dir.
const (
	UpdateFile = "update.json"
	UpdateLog  = "update.log"
)

// startGrace is how long a started update may take to record its process.
const startGrace = 2 * time.Minute

// Updater is what a worker needs to update itself (RunOptions.Updater).
type Updater struct {
	// Build is this worker's build and update ability, read on every ready.
	Build func() workerchan.Build
	// Start launches the update of req outside the worker (Detach) and
	// returns once it started.
	Start func(ctx context.Context, req workerchan.UpdateRequest) error
}

// ReadUpdate reads dir's update record (nil when none). A running record
// whose process is gone reads as failed: the update was interrupted.
func ReadUpdate(dir string) (*workerchan.UpdateRecord, error) {
	data, err := os.ReadFile(filepath.Join(dir, UpdateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r workerchan.UpdateRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.State == workerchan.UpdateRunning && ((r.PID > 0 && !processAlive(r.PID)) || (r.PID == 0 && time.Since(r.StartedAt) > startGrace)) {
		r.State, r.Message = workerchan.UpdateFailed, "the update process ended without recording a result"
	}
	return &r, nil
}

// WriteUpdate replaces dir's update record (0600, atomically).
func WriteUpdate(dir string, r workerchan.UpdateRecord) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".update-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, UpdateFile))
}

// LogTail is the last max bytes of dir's update log ("" when none).
func LogTail(dir string, max int64) string {
	f, err := os.Open(filepath.Join(dir, UpdateLog))
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	if st.Size() > max {
		if _, err := f.Seek(st.Size()-max, io.SeekStart); err != nil {
			return ""
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, max))
	if err != nil {
		return ""
	}
	return string(b)
}

// processAlive reports whether pid runs (signal 0).
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// updateHandler answers workerchan.KindWorkerUpdate: validate, refuse a
// second concurrent update, record the start and launch the updater.
func updateHandler(dir string, u Updater, busy func() bool) workerchan.WorkerHandler {
	var mu sync.Mutex
	return func(ctx context.Context, env workerchan.Envelope, _ workerchan.Upcall) (any, error) {
		var req workerchan.UpdateRequest
		if err := json.Unmarshal(env.Body, &req); err != nil {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeInvalidTarget, Message: "invalid update request"}
		}
		b := u.Build()
		if !b.Updatable {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeUpdateUnavailable, Message: b.Reason}
		}
		if !workerchan.ValidTarget(b.Channel, req.To) {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeInvalidTarget,
				Message: "update target " + req.To + " is not a " + b.Channel + " " + targetNoun(b.Channel)}
		}
		mu.Lock()
		defer mu.Unlock()
		if cur, err := ReadUpdate(dir); err == nil && cur != nil && cur.State == workerchan.UpdateRunning {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeUpdateRunning, Message: "an update to " + cur.Target + " is already running on this machine"}
		}
		if busy != nil && busy() {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeUpdateRunning, Message: "a command is running on this machine. Update it when the command ends"}
		}
		rec := workerchan.UpdateRecord{Target: req.To, Channel: b.Channel, State: workerchan.UpdateRunning, Check: req.Check, StartedAt: time.Now().UTC()}
		if err := WriteUpdate(dir, rec); err != nil {
			return nil, err
		}
		if err := u.Start(ctx, req); err != nil {
			done := time.Now().UTC()
			rec.State, rec.FinishedAt, rec.Exit, rec.Message = workerchan.UpdateFailed, &done, 1, "could not start the update: "+err.Error()
			_ = WriteUpdate(dir, rec)
			return nil, err
		}
		return workerchan.UpdateAccepted{Target: req.To}, nil
	}
}

func targetNoun(channel string) string {
	if channel == workerchan.ChannelDev {
		return "commit (40 hex)"
	}
	return "version (X.Y.Z)"
}

var (
	scopeOnce sync.Once
	scopeOK   bool
)

// scopeAvailable reports whether `systemd-run --user --scope` works here,
// probed once per process.
func scopeAvailable() bool {
	scopeOnce.Do(func() {
		if runtime.GOOS != "linux" {
			return
		}
		if _, err := exec.LookPath("systemd-run"); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		scopeOK = exec.CommandContext(ctx, "systemd-run", "--user", "--scope", "--quiet", "--collect", "true").Run() == nil
	})
	return scopeOK
}

// Detach starts exe args with env in its own session, with output to logPath, so
// stopping the worker service does not stop it: on Linux in a transient
// systemd user scope when available (the service's cgroup is killed on
// restart), else as a session leader (launchd stops the job's process
// group). It returns once the process started.
func Detach(exe string, args, env []string, logPath string) error {
	name, argv := exe, args
	if scopeAvailable() {
		name, argv = "systemd-run", append([]string{"--user", "--scope", "--quiet", "--collect", exe}, args...)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.Command(name, argv...)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
