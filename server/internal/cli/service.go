package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/harnesses"
	"github.com/flexdinesh/stage/server/internal/notices"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

// ExitError ends a command with code after it printed its own output.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("exit %d", e.Code) }

// runVersion is `stage version [--json]`.
func runVersion(env Env, args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return Usagef("version: %v", err)
	}
	if fs.NArg() > 0 {
		return Usagef("version: unexpected argument %q", fs.Arg(0))
	}
	role := env.product.role
	bi := service.ThisBuild(role, env.Schema)
	v := versionInfo{BuildInfo: bi}
	if rec := installInfo(env); rec != nil {
		v.Install = &installSummary{Mode: rec.Mode, Version: rec.Version, Channel: rec.Channel, App: rec.App, CLI: rec.CLI, Link: rec.Link}
	}
	if *asJSON {
		return WriteJSON(env.Stdout, v)
	}
	if role == service.RoleWorker {
		fmt.Fprintf(env.Stdout, "stage worker %s (identity %s, commit %s, api v%d)\n", bi.Version, bi.Identity, OrNone(bi.Commit), bi.APIVersion)
	} else {
		fmt.Fprintf(env.Stdout, "stage %s (identity %s, commit %s, api v%d, schema %d, engines %s)\n", bi.Version, bi.Identity, OrNone(bi.Commit), bi.APIVersion, bi.Schema, strings.Join(bi.Engines, ","))
	}
	if v.Install != nil {
		fmt.Fprintf(env.Stdout, "installed %s mode at %s (%s)\n", v.Install.Mode, v.Install.App, v.Install.Link)
	}
	return nil
}

// runLicenses is `stage licenses`.
func runLicenses(env Env, args []string) error {
	fs := flag.NewFlagSet("licenses", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return Usagef("licenses: %v", err)
	}
	if fs.NArg() > 0 {
		return Usagef("licenses: unexpected argument %q", fs.Arg(0))
	}
	_, err := io.WriteString(env.Stdout, notices.Text)
	return err
}

// versionInfo is `stage version --json`: the build, plus the installation
// this binary belongs to when the installer installed it.
type versionInfo struct {
	service.BuildInfo
	Install *installSummary `json:"install,omitempty"`
}

type installSummary struct {
	Mode    string `json:"mode"`
	Version string `json:"version"`
	Channel string `json:"channel"`
	App     string `json:"app"`
	CLI     string `json:"cli"`
	Link    string `json:"link"`
}

