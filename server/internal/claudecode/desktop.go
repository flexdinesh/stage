package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// Claude Desktop handoff: `claude --desktop --resume <uuid>` moves a session
// into Claude Desktop (macOS and x64 Windows, the app installed, a
// claude.ai login, Claude Code 2.1.285 or later). The CLI can't start a Desktop session with a prompt,
// so a launch that continues in Desktop starts as a background session and
// is handed off when its first turn ends. Markers under the adapter's state
// folder record each session's handoff, so it survives a Stage restart.

// optionContinueIn is the launch option that picks where a session
// continues; ActionOpenDesktop the session action that opens one in Claude
// Desktop.
const (
	optionContinueIn  = "continueIn"
	continueCLI       = "cli"
	continueDesktop   = "desktop"
	ActionOpenDesktop = "openDesktop"
)

// desktopMinVersion is the first Claude Code with `--desktop --resume`.
var desktopMinVersion = [3]int{2, 1, 285}

// versionTTL is how long a read `claude --version` is reused.
const versionTTL = 5 * time.Minute

// Handoff copy.
const (
	desktopRunning     = "Running. Open it in Claude Desktop when the turn ends."
	desktopWaiting     = "Waiting on a permission prompt or question. Answer it first."
	desktopInteractive = "This Claude session runs in a terminal or another app."
	desktopOpened      = "Opened in Claude Desktop. Reply there; Stage keeps following it."
	busyDesktop        = "This session continues in Claude Desktop; reply there."
)

// Handoff states (marker file prefixes).
const (
	handoffNone    = ""
	handoffPending = "pending"
	handoffOpen    = "open"
	handoffFailed  = "failed"
)

// Claude Desktop preconditions (an unmet one disables the Desktop choice),
// and the note on what a Desktop launch does.
const (
	desktopNotInstalled = "Not installed where Claude Code runs."
	desktopNeedsLogin   = "Needs a claude.ai login."
	desktopNeedsVersion = "Needs Claude Code 2.1.285 or later."
	desktopNote         = "Claude Code can't start a session in Claude Desktop. Stage starts it in the Claude Code CLI and moves it to Claude Desktop when the first turn ends."
)

// desktopPlatform reports whether Claude Desktop handoff exists on
// platform (GOOS/GOARCH).
func desktopPlatform(platform string) bool {
	return strings.HasPrefix(platform, "darwin/") || platform == "windows/amd64"
}

// DesktopReadiness reports whether Claude Desktop can exist on platform
// (GOOS/GOARCH) and, where it can, the first unmet precondition for
// handing a session to it ("": ready): the app installed, a claude.ai
// login, Claude Code 2.1.285 or later.
func DesktopReadiness(platform, authMethod, version string, appInstalled bool) (bool, string) {
	switch {
	case !desktopPlatform(platform):
		return false, ""
	case !appInstalled:
		return true, desktopNotInstalled
	case authMethod != "claude.ai":
		return true, desktopNeedsLogin
	case !versionAtLeast(version, desktopMinVersion):
		return true, desktopNeedsVersion
	}
	return true, ""
}

// DesktopAppInstalled reports whether the Claude Desktop app is installed
// for the user with home and environment getenv: Claude.app in
// /Applications or ~/Applications on macOS; on Windows its per-user
// install (%LOCALAPPDATA%\AnthropicClaude\claude.exe) or its registered
// claude:// protocol. Elsewhere it never is.
func DesktopAppInstalled(platform, home string, getenv func(string) string) bool {
	switch {
	case strings.HasPrefix(platform, "darwin/"):
		for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
			if fi, err := os.Stat(filepath.Join(dir, "Claude.app")); err == nil && fi.IsDir() {
				return true
			}
		}
	case strings.HasPrefix(platform, "windows/"):
		if local := getenv("LOCALAPPDATA"); local != "" {
			if fi, err := os.Stat(filepath.Join(local, "AnthropicClaude", "claude.exe")); err == nil && !fi.IsDir() {
				return true
			}
		}
		if runtime.GOOS == "windows" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, "reg", "query", `HKCU\Software\Classes\claude`).Run() == nil
		}
	}
	return false
}

// desktopReadiness: whether Claude Desktop handoff can exist here (the
// platform and a state folder) and why it can't run now ("": it can).
func (a *Adapter) desktopReadiness(ctx context.Context) (bool, string) {
	if a.desktopDir == "" || !desktopPlatform(a.platform) {
		return false, ""
	}
	method := ""
	if au, err := a.authStatus(ctx, false); err == nil {
		method = au.AuthMethod
	}
	v, err := a.cliVersion(ctx)
	if err != nil {
		v = ""
	}
	return DesktopReadiness(a.platform, method, v, a.desktopAppInstalled())
}

