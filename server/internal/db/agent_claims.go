package db

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Agent-run tasks and trees (ADR 0016, docs/api.md "Agent-run tasks"): an
// agent claims a task and reports its outcome; Stage launches and observes
// nothing for it. A person reports work finished elsewhere the same way.

type (
	AgentRun     = store.AgentRun
	TreeAgentRun = store.TreeAgentRun
)

// claimFrom: the states a claim (or a report's implicit claim) starts from.
// running and needs_input take a Stage-launched session over.
var claimFrom = []TaskState{StateBacklog, StateFailed, StateInterrupted, StateCancelled, StateRunning, StateNeedsInput}

// reportFrom: the states a report without an open claim takes over.
var reportFrom = []TaskState{StateRunning, StateNeedsInput, StateFailed, StateInterrupted, StateCancelled}

// ClaimResult is a claim: the task, and whether this call created it
// (false: the task was already claimed; the same claim is returned).
type ClaimResult struct {
	Task    Task
	Created bool
	// Change is the state transition the claim made (nil: none).
	Change *TransitionResult
}

// claimActor names who claims or reports: the work attribution's actor.
func claimActor(ctx context.Context) string {
	if WorkAttribution(ctx).Actor.Kind == "agent" {
		return store.ClaimByAgent
	}
	return store.ClaimByUser
}

func actorLabel(actor string) string {
	if actor == store.ClaimByAgent {
		return "agent"
	}
	return "you"
}

// ClaimTask makes task id agent-run (running, no launch). An open claim is
// returned as is. Refused for adopted, completed, launching or finished
// (done) tasks, a task whose needs lack acceptance, an active steerer, and
// a member of an auto tree that is not agent-claimed (Stage would launch
// its dependents itself).
func (s *Store) ClaimTask(ctx context.Context, id int64) (ClaimResult, error) {
	var r ClaimResult
	caller := CallerRef(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		r = ClaimResult{}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		if _, err := tx.AgentClaims().Open(ctx, id); err == nil {
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		viaTree, err := claimable(ctx, tx, t, true)
		if err != nil {
			return err
		}
		change, err := s.claimTx(ctx, tx, t, caller, viaTree)
		if err != nil {
			return err
		}
		r.Created, r.Change = true, change
		return nil
	})
	if err != nil {
		return r, err
	}
	r.Task, err = s.GetTask(ctx, id)
	return r, err
}

// claimable checks that t may be claimed and reports whether its tree is
// agent-claimed. guardAuto refuses an auto tree member outside an
// agent-claimed tree unless the claim takes a running session over.
func claimable(ctx context.Context, tx store.Tx, t Task, guardAuto bool) (bool, error) {
	if t.Adopted {
		return false, Conflict("Adopted tasks continue in their harness; they cannot be claimed.")
	}
	if t.AcceptanceID != nil {
		return false, Conflict("Task is completed. Reopen it before claiming it.")
	}
	switch t.State {
	case StateLaunching:
		return false, Conflict("Task #%d is launching. Wait for its launch or link its session before claiming it.", t.ID)
	case StateDone:
		return false, Conflict("Task #%d already finished. Review and complete it instead.", t.ID)
	}
	if !slices.Contains(claimFrom, t.State) {
		return false, Conflict("task is %s; cannot claim", t.State)
	}
	if _, err := tx.Steering().ActiveByTask(ctx, t.ID); err == nil {
		return false, Conflict("Task #%d steers a tree. End steering before claiming it.", t.ID)
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}
	if t.State == StateBacklog {
		needs, err := tx.Acceptances().UnacceptedNeeds(ctx, t.ID)
		if err != nil {
			return false, err
		}
		if len(needs) > 0 {
			return false, Conflict("Prerequisites %v need completion in Stage before #%d can be claimed.", needs, t.ID)
		}
	}
	viaTree := false
	if t.TreeID != nil {
		if err := treeOpen(ctx, tx, *t.TreeID); err != nil {
			return false, err
		}
		claimed, err := tx.AgentClaims().TreeOpen(ctx, *t.TreeID)
		if err != nil {
			return false, err
		}
		viaTree = claimed
		// Only a backlog member with needs is one Stage would launch on its own.
		autoLaunched := t.State == StateBacklog && len(t.Needs) > 0 && t.EffectiveStartMode != nil && *t.EffectiveStartMode == StartAuto
		if guardAuto && !claimed && autoLaunched {
			return false, &ConflictError{Code: "tree_claim_required", Msg: fmt.Sprintf("Tree %d starts members automatically. Claim the tree first (claim_tree, stage tree claim %d) so Stage launches none of them while you run them.", *t.TreeID, *t.TreeID)}
		}
	}
	return viaTree, nil
}

