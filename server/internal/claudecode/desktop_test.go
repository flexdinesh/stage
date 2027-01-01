package claudecode_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest/fakestate"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// desktopOptions are the fake's adapter options on a Mac with a state
// folder and Claude Desktop installed: handoff is supported (claude.ai
// login, 2.1.332).
func desktopOptions(f *claudetest.Fake) claudecode.Options {
	o := f.Options(conn)
	o.StateDir = filepath.Join(f.Home, "stage-claude")
	o.Platform = "darwin/arm64"
	o.DesktopHost = hostWith("")
	return o
}

// hostWith is a machine check that finds reason ("": ready).
func hostWith(reason string) func() claudecode.DesktopHost {
	return func() claudecode.DesktopHost { return claudecode.DesktopHost{Reason: reason} }
}

func desktopIntent(f *claudetest.Fake, req string) execution.Intent {
	in := intent(f, req)
	in.Config.Options = append(in.Config.Options, execution.ModelOption{ID: "continueIn", Value: execution.StringValue("desktop")})
	return in
}

// cliIntent continues in the CLI (Desktop is the default where ready).
func cliIntent(f *claudetest.Fake, req string) execution.Intent {
	in := intent(f, req)
	in.Config.Options = append(in.Config.Options, execution.ModelOption{ID: "continueIn", Value: execution.StringValue("cli")})
	return in
}

// desktopCalls are the fake's `--desktop` calls.
func desktopCalls(f *claudetest.Fake) []fakestate.Call {
	var out []fakestate.Call
	for _, c := range f.Read().Calls {
		if len(c.Args) > 0 && c.Args[0] == "--desktop" {
			out = append(out, c)
		}
	}
	return out
}

func continueFact(o execution.Observation) (execution.Fact, bool) {
	i := slices.IndexFunc(o.Facts, func(f execution.Fact) bool { return f.ID == "continueIn" })
	if i < 0 {
		return execution.Fact{}, false
	}
	return o.Facts[i], true
}

func openState(o execution.Observation) (execution.ActionState, bool) {
	i := slices.IndexFunc(o.Actions, func(s execution.ActionState) bool { return s.ID == claudecode.ActionOpenDesktop })
	if i < 0 {
		return execution.ActionState{}, false
	}
	return o.Actions[i], true
}

