package launch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Diagnostics is a plain-text report for support: app, CLI and server
// versions, identity, the active server, the connection state, and for
// this machine's server `service status --json` without secrets and the
// last 50 server log lines.
func (l *Launcher) Diagnostics(ctx context.Context) string {
	st := l.State()
	var b strings.Builder
	fmt.Fprintf(&b, "Stage desktop diagnostics\n\n")
	fmt.Fprintf(&b, "app        %s %s\n", st.App.Name, st.App.Version)
	fmt.Fprintf(&b, "cli        %s\n", l.cfg.CLI)
	if l.devMode() {
		fmt.Fprintf(&b, "dev        socket %s (STAGE_DESKTOP_SOCKET)\n", l.cfg.DevSocket)
	}
	if t := st.Target; t.Remote() {
		fmt.Fprintf(&b, "target     %s (%s), remote %s\n", t.Name, t.ID, t.URL)
	} else {
		fmt.Fprintf(&b, "target     this machine\n")
	}
	l.mu.Lock()
	info := l.info
	l.mu.Unlock()
	if info != nil {
		fmt.Fprintf(&b, "bundled    stage %s (identity %s, commit %s, api v%d)\n", info.Version, info.Identity, orNone(info.Commit), info.APIVersion)
	}
	if s := st.Server; s != nil {
		pub := "none"
		if s.PublicURL != nil {
			pub = *s.PublicURL
		}
		pid := "unknown"
		if s.PID != nil {
			pid = fmt.Sprint(*s.PID)
		}
		fmt.Fprintf(&b, "server     stage %s (identity %s, api v%d), managed %v, pid %s, public URL %s\n", s.Version, s.Identity, s.APIVersion, s.Managed, pid, pub)
		if s.Socket != "" {
			fmt.Fprintf(&b, "socket     %s\n", s.Socket)
		}
	}
	fmt.Fprintf(&b, "state      %s (epoch %d, server epoch %d, foreground %v, version skew %v)\n", st.Phase, st.Epoch, st.ServerEpoch, st.Foreground, st.VersionSkew)
	for _, line := range []struct{ k, v string }{{"title", st.Title}, {"message", st.Message}, {"fix", st.Fix}, {"command", st.Command}} {
		if line.v != "" {
			fmt.Fprintf(&b, "%-10s %s\n", line.k, line.v)
		}
	}
	for _, p := range st.Problems {
		fmt.Fprintf(&b, "problem    %s: %s (%s)\n", p.Code, p.Message, p.Fix)
	}
	if w := st.Worker; w != nil {
		fmt.Fprintf(&b, "worker     machine %d of %s (%s), %s\n", w.MachineID, w.ServerName, w.URL, w.Status)
		if w.Message != "" {
			fmt.Fprintf(&b, "           %s\n", w.Message)
		}
		b.WriteString("\n--- stage worker service status --json ---\n")
		res := l.run(ctx, l.t.Status, "worker", "service", "status", "--json")
		if res.Err != nil {
			fmt.Fprintf(&b, "(failed: %v)\n", res.Err)
		} else {
			b.WriteString(redact(res.Stdout))
			b.WriteString("\n")
		}
	}
	if l.devMode() || st.Target.Remote() || st.Worker != nil {
		return b.String()
	}
	b.WriteString("\n--- stage service status --json ---\n")
	res := l.run(ctx, l.t.Status, "service", "status", "--json")
	if res.Err != nil {
		fmt.Fprintf(&b, "(failed: %v)\n", res.Err)
	} else {
		b.WriteString(redact(res.Stdout))
		b.WriteString("\n")
	}
	b.WriteString("\n--- stage service logs -n 50 ---\n")
	res = l.run(ctx, l.t.Command, "service", "logs", "-n", "50")
	switch {
	case res.Err != nil:
		fmt.Fprintf(&b, "(failed: %v)\n", res.Err)
	case res.Code != 0:
		fmt.Fprintf(&b, "(exit %d) %s\n", res.Code, strings.TrimSpace(string(res.Stderr)))
	default:
		for _, line := range lines(res.Stdout, 50) {
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// TraceAction is a startup trace operation on this machine's server.
type TraceAction string

const (
	TraceArm    TraceAction = "arm"
	TraceCancel TraceAction = "cancel"
	TraceShow   TraceAction = "show"
)

// StartupTrace runs the bundled CLI's offline trace command. Its output is
// a short status message for arm and cancel, or the raw JSONL for show.
func (l *Launcher) StartupTrace(ctx context.Context, action TraceAction) (string, error) {
	if l.cfg.Dev {
		return "", ErrServiceDev
	}
	res := l.run(ctx, l.t.Command, "service", "trace", string(action))
	if res.Err != nil {
		return "", res.Err
	}
	if res.Code != codeOK {
		if msg := strings.TrimSpace(string(res.Stderr)); msg != "" {
			return "", errors.New(msg)
		}
		return "", fmt.Errorf("stage service trace %s exited with status %d", action, res.Code)
	}
	return string(res.Stdout), nil
}

func orNone(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// secretKey matches JSON keys (and {key, value} entries) that may hold a
// credential.
var secretKey = regexp.MustCompile(`(?i)token|secret|password|passwd|credential|auth`)

// redact pretty-prints a JSON document with every value under a
// secret-looking key replaced; non-JSON output is dropped (it may echo
// anything).
func redact(doc []byte) string {
	var v any
	if err := json.Unmarshal(bytes.TrimSpace(doc), &v); err != nil {
		return "(not JSON)"
	}
	out, err := json.MarshalIndent(redactValue(v), "", "  ")
	if err != nil {
		return "(unprintable)"
	}
	return string(out)
}

func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		if k, ok := t["key"].(string); ok && secretKey.MatchString(k) {
			if _, has := t["value"]; has {
				t["value"] = "[redacted]"
			}
		}
		for k, x := range t {
			if secretKey.MatchString(k) {
				t[k] = "[redacted]"
				continue
			}
			t[k] = redactValue(x)
		}
	case []any:
		for i, x := range t {
			t[i] = redactValue(x)
		}
	}
	return v
}

// ErrServiceDev is returned by actions on the background service that
// are unavailable in a development run.
var ErrServiceDev = errors.New("the background service is not managed in a development run")

// AppAtLogin reports whether the app opens at login (MyGo's login item
// only; the service's login startup is BackgroundAtLogin).
func (l *Launcher) AppAtLogin() bool {
	if l.cfg.OpenAtLogin == nil {
		return false
	}
	return l.cfg.OpenAtLogin()
}

// SetAppAtLogin turns "Open the app at login" on or off: MyGo's login item
// only (a login launch starts the app resident without a window).
func (l *Launcher) SetAppAtLogin(on bool) error {
	if l.cfg.SetOpenAtLogin == nil {
		return errors.New("opening the app at login is not supported here")
	}
	return l.cfg.SetOpenAtLogin(on)
}

// loginService is the CLI command prefix of the service whose login
// startup "Run Stage in the background at login" is: `worker service`
// while this machine is a worker, else `service`. ErrServiceDev in a
// development run; ErrRemote while a remote is active and this machine is
// not a worker (it concerns this machine's server).
func (l *Launcher) loginService() ([]string, error) {
	if l.devMode() {
		return nil, ErrServiceDev
	}
	worker := l.joined()
	if l.remote() && !worker {
		return nil, ErrRemote
	}
	if worker {
		return []string{"worker", "service"}, nil
	}
	return []string{"service"}, nil
}

// runLogin runs one command of loginService, holding the worker CLI lock
// for a worker command.
func (l *Launcher) runLogin(ctx context.Context, bound time.Duration, args ...string) Result {
	if args[0] == "worker" {
		l.w.cli.Lock()
		defer l.w.cli.Unlock()
	}
	return l.run(ctx, bound, args...)
}

// BackgroundAtLogin reports whether this machine's service starts at login
// (`[worker] service status --json` definition.loginStartup; the worker
// service while this machine is a worker). A development run reports
// false; ErrRemote as for SetBackgroundAtLogin.
func (l *Launcher) BackgroundAtLogin(ctx context.Context) (bool, error) {
	if l.devMode() {
		return false, nil
	}
	prefix, err := l.loginService()
	if err != nil {
		return false, err
	}
	cmd := "stage " + strings.Join(prefix, " ") + " status"
	res := l.runLogin(ctx, l.t.Status, append(slices.Clone(prefix), "status", "--json")...)
	if res.Err != nil {
		return false, fmt.Errorf("%s: %w", cmd, res.Err)
	}
	var s struct {
		Definition struct {
			LoginStartup bool `json:"loginStartup"`
		} `json:"definition"`
	}
	if parseJSON(res.Stdout, &s) != nil {
		return false, fmt.Errorf("%s exited %d without a report", cmd, res.Code)
	}
	return s.Definition.LoginStartup, nil
}

// SetBackgroundAtLogin turns "Run Stage in the background at login" on or
// off: the login startup of this machine's service (`service
// enable|disable`; while this machine is a worker, `worker service
// enable|disable`). It neither starts nor stops the service, and leaves
// the app's login item alone. ErrServiceDev in a development run;
// ErrRemote while a remote is active and this machine is not a worker.
func (l *Launcher) SetBackgroundAtLogin(ctx context.Context, on bool) error {
	prefix, err := l.loginService()
	if err != nil {
		return err
	}
	args := append(slices.Clone(prefix), "disable", "--json")
	if on {
		args = append(slices.Clone(prefix), "enable", "--exe", l.cfg.CLI, "--json")
	}
	cmd := "stage " + strings.Join(prefix, " ") + " " + args[len(prefix)]
	res := l.runLogin(ctx, l.t.Command, args...)
	switch {
	case res.Err != nil:
		return fmt.Errorf("%s: %w", cmd, res.Err)
	case res.Code != 0:
		msg := fmt.Sprintf("exit %d", res.Code)
		var rep report
		if parseJSON(res.Stdout, &rep) == nil && rep.Message != "" {
			msg = rep.Message
		}
		return fmt.Errorf("%s: %s", cmd, msg)
	}
	return nil
}
