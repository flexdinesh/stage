package workercli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/toolpath"
	"github.com/flexdinesh/stage/server/internal/worker"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const mainSHA = "0123456789abcdef0123456789abcdef01234567"

type fakeCommits struct {
	head    string
	fetched []string // ref:path
	script  string
}

func (f *fakeCommits) Head(context.Context, string) (string, error) { return f.head, nil }

func (f *fakeCommits) FetchFile(_ context.Context, ref, path, dest string, _ int64) error {
	f.fetched = append(f.fetched, ref+":"+path)
	return os.WriteFile(dest, []byte(f.script), 0o600)
}

type fakeReleases struct{ latest string }

func (f fakeReleases) Latest(context.Context) (string, error) { return f.latest, nil }
func (f fakeReleases) Fetch(context.Context, string, string, string, int64) error {
	return errors.New("offline")
}

// updateEnv is an installer install of channel in mode, joined as a worker.
func updateEnv(t *testing.T, channel, mode string) (cli.Env, string, *[][]string) {
	t.Helper()
	home := t.TempDir()
	exe := filepath.Join(home, "app", "bin", "stage")
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	rec := install.Record{Schema: 1, Identity: buildinfo.Identity, Channel: channel, Mode: mode, Version: "0.1.0", CLIName: buildinfo.Identity, CLI: exe, State: install.StateActive}
	root := install.RootFor(install.Platform{Home: home}, buildinfo.Identity)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(root, "install.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, "data", "worker", "worker.json")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := worker.SaveConfig(cfg, worker.Config{Schema: worker.ConfigSchema, URL: "http://main.test", MachineID: 2, Token: "t", JoinedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	env := cli.Env{
		Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Getenv: func(string) string { return "" },
		Home: home, Executable: exe,
		Install: func() install.Deps {
			return install.Deps{Worker: true, Platform: install.Platform{Home: home, GOOS: "linux", GOARCH: "amd64", Getenv: func(string) string { return "" }}, Identity: buildinfo.Identity}
		},
		Exec: func(name string, args ...string) error {
			calls = append(calls, append([]string{name}, args...))
			return nil
		},
		LookPath: func(string) error { return nil },
	}
	return env, cfg, &calls
}