// claimTx inserts t's claim and moves it to running.
func (s *Store) claimTx(ctx context.Context, tx store.Tx, t Task, caller *SessionRef, viaTree bool) (*TransitionResult, error) {
	var sessionID *int64
	if caller != nil {
		sid, err := ensureSession(ctx, tx, *caller)
		if err != nil {
			return nil, err
		}
		sessionID = &sid
	}
	actor := claimActor(ctx)
	tookOver := t.Session != nil && (t.State == StateRunning || t.State == StateNeedsInput)
	if _, err := tx.AgentClaims().Insert(ctx, store.NewAgentClaim{TaskID: t.ID, LaunchAttempt: t.LaunchAttempt, SessionID: sessionID,
		Actor: actor, ViaTree: viaTree, TookOver: tookOver}); err != nil {
		return nil, err
	}
	detail := "claimed by " + actorLabel(actor) + "; Stage does not launch or watch a session for it"
	if tookOver {
		detail = "taken over by " + actorLabel(actor) + "; its session is no longer followed"
	}
	if t.State == StateRunning {
		from := t.State
		return nil, addTaskEvent(ctx, tx, t.ID, &from, StateRunning, detail)
	}
	res, err := s.transitionTx(ctx, tx, Transition{TaskID: t.ID, From: []TaskState{t.State}, To: StateRunning, Detail: detail})
	if err != nil {
		return nil, err
	}
	if !res.Changed {
		return nil, Conflict("task changed; retry the claim")
	}
	return &res, nil
}

// ReportInput is an agent's (or a person's) report on an agent-run task.
type ReportInput struct {
	// State: done or failed.
	State    TaskState `json:"state"`
	Summary  string    `json:"summary"`
	Reason   string    `json:"reason"`
	Branch   *string   `json:"branch"`
	Worktree *string   `json:"worktree"`
	PRURL    *string   `json:"prUrl"`
	// Complete (done only, default true): also complete the task.
	Complete  *bool  `json:"complete"`
	RequestID string `json:"requestId"`
}

// ReportResult is a report's outcome.
type ReportResult struct {
	Task         Task
	Replayed     bool
	Change       *TransitionResult
	AcceptanceID *int64
}

const reportMaxBytes = 16 * 1024

func (in ReportInput) validate() error {
	if strings.TrimSpace(in.RequestID) == "" {
		return Invalid("requestId is required")
	}
	switch in.State {
	case StateDone:
		if strings.TrimSpace(in.Summary) == "" {
			return Invalid("summary is required to report done")
		}
		if in.Reason != "" {
			return Invalid("reason applies to failed reports only")
		}
	case StateFailed:
		if strings.TrimSpace(in.Reason) == "" {
			return Invalid("reason is required to report failed")
		}
		if in.Complete != nil && *in.Complete {
			return Invalid("a failed report cannot complete the task")
		}
	default:
		return Invalid("state must be done or failed")
	}
	for _, f := range []string{in.Summary, in.Reason} {
		if !utf8.ValidString(f) || len(f) > reportMaxBytes {
			return Invalid("summary and reason must be UTF-8, at most 16 KiB")
		}
	}
	for _, f := range []*string{in.Branch, in.Worktree, in.PRURL} {
		if f != nil && (!utf8.ValidString(*f) || len(*f) > 2048) {
			return Invalid("branch, worktree and prUrl must be UTF-8, at most 2 KiB")
		}
	}
	return nil
}

func (in ReportInput) completes() bool {
	return in.State == StateDone && (in.Complete == nil || *in.Complete)
}

