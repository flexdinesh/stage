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
	// audience aborts the launch before anything is composed.
	previous, err := s.store.LaunchHandoffs(ctx, task.ID, task.LaunchAttempt)
	if err != nil {
		return "", err
	}
	// Every block composes from the frozen accepted inputs (#901),
	// including on a retry: text cached before publications may carry
	// session content, and the stored record stays unchanged.
	shared := ResultHandoffs(sources)
	sent := map[int64]string{}
	var blocks []string
	for _, h := range previous {
		if h.Status == db.HandoffSent && h.SourceTaskID != nil {
			// No frozen input to rebuild it from: omit it.
			text, ok := shared[*h.SourceTaskID]
			if !ok {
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
		block := ComposeResultHandoff(db.ProjectResult(source), replyCap(len(sources)))
		h := db.Handoff{Session: source.Evidence.Session, Attempt: task.LaunchAttempt, Status: db.HandoffSent, SourceTaskID: &source.TaskID, SourceTitle: source.Evidence.Title, Text: block}
		if err := s.store.RecordHandoff(ctx, task.ID, h); err != nil {
			return "", err
		}
		blocks = append(blocks, block)
	}
	return strings.Join(blocks, "\n\n"), nil
}

// ResultHandoffs are the handoff blocks of an attempt's accepted
// inputs, by source task: each projected from its frozen acceptance and the
// publication it pinned (#901), at the attempt's per-need cap.
func ResultHandoffs(sources []db.Acceptance) map[int64]string {
	out := make(map[int64]string, len(sources))
	for _, a := range sources {
		out[a.TaskID] = ComposeResultHandoff(db.ProjectResult(a), replyCap(len(sources)))
	}
	return out
}

// ComposeResultHandoff is a handoff block from a projected result (ADR
// 0033 "Results", #901): what the need produced (its shared result), never
// its session, session link, worktree path, checked out branch, reporter or an
// observed (unreported) reply, so it is safe for any member of the task's audience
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
	if r.Branch != nil {
		fmt.Fprintf(&b, "Branch: %s\n", *r.Branch)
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