// desktopAppInstalled reuses the app check within versionTTL.
func (a *Adapter) desktopAppInstalled() bool {
	a.versionMu.Lock()
	defer a.versionMu.Unlock()
	if !a.appAt.IsZero() && a.now().Sub(a.appAt) < versionTTL {
		return a.appInstalled
	}
	if a.appCheck != nil {
		a.appInstalled = a.appCheck()
	} else {
		a.appInstalled = DesktopAppInstalled(a.platform, a.cli.claudeHome(), a.cli.getenv)
	}
	a.appAt = a.now()
	return a.appInstalled
}

// cliVersion reuses the read version within versionTTL.
func (a *Adapter) cliVersion(ctx context.Context) (string, error) {
	a.versionMu.Lock()
	defer a.versionMu.Unlock()
	if !a.versionAt.IsZero() && a.now().Sub(a.versionAt) < versionTTL {
		return a.version, a.versionErr
	}
	call, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	v, err := ReadVersion(call, a.cli)
	if err != nil && ctx.Err() != nil {
		return v, err
	}
	a.version, a.versionErr, a.versionAt = v, err, a.now()
	return v, err
}

// versionAtLeast compares a dotted version ("2.1.332") with min; an
// unparsable one is not.
func versionAtLeast(v string, min [3]int) bool {
	parts := strings.Split(v, ".")
	if len(parts) < 3 {
		return false
	}
	for i := range 3 {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return false
		}
		if n != min[i] {
			return n > min[i]
		}
	}
	return true
}

// continueInOption is the Continue in option: Claude Desktop by default
// where it is ready, else the CLI with Desktop unavailable for reason.
func continueInOption(reason string) execution.Option {
	def := execution.StringValue(continueDesktop)
	var unavailable map[string]string
	if reason != "" {
		def = execution.StringValue(continueCLI)
		unavailable = map[string]string{continueDesktop: reason}
	}
	return execution.Option{
		ID: optionContinueIn, Kind: execution.OptionChoice, Label: "Continue in",
		Values:            []execution.OptionValue{execution.StringValue(continueCLI), execution.StringValue(continueDesktop)},
		ValueLabels:       map[string]string{continueCLI: "Claude Code CLI", continueDesktop: "Claude Desktop"},
		ValueNotes:        map[string]string{continueDesktop: desktopNote},
		UnavailableValues: unavailable,
		Default:           &def,
		Fixed:             true,
	}
}

func openDesktopAction() execution.Action {
	return execution.Action{
		ID: ActionOpenDesktop, Label: "Open in Claude Desktop", Target: execution.TargetSession,
		Callers: []execution.Caller{execution.CallerUser}, Availability: available,
	}
}

// wantsDesktop: a launch with config c continues in Claude Desktop, chosen
// or by default (Continue in declared and ready).
func (a *Adapter) wantsDesktop(ctx context.Context, c execution.Config) bool {
	ok, reason := a.desktopReadiness(ctx)
	if !ok {
		return false
	}
	v, set := continueInOption(reason).Value(c)
	return set && !v.IsBool && v.Str == continueDesktop
}

func (a *Adapter) handoffMarker(state, id string) string {
	return filepath.Join(a.desktopDir, state+"-"+id)
}

// handoff is session id's handoff state, and the reason a failed one
// failed.
func (a *Adapter) handoff(id string) (string, string) {
	if a.desktopDir == "" || !validUUID(id) {
		return handoffNone, ""
	}
	for _, state := range []string{handoffOpen, handoffFailed, handoffPending} {
		b, err := os.ReadFile(a.handoffMarker(state, id))
		if err == nil {
			return state, strings.TrimSpace(string(b))
		}
	}
	return handoffNone, ""
}