// ReportTask records a report on task id. Without an open claim it takes a
// running, needs-input, failed, interrupted or cancelled task over first.
// done records the summary (and references) and, unless complete is
// false, completes the task with them as its accepted result; failed
// records the reason. The claim ends either way. requestId replays exactly.
func (s *Store) ReportTask(ctx context.Context, id int64, in ReportInput) (ReportResult, error) {
	var r ReportResult
	if err := in.validate(); err != nil {
		return r, err
	}
	raw, _ := json.Marshal(in)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	caller := CallerRef(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller, RequestID: in.RequestID})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		r = ReportResult{}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		ac := tx.AgentClaims()
		if previous, err := ac.ByReport(ctx, id, in.RequestID); err == nil {
			if previous.ReportDigest == nil || *previous.ReportDigest != digest {
				return Conflict("requestId already used with different content")
			}
			r.Replayed = true
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		claim, err := ac.Open(ctx, id)
		if errors.Is(err, ErrNotFound) {
			if !slices.Contains(reportFrom, t.State) {
				if t.State == StateBacklog {
					return Conflict("Task #%d has not run. Claim it first (claim_task, stage task claim %d).", id, id)
				}
				return Conflict("task is %s; nothing to report on", t.State)
			}
			viaTree, err := claimable(ctx, tx, t, false)
			if err != nil {
				return err
			}
			if _, err := s.claimTx(ctx, tx, t, caller, viaTree); err != nil {
				return err
			}
			if claim, err = ac.Open(ctx, id); err != nil {
				return err
			}
			if t, err = tx.Tasks().Get(ctx, id); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		actor := claimActor(ctx)
		by := actorLabel(actor)
		note := in.Summary
		category := "outcome"
		detail := "reported done by " + by
		var lastError *string
		if in.State == StateFailed {
			note, category, detail = in.Reason, "blocker", "reported failed by "+by+": "+in.Reason
			reason := in.Reason
			lastError = &reason
		}
		if _, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: note, Category: category, RequestID: "report:" + in.RequestID, SourceSession: caller}); err != nil {
			return err
		}
		res, err := s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{t.State}, To: in.State, Detail: detail, LastError: lastError})
		if err != nil {
			return err
		}
		if res.Changed {
			r.Change = &res
		}
		requestID := in.RequestID
		if err := ac.End(ctx, claim.ID, store.ClaimReported, &requestID, &digest); err != nil {
			return err
		}
		if !in.completes() {
			return nil
		}
		acceptanceID, err := s.acceptReport(ctx, tx, id, in, caller, by)
		if err != nil {
			return err
		}
		r.AcceptanceID = &acceptanceID
		return nil
	})
	if err != nil {
		return r, err
	}
	r.Task, err = s.GetTask(ctx, id)
	if err == nil && r.Replayed && in.completes() {
		// An exact replay returns the acceptance the report made.
		r.AcceptanceID = r.Task.AcceptanceID
	}
	return r, err
}

// acceptReport completes task id with the report as its accepted result:
// the summary as the reply and the reported references over observed ones.
// A session that still reads active does not block it: the agent's report
// decides an agent-run task.
func (s *Store) acceptReport(ctx context.Context, tx store.Tx, id int64, in ReportInput, caller *SessionRef, by string) (int64, error) {
	p, err := completionPreview(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	current, err := tx.Acceptances().Current(ctx, id)
	if err != nil {
		return 0, err
	}
	if current != nil {
		return 0, Conflict("This task is already completed. Change its state back to accept another result.")
	}
	e := p.Evidence
	summary := in.Summary
	reporter := by
	e.Reply, e.ReplyTruncated, e.ReportedBy = &summary, false, &reporter
	e.ReplyRunID, e.ReplyItemID, e.RunID, e.ReplyAt = nil, nil, nil, nil
	e.ExecutionState = StateDone
	if caller != nil {
		session := *caller
		e.Session, e.ExternalSessionID, e.SessionLink = &session, &session.ExternalSessionID, nil
	}
	if in.Branch != nil {
		e.Branch = nullIfEmpty(*in.Branch)
	}
	if in.Worktree != nil {
		e.WorktreePath = nullIfEmpty(*in.Worktree)
	}
	if in.PRURL != nil {
		e.PRURL = nullIfEmpty(*in.PRURL)
	}
	acceptanceID, err := insertAcceptance(ctx, tx, id, "user", e, "")
	if err != nil {
		return 0, err
	}
	detail := "Completed by " + by + " from a report; accepted evidence saved in Stage."
	if by == "you" {
		detail = "Completed by you: finished elsewhere; accepted evidence saved in Stage."
	}
	return acceptanceID, recordAcceptance(ctx, tx, id, p.Revision+1, &acceptanceID, "task_completed", detail)
}

// ReleaseTask ends task id's open claim and returns it to backlog (ready
// again where its needs allow). A claim taken over from a session leaves
// that session unfollowed for the attempt.
func (s *Store) ReleaseTask(ctx context.Context, id int64) (Task, *TransitionResult, error) {
	var change *TransitionResult
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: CallerRef(ctx)})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		change = nil
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		claim, err := tx.AgentClaims().Open(ctx, id)
		if errors.Is(err, ErrNotFound) {
			if _, err := tx.Tasks().Get(ctx, id); err != nil {
				return err
			}
			return Conflict("Task #%d is not claimed.", id)
		}
		if err != nil {
			return err
		}
		if err := tx.AgentClaims().End(ctx, claim.ID, store.ClaimReleased, nil, nil); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		detail := "released by " + actorLabel(claimActor(ctx)) + "; back to backlog"
		res, err := s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{t.State}, To: StateBacklog, Detail: detail})
		if err != nil {
			return err
		}
		if res.Changed {
			change = &res
		}
		return nil
	})
	if err != nil {
		return Task{}, nil, err
	}
	t, err := s.GetTask(ctx, id)
	return t, change, err
}

