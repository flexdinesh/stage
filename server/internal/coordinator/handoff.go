package coordinator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

const (
	// handoffBudgetChars is the reply budget shared by a launch's needs; each
	// need's final reply is capped at replyCap(n) (Unicode characters).
	handoffBudgetChars = 8000
	// handoffReplyMaxChars and handoffReplyMinChars bound one need's cap.
	handoffReplyMaxChars = 4000
	handoffReplyMinChars = 1000
)

// replyCap is each need's final-reply cap when n needs hand off.
func replyCap(n int) int {
	return min(handoffReplyMaxChars, max(handoffReplyMinChars, handoffBudgetChars/max(n, 1)))
}

func (s *Service) prepareHandoff(ctx context.Context, task db.Task) (string, error) {
	sources, err := s.store.AcceptedLaunchInputs(ctx, task.ID, task.LaunchAttempt)
	if err != nil {
		return "", err
	}
	// Cached retries are revalidated too: a source outside the task's
	// audience aborts the launch before anything is composed (captured
	// text is reused unchanged otherwise).
	previous, err := s.store.LaunchHandoffs(ctx, task.ID, task.LaunchAttempt)
	if err != nil {
		return "", err
	}
	// Teams v1 composes every block from the frozen accepted inputs (#901),
	// including on a retry: text cached before publications may carry
	// session content, and the stored record stays unchanged.
	shared := map[int64]string{}
	if s.teams.Enabled() {
		shared = ResultHandoffs(sources)
	}
	sent := map[int64]string{}
	var blocks []string
	for _, h := range previous {
		if h.Status == db.HandoffSent && h.SourceTaskID != nil {
			text := h.Text
			if block, ok := shared[*h.SourceTaskID]; ok {
				text = block
			} else if s.teams.Enabled() {
				// No frozen input to rebuild it from: omit it.
				continue
			}
			sent[*h.SourceTaskID] = text
			blocks = append(blocks, text)
		}
	}
	for _, source := range sources {
		if _, ok := sent[source.TaskID]; ok {
			continue
		}
		block := s.composeHandoff(source, replyCap(len(sources)))
		h := db.Handoff{Session: source.Evidence.Session, Attempt: task.LaunchAttempt, Status: db.HandoffSent, SourceTaskID: &source.TaskID, SourceTitle: source.Evidence.Title, Text: block}
		if err := s.store.RecordHandoff(ctx, task.ID, h); err != nil {
			return "", err
		}
		blocks = append(blocks, block)
	}
	return strings.Join(blocks, "\n\n"), nil
}

// ResultHandoffs are the Teams v1 handoff blocks of an attempt's accepted
// inputs, by source task: each projected from its frozen acceptance and the
// publication it pinned (#901), at the attempt's per-need cap.
func ResultHandoffs(sources []db.Acceptance) map[int64]string {
	out := make(map[int64]string, len(sources))
	for _, a := range sources {
		out[a.TaskID] = ComposeResultHandoff(db.ProjectResult(a), replyCap(len(sources)))
	}
	return out
}

// composeHandoff is a need's handoff block: the full accepted snapshot on
// legacy servers, the projected result (no session content) on Teams v1.
func (s *Service) composeHandoff(a db.Acceptance, maxChars int) string {
	if s.teams.Enabled() {
		return ComposeResultHandoff(db.ProjectResult(a), maxChars)
	}
	return ComposeAcceptedHandoff(a, maxChars)
}