func TestWorkerUpdateDevBuildsMainHead(t *testing.T) {
	env, cfg, calls := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	fc := &fakeCommits{head: mainSHA, script: "echo dev"}
	env.Commits = fc
	if err := runWorkerUpdate(context.Background(), env, cfg, "", false, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(fc.fetched, []string{mainSHA + ":scripts/install-dev.sh"}) {
		t.Fatalf("fetched %v", fc.fetched)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls %v", *calls)
	}
	c := (*calls)[0]
	// sh <script> --worker <sha>; no --check unless asked (auto updates skip it).
	if c[0] != "sh" || !strings.HasSuffix(c[1], "install-dev.sh") || !slices.Equal(c[2:], []string{"--worker", mainSHA}) {
		t.Fatalf("call %v", c)
	}
	r, err := worker.ReadUpdate(worker.Dir(cfg))
	if err != nil || r == nil || r.State != workerchan.UpdateSucceeded || r.Target != mainSHA || r.Channel != workerchan.ChannelDev || r.FinishedAt == nil || r.PID != 0 {
		t.Fatalf("record %+v %v", r, err)
	}
}

func TestWorkerUpdateDevCheckAndRollback(t *testing.T) {
	env, cfg, calls := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	env.Commits = &fakeCommits{script: "x"}
	env.Exec = func(name string, args ...string) error {
		*calls = append(*calls, append([]string{name}, args...))
		return exec.Command("sh", "-c", "exit 12").Run()
	}
	err := runWorkerUpdate(context.Background(), env, cfg, mainSHA, true, false)
	if exitCodeOf(err) != exitRolledBack {
		t.Fatalf("err %v", err)
	}
	if c := (*calls)[0]; !slices.Equal(c[2:], []string{"--worker", "--check", mainSHA}) {
		t.Fatalf("call %v", c)
	}
	r, _ := worker.ReadUpdate(worker.Dir(cfg))
	if r == nil || r.State != workerchan.UpdateRolledBack || r.Exit != exitRolledBack || !r.Check {
		t.Fatalf("record %+v", r)
	}
}

func TestWorkerUpdateRejectsWrongTarget(t *testing.T) {
	env, cfg, _ := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	var ue cli.UsageError
	if err := runWorkerUpdate(context.Background(), env, cfg, "1.2.3", false, false); !errors.As(err, &ue) {
		t.Fatalf("dev with a version: %v", err)
	}
	env, cfg, _ = updateEnv(t, workerchan.ChannelStable, install.ModeWorker)
	if err := runWorkerUpdate(context.Background(), env, cfg, mainSHA, false, false); !errors.As(err, &ue) {
		t.Fatalf("stable with a commit: %v", err)
	}
	if r, _ := worker.ReadUpdate(worker.Dir(cfg)); r != nil {
		t.Fatalf("recorded a refused target: %+v", r)
	}
}

// A stable update runs `stage update --version` and records its exit.
func TestWorkerUpdateStableRecordsFailure(t *testing.T) {
	env, cfg, _ := updateEnv(t, workerchan.ChannelStable, install.ModeWorker)
	env.Releases = fakeReleases{latest: "0.2.0"}
	err := runWorkerUpdate(context.Background(), env, cfg, "", false, false)
	code := exitCodeOf(err)
	if code == 0 {
		t.Fatal("update with an offline source succeeded")
	}
	r, _ := worker.ReadUpdate(worker.Dir(cfg))
	if r == nil || r.State != workerchan.UpdateFailed || r.Target != "0.2.0" || r.Exit != code {
		t.Fatalf("record %+v (exit %d)", r, code)
	}
}

func TestWorkerUpdateRefusesConcurrentRun(t *testing.T) {
	env, cfg, calls := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	env.Commits = &fakeCommits{script: "x"}
	// The parent test process stands in for a running updater.
	if err := worker.WriteUpdate(worker.Dir(cfg), workerchan.UpdateRecord{Target: mainSHA, State: workerchan.UpdateRunning, PID: os.Getppid(), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := runWorkerUpdate(context.Background(), env, cfg, mainSHA, false, false); exitCodeOf(err) != exitBusy {
		t.Fatalf("err %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("ran %v", *calls)
	}
}

// missingTool finds everything but one command.
type missingTool struct {
	name      string
	refreshed bool
}

func (m *missingTool) LookPath(file string) (string, error) {
	if file == m.name {
		return "", exec.ErrNotFound
	}
	return "/usr/bin/" + file, nil
}
func (m *missingTool) PATH() string { return "/usr/bin" }
func (m *missingTool) Refresh()     { m.refreshed = true }

func TestWorkerBuild(t *testing.T) {
	env, _, _ := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	all := &missingTool{}
	b := workerBuild(env, all, true)
	if !b.Updatable || b.Channel != workerchan.ChannelDev || b.Mode != install.ModeWorker || b.Identity != buildinfo.Identity {
		t.Fatalf("managed dev: %+v", b)
	}
	if b := workerBuild(env, all, false); b.Updatable || !strings.Contains(b.Reason, "foreground") {
		t.Fatalf("foreground: %+v", b)
	}
	noMise := &missingTool{name: "mise"}
	if b := workerBuild(env, noMise, true); b.Updatable || !strings.Contains(b.Reason, "mise") || !noMise.refreshed {
		t.Fatalf("no mise: %+v (looked again: %v)", b, noMise.refreshed)
	}
	if b := workerBuild(env, noMise, true); b.Blocker == nil || b.Blocker.Command == "" {
		t.Fatalf("no mise: no command to fix it: %+v", b.Blocker)
	}
	deps := env.Install
	env.Install = func() install.Deps {
		d := deps()
		d.FreeSpace = func(string) (uint64, error) { return 1 << 20, nil }
		return d
	}
	if b := workerBuild(env, all, true); b.Updatable || b.Blocker == nil || !strings.Contains(b.Blocker.Summary, "disk space") {
		t.Fatalf("full disk: %+v", b)
	}
	env.Install = deps
	if os.Getuid() != 0 {
		root := install.RootFor(install.Platform{Home: env.Home}, buildinfo.Identity)
		if err := os.Chmod(root, 0o500); err != nil {
			t.Fatal(err)
		}
		if b := workerBuild(env, all, true); b.Updatable || b.Blocker == nil || !strings.Contains(b.Blocker.Message, root) {
			t.Fatalf("read-only install: %+v", b)
		}
		if err := os.Chmod(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env.Executable = filepath.Join(t.TempDir(), "stage")
	if b := workerBuild(env, all, true); b.Updatable || !strings.Contains(b.Reason, "not installed by the Stage installer") {
		t.Fatalf("not installed: %+v", b)
	}
}

// A service manager starts the worker with a minimal PATH: the build tools
// are found in the user's install dirs, and the updater gets them too.
func TestWorkerUpdaterServicePath(t *testing.T) {
	env, cfg, _ := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	bin := filepath.Join(env.Home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"git", "mise"} {
		if err := os.WriteFile(filepath.Join(bin, cmd), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(env.Executable, []byte("#!/bin/sh\ncommand -v mise\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	tools := &toolpath.Resolver{Home: env.Home, Getenv: func(k string) string {
		if k == "PATH" {
			return t.TempDir()
		}
		return ""
	}, Probe: func(context.Context) (string, error) { return "", nil }}
	u := workerUpdater(env, tools, cfg, true)
	if b := u.Build(); !b.Updatable {
		t.Fatalf("not updatable: %s", b.Reason)
	}
	if err := u.Start(context.Background(), workerchan.UpdateRequest{To: mainSHA}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(bin, "mise") + "\n"
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if worker.LogTail(worker.Dir(cfg), 1024) == want {
			return
		}
	}
	t.Fatalf("updater found mise at %q, want %q", worker.LogTail(worker.Dir(cfg), 1024), want)
}

// The record keeps the reason and fix of whichever installer failed: this
// process, or a child that writes its result to $STAGE_INSTALL_RESULT.
func TestWorkerUpdateRecordsReasonAndFix(t *testing.T) {
	env, cfg, _ := updateEnv(t, workerchan.ChannelDev, install.ModeWorker)
	env.Commits = &fakeCommits{script: "x"}
	env.Exec = func(string, ...string) error {
		return exec.Command("sh", "-c", `printf '{"ok":false,"code":7,"message":"mise is required","fix":"install mise"}' >"$STAGE_INSTALL_RESULT"; exit 7`).Run()
	}
	if err := runWorkerUpdate(context.Background(), env, cfg, mainSHA, false, false); exitCodeOf(err) != install.CodeUnsupported {
		t.Fatalf("err %v", err)
	}
	r, _ := worker.ReadUpdate(worker.Dir(cfg))
	if r == nil || r.Exit != install.CodeUnsupported || r.Message != "mise is required" || r.Fix != "install mise" {
		t.Fatalf("child: %+v", r)
	}
	// The next failure gives no reason: the old one is not repeated.
	env.Exec = func(string, ...string) error { return exec.Command("sh", "-c", "exit 1").Run() }
	_ = runWorkerUpdate(context.Background(), env, cfg, mainSHA, false, false)
	if r, _ := worker.ReadUpdate(worker.Dir(cfg)); r == nil || r.Message != "the update exited 1" || r.Fix != "" {
		t.Fatalf("silent: %+v", r)
	}
	left, err := filepath.Glob(filepath.Join(worker.Dir(cfg), ".update-result-*"))
	if err != nil || len(left) != 0 || os.Getenv(install.ResultEnv) != "" {
		t.Fatalf("left %v, %v, env %q", left, err, os.Getenv(install.ResultEnv))
	}

	env, cfg, _ = updateEnv(t, workerchan.ChannelStable, install.ModeWorker)
	env.Releases = failingRelease{}
	_ = runWorkerUpdate(context.Background(), env, cfg, "0.2.0", false, false)
	if r, _ := worker.ReadUpdate(worker.Dir(cfg)); r == nil || r.Exit != install.CodeNetwork || !strings.Contains(r.Message, "GitHub") || r.Fix != "retry later" {
		t.Fatalf("own process: %+v", r)
	}
}

// failingRelease cannot download anything.
type failingRelease struct{ fakeReleases }

func (failingRelease) Fetch(context.Context, string, string, string, int64) error {
	return &install.Error{Code: install.CodeNetwork, Msg: "cannot reach GitHub", Fix: "retry later"}
}
