package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// Claude Desktop handoff: `claude --desktop --resume <uuid>` moves a session
// into Claude Desktop (macOS, Windows, and Linux desktops; the app
// installed, a claude.ai login, Claude Code 2.1.285 or later, 2.1.334 on
// Arm Windows, 2.1.335 on Linux). The CLI can't start a Desktop session
// with a prompt, so a launch that continues in Desktop starts as a
// background session and is handed off when its first turn ends. Markers
// under the adapter's state folder record each session's handoff, so it
// survives a Stage restart.
//
// A first turn that stops on a permission prompt or question would never
// end, so a session waiting on a prompt whose PermissionRequest hook Stage
// holds is parked, once: Stage denies the prompt with parkMessage, which
// Claude reads as the tool's result (ADR 0005 E11, E13), and the model ends
// its turn restating what it needs. The handoff then runs as usual, and
// the user's first message in Claude Desktop answers it (nothing can send
// a prompt into a Desktop session).
//
// The user action can't wait for a turn to end, so on a background session
// that works, or waits on a prompt Stage doesn't hold, it moves the session
// now: confirmed, it stops the turn (as Esc does) and opens the session in
// Claude Desktop, where the user's reply continues it. Stage never
// interrupts a session on its own.

// optionContinueIn is the launch option that picks where a session
// continues; ActionOpenDesktop the session action that opens one in Claude
// Desktop.
const (
	optionContinueIn  = "continueIn"
	continueCLI       = "cli"
	continueDesktop   = "desktop"
	ActionOpenDesktop = "openDesktop"
)

// desktopMinVersion is the first Claude Code with `--desktop --resume` on
// platform (GOOS/GOARCH): 2.1.285 on macOS and x64 Windows, 2.1.334 on Arm
// Windows, 2.1.335 on Linux.
func desktopMinVersion(platform string) [3]int {
	switch {
	case platform == "windows/arm64":
		return [3]int{2, 1, 334}
	case strings.HasPrefix(platform, "linux/"):
		return [3]int{2, 1, 335}
	}
	return [3]int{2, 1, 285}
}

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

// Handoff copy. desktopRunning and desktopWaiting are desktopBlock's
// reasons for a turn that isn't over (the automatic handoff waits); the
// action moves such a session now instead (desktopMove).
const (
	desktopRunning     = "Running. Move it to Claude Desktop when the turn ends."
	desktopWaiting     = "Waiting on a permission prompt or question. Answer it first."
	desktopInteractive = "This Claude session runs in a terminal or another app."
	desktopOpened      = "The session is in Claude Desktop. Reply there; Stage keeps following it."
	busyDesktop        = "This session continues in Claude Desktop; reply there."
	// busyMoving: a message would race a move to Claude Desktop.
	busyMoving = "Moving to Claude Desktop. Reply there once it opens."
	// A park: the fact, the action's result and its reasons while parked.
	desktopMoving        = "Moving to Claude Desktop"
	desktopParked        = "Moving to Claude Desktop. Claude ends its turn and restates what it needs; answer it there."
	desktopAnsweredFirst = "The prompt was answered first. The session moves to Claude Desktop when the turn ends."
	desktopParking       = "Moving to Claude Desktop once Claude ends its turn."
	parkTimedOut         = "Claude didn't end its turn when asked. Move session to Claude Desktop now interrupts it."
	// Move now: the action's confirmation and result, and its failures.
	desktopInterruptConfirm = "Claude is mid-turn. Moving it to Claude Desktop stops the turn now, like Esc: the running tool call or open prompt is dropped. Reply in Claude Desktop to continue."
	desktopInterrupted      = "Interrupted the turn and moved the session to Claude Desktop. Reply there to continue; Stage keeps following it."
	desktopMovingNow        = "Moving to Claude Desktop now."
	desktopChanged          = "The session changed. Try Move session to Claude Desktop again."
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
	desktopNoDisplay    = "Needs a graphical desktop session where Claude Code runs."
	desktopOverSSH      = "Not available over SSH."
	desktopInDocker     = "Not available in Docker."
	desktopUnsupported  = "Not available on this platform."
	desktopNote         = "Claude Code can't start a session in Claude Desktop. Stage starts it in the Claude Code CLI and moves it to Claude Desktop when the first turn ends. If Claude first asks a question or for permission, Stage has it end the turn and restate the ask; you answer in Claude Desktop."
)

