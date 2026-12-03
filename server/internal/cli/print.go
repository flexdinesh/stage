package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func table(w io.Writer, header string, rows func(tw io.Writer)) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, header)
	rows(tw)
	_ = tw.Flush()
}

func orDash(s *string) string {
	if s == nil || *s == "" {
		return "-"
	}
	return *s
}

func ts(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func printContext(w io.Writer, c agenttools.ContextOut) {
	session := ""
	if c.Session != nil {
		session = fmt.Sprintf("%s (connection %d)", c.Session.ExternalSessionID, c.Session.ConnectionID)
		if c.SessionSource != "" {
			session += ", from " + c.SessionSource
		}
	} else if c.CallerWarning != "" {
		session = "- (" + c.CallerWarning + ")"
	}
	fmt.Fprintf(w, "session  %s\ncwd      %s\napi      %s\n", dash(session), dash(c.Cwd), c.APIURL)
	if c.Project != nil {
		fmt.Fprintf(w, "project  %d %s (from %s)\n", c.Project.ID, c.Project.Title, c.ProjectSource)
	} else {
		fmt.Fprintf(w, "project  - (%s)\n", c.ProjectError)
	}
	if c.BindingID != nil {
		fmt.Fprintf(w, "binding  %d\n", *c.BindingID)
	}
	if c.WorkspaceID != "" {
		fmt.Fprintf(w, "workspace %s\n", c.WorkspaceID)
	}
	if c.TreeID != nil {
		fmt.Fprintf(w, "tree     %d %s\n", *c.TreeID, orDash(c.TreeTitle))
	}
	if c.CallerTaskID != nil {
		fmt.Fprintf(w, "task     %d\n", *c.CallerTaskID)
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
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
			vals = optionValues(o.Values, "|")
		}
		when := ""
		if o.DependsOn != nil {
			when = fmt.Sprintf(", with %s=%s", o.DependsOn.Option, optionValues([]execution.OptionValue{o.DependsOn.Value}, ""))
		}
		fmt.Fprintf(w, "option %s=%s  %s (any model%s)\n", o.ID, vals, o.Title(), when)
	}
	fmt.Fprintln(w, "Use --json for model options, permissions and operation availability.")
}

// optionValues joins option values as the CLI prints them (strings
// unquoted).
func optionValues(vs []execution.OptionValue, sep string) string {
	out := make([]string, len(vs))
	for i, v := range vs {
		b, _ := v.MarshalJSON()
		out[i] = strings.Trim(string(b), `"`)
	}
	return strings.Join(out, sep)
}

func printTaskRows(w io.Writer, res agenttools.TasksOut) {
	table(w, "ID\tSTATE\tPROJECT\tTITLE\tWAITS ON", func(tw io.Writer) {
		for _, t := range res.Tasks {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", t.ID, t.State, t.Project, t.Title, waitsOn(t.Needs, t.StartAt))
		}
	})
	if res.Total > len(res.Tasks) {
		fmt.Fprintf(w, "(%d of %d; --limit for more)\n", len(res.Tasks), res.Total)
	}
}

func waitsOn(needs []int64, start *time.Time) string {
	switch {
	case len(needs) > 0:
		return "needs " + needLabels(needs)
	case start != nil:
		return "start " + ts(start)
	}
	return "-"
}