func OrNone(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (e Env) ServiceDeps(role service.Role) service.Deps {
	d := service.OSDeps()
	if e.Service != nil {
		d = e.Service()
	}
	d.Role = role
	d.HarnessEnv = harnesses.Env()
	return d
}

// runService is `stage service VERB`: the per-user OS service of this
// installation (docs/service.md). It always targets the local identity:
// --url and STAGE_URL do not apply.
func runService(ctx context.Context, env Env, args []string) error {
	if len(args) > 0 && args[0] == "trace" {
		return runStartupTrace(env, args[1:])
	}
	return runRoleService(ctx, env, args, service.RoleServer)
}

func runStartupTrace(env Env, args []string) error {
	if len(args) != 1 {
		return Usagef("service trace: want arm|cancel|show")
	}
	s, err := startuptrace.ForHome(env.Home, runtime.GOOS)
	if err != nil {
		return err
	}
	switch args[0] {
	case "arm":
		if err := s.Arm(); err != nil {
			return err
		}
		_, err = fmt.Fprintln(env.Stdout, "The next managed Stage server startup will be traced. This request expires in 24 hours.")
	case "cancel":
		removed, cancelErr := s.Cancel()
		if cancelErr != nil {
			return cancelErr
		}
		message := "No startup trace was pending."
		if removed {
			message = "Canceled the pending startup trace."
		}
		_, err = fmt.Fprintln(env.Stdout, message)
	case "show":
		return s.WriteReport(env.Stdout)
	default:
		return Usagef("service trace: want arm|cancel|show")
	}
	return err
}

// runRoleService is `stage service VERB` (server) or `stage worker
// service VERB` (worker).
func runRoleService(ctx context.Context, env Env, args []string, role service.Role) error {
	name := "service"
	if role == service.RoleWorker {
		name = "worker service"
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return Usagef("%s: want start|stop|restart|status|logs|enable|disable|linger|uninstall", name)
	}
	verb, rest := args[0], args[1:]
	fs := flag.NewFlagSet(name+" "+verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "JSON output")
	var exe string
	var wait time.Duration
	var n int
	var follow, noLogin bool
	var lingerOn bool
	if verb == "linger" {
		if len(rest) == 0 || (rest[0] != "on" && rest[0] != "off") {
			return Usagef("%s linger: want on|off", name)
		}
		lingerOn, rest = rest[0] == "on", rest[1:]
	}
	switch verb {
	case "start", "restart":
		def := service.DefaultStartWait
		if verb == "restart" {
			def = service.DefaultRestartWait
		}
		fs.StringVar(&exe, "exe", "", "executable the service runs (default this CLI)")
		fs.DurationVar(&wait, "wait", def, "wait this long for readiness (0: return once requested)")
		fs.BoolVar(&noLogin, "no-login-startup", false, "keep login startup off when this first registers the service")
	case "stop", "uninstall":
		fs.DurationVar(&wait, "wait", service.DefaultStopWait, "wait this long for the process to exit")
	case "enable":
		fs.StringVar(&exe, "exe", "", "executable the service runs (default this CLI)")
	case "logs":
		fs.IntVar(&n, "n", 100, "number of recent lines")
		fs.BoolVar(&follow, "f", false, "follow")
	case "status", "disable", "linger":
	default:
		return Usagef("%s %s: unknown (want start|stop|restart|status|logs|enable|disable|linger|uninstall)", name, verb)
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(env.Stdout, env.Usage())
			return err
		}
		return Usagef("%s %s: %v (service commands target this installation; --url/STAGE_URL do not apply)", name, verb, err)
	}
	if fs.NArg() > 0 {
		return Usagef("%s %s: unexpected argument %q", name, verb, fs.Arg(0))
	}
	c := service.New(env.ServiceDeps(role))
	switch verb {
	case "status":
		st, code := c.Status(ctx)
		if *asJSON {
			if err := WriteJSON(env.Stdout, st); err != nil {
				return err
			}
		} else {
			printServiceStatus(env.Output(), st, env.CLIName())
		}
		return CodeErr(code)
	case "logs":
		if *asJSON {
			return Usagef("%s logs: --json is not supported", name)
		}
		if err := c.Logs(ctx, env.Stdout, n, follow); err != nil {
			return err
		}
		return nil
	}
	var rep service.Report
	switch verb {
	case "start":
		rep = c.Start(ctx, service.StartOptions{Exe: exe, Wait: wait, NoLoginStartup: noLogin})
	case "restart":
		rep = c.Restart(ctx, service.StartOptions{Exe: exe, Wait: wait, NoLoginStartup: noLogin})
	case "stop":
		rep = c.Stop(ctx, wait)
	case "enable":
		rep = c.Enable(ctx, exe)
	case "disable":
		rep = c.Disable(ctx)
	case "linger":
		rep = c.Linger(ctx, lingerOn)
	case "uninstall":
		rep = c.Uninstall(ctx, wait)
	}
	if *asJSON {
		if err := WriteJSON(env.Stdout, rep); err != nil {
			return err
		}
	} else {
		printReport(env.Output(), env.stderr(), rep)
	}
	return CodeErr(rep.Code)
}

// printWorkerServiceStatus is the rest of `stage worker service status`.
func printWorkerServiceStatus(w io.Writer, s service.Status, wk *service.WorkerStatus, cli string) {
	if wk.Joined {
		KV(w, "machine", "%d at %s", wk.MachineID, wk.URL)
	} else {
		KV(w, "machine", "%s", ToneWarn.Paint("not joined"))
	}
	if wk.State != "" {
		KV(w, "channel", "%s", StateTone(wk.State).Paint(wk.State))
	}
	printServiceDefinition(w, s)
	KV(w, "worker", "%s", wk.Config)
	KV(w, "config", "%s", s.ServiceEnv.Path)
	printServiceLogs(w, s, cli+" worker service logs")
	if h := wk.Holder; h != nil && !wk.OwnedByService {
		KV(w, "held by", "pid %d (managed %t) holds the worker dir", h.PID, h.Managed)
	}
	printProblems(w, s.Problems)
}

// printServiceDefinition is the login start, linger, definition and exe rows.
func printServiceDefinition(w io.Writer, s service.Status) {
	login := "off"
	if s.Definition.LoginStartup {
		login = "on"
	}
	KV(w, "login start", "%s", login)
	if s.Manager.Linger != nil {
		KV(w, "linger", "%t", *s.Manager.Linger)
	}
	if s.Definition.Present {
		KV(w, "definition", "%s", s.Definition.Path)
		KV(w, "exe", "%s", s.Definition.Exe)
	}
}

// printServiceLogs is the logs row: where the logs are and the command that
// prints them.
func printServiceLogs(w io.Writer, s service.Status, logsCmd string) {
	where := s.Logs.Path
	if s.Logs.Kind == "journald" {
		where = "journalctl --user -u " + s.Logs.Unit
	}
	KV(w, "logs", "%s %s", where, Dim("("+logsCmd+")"))
}