// waitFor polls cond until it holds or 5 seconds pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func observe(t *testing.T, a *claudecode.Adapter, ref execution.SessionRef) execution.Observation {
	t.Helper()
	o, err := a.Observe(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// Where Claude Desktop can exist (macOS, x64 or Arm Windows, x64 or Arm
// Linux, with a state folder) the Continue in option is declared, fixed (no
// harness setting), with a note on Desktop. Desktop is its default once
// ready (the machine's preconditions, a claude.ai login, the platform's
// minimum Claude Code); otherwise the CLI is, and Desktop is unavailable
// with the reason. The Move session to Claude Desktop action exists only once
// ready.
func TestDesktopDeclaredOnlyWhereSupported(t *testing.T) {
	cases := []struct {
		name     string
		platform string
		method   string
		version  string
		host     string
		noState  bool
		declared bool
		reason   string
	}{
		{name: "mac", platform: "darwin/arm64", declared: true},
		{name: "x64 windows", platform: "windows/amd64", declared: true},
		{name: "arm windows", platform: "windows/arm64", version: "2.1.334", declared: true},
		{name: "arm windows old claude", platform: "windows/arm64", version: "2.1.333", declared: true, reason: "Needs Claude Code 2.1.334 or later."},
		{name: "x64 linux", platform: "linux/amd64", version: "2.1.335", declared: true},
		{name: "arm linux", platform: "linux/arm64", version: "2.1.336", declared: true},
		{name: "linux old claude", platform: "linux/amd64", declared: true, reason: "Needs Claude Code 2.1.335 or later."},
		{name: "linux without a display", platform: "linux/amd64", version: "2.1.335", host: "Needs a graphical desktop session where Claude Code runs.", declared: true, reason: "Needs a graphical desktop session where Claude Code runs."},
		{name: "linux over ssh", platform: "linux/arm64", version: "2.1.335", host: "Not available over SSH.", declared: true, reason: "Not available over SSH."},
		{name: "32-bit linux", platform: "linux/386", version: "2.1.335"},
		{name: "32-bit windows", platform: "windows/386"},
		{name: "freebsd", platform: "freebsd/amd64", version: "2.1.335"},
		{name: "no state folder", platform: "darwin/arm64", noState: true},
		{name: "no app", platform: "darwin/arm64", host: "Not installed where Claude Code runs.", declared: true, reason: "Not installed where Claude Code runs."},
		{name: "api key login", platform: "darwin/arm64", method: "api_key", declared: true, reason: "Needs a claude.ai login."},
		{name: "old claude", platform: "darwin/arm64", version: "2.1.284", declared: true, reason: "Needs Claude Code 2.1.285 or later."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := claudetest.New(t)
			f.Update(func(s *fakestate.State) {
				s.AuthMethod = c.method
				if c.version != "" {
					s.Version = c.version
				}
			})
			o := desktopOptions(f)
			o.Platform = c.platform
			if c.noState {
				o.StateDir = ""
			}
			if c.host != "" {
				o.DesktopHost = hostWith(c.host)
			}
			a := claudecode.New(o)
			base, err := a.Features(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := base.Valid(); err != nil {
				t.Fatal(err)
			}
			// Task sessions read the workspace-scoped declarations.
			scoped, err := a.FeaturesForWorkspace(t.Context(), f.Home, f.Home)
			if err != nil {
				t.Fatal(err)
			}
			if err := execution.ScopedActions(base.Actions, scoped.Actions); err != nil {
				t.Fatal(err)
			}
			ready := c.declared && c.reason == ""
			for name, caps := range map[string]execution.Capabilities{"Features": base, "FeaturesForWorkspace": scoped} {
				i := slices.IndexFunc(caps.Options, func(o execution.Option) bool { return o.ID == "continueIn" })
				j := slices.IndexFunc(caps.Actions, func(a execution.Action) bool { return a.ID == claudecode.ActionOpenDesktop })
				if (i >= 0) != c.declared || (j >= 0) != ready {
					t.Fatalf("%s: option at %d, action at %d, want option %v, action %v", name, i, j, c.declared, ready)
				}
				wantsDesktop := execution.Config{Options: []execution.ModelOption{{ID: "continueIn", Value: execution.StringValue("desktop")}}}
				if err := caps.ValidateConfig(wantsDesktop); (err == nil) != ready {
					t.Fatalf("%s: ValidateConfig(desktop) = %v, want accepted %v", name, err, ready)
				}
				if !c.declared {
					continue
				}
				opt := caps.Options[i]
				want := "desktop"
				if !ready {
					want = "cli"
				}
				if opt.Label != "Continue in" || !opt.Fixed || opt.Default == nil || opt.Default.Str != want || opt.ValueLabels["cli"] != "Claude Code CLI" || opt.ValueLabels["desktop"] != "Claude Desktop" {
					t.Fatalf("%s: option %+v", name, opt)
				}
				if !strings.Contains(opt.ValueNotes["desktop"], "starts it in the Claude Code CLI") {
					t.Fatalf("%s: desktop note %q", name, opt.ValueNotes["desktop"])
				}
				if got := opt.UnavailableValues["desktop"]; got != c.reason {
					t.Fatalf("%s: desktop unavailable %q, want %q", name, got, c.reason)
				}
				if !ready {
					continue
				}
				act := caps.Actions[j]
				if act.Label != "Move session to Claude Desktop" || act.Target != execution.TargetSession || act.Confirm != "" || !act.Allows(execution.CallerUser) || act.Allows(execution.CallerAgent) || !act.Availability.Available {
					t.Fatalf("%s: action %+v", name, act)
				}
			}
		})
	}
}

// A machine where Desktop is declared but not ready rejects a launch that
// asks for it with the reason; nothing runs.
func TestDesktopLaunchRejectedWhenNotReady(t *testing.T) {
	f := claudetest.New(t)
	o := desktopOptions(f)
	o.DesktopHost = hostWith("Not installed where Claude Code runs.")
	_, err := claudecode.New(o).Launch(t.Context(), desktopIntent(f, "req-noapp"), execution.Checkpoint{}, nil)
	var rejected *execution.Rejected
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Reason, "Not installed where Claude Code runs.") {
		t.Fatalf("launch: %v", err)
	}
	if n := len(f.Launches()); n != 0 {
		t.Fatalf("%d launches ran", n)
	}
}

