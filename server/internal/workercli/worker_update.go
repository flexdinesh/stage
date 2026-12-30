package workercli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/toolpath"
	"github.com/flexdinesh/stage/server/internal/worker"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Worker self-update (docs/adr/0015-worker-updates.md).

// Install exit codes `stage worker update` maps to update states
// (docs/install.md "Exit codes").
const (
	exitRolledBack = 12
	exitBusy       = 3
)

// devScript is the Stage Dev installer a dev update runs at its target.
const devScript = "scripts/install-dev.sh"

func commits(ctx context.Context, e cli.Env, d install.Deps) install.Commits {
	if e.Commits != nil {
		return e.Commits
	}
	return install.NewGitHub(install.Token(ctx, d))
}

// workerBuild is this worker's build and whether it can update itself
// when the main server asks (worker.Updater.Build). tools finds what a dev
// build runs: a service manager starts the worker with a minimal PATH.
func workerBuild(env cli.Env, tools toolpath.Tools, managed bool) workerchan.Build {
	b := workerchan.Build{Identity: buildinfo.Identity, Version: buildinfo.Version, Commit: buildinfo.Revision(), Channel: workerchan.ChannelOf(buildinfo.Version)}
	rec := install.Lookup(env.InstallDeps(), env.Executable)
	if rec == nil || rec.Mode != install.ModeWorker {
		b.Reason = "This worker's stage binary was not installed by the Stage installer: update it the way it was installed."
		return b
	}
	b.Channel, b.Mode = rec.Channel, rec.Mode
	if !managed {
		b.Reason = fmt.Sprintf("The worker runs in the foreground: run `%s worker update` on that machine, then restart it.", rec.CLIName)
		return b
	}
	if rec.Channel == workerchan.ChannelDev {
		for _, cmd := range []string{"git", "mise"} {
			if !hasTool(tools, cmd) {
				b.Reason = fmt.Sprintf("Stage Dev updates build from source and need %s, which the worker cannot find on this machine.", cmd)
				return b
			}
		}
	}
	b.Updatable = true
	return b
}

// hasTool reports whether tools finds cmd, looking again for one installed
// after the worker started.
func hasTool(tools toolpath.Tools, cmd string) bool {
	if _, err := tools.LookPath(cmd); err == nil {
		return true
	}
	tools.Refresh()
	_, err := tools.LookPath(cmd)
	return err == nil
}

// workerUpdater is what `stage worker run` serves for
// workerchan.KindWorkerUpdate: it starts `stage worker update` detached,
// with the PATH tools searched.
func workerUpdater(env cli.Env, tools toolpath.Tools, configPath string, managed bool) *worker.Updater {
	return &worker.Updater{
		Build: func() workerchan.Build { return workerBuild(env, tools, managed) },
		Start: func(_ context.Context, req workerchan.UpdateRequest) error {
			args := []string{"worker", "update", "--to", req.To, "--config", configPath, "--detached"}
			if req.Check {
				args = append(args, "--check")
			}
			return worker.Detach(env.Executable, args, toolpath.Env(os.Environ(), tools.PATH(), ""), filepath.Join(worker.Dir(configPath), worker.UpdateLog))
		},
	}
}