func printProblems(w io.Writer, ps []service.Problem) {
	for _, p := range ps {
		Line(w, ToneBad, "%s", prose(p.Message))
		if p.Fix != "" {
			FixLine(w, inlineCmds(p.Fix))
		}
	}
}

func CodeErr(code int) error {
	if code == 0 {
		return nil
	}
	return ExitError{code}
}

func printReport(out, errw io.Writer, r service.Report) {
	printOutcome(out, errw, outcome{ok: r.OK, message: r.Message, fix: r.Fix, logTail: r.LogTail, notes: r.Notes, warnings: r.Warnings})
}

// outcome is a service or install command's result: its message (with a
// fix and recent log lines on failure), warnings and notes.
type outcome struct {
	ok                       bool
	message, fix             string
	logTail, notes, warnings []string
}

// printOutcome prints warnings and failures to errw; the success and notes
// to out.
func printOutcome(out, errw io.Writer, o outcome) {
	for _, w := range o.warnings {
		Warn(errw, "%s", prose(w))
	}
	if o.ok {
		Success(out, "%s", prose(o.message))
	} else {
		fail(errw, "%s", inlineCmds(o.message))
		if o.fix != "" {
			FixLine(errw, inlineCmds(o.fix))
		}
		if len(o.logTail) > 0 {
			fmt.Fprintf(errw, "  %s\n", Dim("recent log lines:"))
			for _, l := range o.logTail {
				fmt.Fprintf(errw, "    %s\n", Dim(l))
			}
		}
	}
	for _, n := range o.notes {
		fmt.Fprintf(out, "  %s %s\n", Dim("note:"), inlineCmds(n))
	}
}

// serviceTone is a service's heading tone: ok when running (and ready, for
// the server), bad when failed or unknown, warn otherwise.
func serviceTone(s service.Status) Tone {
	switch s.State {
	case string(service.PhaseRunning):
		if s.Ready || s.Worker != nil {
			return ToneOK
		}
	case string(service.PhaseFailed), "unknown":
		return ToneBad
	}
	return ToneWarn
}

func printServiceStatus(w io.Writer, s service.Status, cli string) {
	kind := "service"
	if s.Worker != nil {
		kind = "worker service"
	}
	ready := ""
	if s.Ready {
		ready = ", ready"
	}
	t := serviceTone(s)
	Line(w, t, "%s %s %s: %s", s.Identity, kind, Dim("("+s.Manager.Kind+" "+s.Definition.Name+")"), t.Paint(s.State+ready))
	if s.Process.PID != 0 {
		KV(w, "pid", "%d (restarts %d)", s.Process.PID, s.Process.Restarts)
	}
	if wk := s.Worker; wk != nil {
		printWorkerServiceStatus(w, s, wk, cli)
		return
	}
	if s.Stage.Reachable {
		KV(w, "stage", "%s at %s %s", s.Stage.Version, s.Stage.URL, Dim("(db "+s.Stage.DB+")"))
	} else {
		KV(w, "stage", "%s at %s", ToneBad.Paint("not reachable"), s.Stage.URL)
	}
	if s.Harnesses == nil {
		KV(w, "harnesses", "%s", Dim("unknown (Stage not reachable)"))
	}
	for _, h := range s.Harnesses {
		printHarnessState(w, h.Kind, h.Connected, h.Configured, h.LastError)
	}
	printServiceDefinition(w, s)
	KV(w, "data dir", "%s", s.DataDir)
	KV(w, "config", "%s", s.ServiceEnv.Path)
	printServiceLogs(w, s, cli+" service logs")
	if h := s.Lock.Holder; h != nil && !s.Lock.OwnedByService {
		KV(w, "held by", "pid %d (managed %t) holds the data dir", h.PID, h.Managed)
	}
	printProblems(w, s.Problems)
}

// printHarnessState is a harness row: connected, not set up, or offline.
func printHarnessState(w io.Writer, kind string, connected, configured bool, lastError *string) {
	switch {
	case connected:
		KV(w, kind, "%s", ToneOK.Paint("connected"))
	case !configured:
		KV(w, kind, "%s", ToneWarn.Paint("not set up"))
	case lastError != nil:
		KV(w, kind, "%s %s", ToneBad.Paint("offline:"), *lastError)
	default:
		KV(w, kind, "%s", ToneBad.Paint("offline"))
	}
}

func (e Env) PrintFailure(msg, fix string) {
	printOutcome(e.Output(), e.stderr(), outcome{message: msg, fix: fix})
}
