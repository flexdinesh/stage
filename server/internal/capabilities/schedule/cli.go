package schedule

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/capability/runconfig"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage schedule: recurring work

Each cron fire creates a task from the schedule. Run by Stage (default) it
launches; run by agent it waits ready for an agent to claim.

Usage:
  stage schedule list [--project P] [--due-within DUR]
  stage schedule show ID              with its prompt and recent runs
  stage schedule create --title T --cron CRON --tz ZONE [config] [--notes TEXT] [--paused]
                        [--run-by stage|agent]
  stage schedule edit ID [config] [--cron CRON] [--tz ZONE] [--notes TEXT] [--run-by stage|agent]
  stage schedule pause|resume ID      resuming never fires a missed time
  stage schedule run ID               run it once now, paused or not
  stage schedule preview --cron CRON --tz ZONE
                                      the next three fire times
  stage schedule delete ID            tasks it created stay

Cron: 5 fields (minute hour day-of-month month day-of-week) or @hourly, @daily,
@weekly, @monthly. ZONE is an IANA name such as America/New_York.
Config: [--prompt TEXT|- | --prompt-file PATH] [--image PATH]... [--project P]
        [--connection ID --workspace-id ID] from project list: required unless run by agent
        or paused. Edit: --no-connection removes the harness (pause the schedule first).
        [--execution-config JSON] harness models shows the choices; null clears it on edit.
        edit also takes --title.
--notes is the first journal note of each task it creates.
--caller-connection ID --caller-session ID on create: the session that creates it.
ls, add and rm are short for list, create and delete. Without a verb: list.
Global flags (--url, --json, --human, --team): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	c := cli("schedule " + v)
	// parseID parses the flags and the schedule id, the only positional arg.
	parseID := func() (int64, error) {
		pos, err := c.Parse(rest)
		if err != nil {
			return 0, err
		}
		return c.OneID(pos)
	}
	printSchedule := func(s contract.Schedule, err error) error {
		if err != nil {
			return err
		}
		return c.Out(s, func(w io.Writer) { printOne(w, s) })
	}
	switch v {
	case "list", "ls":
		var a ListArgs
		c.Flags.StringVar(&a.Project, "project", "", "project")
		c.Flags.StringVar(&a.DueWithin, "due-within", "", "only unpaused schedules firing within this Go duration (e.g. 24h)")
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		res, err := List(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printRows(w, res.Schedules) })
	case "show", "get":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Show(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { PrintDetail(w, res) })
	case "create", "add", "new":
		caller := c.SessionFlags("caller")
		var f runconfig.Flags
		var a CreateArgs
		f.Register(c)
		c.Flags.StringVar(&a.Notes, "notes", "", "note template for spawned tasks")
		c.Flags.StringVar(&a.Cron, "cron", "", "cron")
		c.Flags.StringVar(&a.Tz, "tz", "", "zone")
		c.Flags.BoolVar(&a.Paused, "paused", false, "create paused")
		c.Flags.StringVar(&a.RunBy, "run-by", "", "stage (default: each run launches on --connection/--workspace-id)|agent (each run is a ready task for an agent to claim; no connection needed)")
		_, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if a.Args, err = f.Create(c); err != nil {
			return err
		}
		if a.CallerSession, err = caller(); err != nil {
			return err
		}
		return printSchedule(Create(ctx, c.API(), a))
	case "edit", "update":
		var f runconfig.Flags
		var cron, tz, notes, runBy string
		f.Register(c)
		c.Flags.StringVar(&notes, "notes", "", "note template for spawned tasks")
		c.Flags.StringVar(&cron, "cron", "", "cron")
		c.Flags.StringVar(&tz, "tz", "", "zone")
		c.Flags.StringVar(&runBy, "run-by", "", "stage|agent: who runs the tasks it spawns")
		id, err := parseID()
		if err != nil {
			return err
		}
		e, err := f.Edit(c, id)
		if err != nil {
			return err
		}
		return printSchedule(Edit(ctx, c.API(), EditArgs{
			Edit: e, Notes: capability.IfGiven(c, "notes", notes), Cron: capability.IfGiven(c, "cron", cron),
			Tz: capability.IfGiven(c, "tz", tz), RunBy: capability.IfGiven(c, "run-by", runBy),
		}))
	case "pause", "resume":
		id, err := parseID()
		if err != nil {
			return err
		}
		paused := v == "pause"
		return printSchedule(Edit(ctx, c.API(), EditArgs{Edit: runconfig.Edit{ID: id}, Paused: &paused}))
	case "delete", "rm":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Delete(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { capability.Success(w, "Deleted schedule %d", id) })
	case "run":
		id, err := parseID()
		if err != nil {
			return err
		}
		res, err := Run(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			if res.RunBy == contract.RunByAgent && res.State == contract.StateBacklog {
				capability.Success(w, "Task #%d is ready for an agent to claim (task claim %d)", res.ID, res.ID)
			}
			capability.PrintTask(w, res)
		})
	case "preview":
		var a PreviewArgs
		c.Flags.StringVar(&a.Cron, "cron", "", "cron")
		c.Flags.StringVar(&a.Tz, "tz", "", "zone")
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		res, err := Preview(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			for _, t := range res.Next {
				fmt.Fprintln(w, t.Format(time.RFC3339))
			}
		})
	}
	return capability.Missingf("schedule %s: unknown", v)
}

func printRows(w io.Writer, ss []contract.Schedule) {
	capability.Table(w, "ID\tNEXT\tCRON\tTZ\tPAUSED\tRUN BY\tPROJECT\tTITLE", func(tw io.Writer) {
		for _, s := range ss {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%v\t%s\t%s\t%s\n", s.ID, capability.Time(s.NextRunAt), s.Cron, s.Tz, s.Paused, s.RunBy, s.ProjectTitle, s.Title)
		}
	})
}

func printOne(w io.Writer, s contract.Schedule) {
	fmt.Fprintf(w, "schedule %d  %s  %s  (%s %s)  next %s\n", s.ID, s.Title, s.ProjectTitle, s.Cron, s.Tz, capability.Time(s.NextRunAt))
	capability.PrintStageLink(w, s.StageLink)
	fmt.Fprintf(w, "  run by %s\n", s.RunBy)
	if s.ConnectionID == nil {
		if s.RunBy != contract.RunByAgent {
			fmt.Fprintln(w, "  no harness yet")
		}
	} else if s.WorkspaceID != "" {
		fmt.Fprintf(w, "  connection %d  workspace %s\n", *s.ConnectionID, s.WorkspaceID)
	}
	if s.Paused {
		fmt.Fprintln(w, "  paused")
	}
}

// PrintDetail prints a schedule with its prompt and recent runs.
func PrintDetail(w io.Writer, d client.ScheduleDetail) {
	printOne(w, d.Schedule)
	fmt.Fprintf(w, "\n%s\n", strings.TrimRight(d.Prompt, "\n"))
	for _, r := range d.Runs {
		task := "-"
		if r.TaskID != nil {
			task = fmt.Sprintf("task %d", *r.TaskID)
		}
		fmt.Fprintf(w, "  %s  %s  %s  %s\n", r.FireAt.Local().Format("2006-01-02 15:04"), r.Outcome, task, r.Detail)
	}
}