// runWorkerUpdate is `stage worker update [--to VERSION|SHA] [--check]`:
// install a stable release (stage update --version) or build a Stage Dev
// commit of main (install-dev.sh SHA) in this installation's mode, and
// record the run in the worker dir's update.json, which the worker
// reports to the main server. detached: started by the worker for the
// main server (its output is update.log).
func runWorkerUpdate(ctx context.Context, env cli.Env, configPath, to string, check, detached bool) error {
	if _, err := worker.LoadConfig(configPath); err != nil {
		return err
	}
	dir := worker.Dir(configPath)
	d := env.InstallDeps()
	rec := install.Lookup(d, env.Executable)
	if rec == nil || rec.Mode != install.ModeWorker {
		return env.InstallFailure(fmt.Errorf("this stage (%s) was not installed by the Stage installer: update it the way it was installed", env.Executable))
	}
	if cur, err := worker.ReadUpdate(dir); err == nil && cur != nil && cur.State == workerchan.UpdateRunning && cur.PID != 0 && cur.PID != os.Getpid() {
		fmt.Fprintf(env.Stderr, "an update to %s is already running (pid %d)\n", cur.Target, cur.PID)
		return cli.ExitError{Code: exitBusy}
	}
	if to == "" {
		var err error
		if rec.Channel == workerchan.ChannelDev {
			to, err = commits(ctx, env, d).Head(ctx, "main")
		} else {
			to, err = env.ReleaseSource(ctx, d).Latest(ctx)
		}
		if err != nil {
			return env.InstallFailure(err)
		}
	}
	if !workerchan.ValidTarget(rec.Channel, to) {
		want := "a release version (X.Y.Z)"
		if rec.Channel == workerchan.ChannelDev {
			want = "a full 40-hex commit of main"
		}
		return cli.Usagef("worker update: --to %q: this %s installation takes %s", to, rec.Channel, want)
	}
	r := workerchan.UpdateRecord{Target: to, Channel: rec.Channel, State: workerchan.UpdateRunning, Check: check, StartedAt: time.Now().UTC(), PID: os.Getpid()}
	if err := worker.WriteUpdate(dir, r); err != nil {
		return err
	}
	var err error
	if rec.Channel == workerchan.ChannelDev {
		err = runDevUpdate(ctx, env, d, rec, to, check)
	} else {
		args := []string{"--version", to}
		err = cli.RunUpdate(ctx, env, args)
	}
	code := exitCodeOf(err)
	done := time.Now().UTC()
	r.FinishedAt, r.Exit, r.PID = &done, code, 0
	switch code {
	case 0:
		r.State, r.Message = workerchan.UpdateSucceeded, "installed "+to
	case exitRolledBack:
		r.State, r.Message = workerchan.UpdateRolledBack, "the new version did not start; the previous one was restored"
	default:
		r.State, r.Message = workerchan.UpdateFailed, fmt.Sprintf("the update exited %d", code)
		if err != nil && !isExit(err) {
			r.Message = err.Error()
		}
	}
	if detached {
		r.LogTail = worker.LogTail(dir, 4<<10)
	}
	if werr := worker.WriteUpdate(dir, r); werr != nil {
		fmt.Fprintf(env.Stderr, "recording the update: %v\n", werr)
	}
	return err
}

// runDevUpdate runs install-dev.sh at sha (fetched from GitHub, outside
// any checkout so it builds from its cache clone) for sha in rec's mode.
func runDevUpdate(ctx context.Context, env cli.Env, d install.Deps, rec *install.Record, sha string, check bool) error {
	tmp, err := os.MkdirTemp("", "stage-worker-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	script := filepath.Join(tmp, "install-dev.sh")
	if err := commits(ctx, env, d).FetchFile(ctx, sha, devScript, script, 1<<20); err != nil {
		return env.InstallFailure(err)
	}
	args := []string{script, "--worker"}
	if rec.CLIName != "" && rec.CLIName != rec.Identity {
		args = append(args, "--cli-name", rec.CLIName)
	}
	if check {
		args = append(args, "--check")
	}
	args = append(args, sha)
	if env.Exec == nil {
		return errors.New("cannot run commands here")
	}
	return env.Exec("sh", args...)
}

// exitCodeOf is the process exit code err stands for.
func exitCodeOf(err error) int {
	var ee cli.ExitError
	var xe *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.Code
	case errors.As(err, &xe):
		return xe.ExitCode()
	}
	return 1
}

func isExit(err error) bool {
	var ee cli.ExitError
	var xe *exec.ExitError
	return errors.As(err, &ee) || errors.As(err, &xe)
}
