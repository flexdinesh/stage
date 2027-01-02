package capability

import (
	"cmp"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// A task as the CLI prints it, for every capability that returns one.

// PrintTask prints a task: its state, where it runs and where its work lives.
func PrintTask(w io.Writer, t client.Task) {
	fmt.Fprintf(w, "task %d  %s  [%s]  %s\n", t.ID, t.Title, t.Status, t.ProjectTitle)
	PrintStageLink(w, t.StageLink)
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
			opts[i] = o.ID + "=" + OptionValues([]execution.OptionValue{o.Value}, "")
		}
		fmt.Fprintf(w, "  options  %s\n", strings.Join(opts, " "))
	}
	if t.TreeID != nil {
		fmt.Fprintf(w, "  tree     %d %s (run by %s)\n", *t.TreeID, OrDash(t.TreeTitle), t.RunBy)
	} else {
		fmt.Fprintf(w, "  run by   %s\n", t.RunBy)
	}
	if t.EffectiveReview == contract.ReviewRequired {
		fmt.Fprintln(w, "  review   required: a done report waits for a person to complete it")
	}
	if len(t.Needs) > 0 {
		fmt.Fprintf(w, "  waits on needs %s\n", NeedLabels(t.Needs))
	}
	if t.Readiness != nil {
		fmt.Fprintf(w, "  readiness %s\n", *t.Readiness)
	}
	if t.OriginSession != nil {
		fmt.Fprintf(w, "  created by connection %d session %s %s\n", t.OriginSession.ConnectionID, t.OriginSession.ExternalSessionID, OrDash(t.OriginSessionTitle))
	}
	if t.Session != nil {
		fmt.Fprintf(w, "  session  %s\n", t.Session.ExternalSessionID)
	}
	if open := cmp.Or(t.Links.Web, t.Links.Native); open != "" {
		fmt.Fprintf(w, "  open     %s\n", open)
	}
	if t.Work != nil {
		PrintWorkDetails(w, *t.Work)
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

// NeedLabels is "#3 #5".
func NeedLabels(ids []int64) string {
	labels := make([]string, len(ids))
	for i, id := range ids {
		labels[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(labels, " ")
}

// OptionValues joins option values as the CLI prints them (strings
// unquoted).
func OptionValues(vs []execution.OptionValue, sep string) string {
	out := make([]string, len(vs))
	for i, v := range vs {
		b, _ := v.MarshalJSON()
		out[i] = strings.Trim(string(b), `"`)
	}
	return strings.Join(out, sep)
}

// PrintWorkDetails prints where a task's work lives.
func PrintWorkDetails(w io.Writer, d contract.WorkDetails) {
	for _, p := range d.PullRequests {
		fmt.Fprintf(w, "  pr       %s  %s\n", p.URL, p.State)
	}
	for _, f := range []struct {
		name string
		v    *string
	}{{"branch", d.Branch}, {"commit", d.Commit}, {"worktree", d.Worktree}} {
		if f.v != nil {
			fmt.Fprintf(w, "  %-8s %s\n", f.name, *f.v)
		}
	}
	for _, l := range d.Links {
		fmt.Fprintf(w, "  link     %s: %s\n", l.Label, l.URL)
	}
}

// PrintQuestion: "question 3  answered  <question>" and its answer.
func PrintQuestion(w io.Writer, q contract.AgentQuestion) {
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
