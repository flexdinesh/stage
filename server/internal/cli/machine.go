package cli

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
)

// runMachine is `stage machine rename|rm|ping|pair|update|policy|key`: a
// person's administration of the machines that run harnesses for the server
// (docs/api.md "Machines"). Reading them is the machine capability.
func runMachine(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "")
	if v == "key" {
		return runMachineKey(ctx, env, rest)
	}
	c := newCmd(env, "machine "+v)
	var label, to string
	var check bool
	var repair int64
	switch v {
	case "rename", "rm", "ping", "policy":
	case "pair":
		c.fs.StringVar(&label, "label", "", "name for the machine it adds (default: the worker's host name)")
		c.fs.Int64Var(&repair, "machine", 0, "re-pair this removed machine: it comes back with its id, tasks and connections")
	case "update":
		c.fs.StringVar(&to, "to", "", "release version (stable worker) or 40-hex commit of main (Stage Dev worker); default the main server's build")
		c.fs.BoolVar(&check, "check", false, "Stage Dev: run mise run check before building")
	default:
		return Usagef("machine %s: unknown (want ls, rename, rm, ping, pair, update, policy or key)", v)
	}
	if err := c.parse(rest); err != nil {
		return err
	}
	cl := c.apiClient()
	switch v {
	case "rename":
		if len(c.pos) < 2 {
			return Usagef("machine rename: want ID LABEL")
		}
		id, err := parseID(c.pos[0])
		if err != nil {
			return err
		}
		m, err := cl.RenameMachine(ctx, id, strings.Join(c.pos[1:], " "))
		if err != nil {
			return err
		}
		return c.out(m, func(w io.Writer) { Success(w, "Renamed machine %d to %s", m.ID, m.Label) })
	case "rm":
		id, err := c.oneID()
		if err != nil {
			return err
		}
		if err := cl.RemoveMachine(ctx, id); err != nil {
			return err
		}
		return c.out(map[string]any{"id": id, "removed": true}, func(w io.Writer) {
			Success(w, "Removed machine %d %s", id, Dim("(its token is revoked; its connections retire as history)"))
		})
	case "ping":
		id, err := c.oneID()
		if err != nil {
			return err
		}
		p, err := cl.PingMachine(ctx, id)
		if err != nil {
			return err
		}
		return c.out(p, func(w io.Writer) {
			Success(w, "Machine %d answered in %d ms %s", p.MachineID, p.LatencyMs, Dim("(stage "+p.Version+")"))
		})
	case "update":
		id, err := c.oneID()
		if err != nil {
			return err
		}
		target, err := cl.UpdateMachine(ctx, id, to, check)
		if err != nil {
			return err
		}
		return c.out(map[string]any{"id": id, "target": target}, func(w io.Writer) {
			Success(w, "Machine %d is updating to %s %s", id, target, Dim("(the worker restarts; see stage machine ls)"))
		})
	case "policy":
		if len(c.pos) != 2 {
			return Usagef("machine policy: want ID off|notify|auto")
		}
		id, err := parseID(c.pos[0])
		if err != nil {
			return err
		}
		m, err := cl.SetMachineUpdatePolicy(ctx, id, c.pos[1])
		if err != nil {
			return err
		}
		return c.out(m, func(w io.Writer) { Success(w, "Machine %d update policy: %s", m.ID, c.pos[1]) })
	default: // pair
		if len(c.pos) > 0 {
			return Usagef("machine pair: unexpected argument %q (name it with --label)", c.pos[0])
		}
		var p client.Pairing
		var err error
		if repair != 0 {
			p, err = cl.RepairMachine(ctx, repair, label)
		} else {
			p, err = cl.PairMachine(ctx, label)
		}
		if err != nil {
			return err
		}
		return c.out(p, func(w io.Writer) { printPairing(w, p) })
	}
}

func printPairing(w io.Writer, p client.Pairing) {
	Success(w, "Pairing link ready %s", Dim("(expires "+p.ExpiresAt.Local().Format(time.Kitchen)+", works once)"))
	KV(w, "link", "%s", p.Link)
	if p.Label != "" {
		KV(w, "name", "%s", p.Label)
	}
	nextStepsOn(w, "on the machine to add", Step{p.Command, ""})
}
