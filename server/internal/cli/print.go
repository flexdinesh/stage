package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capabilities/journal"
	notes "github.com/flexdinesh/stage/server/internal/capabilities/note"
	"github.com/flexdinesh/stage/server/internal/capabilities/schedule"
	"github.com/flexdinesh/stage/server/internal/capabilities/tree"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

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
		tree.Print(w, *r.Tree)
	case r.Schedule != nil:
		schedule.PrintDetail(w, *r.Schedule)
	case r.Note != nil:
		notes.Print(w, *r.Note)
	case r.Project != nil:
		fmt.Fprintf(w, "project %d  %s\n", r.Project.ID, r.Project.Title)
	case r.Entry != nil:
		journal.Print(w, *r.Entry)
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
