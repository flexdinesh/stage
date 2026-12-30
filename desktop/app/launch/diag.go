package launch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
	if l.devMode() || st.Target.Remote() {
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

// BackgroundAtLogin reports whether this machine's Stage service starts at
// login. A development run reports false. A remote target returns ErrRemote.
func (l *Launcher) BackgroundAtLogin(ctx context.Context) (bool, error) {
	if l.devMode() {
		return false, nil
	}
	if l.remote() {
		return false, ErrRemote
	}
	st, code, res := l.status(ctx)
	if res.Err != nil {
		return false, fmt.Errorf("stage service status: %w", res.Err)
	}
	if st == nil {
		return false, fmt.Errorf("stage service status exited %d without a report", code)
	}
	return st.Definition.LoginStartup, nil
}

// SetBackgroundAtLogin changes login startup for this machine's service.
// It leaves the running state and the app's login item alone.
func (l *Launcher) SetBackgroundAtLogin(ctx context.Context, on bool) error {
	if l.devMode() {
		return ErrServiceDev
	}
	if l.remote() {
		return ErrRemote
	}
	args := []string{"service", "disable", "--json"}
	if on {
		args = []string{"service", "enable", "--exe", l.cfg.CLI, "--json"}
	}
	cmd := "stage service " + args[1]
	res := l.run(ctx, l.t.Command, args...)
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