// setHandoff records state (with reason) for session id and drops its
// other markers.
func (a *Adapter) setHandoff(id, state, reason string) error {
	if a.desktopDir == "" || !validUUID(id) {
		return errors.New("Stage has no folder for Claude Desktop handoffs on this machine")
	}
	if err := os.MkdirAll(a.desktopDir, 0o700); err != nil {
		return err
	}
	if err := writeFile0600(a.desktopDir, a.handoffMarker(state, id), []byte(reason)); err != nil {
		return err
	}
	for _, other := range []string{handoffPending, handoffOpen, handoffFailed} {
		if other == state {
			continue
		}
		if err := os.Remove(a.handoffMarker(other, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// markDesktop records a launch that continues in Claude Desktop, unless
// its session was already handed off or failed.
func (a *Adapter) markDesktop(ctx context.Context, in execution.Intent, id string) {
	if !a.wantsDesktop(ctx, in.Config) {
		return
	}
	if state, _ := a.handoff(id); state != handoffNone {
		return
	}
	if err := a.setHandoff(id, handoffPending, ""); err != nil {
		a.log.Warn("claude: record desktop handoff", "session", id, "err", err)
	}
}

// desktopBlock is why session s can't move to Claude Desktop now ("": it
// can). A session already there can always be opened again.
func (a *Adapter) desktopBlock(s session) string {
	if state, _ := a.handoff(s.id); state == handoffOpen {
		return ""
	}
	switch {
	case !s.listed:
		return ""
	case !s.entry.Background():
		if s.entry.PID > 0 {
			return desktopInteractive
		}
		return ""
	}
	switch s.entry.State {
	case "working":
		if !s.idleAfterTurn() {
			return desktopRunning
		}
	case "blocked":
		if s.entry.Status == "waiting" || s.entry.WaitingFor != "" || !s.hasLog || !s.transcript.TurnOver {
			return desktopWaiting
		}
	}
	return ""
}

// openInDesktop moves session s into Claude Desktop: a background session's
// live process (its turn over) is stopped first, since Claude doesn't move
// a session still running in the background.
func (a *Adapter) openInDesktop(ctx context.Context, s session) error {
	defer a.roster.invalidate()
	if s.listed && s.entry.Background() && s.entry.PID > 0 {
		if err := a.stopForWake(ctx, s.entry.ID, s.entry.PID); err != nil {
			return err
		}
	}
	dir := s.cwd()
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		dir = ""
	}
	call, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := a.cli.Run(call, dir, "--desktop", "--resume", s.id)
	if err != nil {
		return fmt.Errorf("claude --desktop: %w", err)
	}
	if res.Code != 0 {
		return exitError("--desktop", res)
	}
	if out := res.Stdout + res.Stderr; !strings.Contains(out, "Opening session") {
		return fmt.Errorf("claude --desktop didn't open the session: %s", excerpt(out))
	}
	return nil
}

// continueInDesktop hands a pending session off once its turn is over, in
// the background (one handoff per session at a time). A failure keeps it
// in the CLI with the reason; it is not retried.
func (a *Adapter) continueInDesktop(s session) {
	if state, _ := a.handoff(s.id); state != handoffPending || a.desktopBlock(s) != "" {
		return
	}
	a.handingMu.Lock()
	if a.handing[s.id] {
		a.handingMu.Unlock()
		return
	}
	a.handing[s.id] = true
	a.handingMu.Unlock()
	go func() {
		defer func() {
			a.handingMu.Lock()
			delete(a.handing, s.id)
			a.handingMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		state, reason := handoffOpen, ""
		if err := a.openInDesktop(ctx, s); err != nil {
			state, reason = handoffFailed, err.Error()
			a.log.Warn("claude: hand off to Claude Desktop", "session", s.id, "err", err)
		}
		if err := a.setHandoff(s.id, state, reason); err != nil {
			a.log.Warn("claude: record desktop handoff", "session", s.id, "err", err)
		}
	}()
}

// desktopView adds the session's handoff to its observation: where it
// continues, and whether it can be opened in Claude Desktop now.
func (a *Adapter) desktopView(o *execution.Observation, s session) {
	if a.desktopDir == "" {
		return
	}
	state, reason := a.handoff(s.id)
	switch state {
	case handoffPending:
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: "Claude Desktop after this turn"})
	case handoffOpen:
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: "Claude Desktop"})
	case handoffFailed:
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: "Couldn't open in Claude Desktop: " + reason, Tone: execution.ToneWarn})
	}
	if block := a.desktopBlock(s); block != "" {
		o.Actions = append(o.Actions, execution.ActionState{ID: ActionOpenDesktop, Availability: execution.Availability{Reason: block}})
	}
}

// actOpenDesktop runs the open-in-Claude-Desktop action on a session.
func (a *Adapter) actOpenDesktop(ctx context.Context, r execution.ActionRequest) (execution.ActionResult, error) {
	if r.Session == nil || r.Session.ConnectionID != a.conn {
		return execution.ActionResult{}, &execution.Invalid{Reason: "Open in Claude Desktop applies to a session on this connection."}
	}
	if ok, reason := a.desktopReadiness(ctx); !ok || reason != "" {
		if reason == "" {
			reason = "Needs macOS or x64 Windows."
		}
		return execution.ActionResult{}, fmt.Errorf("%w: Claude Desktop: %s", execution.ErrUnavailable, reason)
	}
	s, err := a.read(ctx, r.Session.ExternalSessionID, true)
	if err != nil {
		return execution.ActionResult{}, err
	}
	if block := a.desktopBlock(s); block != "" {
		return execution.ActionResult{}, &execution.Busy{Reason: block}
	}
	if err := a.openInDesktop(ctx, s); err != nil {
		return execution.ActionResult{}, err
	}
	if err := a.setHandoff(s.id, handoffOpen, ""); err != nil {
		a.log.Warn("claude: record desktop handoff", "session", s.id, "err", err)
	}
	return execution.ActionResult{Message: desktopOpened}, nil
}