// TouchAgentClaim marks a report on task id's open claim (a note from an
// agent keeps it fresh). No open claim: no-op.
func (s *Store) TouchAgentClaim(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.AgentClaims().Touch(ctx, id) })
}

// ClaimTree makes tree id agent-run: Stage launches none of its members on
// its own until released. Idempotent; refused for a tree that is not open
// or has an active steerer.
func (s *Store) ClaimTree(ctx context.Context, id int64) (TreeDetail, bool, error) {
	created := false
	caller := CallerRef(ctx)
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		created = false
		if err := tx.Trees().Lock(ctx, id); err != nil {
			return err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return err
		}
		if err := treeOpen(ctx, tx, id); err != nil {
			return err
		}
		ac := tx.AgentClaims()
		open, err := ac.TreeOpen(ctx, id)
		if err != nil || open {
			return err
		}
		if s, err := tx.Steering().Active(ctx, id); err == nil {
			return Conflict("Tree %d has a steerer (#%d). End steering before claiming the tree.", id, s.TaskID)
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		var sessionID *int64
		if caller != nil {
			sid, err := ensureSession(ctx, tx, *caller)
			if err != nil {
				return err
			}
			sessionID = &sid
		}
		if err := ac.InsertTree(ctx, id, sessionID, claimActor(ctx)); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return TreeDetail{}, false, err
	}
	d, err := s.GetTree(ctx, id)
	return d, created, err
}

// ReleaseTree ends tree id's claim: automatic starts resume. Member claims
// stay open.
func (s *Store) ReleaseTree(ctx context.Context, id int64) (TreeDetail, error) {
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Trees().Lock(ctx, id); err != nil {
			return err
		}
		if err := treeExists(ctx, tx, id); err != nil {
			return err
		}
		ended, err := tx.AgentClaims().EndTree(ctx, id)
		if err == nil && !ended {
			return Conflict("Tree %d is not claimed.", id)
		}
		return err
	})
	if err != nil {
		return TreeDetail{}, err
	}
	return s.GetTree(ctx, id)
}

// NeedAcceptances are the current accepted results of task id's needs, by
// need id (a claim's handoff).
func (s *Store) NeedAcceptances(ctx context.Context, id int64) ([]Acceptance, error) {
	return read(ctx, s, func(tx store.Tx) ([]Acceptance, error) {
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out := []Acceptance{}
		for _, need := range t.Needs {
			list, err := tx.Acceptances().List(ctx, need)
			if err != nil {
				return nil, err
			}
			nt, err := tx.Tasks().Get(ctx, need)
			if err != nil {
				return nil, err
			}
			for _, a := range list {
				if nt.AcceptanceID != nil && a.ID == *nt.AcceptanceID {
					out = append(out, a)
				}
			}
		}
		return out, nil
	})
}