func printTask(w io.Writer, t client.Task) {
	fmt.Fprintf(w, "task %d  %s  [%s]  %s\n", t.ID, t.Title, t.State, t.ProjectTitle)
	fmt.Fprintf(w, "  state revision %d\n", t.StateRevision)
	model, permission, mode := "harness default", "", ""
	if !t.ConnectionActive && t.ConnectionID > 0 {
		fmt.Fprintf(w, "  replaced connection %d (%s): history only\n", t.ConnectionID, t.ConnectionLabel)
	}
	if t.ConnectionID > 0 {
		fmt.Fprintf(w, "  connection %d\n", t.ConnectionID)
	}
	if t.WorkspaceID != "" {
		fmt.Fprintf(w, "  workspace %s\n", t.WorkspaceID)
	}
	if cfg := t.ExecutionConfig; cfg != nil {
		if cfg.Model != "" {
			model = cfg.Model
		}
		permission, mode = cfg.Permission, cfg.Mode
	}
	fmt.Fprintf(w, "  model    %s  %s  %s\n", model, permission, mode)
	if cfg := t.ExecutionConfig; cfg != nil && len(cfg.Options) > 0 {
		opts := make([]string, len(cfg.Options))
		for i, o := range cfg.Options {
			opts[i] = o.ID + "=" + optionValues([]execution.OptionValue{o.Value}, "")
		}
		fmt.Fprintf(w, "  options  %s\n", strings.Join(opts, " "))
	}
	if t.TreeID != nil {
		mode := "-"
		if t.EffectiveStartMode != nil {
			mode = string(*t.EffectiveStartMode)
		}
		fmt.Fprintf(w, "  tree     %d %s (start %s)\n", *t.TreeID, orDash(t.TreeTitle), mode)
	}
	if s := waitsOn(t.Needs, t.StartAt); s != "-" {
		fmt.Fprintf(w, "  waits on %s\n", s)
	}
	if t.Readiness != nil {
		fmt.Fprintf(w, "  readiness %s\n", *t.Readiness)
	}
	if t.Adopted {
		fmt.Fprintln(w, "  adopted  tracks an existing session (stage never starts it)")
	}
	if t.OriginSession != nil {
		fmt.Fprintf(w, "  created by connection %d session %s %s\n", t.OriginSession.ConnectionID, t.OriginSession.ExternalSessionID, orDash(t.OriginSessionTitle))
	}
	if t.Session != nil {
		fmt.Fprintf(w, "  session  %s\n", t.Session.ExternalSessionID)
	}
	if open := orFirst(t.Links.Web, t.Links.Native); open != "" {
		fmt.Fprintf(w, "  open     %s\n", open)
	}
	if t.LastError != nil {
		fmt.Fprintf(w, "  error    %s\n", *t.LastError)
	}
}

func printAnyTask(w io.Writer, v any) {
	switch t := v.(type) {
	case client.Task:
		printTask(w, t)
	case client.TaskDetail:
		printTaskDetail(w, t)
	default:
		fmt.Fprintf(w, "%v\n", v)
	}
}

func printTaskDetail(w io.Writer, d client.TaskDetail) {
	printTask(w, d.Task)
	for _, session := range d.Sessions {
		state, current := session.State, ""
		if state == "" {
			state = "unknown"
		}
		if session.Current {
			current = " (current)"
		}
		fmt.Fprintf(w, "  attempt %d  %s  %s%s\n", session.Attempt, state, session.Session.ExternalSessionID, current)
	}
	printUsage(w, d.Usage)
	printHandoff(w, d)
	fmt.Fprintf(w, "\n%s\n", strings.TrimRight(d.Prompt, "\n"))
	if d.FinalReply != nil {
		fmt.Fprintf(w, "\nFinal reply\n%s\n", d.FinalReply.Text)
	}
	if len(d.Events) > 0 {
		fmt.Fprintln(w)
		for _, e := range d.Events {
			fmt.Fprintf(w, "  %s  %s  %s\n", e.At.Local().Format("2006-01-02 15:04:05"), e.ToState, e.Detail)
		}
	}
}

// printHandoff: the toggle for a task with needs, then the current
// attempt's record per need.
func printHandoff(w io.Writer, d client.TaskDetail) {
	if len(d.Needs) > 0 {
		state := "on"
		if !d.Handoff {
			state = "off"
		}
		fmt.Fprintf(w, "  handoff  %s\n", state)
	}
	for _, h := range d.CurrentHandoffs {
		from := h.SourceTitle
		if h.SourceTaskID != nil {
			from = fmt.Sprintf("#%d", *h.SourceTaskID)
		}
		switch h.Status {
		case db.HandoffSent:
			fmt.Fprintf(w, "  handoff  sent from %s (attempt %d, %d chars)\n", from, h.Attempt, len([]rune(h.Text)))
		default:
			reason := ""
			if h.Reason != nil {
				reason = *h.Reason
			}
			fmt.Fprintf(w, "  handoff  skipped from %s (attempt %d): %s\n", from, h.Attempt, reason)
		}
	}
	if s := d.CurrentSteering; s != nil {
		fmt.Fprintf(w, "  steering brief  attempt %d, %d chars\n", s.Attempt, len([]rune(s.Brief)))
	}
}