// desktopNeedsVersion is the reason for a Claude Code older than min.
func desktopNeedsVersion(min [3]int) string {
	return fmt.Sprintf("Needs Claude Code %d.%d.%d or later.", min[0], min[1], min[2])
}

// desktopPlatform reports whether Claude Desktop handoff exists on
// platform (GOOS/GOARCH).
func desktopPlatform(platform string) bool {
	switch platform {
	case "windows/amd64", "windows/arm64", "linux/amd64", "linux/arm64":
		return true
	}
	return strings.HasPrefix(platform, "darwin/")
}

// DesktopReadiness reports whether Claude Desktop can exist on platform
// (GOOS/GOARCH) and, where it can, the first unmet precondition for
// handing a session to it ("": ready): the machine's (hostReason, from
// CheckDesktopHost), a claude.ai login, the platform's minimum Claude Code.
func DesktopReadiness(platform, authMethod, version, hostReason string) (bool, string) {
	min := desktopMinVersion(platform)
	switch {
	case !desktopPlatform(platform):
		return false, ""
	case hostReason != "":
		return true, hostReason
	case authMethod != "claude.ai":
		return true, desktopNeedsLogin
	case !versionAtLeast(version, min):
		return true, desktopNeedsVersion(min)
	}
	return true, ""
}

// DesktopHost is what Claude Desktop handoff needs from the machine where
// Claude Code runs.
type DesktopHost struct {
	// Reason is the first unmet precondition ("": none): on Linux Docker,
	// SSH, the app not installed, no graphical session; elsewhere the app
	// not installed.
	Reason string
	// Env is the graphical session's variables borrowed from the systemd
	// user manager (Linux, when Stage's environment has no display), added
	// to `claude --desktop`'s environment.
	Env []string
}

// hostProbe is how CheckDesktopHost reads the machine (tests stub it).
type hostProbe struct {
	// dockerenv exists inside a Docker container.
	dockerenv string
	// managerEnv is the systemd user manager's environment (nil: none).
	managerEnv func(ctx context.Context, environ []string) []string
	// schemeHandler reports whether a claude:// handler is registered.
	schemeHandler func(ctx context.Context, environ []string) bool
	// windowsProtocol reports whether Windows has the claude:// protocol.
	windowsProtocol func(ctx context.Context) bool
}

var machineProbe = hostProbe{dockerenv: "/.dockerenv", managerEnv: userManagerEnv, schemeHandler: claudeSchemeHandler, windowsProtocol: windowsClaudeProtocol}

// CheckDesktopHost checks the machine for Claude Desktop handoff, for the
// user with home and the environment Claude Code runs with (nil:
// os.Environ()). macOS: Claude.app in /Applications or ~/Applications.
// Windows: the per-user install (%LOCALAPPDATA%\AnthropicClaude\claude.exe)
// or the registered claude:// protocol. Linux, as Claude Code decides it:
// not in Docker (/.dockerenv), not over SSH, a claude:// handler
// registered (`xdg-mime query default x-scheme-handler/claude`), and
// DISPLAY or WAYLAND_DISPLAY set, borrowed with the session's other
// graphical variables from the systemd user manager when Stage's
// environment has neither (a user service starts before the graphical
// session exports them). Elsewhere the app is never installed.
func CheckDesktopHost(ctx context.Context, platform, home string, environ []string) DesktopHost {
	return checkDesktopHost(ctx, platform, home, environ, machineProbe)
}

