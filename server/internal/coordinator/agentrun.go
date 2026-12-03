package coordinator

import (
	"context"
	"fmt"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Agent-run tasks (ADR 0016): an agent claims a task and reports its
// outcome. The coordinator serializes them with launches per task and
// publishes their state changes like any other.

// ClaimTask claims task id for the caller and returns the brief a launch
// would have sent: the prompt, each accepted need's handoff and how to
// report. created is false when the task was already claimed.
func (s *Service) ClaimTask(ctx context.Context, id int64) (task db.Task, brief string, created bool, err error) {
	unlock := s.lock(id)
	defer unlock()
	r, err := s.store.ClaimTask(ctx, id)
	if err != nil {
		return r.Task, "", false, err
	}
	s.publish(ctx, id, db.StateRunning, r.Change)
	brief, err = s.ClaimBrief(ctx, r.Task)
	return r.Task, brief, r.Created, err
}

// CreateClaimedTask creates a task and opens the caller's claim on it
// (create-and-claim, ADR 0022), returning the brief a claim returns.
func (s *Service) CreateClaimedTask(ctx context.Context, in db.NewTask) (task db.Task, brief string, err error) {
	r, err := s.store.CreateClaimedTask(ctx, in)
	if err != nil {
		return r.Task, "", err
	}
	s.publish(ctx, r.Task.ID, db.StateRunning, r.Change)
	brief, err = s.ClaimBrief(ctx, r.Task)
	return r.Task, brief, err
}

// ReportTask records a report on task id (taking a running session over
// when it has no open claim).
func (s *Service) ReportTask(ctx context.Context, id int64, in db.ReportInput) (db.ReportResult, error) {
	unlock := s.lock(id)
	defer unlock()
	r, err := s.store.ReportTask(ctx, id, in)
	if err == nil {
		s.publish(ctx, id, in.State, r.Change)
	}
	return r, err
}

// ReleaseTask ends task id's claim and returns it to backlog.
func (s *Service) ReleaseTask(ctx context.Context, id int64) (db.Task, error) {
	unlock := s.lock(id)
	defer unlock()
	t, change, err := s.store.ReleaseTask(ctx, id)
	if err == nil {
		s.publish(ctx, id, db.StateBacklog, change)
	}
	return t, err
}

func (s *Service) publish(ctx context.Context, id int64, to db.TaskState, change *db.TransitionResult) {
	if change == nil || !change.Changed || s.OnTransition == nil {
		return
	}
	s.OnTransition(ctx, workevent.TaskChange{TaskID: id, From: change.From, To: to, Attribution: change.Attribution})
}

// ClaimBrief is what an agent working task t itself needs: the task, the
// accepted results of its needs (handoff is always on) and the reporting
// contract.
func (s *Service) ClaimBrief(ctx context.Context, t db.Task) (string, error) {
	cli := s.CLI
	if cli == "" {
		cli = "stage"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<stage-task id=\"%d\">\nTask #%d: %s\n", t.ID, t.ID, t.Title)
	if t.TreeID != nil {
		title := ""
		if t.TreeTitle != nil {
			title = " " + *t.TreeTitle
		}
		fmt.Fprintf(&b, "Tree #%d%s. Needs: %s.\n", *t.TreeID, title, idList(t.Needs))
	}
	prompt := strings.TrimSpace(t.Prompt)
	if prompt == "" {
		prompt = "(no prompt)"
	}
	b.WriteString("Prompt:\n" + prompt + "\n</stage-task>")
	if len(t.Needs) > 0 {
		sources, err := s.store.NeedAcceptances(ctx, t.ID)
		if err != nil {
			return "", err
		}
		for _, source := range sources {
			b.WriteString("\n\n" + ComposeAcceptedHandoff(source, replyCap(len(sources))))
		}
	}
	fmt.Fprintf(&b, `

<stage-agent-run task="%[1]d">
You claimed task #%[1]d in Stage. Stage launches and watches no session for it: it relies on your reports. Work in this session, in others or through subagents as you see fit.
- Progress: append_note with taskId %[1]d (%[2]s task notes %[1]d add --text TEXT). Notes keep the claim fresh.
- Done: report_task {taskId: %[1]d, state: "done", summary, branch?, worktree?, prUrl?, requestId} (%[2]s task done %[1]d --summary TEXT [--branch B] [--worktree W] [--pr URL]). It completes the task with your summary as its accepted result and releases dependents; complete: false (--no-complete) leaves it for review.
- Failed: report_task {taskId: %[1]d, state: "failed", reason, requestId} (%[2]s task fail %[1]d --reason TEXT).
- Hand it back unfinished: release_task {taskId: %[1]d} (%[2]s task release %[1]d).
</stage-agent-run>`, t.ID, cli)
	return b.String(), nil
}

func idList(ids []int64) string {
	if len(ids) == 0 {
		return "none"
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(parts, " ")
}

// treeBriefReply caps each member's accepted summary in a tree brief.
const treeBriefReply = 600

// TreeBrief is what an agent running tree d itself needs: how levels and
// needs order the work, then each member (roots first) with its state,
// prompt and accepted result.
func (s *Service) TreeBrief(ctx context.Context, d db.TreeDetail) (string, error) {
	cli := s.CLI
	if cli == "" {
		cli = "stage"
	}
	byID := map[int64]db.Task{}
	for _, t := range d.Tasks {
		byID[t.ID] = t
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<stage-tree id=\"%d\">\nTree #%d %s (run by %s, status %s).\n", d.ID, d.ID, d.Title, d.RunBy, d.Status)
	if d.RunBy == db.RunByAgent {
		b.WriteString("Run by agent: Stage launches none of its members on its own. Members whose needs are completed read ready.\n")
	} else {
		fmt.Fprintf(&b, "Run by Stage: Stage launches members once their needs are completed. To run members yourself, switch the tree to run by agent first (update_tree {id: %[2]d, runBy: \"agent\"}, %[1]s tree edit %[2]d --run-by agent).\n", cli, d.ID)
	}
	b.WriteString("Order: members on the same level may run in parallel; a member may start once every task it needs is completed in Stage. Claim a member before working it (claim_task), report it when done (report_task).\n")
	for level, ids := range d.Levels {
		fmt.Fprintf(&b, "\nLevel %d\n", level)
		for _, id := range ids {
			t, ok := byID[id]
			if !ok {
				continue
			}
			state := string(t.State)
			if t.AcceptanceID != nil {
				state = "completed"
			} else if t.Readiness != nil {
				state = string(*t.Readiness)
			}
			if t.AgentRun != nil && t.AgentRun.Active {
				state += " (agent-run)"
			}
			fmt.Fprintf(&b, "- #%d %s [%s] needs %s\n", t.ID, t.Title, state, idList(t.Needs))
			if prompt := strings.TrimSpace(t.Prompt); prompt != "" && t.AcceptanceID == nil {
				b.WriteString(indent(prompt) + "\n")
			}
			if t.AcceptanceID == nil {
				continue
			}
			list, err := s.store.Acceptances(ctx, t.ID)
			if err != nil {
				return "", err
			}
			for _, a := range list {
				if a.ID != *t.AcceptanceID {
					continue
				}
				e := a.Evidence
				if e.Branch != nil {
					fmt.Fprintf(&b, "  Branch: %s\n", *e.Branch)
				}
				if e.PRURL != nil {
					fmt.Fprintf(&b, "  Pull request: %s\n", *e.PRURL)
				}
				if e.Reply != nil && strings.TrimSpace(*e.Reply) != "" {
					text := []rune(strings.TrimSpace(*e.Reply))
					suffix := ""
					if len(text) > treeBriefReply {
						text, suffix = text[:treeBriefReply], " [truncated; get_task for more]"
					}
					b.WriteString("  Accepted result:\n" + indent(string(text)+suffix) + "\n")
				}
			}
		}
	}
	b.WriteString("</stage-tree>")
	return b.String(), nil
}

func indent(s string) string {
	return "    " + strings.ReplaceAll(s, "\n", "\n    ")
}
