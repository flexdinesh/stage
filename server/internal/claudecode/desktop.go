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
//
// A first turn that stops on a permission prompt or question would never
// end, so a session waiting on a prompt whose PermissionRequest hook Stage
// holds is parked, once: Stage denies the prompt with parkMessage, which
// Claude reads as the tool's result (ADR 0005 E11, E13), and the model ends
// its turn restating what it needs. The handoff then runs as usual, and
// the user's first message in Claude Desktop answers it (nothing can send
// a prompt into a Desktop session).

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

// parkTimeout is how long a parked session may take to end its turn
// before the handoff gives up (Options.DesktopParkTimeout).
const parkTimeout = 2 * time.Minute

// parkMessage denies the prompt a parked session waits on; Claude reads it
// as the tool's result.
const parkMessage = "Stage is moving this session to Claude Desktop for the user. Don't retry this tool or ask again now. " +
	"End your turn right away with a short reply that restates the question you wanted to ask, or the action you need approved and why, " +
	"so the user's next message in Claude Desktop answers it."

// Handoff copy.
const (
	desktopRunning     = "Running. Open it in Claude Desktop when the turn ends."
	desktopWaiting     = "Waiting on a permission prompt or question. Answer it first."
	desktopInteractive = "This Claude session runs in a terminal or another app."
	desktopOpened      = "Opened in Claude Desktop. Reply there; Stage keeps following it."
	busyDesktop        = "This session continues in Claude Desktop; reply there."
	// A park: the fact, the action's result and its reasons while parked.
	desktopMoving        = "Moving to Claude Desktop"
	desktopParked        = "Moving to Claude Desktop. Claude ends its turn and restates what it needs; answer it there."
	desktopAnsweredFirst = "The prompt was answered first. The session moves to Claude Desktop when the turn ends."
	desktopParking       = "Moving to Claude Desktop once Claude ends its turn."
	desktopAskedAgain    = "Claude asked again. Answer it first; the session moves to Claude Desktop when the turn ends."
	parkTimedOut         = "Claude didn't end its turn when asked. Use Open in Claude Desktop once it does."
)

// Handoff states (marker file prefixes). A parked marker holds when the
// park was sent (RFC 3339), empty once Claude asked again.
const (
	handoffNone    = ""
	handoffPending = "pending"
	handoffParked  = "parked"
	handoffOpen    = "open"
	handoffFailed  = "failed"
)

