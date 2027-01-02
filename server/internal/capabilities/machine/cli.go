package machine

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage machine: where work runs and what has room for more

Usage:
  stage machine list [--removed]      the machines that run harnesses: kind, status, load, connections;
                                      --removed: removed ones, to add again with machine pair
  stage machine show ID
  stage machine capacity [--project P]
                                      what each machine can take now: busy or not, runs, projects; with a
                                      project, the connection and workspace to create tasks on

ls and get are short for list and show. stage capacity is stage machine
capacity.
Without a verb: list. Global flags (--url, --json, --human, --team): stage help.
On the server, stage machine also adds, updates and removes machines (pair,
key, rename, rm, ping, update, policy): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	c := cli("machine " + v)
	switch v {
	case "list", "ls":
		var removed bool
		c.Flags.BoolVar(&removed, "removed", false, "list removed machines (re-pair one with machine pair --machine ID)")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) > 0 {
			return capability.Usagef("machine list: unexpected argument %q", pos[0])
		}
		if removed {
			rs, err := c.API().Client.RemovedMachines(ctx)
			if err != nil {
				return err
			}
			return c.Out(rs, func(w io.Writer) { printRemovedMachines(w, rs) })
		}
		res, err := List(ctx, c.API(), struct{}{})
		if err != nil {
			return err
		}
		return c.Out(res.Machines, func(w io.Writer) { printMachines(w, res.Machines) })
	case "show", "get":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		m, err := Show(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(m, func(w io.Writer) { printMachines(w, []client.Machine{m}) })
	case "capacity":
		var a CapacityArgs
		c.Flags.StringVar(&a.Project, "project", "", "project id or title")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) > 0 {
			return capability.Missingf("machine capacity %s: unknown", pos[0])
		}
		res, err := Capacity(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printCapacity(w, res) })
	}
	return capability.Missingf("machine %s: unknown", v)
}

func printMachines(w io.Writer, ms []client.Machine) {
	capability.Table(w, "ID\tLABEL\tKIND\tOS\tSTATUS\tLOAD\tVERSION\tUPDATE\tLAST SEEN\tCONNECTIONS", func(tw io.Writer) {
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
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.ID, m.Label, m.Kind, capability.OrDash(m.OS), status, loadCell(m.Load), capability.OrDash(m.Version), updateCell(m.Update), capability.Time(m.LastSeenAt), list)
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
		fmt.Fprintln(w, capability.Dim("No removed machines."))
		return
	}
	capability.Table(w, "ID\tLABEL\tOS\tLAST SEEN\tREMOVED", func(tw io.Writer) {
		for _, m := range rs {
			os := m.OS
			if os == "" {
				os = "-"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", m.ID, m.Label, os, capability.Time(m.LastSeenAt), capability.Time(&m.RemovedAt))
		}
	})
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

// printCapacity prints one line per machine, then where to create tasks for a
// project, or each machine's projects.
func printCapacity(w io.Writer, c contract.Capacity) {
	capability.Table(w, "ID\tMACHINE\tOS\tSTATUS\tRUNS", func(tw io.Writer) {
		for _, m := range c.Machines {
			label := m.Label
			if m.Here {
				label += " (this one)"
			}
			status := "free"
			switch {
			case !m.Usable:
				status = "can't take work: " + m.Unusable
			case m.Busy:
				status = "busy: " + m.BusyReason
			}
			runs := "-"
			if m.Runs != nil {
				runs = fmt.Sprint(*m.Runs)
				if m.RunLimit != nil {
					runs += fmt.Sprintf(" of %d", *m.RunLimit)
				}
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", m.ID, label, capability.OrDash(m.OS), status, runs)
		}
	})
	for _, m := range c.Machines {
		if c.Project != nil && !m.Usable || len(m.Harnesses) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", m.Label)
		for _, h := range m.Harnesses {
			if len(h.Workspaces) == 0 {
				fmt.Fprintf(w, "  %s  --connection %d\n", h.Name, h.ConnectionID)
			}
			for _, ws := range h.Workspaces {
				fmt.Fprintf(w, "  %s  --connection %d --workspace-id %s  (%s)\n", h.Name, h.ConnectionID, ws.WorkspaceID, ws.Path)
			}
		}
		if len(m.Projects) > 0 {
			names := make([]string, len(m.Projects))
			for i, p := range m.Projects {
				names[i] = fmt.Sprintf("%d %s", p.ID, p.Title)
			}
			fmt.Fprintf(w, "  projects: %s\n", strings.Join(names, ", "))
		}
	}
	if c.Waiting != nil && *c.Waiting > 0 {
		fmt.Fprintf(w, "\n%d Auto tasks wait for a machine\n", *c.Waiting)
	}
}
