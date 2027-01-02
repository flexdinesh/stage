package task

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func printRows(w io.Writer, res ListOut) {
	capability.Table(w, "ID\tSTATE\tPROJECT\tTITLE\tWAITS ON", func(tw io.Writer) {
		for _, t := range res.Tasks {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", t.ID, rowState(t), t.Project, t.Title, waitsOn(t.Needs))
		}
	})
	if res.Total > len(res.Tasks) {
		fmt.Fprintf(w, "(%d of %d; --limit for more)\n", len(res.Tasks), res.Total)
	}
}

// rowState is a row's state, marking an agent claim and a stale one.
func rowState(t Row) string {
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
		return "needs " + capability.NeedLabels(needs)
	}
	return "-"
}

// PrintDetail prints a task with its attempts, usage, handoffs, inbox, prompt and
// events.
func PrintDetail(w io.Writer, d client.TaskDetail) {
	capability.PrintTask(w, d.Task)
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
		capability.PrintQuestion(w, q)
	}
	printMessages(w, in.Messages)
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
