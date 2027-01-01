package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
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
	if c.LaunchAttempt > 0 {
		fmt.Fprintf(w, "attempt  %d, secret requests available: %t\n", c.LaunchAttempt, c.SecretRequestsAvailable)
		if c.SecretRequestsReason != "" {
			fmt.Fprintln(w, c.SecretRequestsReason)
		}
	}
	if c.Machines != "" {
		fmt.Fprintf(w, "machines %s\n", c.Machines)
	}
}

// printCapacity prints one line per machine, then where to create tasks for a
// project, or each machine's projects.
func printCapacity(w io.Writer, c contract.Capacity) {
	table(w, "ID\tMACHINE\tOS\tSTATUS\tRUNS", func(tw io.Writer) {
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
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", m.ID, label, orDash(m.OS), status, runs)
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
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", t.ID, rowState(t), t.Project, t.Title, waitsOn(t.Needs))
		}
	})
	if res.Total > len(res.Tasks) {
		fmt.Fprintf(w, "(%d of %d; --limit for more)\n", len(res.Tasks), res.Total)
	}
}

// rowState is a row's state, marking an agent claim and a stale one.
func rowState(t agenttools.TaskRow) string {
	switch {
	case t.Stale:
		return string(t.Status) + " (agent, stale)"
	case t.Claimed:
		return string(t.Status) + " (agent)"
	}
	return string(t.Status)
}

func waitsOn(needs []int64) string {
	if len(needs) > 0 {
		return "needs " + needLabels(needs)
	}
	return "-"
}

// claimantText names who works a claim: the reporter, then the session.
func claimantText(session *contract.SessionRef, reporter *contract.Reporter) string {
	parts := []string{}
	if reporter != nil {
		parts = append(parts, reporter.String())
	}
	if session != nil {
		parts = append(parts, fmt.Sprintf("connection %d session %s", session.ConnectionID, session.ExternalSessionID))
	}
	if len(parts) == 0 {
		return "no session"
	}
	return strings.Join(parts, ", ")
}

// printStageLink prints the link that opens a record in Stage.
func printStageLink(w io.Writer, link string) {
	if link != "" {
		fmt.Fprintf(w, "  %s\n", link)
	}
}