// needLabels is "#3 #5".
func needLabels(ids []int64) string {
	labels := make([]string, len(ids))
	for i, id := range ids {
		labels[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(labels, " ")
}

func printTreeRows(w io.Writer, res agenttools.TreesOut) {
	if len(res.Trees) == 0 {
		fmt.Fprintln(w, "no trees")
		return
	}
	table(w, "ID\tMODE\tTASKS\tLEVELS\tSTATES\tPROJECTS\tTITLE", func(tw io.Writer) {
		for _, t := range res.Trees {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%s\t%s\t%s\n", t.ID, t.StartMode, t.Tasks, t.Levels, stateCounts(t.States),
				strings.Join(t.Projects, ","), t.Title)
		}
	})
}

// stateCounts is "running 1, ready 2" in lifecycle order.
func stateCounts(m map[string]int) string {
	var parts []string
	for _, k := range []string{"needs_input", "ready", "running", "launching", "blocked", "backlog", "done", "failed", "interrupted", "cancelled", "completed"} {
		if n := m[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k, n))
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func printAnyTree(w io.Writer, v any) {
	if t, ok := v.(client.TreeDetail); ok {
		printTree(w, t)
		return
	}
	if t, ok := v.(client.TreeBrief); ok {
		printTreeBrief(w, t)
		return
	}
	fmt.Fprintf(w, "%v\n", v)
}

// printTree prints a tree's levels (roots first): each member's state, id,
// title, needs and readiness.
func printTree(w io.Writer, t client.TreeDetail) {
	fmt.Fprintf(w, "tree %d  %s  (%s)  %d tasks, %d levels\n", t.ID, t.Title, t.StartMode, len(t.Tasks), len(t.Levels))
	if st := t.Steerer; st != nil {
		fmt.Fprintf(w, "steered by #%d %s [%s], %d pending\n", st.TaskID, st.Title, st.State, st.Pending)
	}
	if t.AgentRun != nil {
		fmt.Fprintln(w, "agent-run: Stage launches no member on its own until the tree is released")
	}
	byID := make(map[int64]client.Task, len(t.Tasks))
	for _, m := range t.Tasks {
		byID[m.ID] = m
	}
	table(w, "  LEVEL\tID\tSTATE\tTITLE\tNEEDS\tREADINESS", func(tw io.Writer) {
		for lvl, ids := range t.Levels {
			for _, id := range ids {
				m, ok := byID[id]
				if !ok {
					continue
				}
				needs, ready := "-", "-"
				if len(m.Needs) > 0 {
					needs = needLabels(m.Needs)
				}
				if m.Readiness != nil {
					ready = string(*m.Readiness)
				}
				state := string(m.State)
				if m.AgentRun != nil && m.AgentRun.Active {
					state += " (agent)"
				}
				fmt.Fprintf(tw, "  %d\t#%d\t%s\t%s\t%s\t%s\n", lvl, m.ID, state, m.Title, needs, ready)
			}
		}
	})
	if len(t.Levels) > 1 {
		fmt.Fprintln(w, dim("  Same LEVEL may run in parallel; a task starts once every NEED is completed."))
	}
}

// printSteerer prints a set or stop steering result.
func printSteerer(w io.Writer, res client.SteererResult) {
	if res.Task != nil {
		success(w, "Steering tree %d with #%d %s %s", res.Tree.ID, res.Task.ID, dim("["+string(res.Task.State)+"]"), res.Task.Title)
	} else {
		success(w, "Stopped steering tree %d", res.Tree.ID)
	}
	for _, msg := range res.Warnings {
		warn(w, "%s", msg)
	}
}

// printSteeringEvents prints a steering feed page, one event per line.
func printSteeringEvents(w io.Writer, res client.SteeringEvents) {
	if len(res.Events) == 0 {
		warn(w, "No steering events")
	}
	table(w, "ID\tKIND\tTASK\tBY\tPAYLOAD", func(tw io.Writer) {
		for _, e := range res.Events {
			task, by := "-", "-"
			if e.TaskID != nil {
				task = fmt.Sprintf("#%d", *e.TaskID)
			}
			if e.Self {
				by = "steerer"
			} else if e.CausedBy != nil && e.CausedBy.TaskID != nil {
				by = fmt.Sprintf("#%d", *e.CausedBy.TaskID)
			} else if e.CausedBy != nil {
				by = "agent"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", e.ID, e.Kind, task, by, e.Payload)
		}
	})
	if res.HasMore && len(res.Events) > 0 {
		fmt.Fprintf(w, "more: --after %d\n", res.Events[len(res.Events)-1].ID)
	}
}

func printTreeStart(w io.Writer, res client.TreeStart) {
	if len(res.Started) == 0 && len(res.Errors) == 0 {
		warn(w, "No ready tasks")
	}
	for _, t := range res.Started {
		success(w, "Started #%d %s %s", t.ID, dim("["+string(t.State)+"]"), t.Title)
	}
	for _, e := range res.Errors {
		line(w, toneBad, "Failed #%d: %s", e.TaskID, e.Error)
	}
}

func printSchedules(w io.Writer, ss []db.Schedule) {
	table(w, "ID\tNEXT\tCRON\tTZ\tPAUSED\tPROJECT\tTITLE", func(tw io.Writer) {
		for _, s := range ss {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%v\t%s\t%s\n", s.ID, ts(s.NextRunAt), s.Cron, s.Tz, s.Paused, s.ProjectTitle, s.Title)
		}
	})
}

func printSchedule(w io.Writer, s db.Schedule) {
	fmt.Fprintf(w, "schedule %d  %s  %s  (%s %s)  next %s\n", s.ID, s.Title, s.ProjectTitle, s.Cron, s.Tz, ts(s.NextRunAt))
	if s.WorkspaceID != "" {
		fmt.Fprintf(w, "  connection %d  workspace %s\n", s.ConnectionID, s.WorkspaceID)
	}
	if s.Paused {
		fmt.Fprintln(w, "  paused")
	}
}

func printAnySchedule(w io.Writer, v any) {
	if s, ok := v.(db.Schedule); ok {
		printSchedule(w, s)
		return
	}
	fmt.Fprintf(w, "%v\n", v)
}

func printScheduleDetail(w io.Writer, d client.ScheduleDetail) {
	printSchedule(w, d.Schedule)
	fmt.Fprintf(w, "\n%s\n", strings.TrimRight(d.Prompt, "\n"))
	for _, r := range d.Runs {
		task := "-"
		if r.TaskID != nil {
			task = fmt.Sprintf("task %d", *r.TaskID)
		}
		fmt.Fprintf(w, "  %s  %s  %s  %s\n", r.FireAt.Local().Format("2006-01-02 15:04"), r.Outcome, task, r.Detail)
	}
}

func printSessionDetail(w io.Writer, d client.SessionContext) {
	project := "-"
	if d.Project != nil {
		project = d.Project.Title
	}
	fmt.Fprintf(w, "session %s (connection %d)  %s  %s\n", d.Session.ExternalSessionID, d.Session.ConnectionID, d.Title, project)
	if d.Task != nil {
		fmt.Fprintf(w, "  task  %d %s\n", d.Task.ID, d.Task.Title)
	}
}

// printRef prints what a reference names: a task (with its session id), a
// tree, a schedule, a project, a journal entry, or a session (with its task),
// then how to read the full conversation.
func printRef(w io.Writer, r agenttools.RefOut) {
	switch {
	case r.Tree != nil:
		printTree(w, *r.Tree)
	case r.Schedule != nil:
		printScheduleDetail(w, *r.Schedule)
	case r.Project != nil:
		fmt.Fprintf(w, "project %d  %s\n", r.Project.ID, r.Project.Title)
	case r.Entry != nil:
		printJournalEntry(w, *r.Entry)
		fmt.Fprintf(w, "\n%s\n", strings.TrimRight(r.Entry.Text, "\n"))
	case r.Kind == "session" && r.Session != nil:
		printSessionDetail(w, *r.Session)
	case r.Task != nil:
		printTaskDetail(w, *r.Task)
	}
	if r.SessionRef != nil && r.Session == nil {
		fmt.Fprintf(w, "session %s (connection %d)  %s\n", r.SessionRef.ExternalSessionID, r.SessionRef.ConnectionID, r.SessionTitle)
	}
	for _, link := range []string{r.Links.Web, r.Links.Native} {
		if link != "" {
			fmt.Fprintln(w, link)
		}
	}
	if r.Next != "" {
		fmt.Fprintf(w, "\n%s\n", r.Next)
	}
}

// span is to - from rounded to seconds; "-" when either end is unknown.
func span(from, to *time.Time) string {
	if from == nil || to == nil || from.IsZero() || to.Before(*from) {
		return "-"
	}
	return to.Sub(*from).Round(time.Second).String()
}

// printUsage prints the session's usage on one line: turns, input (all of
// it, with the cache reads), output, working time and a reported cost.
func printUsage(w io.Writer, u *execution.Usage) {
	if u == nil {
		return
	}
	turns := "turns"
	if u.Turns == 1 {
		turns = "turn"
	}
	in := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	parts := []string{fmt.Sprintf("%d %s", u.Turns, turns), compactCount(in) + " in"}
	if u.CacheReadTokens > 0 {
		parts[1] += " (" + compactCount(u.CacheReadTokens) + " cached)"
	}
	parts = append(parts, compactCount(u.OutputTokens)+" out")
	if u.WorkingMs > 0 {
		parts = append(parts, (time.Duration(u.WorkingMs)*time.Millisecond).Round(time.Second).String()+" working")
	}
	if u.CostUSD != nil {
		parts = append(parts, fmt.Sprintf("$%.2f", *u.CostUSD))
	}
	fmt.Fprintf(w, "  usage    %s\n", strings.Join(parts, " · "))
}

// compactCount is n with a k or M suffix and one decimal (4875 is 4.9k).
func compactCount(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 999_950:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	}
}

// orFirst is the first nonempty value.
func orFirst(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