func checkDesktopHost(ctx context.Context, platform, home string, environ []string, p hostProbe) DesktopHost {
	if environ == nil {
		environ = os.Environ()
	}
	get := lookupEnv(environ)
	switch {
	case strings.HasPrefix(platform, "darwin/"):
		for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
			if fi, err := os.Stat(filepath.Join(dir, "Claude.app")); err == nil && fi.IsDir() {
				return DesktopHost{}
			}
		}
	case strings.HasPrefix(platform, "windows/"):
		if local := get("LOCALAPPDATA"); local != "" {
			if fi, err := os.Stat(filepath.Join(local, "AnthropicClaude", "claude.exe")); err == nil && !fi.IsDir() {
				return DesktopHost{}
			}
		}
		if p.windowsProtocol(ctx) {
			return DesktopHost{}
		}
	case strings.HasPrefix(platform, "linux/"):
		if _, err := os.Stat(p.dockerenv); err == nil {
			return DesktopHost{Reason: desktopInDocker}
		}
		if get("SSH_CONNECTION") != "" || get("SSH_CLIENT") != "" || get("SSH_TTY") != "" {
			return DesktopHost{Reason: desktopOverSSH}
		}
		display := get("DISPLAY") != "" || get("WAYLAND_DISPLAY") != ""
		var borrowed []string
		if !display {
			borrowed = graphicalEnv(get, p.managerEnv(ctx, environ))
			display = len(borrowed) > 0
		}
		if !p.schemeHandler(ctx, append(slices.Clone(environ), borrowed...)) {
			return DesktopHost{Reason: desktopNotInstalled}
		}
		if !display {
			return DesktopHost{Reason: desktopNoDisplay}
		}
		return DesktopHost{Env: borrowed}
	}
	return DesktopHost{Reason: desktopNotInstalled}
}

// graphicalKeys are the graphical session's variables the handoff (and
// xdg-open behind it) reads.
var graphicalKeys = []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP", "DBUS_SESSION_BUS_ADDRESS"}