// Where Desktop is ready it is the default: a launch that leaves Continue
// in out hands off like one that chose Desktop; choosing the CLI does not.
func TestDesktopIsTheDefaultWhereReady(t *testing.T) {
	for _, c := range []struct {
		name   string
		choose string
		want   bool
	}{{name: "omitted", want: true}, {name: "cli", choose: "cli"}} {
		t.Run(c.name, func(t *testing.T) {
			f := claudetest.New(t)
			a := claudecode.New(desktopOptions(f))
			in := intent(f, "req-default-"+c.name)
			if c.choose != "" {
				in.Config.Options = append(in.Config.Options, execution.ModelOption{ID: "continueIn", Value: execution.StringValue(c.choose)})
			}
			o, err := a.Launch(t.Context(), in, execution.Checkpoint{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			fact, ok := continueFact(observe(t, a, o.Session))
			if ok != c.want || (ok && fact.Value != "Claude Desktop after this turn") {
				t.Fatalf("continueIn fact %+v (present %v), want present %v", fact, ok, c.want)
			}
		})
	}
}

// A machine without Claude Desktop handoff rejects a launch that asks to
// continue there; nothing runs.
func TestDesktopLaunchRejectedWhereUnsupported(t *testing.T) {
	f := claudetest.New(t)
	o := desktopOptions(f)
	o.Platform = "freebsd/amd64"
	_, err := claudecode.New(o).Launch(t.Context(), desktopIntent(f, "req-freebsd"), execution.Checkpoint{}, nil)
	var rejected *execution.Rejected
	if !errors.As(err, &rejected) {
		t.Fatalf("launch: %v", err)
	}
	if n := len(f.Launches()); n != 0 {
		t.Fatalf("%d launches ran", n)
	}
}

// A launch that continues in Claude Desktop starts as a background session
// with the usual flags, reads "after this turn" while it runs, and is
// handed off once its turn ends: the live process stopped first, then
// `claude --desktop --resume <uuid>` in its folder, exactly once. Then it
// reads Claude Desktop, resumes there, and takes no message from Stage.
func TestDesktopLaunchHandsOffAfterFirstTurn(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	o, err := a.Launch(t.Context(), desktopIntent(f, "req-desktop"), execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref, id := o.Session, o.Session.ExternalSessionID
	if args := f.Launches()[0].Args; args[0] != "--bg" || slices.Contains(args, "--desktop") {
		t.Fatalf("launch %q", args)
	}

	running := observe(t, a, ref)
	if fact, ok := continueFact(running); !ok || fact.Value != "Claude Desktop after this turn" || fact.Label != "Continue in" {
		t.Fatalf("running facts %+v", running.Facts)
	}
	// Mid-turn the user may move it now (confirmed); Stage never does.
	if st, ok := openState(running); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("running action state %+v", running.Actions)
	}
	if n := len(desktopCalls(f)); n != 0 {
		t.Fatalf("handed off mid-turn: %d calls", n)
	}

	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	short := f.Session(id).ID
	probe, err := a.Observe(execution.WithSessionReadMode(t.Context(), execution.SessionReadProposal), ref)
	if err != nil || probe.Active || probe.Reply != nil || len(desktopCalls(f)) != 0 {
		t.Fatal("proposal check advanced the handoff or returned a finished turn")
	}
	observe(t, a, ref)
	waitFor(t, "the handoff", func() bool {
		got := observe(t, a, ref)
		fact, ok := continueFact(got)
		return ok && fact.Value == "Claude Desktop"
	})
	calls := f.Read().Calls
	stopAt := slices.IndexFunc(calls, func(c fakestate.Call) bool { return slices.Equal(c.Args, []string{"stop", short}) })
	openAt := slices.IndexFunc(calls, func(c fakestate.Call) bool { return len(c.Args) > 0 && c.Args[0] == "--desktop" })
	if stopAt < 0 || openAt < stopAt {
		t.Fatalf("stop at %d, desktop at %d", stopAt, openAt)
	}
	if want := []string{"--desktop", "--resume", id}; !slices.Equal(calls[openAt].Args, want) || calls[openAt].Dir != f.Workspace {
		t.Fatalf("desktop %q in %s", calls[openAt].Args, calls[openAt].Dir)
	}
	if got := f.Read().Desktop; !slices.Equal(got, []string{id}) {
		t.Fatalf("opened in Desktop: %v", got)
	}

	handed := observe(t, a, ref)
	if handed.Links.Command != "claude --desktop --resume "+id {
		t.Fatalf("links %+v", handed.Links)
	}
	if _, ok := openState(handed); ok {
		t.Fatalf("reopen blocked: %+v", handed.Actions)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(desktopCalls(f)); n != 1 {
		t.Fatalf("%d desktop calls", n)
	}
	for _, d := range []execution.Delivery{"", execution.DeliverySteer, execution.DeliveryQueue} {
		var busy *execution.Busy
		if err := a.Send(t.Context(), ref, execution.Message{Text: "more", Delivery: d}); !errors.As(err, &busy) || busy.Reason != "This session continues in Claude Desktop; reply there." {
			t.Fatalf("send %q after handoff: %v", d, err)
		}
	}
	if n := len(resumes(f)); n != 0 {
		t.Fatalf("%d resumes after handoff", n)
	}

	// A restarted Stage still knows the session moved.
	again := claudecode.New(desktopOptions(f))
	if got := observe(t, again, ref); got.Links.Command != "claude --desktop --resume "+id {
		t.Fatalf("after restart links %+v", got.Links)
	}
}

// A handoff that fails keeps the session in the CLI with the reason as a
// warning, is not retried, and leaves Send working.
func TestDesktopHandoffFailureStaysInCLI(t *testing.T) {
	f := claudetest.New(t)
	f.Update(func(s *fakestate.State) { s.DesktopMissing = true })
	a := claudecode.New(desktopOptions(f))
	o, err := a.Launch(t.Context(), desktopIntent(f, "req-missing"), execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref, id := o.Session, o.Session.ExternalSessionID
	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	observe(t, a, ref)
	var fact execution.Fact
	waitFor(t, "the failed handoff", func() bool {
		var ok bool
		fact, ok = continueFact(observe(t, a, ref))
		return ok && fact.Tone == execution.ToneWarn
	})
	if !strings.HasPrefix(fact.Value, "Couldn't move to Claude Desktop: ") || !strings.Contains(fact.Value, "isn't installed") {
		t.Fatalf("fact %+v", fact)
	}
	got := observe(t, a, ref)
	if !strings.HasPrefix(got.Links.Command, "claude attach ") {
		t.Fatalf("links %+v", got.Links)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(desktopCalls(f)); n != 1 {
		t.Fatalf("retried: %d desktop calls", n)
	}
	if got.Operations != nil {
		t.Fatalf("failed handoff operations %+v", got.Operations)
	}
	if err := a.Send(t.Context(), ref, execution.Message{Text: "carry on"}); err != nil {
		t.Fatalf("send after failed handoff: %v", err)
	}
}

// Move session to Claude Desktop opens a session whose turn is over with no
// confirmation; while it runs or waits it needs one (it interrupts), and
// opening again just reopens it.
func TestOpenDesktopAction(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	o, err := a.Launch(t.Context(), cliIntent(f, "req-open"), execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref, id := o.Session, o.Session.ExternalSessionID
	if _, ok := continueFact(observe(t, a, ref)); ok {
		t.Fatal("a CLI launch reads a handoff")
	}
	act := func() (execution.ActionResult, error) {
		return a.Act(t.Context(), execution.ActionRequest{ID: claudecode.ActionOpenDesktop, Target: execution.TargetSession, Session: &ref})
	}
	var invalid *execution.Invalid
	if _, err := act(); !errors.As(err, &invalid) || invalid.Reason != "Confirm before running Move session to Claude Desktop: "+moveConfirm {
		t.Fatalf("act while running: %v", err)
	}
	f.SetState(id, "blocked", "waiting", "permission prompt")
	if st, ok := openState(observe(t, a, ref)); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("waiting action state %+v", st)
	}
	if _, err := act(); !errors.As(err, &invalid) {
		t.Fatalf("act while waiting: %v", err)
	}
	if n := len(desktopCalls(f)); n != 0 {
		t.Fatalf("%d desktop calls while busy", n)
	}

	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	res, err := act()
	if err != nil || res.Message != "The session is in Claude Desktop. Reply there; Stage keeps following it." {
		t.Fatalf("act: %+v %v", res, err)
	}
	opened := observe(t, a, ref)
	if fact, ok := continueFact(opened); !ok || fact.Value != "Claude Desktop" {
		t.Fatalf("facts after open: %+v", fact)
	}
	if _, ok := openState(opened); ok {
		t.Fatalf("open session action state %+v", opened.Actions)
	}
	if _, err := act(); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := f.Read().Desktop; !slices.Equal(got, []string{id, id}) {
		t.Fatalf("opened in Desktop: %v", got)
	}
}

// A refused open reports Claude's reason and changes nothing.
func TestOpenDesktopActionFailure(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	o, err := a.Launch(t.Context(), cliIntent(f, "req-refused"), execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref, id := o.Session, o.Session.ExternalSessionID
	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	f.Update(func(s *fakestate.State) { s.DesktopFail = "Couldn't open Claude Desktop" })
	_, err = a.Act(t.Context(), execution.ActionRequest{ID: claudecode.ActionOpenDesktop, Target: execution.TargetSession, Session: &ref})
	if !errors.Is(err, execution.ErrUnavailable) || !strings.Contains(err.Error(), "Couldn't open Claude Desktop") {
		t.Fatalf("act: %v", err)
	}
	if _, ok := continueFact(observe(t, a, ref)); ok {
		t.Fatal("a refused open recorded a handoff")
	}
}

// An uncertain launch found by its marker still continues in Claude
// Desktop.
func TestDesktopCorrelateMarksHandoff(t *testing.T) {
	f := claudetest.New(t)
	f.Update(func(s *fakestate.State) { s.Launch = fakestate.CrashAfterCreate })
	a := claudecode.New(desktopOptions(f))
	in := desktopIntent(f, "req-crash")
	if _, err := a.Launch(t.Context(), in, execution.Checkpoint{}, nil); err == nil {
		t.Fatal("crashed launch succeeded")
	}
	o, err := a.Correlate(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if fact, ok := continueFact(o); !ok || fact.Value != "Claude Desktop after this turn" {
		t.Fatalf("facts %+v", o.Facts)
	}
}