// Claude Desktop preconditions (an unmet one disables the Desktop choice),
// and the note on what a Desktop launch does.
const (
	desktopNotInstalled = "Not installed where Claude Code runs."
	desktopNeedsLogin   = "Needs a claude.ai login."
	desktopNeedsVersion = "Needs Claude Code 2.1.285 or later."
	desktopNote         = "Claude Code can't start a session in Claude Desktop. Stage starts it in the Claude Code CLI and moves it to Claude Desktop when the first turn ends. If Claude first asks a question or for permission, Stage has it end the turn and restate the ask; you answer in Claude Desktop."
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
	for _, state := range []string{handoffOpen, handoffFailed, handoffParked, handoffPending} {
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
	for _, other := range []string{handoffPending, handoffParked, handoffOpen, handoffFailed} {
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

// claimHandoff takes session id for one handoff or park at a time; false
// when one already runs.
func (a *Adapter) claimHandoff(id string) bool {
	a.handingMu.Lock()
	defer a.handingMu.Unlock()
	if a.handing[id] {
		return false
	}
	a.handing[id] = true
	return true
}

func (a *Adapter) releaseHandoff(id string) {
	a.handingMu.Lock()
	delete(a.handing, id)
	a.handingMu.Unlock()
}

// continueInDesktop moves a pending or parked session on: once its turn
// is over it hands it off, in the background (one handoff per session at
// a time; a failure keeps it in the CLI with the reason and is not
// retried). A pending session waiting on a held prompt is parked; a parked
// one whose turn hasn't ended is checked against the park's clock.
func (a *Adapter) continueInDesktop(ctx context.Context, s session) {
	state, _ := a.handoff(s.id)
	if state != handoffPending && state != handoffParked {
		return
	}
	if a.desktopBlock(s) != "" {
		a.parkProgress(ctx, s)
		return
	}
	if !a.claimHandoff(s.id) {
		return
	}
	// A handoff that ended since the read above already moved it.
	if state, _ := a.handoff(s.id); state != handoffPending && state != handoffParked {
		a.releaseHandoff(s.id)
		return
	}
	go func() {
		defer a.releaseHandoff(s.id)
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

// parkProgress handles session s while its turn runs or waits: a pending
// session waiting on a held prompt is parked; for a parked one, a new held
// prompt (Claude asked again) stops the park's clock, and a park older
// than parkTimeout fails with the reason.
func (a *Adapter) parkProgress(ctx context.Context, s session) {
	if !a.claimHandoff(s.id) {
		return
	}
	defer a.releaseHandoff(s.id)
	state, reason := a.handoff(s.id)
	p, held := a.heldRequest(s)
	switch {
	case state == handoffPending && held:
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := a.park(call, s, p); err != nil && !errors.Is(err, errAnswered) {
			a.log.Warn("claude: park for Claude Desktop", "session", s.id, "err", err)
		}
	case state != handoffParked:
	case parkedAt(reason).IsZero():
	case held:
		if err := a.setHandoff(s.id, handoffParked, ""); err != nil {
			a.log.Warn("claude: record desktop handoff", "session", s.id, "err", err)
		}
	case a.now().Sub(parkedAt(reason)) >= a.parkTimeout:
		if err := a.setHandoff(s.id, handoffFailed, parkTimedOut); err != nil {
			a.log.Warn("claude: record desktop handoff", "session", s.id, "err", err)
		}
	}
}

// parkedAt is when a park was sent (its marker's content); zero once
// Claude asked again.
func parkedAt(reason string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, reason)
	if err != nil {
		return time.Time{}
	}
	return t
}

// heldRequest is the open request of a background session Claude lists
// as blocked whose PermissionRequest hook Stage holds.
func (a *Adapter) heldRequest(s session) (*pendingRequest, bool) {
	if a.hooks == nil || !s.listed || !s.entry.Background() || s.entry.State != "blocked" {
		return nil, false
	}
	ps := a.hooks.open(s.id)
	if len(ps) == 0 {
		return nil, false
	}
	return ps[len(ps)-1], true
}

// parking reports a parked session still waiting for Claude to take the
// denial: its clock runs, Claude still lists the prompt and none of it is
// held, so the prompt is the one Stage already answered. A turn that
// ended asking (blocked, idle, no waitingFor) is not.
func (a *Adapter) parking(s session) bool {
	if s.entry.Status != "waiting" && s.entry.WaitingFor == "" {
		return false
	}
	state, reason := a.handoff(s.id)
	if state != handoffParked || parkedAt(reason).IsZero() {
		return false
	}
	_, held := a.heldRequest(s)
	return !held
}

// errAnswered: the prompt was answered before Stage could park it.
var errAnswered = errors.New("the prompt was answered first")

// park asks Claude to end session s's turn for the move to Claude
// Desktop, once (the caller holds claimHandoff and s is pending): it
// records the park, then denies p with parkMessage. A prompt answered
// first, in Claude (the fresh session list no longer shows it waiting) or
// in Stage, leaves s pending and returns errAnswered.
func (a *Adapter) park(ctx context.Context, s session, p *pendingRequest) error {
	es, err := a.roster.list(ctx, true)
	if err != nil {
		return err
	}
	if e, ok := findSession(es, s.id); !ok || !waiting(e) {
		return errAnswered
	}
	body, err := parkDecision()
	if err != nil {
		return err
	}
	if err := a.setHandoff(s.id, handoffParked, a.now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if a.beforePark != nil {
		a.beforePark()
	}
	if err := a.hooks.answer(ctx, s.id, p.id, body); err != nil {
		if !errors.Is(err, execution.ErrNotFound) {
			return err
		}
		if err := a.setHandoff(s.id, handoffPending, ""); err != nil {
			return err
		}
		return errAnswered
	}
	a.roster.invalidate()
	return nil
}

// parkDecision is the hook response that parks a session.
func parkDecision() ([]byte, error) {
	return hookDecision(map[string]any{"behavior": "deny", "message": parkMessage})
}

// parkedReason is why a parked session can't be opened yet.
func (a *Adapter) parkedReason(s session) string {
	if _, held := a.heldRequest(s); held {
		return desktopAskedAgain
	}
	return desktopParking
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
	case handoffParked:
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: desktopMoving})
	case handoffOpen:
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: "Claude Desktop"})
	case handoffFailed:
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: "Couldn't open in Claude Desktop: " + reason, Tone: execution.ToneWarn})
	}
	block := a.desktopBlock(s)
	switch {
	case block == "":
		return
	case state == handoffParked:
		block = a.parkedReason(s)
	case block == desktopWaiting:
		if _, held := a.heldRequest(s); held {
			return
		}
	}
	o.Actions = append(o.Actions, execution.ActionState{ID: ActionOpenDesktop, Availability: execution.Availability{Reason: block}})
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
		return a.parkForAction(ctx, s, block)
	}
	if err := a.openInDesktop(ctx, s); err != nil {
		return execution.ActionResult{}, err
	}
	if err := a.setHandoff(s.id, handoffOpen, ""); err != nil {
		a.log.Warn("claude: record desktop handoff", "session", s.id, "err", err)
	}
	return execution.ActionResult{Message: desktopOpened}, nil
}

// parkForAction runs Open in Claude Desktop on session s, blocked for
// block: one waiting on a held prompt (never parked) is parked and moves
// when its turn ends; any other stays Busy.
func (a *Adapter) parkForAction(ctx context.Context, s session, block string) (execution.ActionResult, error) {
	if state, _ := a.handoff(s.id); state == handoffParked {
		return execution.ActionResult{}, &execution.Busy{Reason: a.parkedReason(s)}
	}
	p, held := a.heldRequest(s)
	if block != desktopWaiting || !held {
		return execution.ActionResult{}, &execution.Busy{Reason: block}
	}
	if !a.claimHandoff(s.id) {
		return execution.ActionResult{}, &execution.Busy{Reason: desktopParking}
	}
	defer a.releaseHandoff(s.id)
	if state, _ := a.handoff(s.id); state == handoffParked {
		return execution.ActionResult{}, &execution.Busy{Reason: a.parkedReason(s)}
	}
	if err := a.setHandoff(s.id, handoffPending, ""); err != nil {
		return execution.ActionResult{}, err
	}
	switch err := a.park(ctx, s, p); {
	case errors.Is(err, errAnswered):
		return execution.ActionResult{Message: desktopAnsweredFirst}, nil
	case err != nil:
		return execution.ActionResult{}, err
	}
	return execution.ActionResult{Message: desktopParked}, nil
}