// ComposeResultHandoff is a handoff block from a projected result (ADR
// 0033 "Results", #901): what the need produced (its shared result), never
// its session, session link, worktree path, branch, reporter or an observed
// (unreported) reply, so it is safe for any member of the task's audience
// and survives the source harness.
func ComposeResultHandoff(r db.ResultEvidence, maxChars int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<handoff from=\"stage\">\nThis task needs %q (task #%d), completed %s.\nAccepted result #%d (%s), captured %s.\n", r.Title, r.TaskID, r.AcceptedAt.UTC().Format(time.RFC3339), r.AcceptanceID, r.Provenance, r.CapturedAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "Task context: #%d; journal through entry #%d (read_journal / get_journal_entry).\n", r.TaskID, r.JournalThroughID)
	if r.TreeID != nil {
		fmt.Fprintf(&b, "Tree at acceptance: #%d.\n", *r.TreeID)
	}
	res := r.Result
	if res == nil {
		res = &db.PublishedResult{}
	}
	if res.PRURL != nil {
		fmt.Fprintf(&b, "Pull request: %s\n", *res.PRURL)
	}
	if res.Commit != nil {
		fmt.Fprintf(&b, "Commit: %s\n", *res.Commit)
	}
	for i, l := range res.Links {
		if i == 0 {
			b.WriteString("Links:\n")
		}
		fmt.Fprintf(&b, "- %s: %s\n", l.Label, l.URL)
	}
	if res.Summary == nil || strings.TrimSpace(*res.Summary) == "" {
		b.WriteString("Shared summary: none. Read the task's journal for context.\n")
	} else {
		text := []rune(*res.Summary)
		truncated := false
		if len(text) > maxChars {
			text, truncated = text[:maxChars], true
		}
		fmt.Fprintf(&b, "Shared summary:\n%s\n", string(text))
		if truncated {
			b.WriteString("[Summary truncated; accepted snapshot retained in Stage.]\n")
		}
	}
	if r.Note != "" {
		b.WriteString("User acceptance note:\n" + r.Note + "\n")
	}
	b.WriteString("</handoff>")
	return b.String()
}

// ComposeAcceptedHandoff uses only the immutable Stage result, including when
// the source harness is offline or the task has since been reopened.
func ComposeAcceptedHandoff(a db.Acceptance, maxChars int) string {
	e := a.Evidence
	var b strings.Builder
	fmt.Fprintf(&b, "<handoff from=\"stage\">\nThis task needs %q (task #%d), completed %s.\nAccepted result #%d (%s), captured %s.\n", e.Title, e.TaskID, a.AcceptedAt.UTC().Format(time.RFC3339), a.ID, a.Provenance, a.CapturedAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "Task context: #%d; journal through entry #%d (read_journal / get_journal_entry).\n", e.TaskID, e.JournalThroughID)
	if e.TreeID != nil {
		fmt.Fprintf(&b, "Tree at acceptance: #%d.\n", *e.TreeID)
	}
	if e.Session != nil {
		fmt.Fprintf(&b, "Harness session: %s %s (connection %d)\n", e.Session.ExternalSessionID, deref(e.SessionLink), e.Session.ConnectionID)
	} else if e.ExternalSessionID != nil {
		fmt.Fprintf(&b, "Harness session: %s %s\n", *e.ExternalSessionID, deref(e.SessionLink))
	}
	if e.Branch != nil {
		fmt.Fprintf(&b, "Branch: %s\n", *e.Branch)
	}
	if e.WorktreePath != nil {
		fmt.Fprintf(&b, "Worktree: %s\n", *e.WorktreePath)
	}
	if e.PRURL != nil {
		fmt.Fprintf(&b, "Pull request: %s\n", *e.PRURL)
	}
	if e.Commit != nil {
		fmt.Fprintf(&b, "Commit: %s\n", *e.Commit)
	}
	for i, l := range e.Links {
		if i == 0 {
			b.WriteString("Links:\n")
		}
		fmt.Fprintf(&b, "- %s: %s\n", l.Label, l.URL)
	}
	if e.Reporter != nil {
		fmt.Fprintf(&b, "Reported by: %s\n", e.Reporter.String())
	}
	if e.Reply == nil || strings.TrimSpace(*e.Reply) == "" {
		b.WriteString("Final reply: missing at acceptance.\n")
	} else if e.ReportedBy != nil {
		text := []rune(*e.Reply)
		truncated := false
		if len(text) > maxChars {
			text, truncated = text[:maxChars], true
		}
		fmt.Fprintf(&b, "Reported summary (by %s):\n%s\n", *e.ReportedBy, string(text))
		if truncated {
			b.WriteString("[Summary truncated; accepted snapshot retained in Stage.]\n")
		}
	} else {
		if e.ReplyRunID == nil || e.RunID == nil || *e.ReplyRunID != *e.RunID {
			b.WriteString("Reply provenance: earlier run or unverified run; not a verified current-run final reply.\n")
		}
		text := []rune(*e.Reply)
		truncated := e.ReplyTruncated
		if len(text) > maxChars {
			text = text[:maxChars]
			truncated = true
		}
		b.WriteString("Cached final-reply excerpt:\n" + string(text) + "\n")
		if truncated {
			b.WriteString("[Excerpt truncated; accepted snapshot retained in Stage.]\n")
		}
	}
	if a.Note != "" {
		b.WriteString("User acceptance note:\n" + a.Note + "\n")
	}
	b.WriteString("</handoff>")
	return b.String()
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
