package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
)

// runMachine is `stage machine ls|rename|rm|ping|pair|update|policy|key`:
// the machines that run harnesses for the server (docs/api.md "Machines").
func runMachine(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	if v == "key" {
		return runMachineKey(ctx, env, rest)
	}
	c := newCmd(env, "machine "+v)
	var label, to string
	var check, removed bool
	var repair int64
	switch v {
	case "ls", "list":
		c.fs.BoolVar(&removed, "removed", false, "list removed machines (re-pair one with machine pair --machine ID)")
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
	case "ls", "list":
		if len(c.pos) > 0 {
			return Usagef("machine ls: unexpected argument %q", c.pos[0])
		}
		if removed {
			rs, err := cl.RemovedMachines(ctx)
			if err != nil {
				return err
			}
			return c.out(rs, func(w io.Writer) { printRemovedMachines(w, rs) })
		}
		ms, err := cl.Machines(ctx)
		if err != nil {
			return err
		}
		return c.out(ms, func(w io.Writer) { printMachines(w, ms) })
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

func printMachines(w io.Writer, ms []client.Machine) {
	table(w, "ID\tLABEL\tKIND\tOS\tSTATUS\tLOAD\tVERSION\tUPDATE\tLAST SEEN\tCONNECTIONS", func(tw io.Writer) {
		for _, m := range ms {
			status := machineStatusCell(m, time.Now())
			conns := make([]string, len(m.Connections))
			for i, c := range m.Connections {
				conns[i] = fmt.Sprintf("%s #%d", c.Harness, c.ID)
			}
			list := strings.Join(conns, ", ")
			if list == "" {
				list = "-"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.ID, m.Label, m.Kind, orDash(m.OS), status, loadCell(m.Load), orDash(m.Version), updateCell(m.Update), ts(m.LastSeenAt), list)
		}
	})
}

// loadCell is a machine's LOAD cell: its level with the worst resource
// ("overloaded memory"), "-" when unknown.
func loadCell(l *client.MachineLoad) string {
	switch {
	case l == nil || l.Level == "" || l.Level == "unknown":
		return "-"
	case len(l.Reasons) > 0:
		return l.Level + " " + l.Reasons[0].Resource
	}
	return l.Level
}

// machineStatusCell is a machine's STATUS cell; offline says for how long
// ("offline 12m", "offline 4d"), or "offline (never connected)" for a worker
// that joined but never connected (no contact, or no OS reported yet).
func machineStatusCell(m client.Machine, now time.Time) string {
	status := strings.ReplaceAll(m.Status, "_", " ")
	if status == "" {
		status = "offline"
		if m.Online {
			status = "online"
		}
	}
	if status != "offline" || m.Kind == "local" {
		return status
	}
	if m.LastSeenAt == nil || m.OS == nil {
		return "offline (never connected)"
	}
	return "offline " + sinceShort(now.Sub(*m.LastSeenAt))
}

// sinceShort is d in its largest whole unit: "45s", "12m", "3h", "4d".
func sinceShort(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d > 0:
		return fmt.Sprintf("%ds", int(d/time.Second))
	}
	return "0s"
}

func printRemovedMachines(w io.Writer, rs []client.RemovedMachine) {
	if len(rs) == 0 {
		fmt.Fprintln(w, Dim("No removed machines."))
		return
	}
	table(w, "ID\tLABEL\tOS\tLAST SEEN\tREMOVED", func(tw io.Writer) {
		for _, m := range rs {
			os := m.OS
			if os == "" {
				os = "-"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", m.ID, m.Label, os, ts(m.LastSeenAt), ts(&m.RemovedAt))
		}
	})
}

func printPairing(w io.Writer, p client.Pairing) {
	Success(w, "Pairing link ready %s", Dim("(expires "+p.ExpiresAt.Local().Format(time.Kitchen)+", works once)"))
	KV(w, "link", "%s", p.Link)
	if p.Label != "" {
		KV(w, "name", "%s", p.Label)
	}
	nextStepsOn(w, "on the machine to add", Step{p.Command, ""})
}

// updateCell is a machine's update column: status and policy, the target
// when behind and what stops it ("-" for the local machine).
func updateCell(u *client.MachineUpdate) string {
	if u == nil {
		return "-"
	}
	cell := strings.ReplaceAll(u.Status, "_", " ")
	if u.Status == "behind" && u.Target != nil {
		t := *u.Target
		if len(t) == 40 {
			t = t[:12]
		}
		cell += " (" + t + ")"
	}
	switch {
	case u.Problem != nil && u.Retry != nil:
		cell += ", retrying: " + u.Problem.Summary
	case u.Problem != nil:
		cell += ", needs you: " + u.Problem.Summary
	}
	return cell + " [" + u.Policy + "]"
}
