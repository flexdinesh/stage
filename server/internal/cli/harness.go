package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/workerstate"
)

// ListFlag is a repeatable string flag.
type ListFlag []string

func (l *ListFlag) String() string     { return strings.Join(*l, ",") }
func (l *ListFlag) Set(v string) error { *l = append(*l, v); return nil }

// runHarness is `stage harness [list]` and `stage harness KIND
// status|set|run|disconnect`: the server's harnesses and their connection
// setup, described by each harness's setup schema (GET /api/harnesses).
func runHarness(ctx context.Context, env Env, args []string) error {
	return harnessCommand(ctx, env, args, false)
}

// runWorkerHarness is `stage worker harness [list] | KIND
// status|set|run|disconnect`: the same, run on a worker host for its own
// machine, with the machine token from the worker config
// (/api/worker/harnesses, ADR 0034). --wait retries while the machine is
// offline or still starting; run --if-disconnected skips a connected harness.
func runWorkerHarness(ctx context.Context, env Env, args []string) error {
	return harnessCommand(ctx, env, args, true)
}

// harnessWaitCodes are the answers that mean the worker was not ready: the
// request never reached its setup, so trying again is safe.
var harnessWaitCodes = []string{"machine_offline", "machine_setup_starting"}

func harnessCommand(ctx context.Context, env Env, args []string, onWorker bool) error {
	name := "harness"
	if onWorker {
		name = "worker harness"
	}
	kind, rest := verb(args, "list")
	v := "list"
	if kind != "list" {
		v, rest = verb(rest, "status")
	}
	cmdName := name + " " + kind + " " + v
	if kind == "list" {
		cmdName = name + " list"
	}
	c := newCmd(env, cmdName)
	var reset ListFlag
	var confirm, ifDisconnected bool
	var cfgFlag string
	var wait time.Duration
	if onWorker {
		c.fs.StringVar(&cfgFlag, "config", "", "worker config file (env "+config.WorkerConfigEnv+"; default worker/worker.json in the data dir)")
		c.fs.DurationVar(&wait, "wait", 0, "retry while the machine is offline or still starting, up to this long")
	}
	switch v {
	case "list", "status", "disconnect":
	case "run":
		c.fs.BoolVar(&confirm, "confirm", false, "confirm the action")
		if onWorker {
			c.fs.BoolVar(&ifDisconnected, "if-disconnected", false, "skip the action when the harness is already connected")
		}
	case "set":
		c.fs.Var(&reset, "reset", "reset FIELD to its default (repeatable)")
	default:
		return Usagef("%s %s %s: unknown (want status, set, run or disconnect)", name, kind, v)
	}
	if err := c.parse(rest); err != nil {
		return err
	}
	var cl *client.Client
	if onWorker {
		path, err := workerstate.ResolveConfigPath(cfgFlag, env.Getenv)
		if err != nil {
			return err
		}
		cfg, err := workerstate.LoadConfig(path)
		if err != nil {
			return err
		}
		cl = client.ForWorker(cfg.URL, cfg.Token)
	} else {
		cl = c.apiClient()
	}
	if v == "list" {
		if len(c.pos) > 0 {
			return Usagef("%s list: unexpected argument %q", name, c.pos[0])
		}
		var hs client.Harnesses
		err := retryHarness(ctx, wait, func() (err error) {
			hs, err = cl.Harnesses(ctx)
			return err
		})
		if err != nil {
			return err
		}
		return c.out(hs, func(w io.Writer) { printHarnesses(w, hs, env.CLIName()) })
	}
	var d client.HarnessDescriptor
	var st client.HarnessStatus
	skipped := false
	err := retryHarness(ctx, wait, func() error {
		var err error
		d, err = harnessDescriptor(ctx, cl, name, kind)
		if err != nil {
			return err
		}
		switch v {
		case "status", "disconnect":
			if len(c.pos) > 0 {
				return Usagef("%s %s %s: unexpected argument %q", name, kind, v, c.pos[0])
			}
			if v == "disconnect" {
				st, err = cl.DisconnectHarness(ctx, kind)
			} else {
				st, err = cl.HarnessStatus(ctx, kind)
			}
		case "set":
			if len(c.pos) == 0 && len(reset) == 0 {
				return Usagef("%s %s set: want FIELD=VALUE or --reset FIELD (fields: %s)", name, kind, fieldIDs(d.Setup.Fields))
			}
			settings, perr := assignments(d.Setup.Fields, c.pos)
			if perr != nil {
				return Usagef("%s %s set: %v", name, kind, perr)
			}
			for _, f := range reset {
				if _, ok := field(d.Setup.Fields, f); !ok {
					return Usagef("%s %s set: unknown field %q (want %s)", name, kind, f, fieldIDs(d.Setup.Fields))
				}
				settings[f] = nil
			}
			st, err = cl.ConfigureHarness(ctx, kind, settings)
		case "run":
			if len(c.pos) == 0 {
				return Usagef("%s %s run: want an action (%s)", name, kind, actionIDs(d.Setup.Actions))
			}
			var a client.SetupAction
			for _, x := range d.Setup.Actions {
				if x.ID == c.pos[0] {
					a = x
				}
			}
			if a.ID == "" {
				return Usagef("%s %s run: unknown action %q (want %s)", name, kind, c.pos[0], actionIDs(d.Setup.Actions))
			}
			input, perr := assignments(a.Input, c.pos[1:])
			if perr != nil {
				return Usagef("%s %s run %s: %v", name, kind, a.ID, perr)
			}
			if ifDisconnected {
				if st, err = cl.HarnessStatus(ctx, kind); err != nil {
					return err
				}
				if st.Phase == harness.PhaseConnected {
					skipped = true
					return nil
				}
			}
			// The machine token is the machine's operator; the server ignores
			// agent hints on worker routes.
			caller := client.ActionCaller{}
			if !onWorker {
				var callerErr error
				if caller, callerErr = c.ops().ActionCaller(ctx, agenttools.CallerArgs{}); callerErr != nil {
					return callerErr
				}
			}
			caller.Confirmed = confirm
			st, err = cl.RunHarnessAction(ctx, kind, a.ID, input, caller)
		}
		return err
	})
	if err != nil {
		return err
	}
	if skipped {
		return c.out(map[string]any{"skipped": true, "status": st}, func(w io.Writer) {
			Success(w, "%s is already connected %s", d.Name, Dim("(--if-disconnected: nothing run)"))
			printHarnessStatus(w, d, st, env.CLIName())
		})
	}
	return c.out(st, func(w io.Writer) { printHarnessStatus(w, d, st, env.CLIName()) })
}

