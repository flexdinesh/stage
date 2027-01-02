package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

const help = `stage harness: connections, their models and launch options, and harness actions

A harness runs agent sessions; a connection is one instance of it on a
machine. KIND is a harness from harness list.

Usage:
  stage harness list [--machine ID]   the harnesses a machine knows and which can run there (default:
                                      the server's), and its machine profile
  stage harness status KIND [--machine ID]
                                      KIND's connection there: state, settings, actions
  stage harness connections           connection ids by harness and machine, replaced ones too
  stage harness models --connection ID [--workspace-id ID]
                                      models and launch options for --execution-config
  stage harness action list TARGET
  stage harness action run ACTION_ID TARGET [--input JSON|-] [--confirm]
                                      TARGET is --connection ID, --task ID, or --project ID
                                      --on-connection ID --workspace-id ID
  stage harness preferences           the default connection and the notifications that are on

ls is short for list. stage models is stage harness models, and stage action
VERB is stage harness action VERB.
Without a verb: list. Global flags (--url, --json, --human, --team): stage help.
On the server, stage harness KIND sets a connection up (status, set, run,
disconnect): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	if v == "action" {
		var sub string
		sub, rest = capability.Verb(rest, "list")
		v += " " + sub
	}
	c := cli("harness " + v)
	switch v {
	case "list", "ls":
		machine := machineFlag(c)
		if err := none(c, rest); err != nil {
			return err
		}
		a := ListArgs{MachineID: machine()}
		res, err := List(ctx, c.API(), a)
		if err != nil {
			return err
		}
		name := c.CLI
		if a.MachineID != nil {
			name = ""
		}
		return c.Out(res, func(w io.Writer) { PrintList(w, res, name) })
	case "status":
		machine := machineFlag(c)
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return capability.Usagef("harness status: want one KIND from harness list")
		}
		res, err := Status(ctx, c.API(), StatusArgs{Kind: pos[0], MachineID: machine()})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { PrintStatus(w, client.HarnessDescriptor{Kind: res.Kind}, res) })
	case "connections":
		if err := none(c, rest); err != nil {
			return err
		}
		res, err := Connections(ctx, c.API(), struct{}{})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printConnections(w, res.Connections) })
	case "models":
		return runModels(ctx, c, rest)
	case "action list", "action ls", "action run":
		return runAction(ctx, c, v == "action run", rest)
	case "preferences":
		if err := none(c, rest); err != nil {
			return err
		}
		res, err := Preferences(ctx, c.API(), struct{}{})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			connection, events := "-", make([]string, len(res.NotifyEvents))
			if res.DefaultConnectionID != nil {
				connection = fmt.Sprint(*res.DefaultConnectionID)
			}
			for i, e := range res.NotifyEvents {
				events[i] = string(e)
			}
			fmt.Fprintf(w, "default connection  %s\nnotify events       %s\n", connection, strings.Join(events, ", "))
		})
	}
	return capability.Missingf("harness %s: unknown", v)
}

// none parses args of a command that takes only flags.
func none(c *capability.Command, args []string) error {
	pos, err := c.Parse(args)
	if err == nil && len(pos) > 0 {
		return capability.Usagef("%s: unexpected argument %q", c.Flags.Name(), pos[0])
	}
	return err
}

// machineFlag registers --machine and returns its id, nil when not given.
func machineFlag(c *capability.Command) func() *int64 {
	var id int64
	c.Flags.Int64Var(&id, "machine", 0, "machine id from machine list (default: the server's)")
	return func() *int64 { return capability.IfGiven(c, "machine", id) }
}

func runModels(ctx context.Context, c *capability.Command, args []string) error {
	var a ModelsArgs
	var workspace string
	c.Flags.Int64Var(&a.ConnectionID, "connection", 0, "show this connection's capabilities")
	c.Flags.StringVar(&workspace, "workspace-id", "", "exact workspace ID from project list")
	runconfig.RetiredDestinationFlag(c, "project")
	runconfig.RetiredDestinationFlag(c, "binding")
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	// stage models ls is this command's older spelling.
	if len(pos) > 0 && pos[0] != "ls" {
		return capability.Missingf("harness models %s: unknown", pos[0])
	}
	a.WorkspaceID = capability.IfGiven(c, "workspace-id", workspace)
	res, err := Models(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printCapabilities(w, *res.Capabilities) })
}

func runAction(ctx context.Context, c *capability.Command, start bool, args []string) error {
	var connection, task, project, onConnection int64
	var workspace, input string
	var confirm bool
	c.Flags.Int64Var(&connection, "connection", 0, "target connection ID")
	c.Flags.Int64Var(&task, "task", 0, "target task ID")
	c.Flags.Int64Var(&project, "project", 0, "target project ID")
	c.Flags.Int64Var(&onConnection, "on-connection", 0, "connection ID for a project action")
	c.Flags.StringVar(&workspace, "workspace-id", "", "exact workspace from project list for a project action")
	runconfig.RetiredDestinationFlag(c, "binding")
	if start {
		c.Flags.StringVar(&input, "input", "{}", "action input JSON object (- = stdin)")
		c.Flags.BoolVar(&confirm, "confirm", false, "confirm the action")
	}
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	scope := client.ActionScope{
		ConnectionID:   capability.IfGiven(c, "connection", connection),
		TaskID:         capability.IfGiven(c, "task", task),
		ProjectID:      capability.IfGiven(c, "project", project),
		OnConnectionID: capability.IfGiven(c, "on-connection", onConnection),
		WorkspaceID:    workspace,
	}
	if err := scope.Validate(); err != nil {
		return capability.Usagef("%s: %v", c.Flags.Name(), err)
	}
	api := c.API()
	if !start {
		if len(pos) != 0 {
			return capability.Usagef("harness action list: unexpected positional arguments")
		}
		caller, err := api.ActionCaller(ctx, capability.CallerArgs{})
		if err != nil {
			return err
		}
		actions, err := api.Client.ListActions(ctx, scope, caller)
		if err != nil {
			return err
		}
		return c.Out(actions, func(w io.Writer) {
			if len(actions) == 0 {
				fmt.Fprintln(w, "No actions available.")
			}
			for _, a := range actions {
				printAction(w, a)
			}
		})
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return capability.Usagef("harness action run: want one action ID")
	}
	if input == "-" {
		text, err := c.ReadStdin()
		if err != nil {
			return err
		}
		input = *text
	}
	if !strings.HasPrefix(strings.TrimSpace(input), "{") || !json.Valid([]byte(input)) {
		return capability.Usagef("action input must be a JSON object")
	}
	caller, err := api.ActionCaller(ctx, capability.CallerArgs{})
	if err != nil {
		return err
	}
	caller.Confirmed = confirm
	result, err := api.Client.RunAction(ctx, scope, pos[0], json.RawMessage(input), caller)
	if err != nil {
		return err
	}
	if result.JournalError != "" && !c.JSON {
		capability.Warn(c.Stderr, "%s", result.JournalError)
	}
	return c.Out(result, func(w io.Writer) { printActionResult(w, result) })
}

func printConnections(w io.Writer, cs []contract.HarnessConnection) {
	capability.Table(w, "ID\tHARNESS\tLABEL\tMACHINE\tSTATE\tTASKS", func(tw io.Writer) {
		for _, c := range cs {
			state := "active"
			switch {
			case !c.Active:
				state = "replaced"
			case !c.Configured:
				state = "not set up"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%s\t%d\n", c.ID, c.Harness, c.Label, c.MachineID, state, c.Tasks)
		}
	})
}

// PrintList prints a machine's harnesses. cli names the setup command of
// each ("": none, another machine's are not this server's to set up).
func PrintList(w io.Writer, hs client.Harnesses, cli string) {
	p := hs.Machine.Profile
	local := "no local harness processes"
	if p.LocalProcesses {
		local = "local harness processes allowed"
	}
	fmt.Fprintf(w, "machine %s %s\n", hs.Machine.Label, capability.Dim("("+p.Kind+"; "+local+")"))
	for _, d := range hs.Harnesses {
		state := capability.ToneOK.Paint("available")
		if !d.Available {
			state = capability.ToneBad.Paint("unavailable:") + " " + d.Reason
		}
		setup := ""
		if d.Connectable && cli != "" {
			setup = capability.Dim("; " + cli + " harness " + d.Kind + " status")
		}
		placement := string(d.Sessions) + " sessions"
		if d.LocalProcesses {
			placement += ", requires local processes"
		}
		capability.KV(w, d.Kind, "%s, %s, %s%s", d.Name, placement, state, setup)
	}
}

// PrintStatus prints a connection's setup from what its harness declares; d
// may be just the kind.
func PrintStatus(w io.Writer, d client.HarnessDescriptor, st client.HarnessStatus) {
	t := capability.StateTone(st.State)
	capability.Line(w, t, "%s %s", d.Kind, t.Paint(st.State))
	const width = 20
	for _, f := range st.Fields {
		label := f.ID
		for _, sf := range d.Setup.Fields {
			if sf.ID == f.ID {
				label = sf.Label
			}
		}
		val := f.Value
		if val == "" && f.Set {
			val = capability.Dim("(set)")
		}
		capability.KVPad(w, width, label, "%s", val)
	}
	for _, a := range st.Actions {
		if !a.Available && a.Reason != "" {
			capability.KVPad(w, width, a.ID, "%s %s", capability.ToneWarn.Paint("unavailable"), capability.Dim("("+a.Reason+")"))
		}
	}
	if st.Reason != "" && !st.Connected {
		capability.KVPad(w, width, "error", "%s", capability.ToneBad.Paint(st.Reason))
	}
}

func printCapabilities(w io.Writer, c execution.Capabilities) {
	for _, m := range c.Models {
		fmt.Fprintf(w, "%s  %s  %s\n", m.ID, m.Label, m.Reason)
	}
	for _, v := range c.Modes {
		fmt.Fprintf(w, "mode %s  %s\n", v.ID, v.Reason)
	}
	for _, o := range c.Options {
		vals := "TEXT"
		if o.EffectiveKind() != execution.OptionText {
			vals = capability.OptionValues(o.Values, "|")
		}
		when := ""
		if o.DependsOn != nil {
			when = fmt.Sprintf(", with %s=%s", o.DependsOn.Option, capability.OptionValues([]execution.OptionValue{o.DependsOn.Value}, ""))
		}
		fmt.Fprintf(w, "option %s=%s  %s (any model%s)\n", o.ID, vals, o.Title(), when)
	}
	fmt.Fprintln(w, "Use --json for model options, permissions and operation availability.")
}

func printAction(w io.Writer, action execution.Action) {
	fmt.Fprintf(w, "%s  %s\n", action.ID, action.Label)
	if !action.Availability.Available {
		fmt.Fprintf(w, "  Unavailable (%s)\n", action.Availability.Reason)
	}
	if action.Confirm != "" {
		fmt.Fprintln(w, "  "+action.Confirm)
	}
	if action.Destructive {
		warning := "Destructive action"
		if !action.Allows(execution.CallerAgent) {
			warning += " (requires --confirm)"
		}
		fmt.Fprintln(w, "  "+warning)
	}
	for _, field := range action.Input {
		required := ""
		if field.Required {
			required = ", required"
		}
		fmt.Fprintf(w, "  %s  %s (%s%s)\n", field.ID, field.Label, field.Kind, required)
		for _, choice := range field.Choices {
			fmt.Fprintf(w, "    %s  %s\n", choice.ID, choice.Label)
		}
	}
}

func printActionResult(w io.Writer, result execution.ActionResult) {
	if result.Message != "" {
		fmt.Fprintln(w, result.Message)
	}
	if result.Link != "" {
		fmt.Fprintln(w, result.Link)
	}
	if result.Replaced != 0 {
		fmt.Fprintf(w, "Replaced connection #%d\n", result.Replaced)
	}
	for _, fact := range result.Facts {
		fmt.Fprintf(w, "%s  %s", fact.Label, fact.Value)
		if fact.Link != "" {
			fmt.Fprintf(w, "  %s", fact.Link)
		}
		fmt.Fprintln(w)
	}
}