// graphicalEnv is manager's graphical variables that get lacks, when
// manager has a display (nil otherwise).
func graphicalEnv(get func(string) string, manager []string) []string {
	m := lookupEnv(manager)
	if m("DISPLAY") == "" && m("WAYLAND_DISPLAY") == "" {
		return nil
	}
	var out []string
	for _, k := range graphicalKeys {
		if v := m(k); v != "" && get(k) == "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

// lookupEnv reads KEY=VALUE pairs; the last one wins.
func lookupEnv(environ []string) func(string) string {
	return func(key string) string {
		value := ""
		for _, kv := range environ {
			if k, v, _ := strings.Cut(kv, "="); k == key {
				value = v
			}
		}
		return value
	}
}

// systemFolders are where Claude Code looks for xdg-mime and xdg-open on
// Linux (its own list, less /usr/local).
var systemFolders = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin", "/snap/bin", "/run/current-system/sw/bin", "/run/current-system/profile/bin"}

// systemTool is name's path in systemFolders ("": none).
func systemTool(name string) string {
	for _, dir := range systemFolders {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// systemEnv is environ with PATH set to systemFolders, as Claude Code runs
// its desktop helpers.
func systemEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if k, _, _ := strings.Cut(kv, "="); k != "PATH" {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+strings.Join(systemFolders, string(os.PathListSeparator)))
}

// claudeSchemeHandler runs `xdg-mime query default x-scheme-handler/claude`
// as Claude Code does: registered when it exits 0 and names a handler.
func claudeSchemeHandler(ctx context.Context, environ []string) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	bin := systemTool("xdg-mime")
	if bin == "" {
		return false
	}
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(call, bin, "query", "default", "x-scheme-handler/claude")
	cmd.Dir, cmd.Env = "/", systemEnv(environ)
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// userManagerEnv is `systemctl --user show-environment` (read-only; nil
// when there is no user manager).
func userManagerEnv(ctx context.Context, environ []string) []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	bin := systemTool("systemctl")
	if bin == "" {
		return nil
	}
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(call, bin, "--user", "show-environment")
	cmd.Dir, cmd.Env = "/", systemEnv(environ)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var env []string
	for _, line := range strings.Split(string(out), "\n") {
		// systemd quotes a value with special characters ($'...'); none of
		// the graphical variables needs it.
		if k, v, ok := strings.Cut(line, "="); ok && k != "" && !strings.HasPrefix(v, "$'") {
			env = append(env, line)
		}
	}
	return env
}

// windowsClaudeProtocol reports whether HKCU registers claude://.
func windowsClaudeProtocol(ctx context.Context) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(call, "reg", "query", `HKCU\Software\Classes\claude`).Run() == nil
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
	return DesktopReadiness(a.platform, method, v, a.desktopHost().Reason)
}

// desktopHost reuses the machine check within versionTTL.
func (a *Adapter) desktopHost() DesktopHost {
	a.versionMu.Lock()
	defer a.versionMu.Unlock()
	if !a.hostAt.IsZero() && a.now().Sub(a.hostAt) < versionTTL {
		return a.host
	}
	if a.hostCheck != nil {
		a.host = a.hostCheck()
	} else {
		a.host = CheckDesktopHost(context.Background(), a.platform, a.cli.claudeHome(), a.cli.env())
	}
	a.hostAt = a.now()
	return a.host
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
		ID: ActionOpenDesktop, Label: "Move session to Claude Desktop", Target: execution.TargetSession,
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

// desktopMode is how the user action moves a session to Claude Desktop.
type desktopMode int

const (
	// moveOpen opens it now: its turn is over, or it is already there.
	moveOpen desktopMode = iota
	// movePark parks it: it waits on a held prompt and was never parked.
	movePark
	// moveInterrupt stops its turn first, confirmed: a background session
	// that works, waits on a prompt Stage doesn't hold, or asked again
	// after its park.
	moveInterrupt
	// moveBlocked can't move it now (the reason): a terminal or other
	// app runs it, or Claude is still taking its park's denial.
	moveBlocked
)

// desktopMove is how Move session to Claude Desktop moves session s, and the
// reason when it can't.
func (a *Adapter) desktopMove(s session) (desktopMode, string) {
	block := a.desktopBlock(s)
	switch {
	case block == "":
		return moveOpen, ""
	case block == desktopInteractive:
		return moveBlocked, block
	}
	_, held := a.heldRequest(s)
	if state, _ := a.handoff(s.id); state == handoffParked {
		if held {
			return moveInterrupt, ""
		}
		return moveBlocked, desktopParking
	}
	if block == desktopWaiting && held {
		return movePark, ""
	}
	return moveInterrupt, ""
}

// openInDesktop moves session s into Claude Desktop: a background session's
// live process (its turn over) is stopped first, since Claude doesn't move
// a session still running in the background.
func (a *Adapter) openInDesktop(ctx context.Context, s session) error {
	defer a.markMoving(s.id)()
	defer a.roster.invalidate()
	if err := a.stopLive(ctx, s); err != nil {
		return err
	}
	return a.resumeInDesktop(ctx, s)
}

// stopLive stops a background session's live process and waits until it
// is gone (none: nothing to do).
func (a *Adapter) stopLive(ctx context.Context, s session) error {
	if s.listed && s.entry.Background() && s.entry.PID > 0 {
		return a.stopForWake(ctx, s.entry.ID, s.entry.PID)
	}
	return nil
}

// resumeInDesktop runs `claude --desktop --resume` for session s, whose
// process no longer runs.
func (a *Adapter) resumeInDesktop(ctx context.Context, s session) error {
	dir := s.cwd()
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		dir = ""
	}
	call, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := a.cli.RunEnv(call, dir, a.desktopHost().Env, "--desktop", "--resume", s.id)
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

// markMoving records that session id is being moved into Claude Desktop
// (stopped and opened there) until the returned func runs.
func (a *Adapter) markMoving(id string) func() {
	a.handingMu.Lock()
	a.moving[id] = true
	a.handingMu.Unlock()
	return func() {
		a.handingMu.Lock()
		delete(a.moving, id)
		a.handingMu.Unlock()
	}
}

// movingNow reports whether a handoff or Move now is moving session id
// into Claude Desktop (markMoving). A park in progress, or the brief claim
// a park check takes, is not.
func (a *Adapter) movingNow(id string) bool {
	a.handingMu.Lock()
	defer a.handingMu.Unlock()
	return a.moving[id]
}

// desktopMoving reports whether session s is moving to Claude Desktop: it
// is parked, a handoff or Move now runs for it, or it is pending with its
// turn over (the handoff starts now). A message from Stage would race the
// move.
func (a *Adapter) desktopMoving(s session) bool {
	switch state, _ := a.handoff(s.id); {
	case state == handoffParked:
		return true
	case a.movingNow(s.id):
		return true
	default:
		return state == handoffPending && a.desktopBlock(s) == ""
	}
}

// messageBlock is why session s takes no message from Stage because of
// its handoff ("": the handoff doesn't stop one): it continues in Claude
// Desktop, or is moving there.
func (a *Adapter) messageBlock(s session) string {
	if state, _ := a.handoff(s.id); state == handoffOpen {
		return busyDesktop
	}
	if a.desktopMoving(s) {
		return busyMoving
	}
	return ""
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

// desktopView adds the session's handoff to its observation: where it
// continues, whether it takes messages from Stage (not once in Claude
// Desktop or while moving there), and whether it can be opened in Claude
// Desktop now.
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
		o.Facts = append(o.Facts, execution.Fact{ID: optionContinueIn, Label: "Continue in", Value: "Couldn't move to Claude Desktop: " + reason, Tone: execution.ToneWarn})
	}
	if reason := a.messageBlock(s); reason != "" {
		blocked := execution.Availability{Reason: reason}
		o.Operations = map[execution.Op]execution.Availability{execution.OpSend: blocked, execution.OpSteer: blocked, execution.OpQueue: blocked}
	}
	switch mode, reason := a.desktopMove(s); mode {
	case moveInterrupt:
		o.Actions = append(o.Actions, execution.ActionState{ID: ActionOpenDesktop, Availability: available, Confirm: desktopInterruptConfirm})
	case moveBlocked:
		o.Actions = append(o.Actions, execution.ActionState{ID: ActionOpenDesktop, Availability: execution.Availability{Reason: reason}})
	}
}

// actOpenDesktop runs the open-in-Claude-Desktop action on a session: it
// opens one whose turn is over, parks one waiting on a held prompt, and,
// confirmed, interrupts one that works or waits otherwise (moveNow).
func (a *Adapter) actOpenDesktop(ctx context.Context, r execution.ActionRequest) (execution.ActionResult, error) {
	if r.Session == nil || r.Session.ConnectionID != a.conn {
		return execution.ActionResult{}, &execution.Invalid{Reason: "Move session to Claude Desktop applies to a session on this connection."}
	}
	if ok, reason := a.desktopReadiness(ctx); !ok || reason != "" {
		if reason == "" {
			reason = desktopUnsupported
		}
		return execution.ActionResult{}, fmt.Errorf("%w: Claude Desktop: %s", execution.ErrUnavailable, reason)
	}
	s, err := a.read(ctx, r.Session.ExternalSessionID, true)
	if err != nil {
		return execution.ActionResult{}, err
	}
	switch mode, reason := a.desktopMove(s); mode {
	case moveBlocked:
		return execution.ActionResult{}, &execution.Busy{Reason: reason}
	case movePark:
		return a.parkForAction(ctx, s)
	case moveInterrupt:
		if !r.Confirmed {
			return execution.ActionResult{}, &execution.Invalid{Reason: "Confirm before running Move session to Claude Desktop: " + desktopInterruptConfirm}
		}
	}
	if !a.claimHandoff(s.id) {
		return execution.ActionResult{}, &execution.Busy{Reason: desktopMovingNow}
	}
	defer a.releaseHandoff(s.id)
	// A handoff or park may have moved it since the read above.
	if s, err = a.read(ctx, s.id, true); err != nil {
		return execution.ActionResult{}, err
	}
	switch mode, reason := a.desktopMove(s); mode {
	case moveOpen:
		if err := a.openInDesktop(ctx, s); err != nil {
			return execution.ActionResult{}, fmt.Errorf("%w: Couldn't move to Claude Desktop: %s", execution.ErrUnavailable, err.Error())
		}
		a.recordHandoff(s.id, handoffOpen, "")
		return execution.ActionResult{Message: desktopOpened}, nil
	case moveInterrupt:
		if !r.Confirmed {
			return execution.ActionResult{}, &execution.Invalid{Reason: "Confirm before running Move session to Claude Desktop: " + desktopInterruptConfirm}
		}
		return a.moveNow(ctx, s)
	case movePark:
		return execution.ActionResult{}, &execution.Busy{Reason: desktopChanged}
	default:
		return execution.ActionResult{}, &execution.Busy{Reason: reason}
	}
}

// moveNow interrupts session s's turn and opens it in Claude Desktop (the
// caller holds claimHandoff and the user confirmed): `claude stop`, wait
// until the process is gone, then `claude --desktop --resume`. A failure
// after the stop leaves the session stopped and resumable, records
// failed with the reason and lets the user retry.
func (a *Adapter) moveNow(ctx context.Context, s session) (execution.ActionResult, error) {
	defer a.markMoving(s.id)()
	defer a.roster.invalidate()
	if err := a.stopLive(ctx, s); err != nil {
		return execution.ActionResult{}, fmt.Errorf("%w: Couldn't stop the turn: %s", execution.ErrUnavailable, err.Error())
	}
	if a.hooks != nil {
		a.hooks.clearDeliveries(s.id)
	}
	if err := a.resumeInDesktop(ctx, s); err != nil {
		a.log.Warn("claude: move to Claude Desktop", "session", s.id, "err", err)
		a.recordHandoff(s.id, handoffFailed, err.Error())
		return execution.ActionResult{}, fmt.Errorf("%w: Stopped the turn, but Claude Desktop didn't open: %s. The session is stopped; use Move session to Claude Desktop to try again.",
			execution.ErrUnavailable, err.Error())
	}
	a.recordHandoff(s.id, handoffOpen, "")
	return execution.ActionResult{Message: desktopInterrupted}, nil
}

// recordHandoff records state for session id, logging a failure.
func (a *Adapter) recordHandoff(id, state, reason string) {
	if err := a.setHandoff(id, state, reason); err != nil {
		a.log.Warn("claude: record desktop handoff", "session", id, "err", err)
	}
}

// parkForAction parks session s, waiting on a held prompt and never
// parked, for Move session to Claude Desktop: it moves when its turn ends.
func (a *Adapter) parkForAction(ctx context.Context, s session) (execution.ActionResult, error) {
	if !a.claimHandoff(s.id) {
		return execution.ActionResult{}, &execution.Busy{Reason: desktopParking}
	}
	defer a.releaseHandoff(s.id)
	if state, _ := a.handoff(s.id); state == handoffParked {
		return execution.ActionResult{}, &execution.Busy{Reason: desktopParking}
	}
	p, held := a.heldRequest(s)
	if !held {
		return execution.ActionResult{}, &execution.Busy{Reason: desktopChanged}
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