// harnessDescriptor is kind's setup schema on the client's machine.
func harnessDescriptor(ctx context.Context, cl *client.Client, name, kind string) (client.HarnessDescriptor, error) {
	hs, err := cl.Harnesses(ctx)
	if err != nil {
		return client.HarnessDescriptor{}, err
	}
	d, ok := hs.Lookup(kind)
	switch {
	case !ok:
		return d, Usagef("%s %s: unknown harness (want one of %s)", name, kind, strings.Join(kinds(hs), ", "))
	case !d.Available:
		// This machine does not allow the kind: the server's reason.
		return d, fmt.Errorf("%s %s: %s", name, kind, d.Reason)
	case !d.Connectable:
		return d, Usagef("%s %s: %s has no connection setup on this machine", name, kind, d.Name)
	}
	return d, nil
}

// retryHarness runs fn, again with backoff (1s to 10s) while it fails
// because the machine is offline or still starting, until wait has passed.
func retryHarness(ctx context.Context, wait time.Duration, fn func() error) error {
	deadline := time.Now().Add(wait)
	for delay := time.Second; ; delay = min(2*delay, 10*time.Second) {
		err := fn()
		var ce *client.Error
		if err == nil || !errors.As(err, &ce) || !slices.Contains(harnessWaitCodes, ce.Code) || !time.Now().Add(delay).Before(deadline) {
			return err
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

func kinds(hs client.Harnesses) []string {
	out := make([]string, len(hs.Harnesses))
	for i, d := range hs.Harnesses {
		out[i] = d.Kind
	}
	return out
}

func field(fs []client.SetupField, id string) (client.SetupField, bool) {
	for _, f := range fs {
		if f.ID == id {
			return f, true
		}
	}
	return client.SetupField{}, false
}

func fieldIDs(fs []client.SetupField) string {
	ids := make([]string, len(fs))
	for i, f := range fs {
		ids[i] = f.ID
	}
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

func actionIDs(as []client.SetupAction) string {
	ids := make([]string, len(as))
	for i, a := range as {
		ids[i] = a.ID
	}
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// assignments parses FIELD=VALUE arguments against the schema; a bool
// field takes true or false. FIELD=@FILE reads the value from FILE (one
// trailing newline dropped), so a secret stays out of argv.
func assignments(fs []client.SetupField, args []string) (map[string]any, error) {
	out := map[string]any{}
	for _, arg := range args {
		k, val, ok := strings.Cut(arg, "=")
		if !ok {
			return nil, fmt.Errorf("want FIELD=VALUE, got %q (fields: %s)", arg, fieldIDs(fs))
		}
		f, ok := field(fs, k)
		if !ok {
			return nil, fmt.Errorf("unknown field %q (want %s)", k, fieldIDs(fs))
		}
		if file, fromFile := strings.CutPrefix(val, "@"); fromFile {
			b, err := os.ReadFile(file)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			val = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		}
		if f.Kind != "bool" {
			out[k] = val
			continue
		}
		switch val {
		case "true":
			out[k] = true
		case "false":
			out[k] = false
		default:
			return nil, fmt.Errorf("%s takes true or false", k)
		}
	}
	return out, nil
}

func printHarnesses(w io.Writer, hs client.Harnesses, cli string) {
	p := hs.Machine.Profile
	local := "no local harness processes"
	if p.LocalProcesses {
		local = "local harness processes allowed"
	}
	fmt.Fprintf(w, "machine %s %s\n", hs.Machine.Label, Dim("("+p.Kind+"; "+local+")"))
	for _, d := range hs.Harnesses {
		state := ToneOK.Paint("available")
		if !d.Available {
			state = ToneBad.Paint("unavailable:") + " " + d.Reason
		}
		setup := ""
		if d.Connectable {
			setup = Dim("; " + cli + " harness " + d.Kind + " status")
		}
		placement := string(d.Sessions) + " sessions"
		if d.LocalProcesses {
			placement += ", requires local processes"
		}
		KV(w, d.Kind, "%s, %s, %s%s", d.Name, placement, state, setup)
	}
}

// printHarnessStatus prints a registered panel for the kind (slots), else
// the generic status from the setup schema.
func printHarnessStatus(w io.Writer, d client.HarnessDescriptor, st client.HarnessStatus, cli string) {
	if p, ok := statusPrinters[d.Kind]; ok && len(st.Details) > 0 {
		if p(w, st, cli) == nil {
			return
		}
	}
	t := StateTone(st.State)
	Line(w, t, "%s %s", d.Kind, t.Paint(st.State))
	const width = 20
	for _, f := range st.Fields {
		label := f.ID
		if sf, ok := field(d.Setup.Fields, f.ID); ok {
			label = sf.Label
		}
		val := f.Value
		if val == "" && f.Set {
			val = Dim("(set)")
		}
		kvPad(w, width, label, "%s", val)
	}
	for _, a := range st.Actions {
		if !a.Available && a.Reason != "" {
			kvPad(w, width, a.ID, "%s %s", ToneWarn.Paint("unavailable"), Dim("("+a.Reason+")"))
		}
	}
	if st.Reason != "" && !st.Connected {
		kvPad(w, width, "error", "%s", ToneBad.Paint(st.Reason))
	}
}

// statusPrinters are harness-specific status panels (slots_*.go); an error
// falls back to the generic print.
var statusPrinters = map[string]func(io.Writer, client.HarnessStatus, string) error{}
