package claudecodesetup_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest/fakestate"
	"github.com/flexdinesh/stage/server/internal/claudecodesetup"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/storeports"
)

var testDB dbtest.DB

type env struct {
	f     *claudetest.Fake
	store *db.Store
	ports storeports.Ports
	local *machine.Local
	opts  claudecodesetup.Options
}

func newEnv(t *testing.T) *env {
	t.Helper()
	f := claudetest.New(t)
	store := db.NewStore(testDB.Reset(t))
	reg := harness.MustRegistry(claudecode.Descriptor)
	e := &env{
		f: f, store: store, ports: storeports.New(store.OnMachine(db.LocalMachine), reg),
		local: machine.NewLocal(db.LocalMachine, harness.Profile{Kind: harness.ProfileDesktop, LocalProcesses: true}, nil),
		// The fake is found by its path; nothing on PATH is named claude.
		opts: claudecodesetup.Options{Home: f.Home, Environ: f.Environ(), LookPath: func(p string) (string, error) {
			if p == f.Bin {
				return p, nil
			}
			return "", errors.New("not found")
		},
			// No Claude Desktop on the test machine, whatever it has.
			DesktopHost: func() claudecode.DesktopHost {
				return claudecode.DesktopHost{Reason: "Not installed where Claude Code runs."}
			}},
	}
	if err := e.saveBinary(t.Context(), f.Bin); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) service(t *testing.T) *claudecodesetup.Service {
	t.Helper()
	s, err := claudecodesetup.New(t.Context(), claudecodesetup.Ports{Settings: e.ports.Settings(), Identity: e.ports, Install: e.local.Install}, e.opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Connect checks the command and its login, creates the machine's
// connection named by its config directory (never the account), installs
// the adapter, and survives a restart; disconnect survives one too, and a
// reconnect resumes the same connection.
func TestConnectDisconnectAndRestart(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	s := e.service(t)
	if st := s.Status(ctx, true); st.State != claudecodesetup.StateDisconnected || st.Configured || st.Reason != "" {
		t.Fatalf("before connect %+v", st)
	}
	if _, err := s.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	id, _ := e.ports.Active(ctx, claudecode.Kind)
	c, err := e.store.GetHarnessConnection(ctx, id)
	if err != nil || id == 0 || c.Label != "Claude Code (~/.claude)" {
		t.Fatalf("connection %d %+v %v", id, c, err)
	}
	a, ok := e.local.Adapter(id)
	if !ok || !a.Health(ctx).Available {
		t.Fatal("adapter not installed or unhealthy")
	}
	if st := s.Status(ctx, true); st.State != claudecodesetup.StateConnected || !st.Connected || st.ConnectionID != id {
		t.Fatalf("connected %+v", st)
	}
	raw, err := e.ports.Settings().Get(ctx, claudecode.Kind)
	var saved claudecodesetup.SetupSettings
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &saved); err != nil || saved.ConfigDir != e.f.ConfigDir() || saved.Disconnected || saved.Binary != e.f.Bin {
		t.Fatalf("settings %+v: %v", saved, err)
	}

	// A restart installs the connected adapter without probing.
	e.local = machine.NewLocal(db.LocalMachine, harness.Profile{Kind: harness.ProfileDesktop, LocalProcesses: true}, nil)
	calls := len(e.f.Read().Calls)
	s = e.service(t)
	if _, ok := e.local.Adapter(id); !ok || len(e.f.Read().Calls) != calls || !s.Summary().Connected {
		t.Fatal("restart did not reinstall the adapter, or probed")
	}

	if err := s.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.local.Adapter(id); ok || s.Summary().Configured {
		t.Fatal("disconnect left the adapter")
	}
	e.local = machine.NewLocal(db.LocalMachine, harness.Profile{Kind: harness.ProfileDesktop, LocalProcesses: true}, nil)
	s = e.service(t)
	if _, ok := e.local.Adapter(id); ok {
		t.Fatal("a restart reconnected a disconnected Claude Code")
	}
	if _, err := s.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.ports.Active(ctx, claudecode.Kind); again != id {
		t.Fatalf("reconnect moved to %d", again)
	}
}

func TestLegacyInstallerLookupAndChildPATH(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	dir := filepath.Join(e.f.Home, ".claude", "local")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "claude")
	if err := os.Symlink(e.f.Bin, bin); err != nil {
		t.Fatal(err)
	}
	e.opts.LookPath = func(name string) (string, error) {
		if name == bin || name == e.f.Bin {
			return name, nil
		}
		return "", os.ErrNotExist
	}
	if err := e.saveBinary(ctx, ""); err != nil {
		t.Fatal(err)
	}
	svc := e.service(t)
	if d := svc.Status(ctx, true).Details.(claudecodesetup.Details); d.Binary != bin || d.Version == "" {
		t.Fatalf("legacy installation: %+v", d)
	}
	// A separately configured executable also gets the legacy tool directory.
	if err := svc.Configure(ctx, []byte(`{"binary":"`+e.f.Bin+`"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	calls := e.f.Read().Calls
	if path := calls[len(calls)-1].Env["PATH"]; !slices.Contains(filepath.SplitList(path), dir) {
		t.Fatalf("Claude PATH %q missing %q", path, dir)
	}
}

// installingClaude models a shell PATH that changes after setup's first lookup.
type installingClaude struct {
	bin       string
	refreshes int
}

func (i *installingClaude) LookPath(name string) (string, error) {
	if name == "claude" && i.refreshes > 0 {
		return i.bin, nil
	}
	return "", os.ErrNotExist
}
func (i *installingClaude) PATH() string { return filepath.Dir(i.bin) }
func (i *installingClaude) Refresh()     { i.refreshes++ }

func TestCheckAndConnectRefreshMissingClaude(t *testing.T) {
	for _, action := range []string{claudecode.ActionCheck, claudecode.ActionConnect} {
		t.Run(action, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			if err := e.saveBinary(ctx, ""); err != nil {
				t.Fatal(err)
			}
			tools := &installingClaude{bin: e.f.Bin}
			e.opts.LookPath = nil
			built, err := claudecodesetup.Module.Compose(ctx, harness.Ports{
				Settings: e.ports.Settings(), Identity: e.ports, Install: e.local.Install,
				Tools: tools, Overrides: map[string]any{claudecode.Kind: e.opts},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(built.Close)
			st, err := built.Connector.Status(ctx, false)
			if err != nil || st.State != claudecodesetup.StateNotFound || tools.refreshes != 0 {
				t.Fatalf("initial status %+v, refreshes %d, error %v", st, tools.refreshes, err)
			}
			if _, err := built.Connector.Run(ctx, action, nil); err != nil {
				t.Fatal(err)
			}
			st, err = built.Connector.Status(ctx, false)
			if err != nil || st.Details.(claudecodesetup.Details).Binary != e.f.Bin || tools.refreshes != 1 {
				t.Fatalf("after %s: %+v, refreshes %d, error %v", action, st, tools.refreshes, err)
			}
		})
	}
}

// Each failed check says what to do; none creates a connection.
func TestConnectFailures(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	var conflict *db.ConflictError

	if err := e.saveBinary(ctx, filepath.Join(e.f.Home, "missing")); err != nil {
		t.Fatal(err)
	}
	s := e.service(t)
	if _, err := s.Connect(ctx); !errors.As(err, &conflict) || conflict.Code != claudecodesetup.CodeNotFound || !strings.Contains(conflict.Msg, "Check the Claude command") {
		t.Fatalf("missing command: %v", err)
	}
	if st := s.Status(ctx, false); st.State != claudecodesetup.StateNotFound || st.Fields[0].Value == "" {
		t.Fatalf("status %+v", st)
	}
	// Blank: PATH, then the tool dirs; nothing there.
	if err := s.Configure(ctx, []byte(`{"binary":null}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(ctx); !errors.As(err, &conflict) || !strings.Contains(conflict.Msg, "Install Claude Code") {
		t.Fatalf("default lookup: %v", err)
	}
	if err := s.Configure(ctx, []byte(`{"binary":"`+e.f.Bin+`"}`)); err != nil {
		t.Fatal(err)
	}

	e.f.Update(func(st *fakestate.State) { st.LoggedIn = false })
	if _, err := s.Connect(ctx); !errors.As(err, &conflict) || conflict.Code != claudecodesetup.CodeLoggedOut || !strings.Contains(conflict.Msg, "claude auth login") {
		t.Fatalf("logged out: %v", err)
	}
	e.f.Update(func(st *fakestate.State) { st.LoggedIn, st.HangVersion = true, true })
	e.opts.CheckTimeout = 300 * time.Millisecond // only here: the other checks must answer, however slowly
	s = e.service(t)
	if _, err := s.Connect(ctx); !errors.As(err, &conflict) || conflict.Code != claudecodesetup.CodeUnresponsive || !strings.Contains(conflict.Msg, "didn't answer") {
		t.Fatalf("hung: %v", err)
	}
	if id, _ := e.ports.Active(ctx, claudecode.Kind); id != 0 {
		t.Fatalf("a failed connect created connection %d", id)
	}
	if err := s.Configure(ctx, []byte(`{"other":1}`)); err == nil {
		t.Fatal("unknown setting accepted")
	}
}

// A connected Claude whose command went missing recovers when the Claude
// command is fixed: the adapter comes back and the status is connected
// again, without another Connect.
func TestConfigureRecoversAMissingCommand(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	s := e.service(t)
	if _, err := s.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	id := s.Summary().ConnectionID
	if err := s.Configure(ctx, []byte(`{"binary":"`+filepath.Join(e.f.Home, "missing")+`"}`)); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(ctx, true); st.State != claudecodesetup.StateNotFound || st.Connected || !st.Configured {
		t.Fatalf("missing command: %+v", st)
	}
	if _, ok := e.local.Adapter(id); ok {
		t.Fatal("adapter kept for a missing command")
	}
	if err := s.Configure(ctx, []byte(`{"binary":"`+e.f.Bin+`"}`)); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(ctx, true); st.State != claudecodesetup.StateConnected || !st.Connected {
		t.Fatalf("fixed command: %+v", st)
	}
	if _, ok := e.local.Adapter(id); !ok {
		t.Fatal("no adapter after the command was fixed")
	}
}

// The connector speaks the generic setup contract.
func TestConnector(t *testing.T) {
	e := newEnv(t)
	dataDir := t.TempDir()
	var hooks *claudecode.Hooks
	e.opts.NewAdapter = func(o claudecode.Options) execution.Adapter {
		hooks = o.Hooks
		return claudecode.New(o)
	}
	composed, err := claudecodesetup.Module.Compose(t.Context(), harness.Ports{
		Settings: e.ports.Settings(), Identity: e.ports, Install: e.local.Install,
		DataDir: dataDir, Overrides: map[string]any{claudecode.Kind: &e.opts},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(composed.Close)
	c := composed.Connector
	if _, err := c.Run(t.Context(), "pair", nil); err == nil {
		t.Fatal("unknown action ran")
	}
	if res, err := c.Run(t.Context(), claudecode.ActionConnect, []byte(`{}`)); err != nil || res.Message != "Connected to Claude Code." {
		t.Fatal(res, err)
	}
	st, err := c.Status(t.Context(), false)
	if err != nil || !st.Connected || st.Phase != harness.PhaseConnected ||
		!slices.ContainsFunc(st.Facts, func(f execution.Fact) bool { return f.ID == "events" && f.Value == "push" }) {
		t.Fatalf("connected status: %+v, %v", st, err)
	}
	if hooks == nil || hooks.SettingsPath() != filepath.Join(dataDir, "claude", claudecode.HooksFile) {
		t.Fatalf("hooks not configured under %s", dataDir)
	}
	sub := hooks.Subscribe()
	composed.Close()
	select {
	case <-sub.Done():
	default:
		t.Fatal("the hook subscription survived module close")
	}
}

func (e *env) saveBinary(ctx context.Context, bin string) error {
	patch, err := json.Marshal(map[string]string{"binary": bin})
	if err != nil {
		return err
	}
	return e.ports.Settings().Save(ctx, claudecode.Kind, patch)
}

func eventsOf(t *testing.T, st harness.Status) *claudecode.EventsStatus {
	t.Helper()
	d, ok := st.Details.(claudecodesetup.Details)
	if !ok {
		t.Fatalf("details %T", st.Details)
	}
	return d.Events
}

// Push starts with the first adapter: the connected status reports push
// (no hook yet, then the last one), the adapter launches with the hook
// settings, receives hooks and answers approvals (respond); disconnect
// ends its subscription and the status drops events.
func TestHookEventsStatus(t *testing.T) {
	e := newEnv(t)
	e.opts.StateDir = filepath.Join(t.TempDir(), "claude")
	ctx := t.Context()
	s := e.service(t)
	if ev := eventsOf(t, s.Status(ctx, true)); ev != nil {
		t.Fatalf("events before connect %+v", ev)
	}
	if _, err := s.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	ev := eventsOf(t, s.Status(ctx, false))
	if ev == nil || ev.Mode != claudecode.ModePush || ev.Reason != "" || ev.LastEventAt != nil {
		t.Fatalf("connected events %+v", ev)
	}
	id, _ := e.ports.Active(ctx, claudecode.Kind)
	installed, _ := e.local.Adapter(id)
	a, ok := installed.(*claudecode.Adapter)
	if !ok {
		t.Fatalf("adapter %T", installed)
	}
	if caps, _ := a.Features(ctx); !caps.Operations[execution.OpRespond].Available {
		t.Fatalf("respond %+v", caps.Operations[execution.OpRespond])
	}
	done := make(chan error, 1)
	go func() {
		done <- a.Events(ctx, func(context.Context, execution.Observation) error { return nil })
	}()
	o, err := a.Launch(ctx, execution.Intent{RequestID: "r", ConnectionID: id, Project: e.f.Workspace, Directory: e.f.Workspace, Prompt: "x"}, execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if args := e.f.Launches()[0].Args; !slices.Contains(args, filepath.Join(e.opts.StateDir, claudecode.HooksFile)) {
		t.Fatalf("launch args %q", args)
	}
	// Images go under the state dir (<data dir>/claude/images).
	img := execution.Intent{RequestID: "r-img", ConnectionID: id, Project: e.f.Workspace, Directory: e.f.Workspace, Prompt: "x",
		Images: []execution.Image{{Name: "a.png", MimeType: "image/png", Data: []byte("x")}}}
	if _, err := a.Launch(ctx, img, execution.Checkpoint{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.opts.StateDir, "images", "stage-r-img", "1-a.png")); err != nil {
		t.Fatalf("image file: %v", err)
	}
	if code := e.f.Hook(o.Session.ExternalSessionID, "Stop", nil); code != 204 {
		t.Fatal(code)
	}
	if ev := eventsOf(t, s.Status(ctx, false)); ev == nil || ev.LastEventAt == nil {
		t.Fatalf("after a hook %+v", ev)
	}
	if err := s.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the removed adapter still receives hooks")
	}
	if ev := eventsOf(t, s.Status(ctx, false)); ev != nil {
		t.Fatalf("events after disconnect %+v", ev)
	}
}

// Without a folder for the hook settings Stage follows sessions by polling
// and says why; approvals are answered in Claude Code.
func TestHookEventsPollingWithoutStateDir(t *testing.T) {
	e := newEnv(t)
	s := e.service(t)
	if _, err := s.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	ev := eventsOf(t, s.Status(t.Context(), false))
	if ev == nil || ev.Mode != claudecode.ModePolling || ev.Reason != "Stage has no folder for its Claude Code hook settings. It checks Claude Code every few seconds instead." {
		t.Fatalf("events %+v", ev)
	}
	id, _ := e.ports.Active(t.Context(), claudecode.Kind)
	a, _ := e.local.Adapter(id)
	caps, _ := a.Features(t.Context())
	if caps.Operations[execution.OpRespond].Available {
		t.Fatal("respond without hooks")
	}
	if caps.Operations["images"].Available {
		t.Fatal("images without a folder")
	}
}

// The status reports Claude Desktop on the machine that runs Claude Code
// (a worker's own when it hosts the setup): available, why not, or nothing
// where Claude Desktop can't exist.
func TestDesktopFact(t *testing.T) {
	for _, c := range []struct {
		name     string
		platform string
		host     string
		method   string
		version  string
		want     string
	}{
		{name: "mac ready", platform: "darwin/arm64", want: "Available"},
		{name: "mac without the app", platform: "darwin/arm64", host: "Not installed where Claude Code runs.", want: "Not installed where Claude Code runs."},
		{name: "api key login", platform: "windows/amd64", method: "api_key", want: "Needs a claude.ai login."},
		{name: "arm windows", platform: "windows/arm64", version: "2.1.334", want: "Available"},
		{name: "arm windows old claude", platform: "windows/arm64", want: "Needs Claude Code 2.1.334 or later."},
		{name: "linux ready", platform: "linux/amd64", version: "2.1.335", want: "Available"},
		{name: "linux old claude", platform: "linux/arm64", want: "Needs Claude Code 2.1.335 or later."},
		{name: "linux without a display", platform: "linux/amd64", version: "2.1.335", host: "Needs a graphical desktop session where Claude Code runs.", want: "Needs a graphical desktop session where Claude Code runs."},
		{name: "linux in docker", platform: "linux/amd64", version: "2.1.335", host: "Not available in Docker.", want: "Not available in Docker."},
		{name: "32-bit linux", platform: "linux/386", version: "2.1.335"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.f.Update(func(s *fakestate.State) {
				s.AuthMethod = c.method
				if c.version != "" {
					s.Version = c.version
				}
			})
			e.opts.Platform = c.platform
			e.opts.DesktopHost = func() claudecode.DesktopHost { return claudecode.DesktopHost{Reason: c.host} }
			st := e.service(t).Status(t.Context(), true)
			i := slices.IndexFunc(st.Facts, func(f execution.Fact) bool { return f.ID == "desktop" })
			if c.want == "" {
				if i >= 0 {
					t.Fatalf("fact %+v", st.Facts[i])
				}
				return
			}
			if i < 0 || st.Facts[i].Label != "Claude Desktop" || st.Facts[i].Value != c.want {
				t.Fatalf("facts %+v", st.Facts)
			}
		})
	}
}