func printTask(w io.Writer, t client.Task) {
	fmt.Fprintf(w, "task %d  %s  [%s]  %s\n", t.ID, t.Title, t.Status, t.ProjectTitle)
	printStageLink(w, t.StageLink)
	fmt.Fprintf(w, "  state revision %d\n", t.StateRevision)
	if t.Stop != nil && t.Stop.State == "pending" {
		fmt.Fprintln(w, "  stop not confirmed yet: the machine may be offline; Stage sends it once it is back")
	}
	if run := t.AgentRun; run != nil && run.Active {
		who := claimantText(run.Session, run.Reporter)
		kind := "shared"
		if run.Exclusive {
			kind = "exclusive"
		}
		line := fmt.Sprintf("  claimed by %s (%s, %s) since %s, last note or report %s", run.Actor, who, kind,
			run.ClaimedAt.Local().Format("2006-01-02 15:04"), run.ReportedAt.Local().Format("2006-01-02 15:04"))
		if run.Stale {
			line += "; stale: release it if it is abandoned"
		}
		fmt.Fprintln(w, line)
		for _, cs := range run.Sessions {
			fmt.Fprintf(w, "  also working: %s (%s), since %s\n", claimantText(cs.Session, cs.Reporter), cs.Actor, cs.AttachedAt.Local().Format("2006-01-02 15:04"))
		}
	}
	if run := t.AgentRun; run != nil && run.LastNote != nil {
		fmt.Fprintf(w, "  last note %s (%s)\n", run.LastNote.Preview, run.LastNote.At.Local().Format("2006-01-02 15:04"))
	}
	model, permission, mode := "harness default", "", ""
	switch id := t.Connection(); {
	case id == 0:
		fmt.Fprintln(w, "  no harness yet (any agent can claim it)")
	case !t.ConnectionActive:
		fmt.Fprintf(w, "  replaced connection %d (%s): history only\n", id, t.ConnectionLabel)
		fmt.Fprintf(w, "  connection %d\n", id)
	default:
		fmt.Fprintf(w, "  connection %d\n", id)
	}
	if t.WorkspaceID != "" {
		fmt.Fprintf(w, "  workspace %s\n", t.WorkspaceID)
	}
	if t.AutoMachine && t.State == contract.StateBacklog {
		fmt.Fprintln(w, "  machine  auto (Stage picks it when the task starts)")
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
		fmt.Fprintf(w, "  tree     %d %s (run by %s)\n", *t.TreeID, orDash(t.TreeTitle), t.RunBy)
	} else {
		fmt.Fprintf(w, "  run by   %s\n", t.RunBy)
	}
	if t.EffectiveReview == contract.ReviewRequired {
		fmt.Fprintln(w, "  review   required: a done report waits for a person to complete it")
	}
	if s := waitsOn(t.Needs); s != "-" {
		fmt.Fprintf(w, "  waits on %s\n", s)
	}
	if t.Readiness != nil {
		fmt.Fprintf(w, "  readiness %s\n", *t.Readiness)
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
	if t.Work != nil {
		printWorkDetails(w, *t.Work)
	}
	if b := t.LaunchBlock; b != nil {
		next := "held until you start it"
		if b.Code == "machines_busy" {
			next = "starts when a machine is free"
		} else if b.RetryAt != nil {
			next = "next try " + b.RetryAt.Local().Format("2006-01-02 15:04:05")
		}
		fmt.Fprintf(w, "  blocked  %s (%s, since %s, %s)\n", b.Reason, b.Code, b.Since.Local().Format("2006-01-02 15:04"), next)
	}
	// A held run's last error repeats why it is blocked.
	if t.LastError != nil && (t.LaunchBlock == nil || *t.LastError != t.LaunchBlock.Reason) {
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
	printInbox(w, d.AgentInbox)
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

// printInbox: an agent-run task's questions and the user's messages.
func printInbox(w io.Writer, in *contract.AgentInbox) {
	if in == nil {
		return
	}
	for _, q := range in.Questions {
		printQuestion(w, q)
	}
	printMessages(w, in.Messages)
}

// printQuestion: "question 3  answered  <question>" and its answer.
func printQuestion(w io.Writer, q contract.AgentQuestion) {
	status := "pending"
	switch {
	case q.Answer != nil:
		status = "answered"
	case q.CloseReason != nil:
		status = "withdrawn (" + *q.CloseReason + ")"
	}
	fmt.Fprintf(w, "  question %d  %s  %s\n", q.ID, status, q.Question)
	if len(q.Options) > 0 {
		fmt.Fprintf(w, "    options: %s\n", strings.Join(q.Options, " | "))
	}
	if q.Answer != nil {
		fmt.Fprintf(w, "    answer: %s\n", *q.Answer)
	}
}

// printMessages: the user's messages for the agent, oldest first.
func printMessages(w io.Writer, ms []contract.AgentMessage) {
	for _, m := range ms {
		fmt.Fprintf(w, "  message %d  %s  %s\n", m.ID, m.CreatedAt.Local().Format("2006-01-02 15:04:05"), m.Text)
	}
}

// printHandoff: the current attempt's record per need.
func printHandoff(w io.Writer, d client.TaskDetail) {
	for _, h := range d.CurrentHandoffs {
		from := h.SourceTitle
		if h.SourceTaskID != nil {
			from = fmt.Sprintf("#%d", *h.SourceTaskID)
		}
		switch h.Status {
		case contract.HandoffSent:
			fmt.Fprintf(w, "  handoff  sent from %s (attempt %d, %d chars)\n", from, h.Attempt, len([]rune(h.Text)))
		default:
			reason := ""
			if h.Reason != nil {
				reason = *h.Reason
			}
			fmt.Fprintf(w, "  handoff  skipped from %s (attempt %d): %s\n", from, h.Attempt, reason)
		}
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
	table(w, "ID\tRUN BY\tTASKS\tLEVELS\tSTATES\tPROJECTS\tTITLE", func(tw io.Writer) {
		for _, t := range res.Trees {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%s\t%s\t%s\n", t.ID, t.RunBy, t.Tasks, t.Levels, stateCounts(t.States),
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
	fmt.Fprintf(w, "tree %d  %s  (run by %s)  %d tasks, %d levels\n", t.ID, t.Title, t.RunBy, len(t.Tasks), len(t.Levels))
	printStageLink(w, t.StageLink)
	if t.Review == contract.ReviewRequired {
		fmt.Fprintln(w, "review required: members' done reports wait for a person to complete them")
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
					if m.AgentRun.Stale {
						state += " (agent, stale)"
					} else {
						state += " (agent)"
					}
				}
				fmt.Fprintf(tw, "  %d\t#%d\t%s\t%s\t%s\t%s\n", lvl, m.ID, state, m.Title, needs, ready)
			}
		}
	})
	if len(t.Levels) > 1 {
		fmt.Fprintln(w, Dim("  Same LEVEL may run in parallel; a task starts once every NEED is completed."))
	}
}

func printTreeStart(w io.Writer, res client.TreeStart) {
	if len(res.Started) == 0 && len(res.Errors) == 0 {
		Warn(w, "No ready tasks")
	}
	for _, t := range res.Started {
		Success(w, "Started #%d %s %s", t.ID, Dim("["+string(t.State)+"]"), t.Title)
	}
	for _, e := range res.Errors {
		Line(w, ToneBad, "Failed #%d: %s", e.TaskID, e.Error)
	}
}

func printTreePause(w io.Writer, res client.TreePause, done string) {
	Success(w, "%s tree %d %s", done, res.Tree.ID, res.Tree.Title)
	for _, t := range res.Tasks {
		Success(w, "%s #%d %s %s", done, t.ID, Dim("["+string(t.Status)+"]"), t.Title)
	}
	for _, e := range res.Errors {
		Line(w, ToneBad, "Failed #%d: %s", e.TaskID, e.Error)
	}
}

func printTreeTarget(w io.Writer, res client.TreeTarget) {
	if len(res.Updated) == 0 && len(res.Unchanged) == 0 && len(res.Skipped) == 0 {
		Warn(w, "No unstarted tasks")
	}
	for _, id := range res.Updated {
		Success(w, "Updated #%d", id)
	}
	for _, id := range res.Unchanged {
		fmt.Fprintf(w, "%s Unchanged #%d\n", Dim("-"), id)
	}
	for _, s := range res.Skipped {
		Warn(w, "Skipped #%d (%s): %s", s.TaskID, s.Field, s.Reason)
	}
}

func printSchedules(w io.Writer, ss []contract.Schedule) {
	table(w, "ID\tNEXT\tCRON\tTZ\tPAUSED\tRUN BY\tPROJECT\tTITLE", func(tw io.Writer) {
		for _, s := range ss {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%v\t%s\t%s\t%s\n", s.ID, ts(s.NextRunAt), s.Cron, s.Tz, s.Paused, s.RunBy, s.ProjectTitle, s.Title)
		}
	})
}

func printSchedule(w io.Writer, s contract.Schedule) {
	fmt.Fprintf(w, "schedule %d  %s  %s  (%s %s)  next %s\n", s.ID, s.Title, s.ProjectTitle, s.Cron, s.Tz, ts(s.NextRunAt))
	printStageLink(w, s.StageLink)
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

func printAnySchedule(w io.Writer, v any) {
	if s, ok := v.(contract.Schedule); ok {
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
	case r.Note != nil:
		printNote(w, *r.Note)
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
	var parts []string
	switch {
	case u.Turns == 1:
		parts = append(parts, "1 turn")
	case u.Turns > 1: // 0: the harness counts none
		parts = append(parts, fmt.Sprintf("%d turns", u.Turns))
	}
	in := compactCount(u.InputTokens+u.CacheReadTokens+u.CacheWriteTokens) + " in"
	if u.CacheReadTokens > 0 {
		in += " (" + compactCount(u.CacheReadTokens) + " cached)"
	}
	parts = append(parts, in, compactCount(u.OutputTokens)+" out")
	if u.ContextTokens > 0 {
		used := compactCount(u.ContextTokens)
		if u.ContextWindow > 0 {
			used += " of " + compactCount(u.ContextWindow)
		}
		parts = append(parts, used+" context")
	}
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
