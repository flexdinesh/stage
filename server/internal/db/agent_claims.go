package db

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Agent-run tasks (ADR 0016, docs/api.md "Agent-run tasks"): an agent
// claims a task and reports its outcome; Stage launches and observes
// nothing for it. A person reports work finished elsewhere the same way.

type AgentRun = store.AgentRun

// claimFrom: the states a claim (or a report's implicit claim) starts from.
// running and needs_input take a Stage-launched session over.
var claimFrom = []TaskState{StateBacklog, StateFailed, StateInterrupted, StateCancelled, StateRunning, StateNeedsInput}

// reportFrom: the states a report without an open claim takes over. done:
// work a session finished, or reported with complete false, that the
// report now decides.
var reportFrom = []TaskState{StateRunning, StateNeedsInput, StateFailed, StateInterrupted, StateCancelled, StateDone}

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

// agentReport: a report comes from an agent when its actor is one or it
// names a caller session (a CLI or HTTP report from a harness session in
// personal mode). A person reports with no caller session (ADR 0016, 0020).
func agentReport(ctx context.Context, caller *SessionRef) bool {
	return claimActor(ctx) == store.ClaimByAgent || caller != nil
}

func actorLabel(actor string) string {
	if actor == store.ClaimByAgent {
		return "agent"
	}
	return "you"
}

// ClaimOptions shape a claim (ADR 0025).
type ClaimOptions struct {
	// Exclusive: the claim holds the task for the caller's session; another
	// session's claim is refused (ClaimHeldError) until it is reported or
	// released.
	Exclusive bool
	// Next: claim_next takes only ready work: a backlog task run by agent
	// whose needs are completed, with no open claim (ErrNotReady otherwise).
	Next bool
}

// ErrNotReady: claim_next's candidate is no longer ready to take (claimed
// or changed since it was listed).
var ErrNotReady = errors.New("task is not ready to take")

// ClaimHeldError: the task's open claim is held by another session and
// the claim (or this request) is exclusive (409 claim_held, ADR 0025).
type ClaimHeldError struct {
	TaskID int64
	Holder AgentRun
	// State is the task's state (a claim waiting on the user's answer never
	// reads stale).
	State TaskState
}

func (e *ClaimHeldError) Error() string {
	who := "no session"
	if e.Holder.Session != nil {
		who = fmt.Sprintf("connection %d session %s", e.Holder.Session.ConnectionID, e.Holder.Session.ExternalSessionID)
		if e.Holder.SessionTitle != nil && *e.Holder.SessionTitle != "" {
			who = fmt.Sprintf("session %q, %s", *e.Holder.SessionTitle, who)
		}
	}
	by := "a person"
	if e.Holder.Actor == store.ClaimByAgent {
		by = "an agent"
	}
	return fmt.Sprintf("Task #%d is claimed by %s (%s) since %s, last note or report %s. Take other work (claim_next, stage next --claim), or release it if it is abandoned (release_task {taskId: %d}, stage task release %d), then claim it.",
		e.TaskID, by, who, e.Holder.ClaimedAt.UTC().Format(time.RFC3339), e.Holder.ReportedAt.UTC().Format(time.RFC3339), e.TaskID, e.TaskID)
}

// ClaimTask makes task id agent-run (running, no launch). The caller's own
// open claim is returned as is (made exclusive when asked); another
// session's open claim is returned only when neither it nor this request is
// exclusive, else ClaimHeldError. Refused for completed, launching or
// finished (done) tasks, a task whose needs lack acceptance, and a backlog
// member of a tree run by Stage (ADR 0023: switch the tree to run by agent
// first).
func (s *Store) ClaimTask(ctx context.Context, id int64, opts ClaimOptions) (ClaimResult, error) {
	var r ClaimResult
	caller := CallerRef(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		r = ClaimResult{}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		if open, err := tx.AgentClaims().Open(ctx, id); err == nil {
			if opts.Next {
				return ErrNotReady
			}
			return heldOrOwn(ctx, tx, id, open, caller, opts.Exclusive)
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if opts.Next && !ready(t) {
			return ErrNotReady
		}
		viaTree, err := claimable(ctx, tx, t, false)
		if err != nil {
			return err
		}
		change, err := s.claimTx(ctx, tx, t, caller, viaTree, opts.Exclusive)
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

// ready: t is work an agent may take (the ready list's rule, ADR 0025).
func ready(t Task) bool {
	return t.State == StateBacklog && t.Readiness != nil && *t.Readiness == ReadinessReady && t.RunBy == RunByAgent &&
		t.ArchivedAt == nil && (t.TreeStatus == nil || *t.TreeStatus == TreeOpen) && t.AcceptanceID == nil
}

// heldOrOwn answers a claim on a task that already has an open claim: the
// caller's own (same session, or neither names one) is returned, made
// exclusive when asked; another session's is refused when either side is
// exclusive.
func heldOrOwn(ctx context.Context, tx store.Tx, id int64, open store.AgentClaim, caller *SessionRef, exclusive bool) error {
	var callerID *int64
	if caller != nil {
		sid, err := ensureSession(ctx, tx, *caller)
		if err != nil {
			return err
		}
		callerID = &sid
	}
	own := (open.SessionID == nil && callerID == nil) || (open.SessionID != nil && callerID != nil && *open.SessionID == *callerID)
	if own {
		if exclusive && !open.Exclusive {
			return tx.AgentClaims().SetExclusive(ctx, open.ID)
		}
		return nil
	}
	if !open.Exclusive && !exclusive {
		return nil
	}
	t, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return err
	}
	held := &ClaimHeldError{TaskID: id, State: t.State}
	if t.AgentRun != nil {
		held.Holder = *t.AgentRun
	}
	return held
}

// claimable checks that t may be claimed and reports whether its tree is
// run by agent. A claim refuses done work and a backlog member of a tree
// run by Stage (Stage launches it or its dependents itself, ADR 0023); a
// report (report) takes done work and skips the gate.
func claimable(ctx context.Context, tx store.Tx, t Task, report bool) (bool, error) {
	if t.AcceptanceID != nil {
		return false, Conflict("Task is completed. Reopen it before claiming it.")
	}
	switch {
	case t.State == StateLaunching:
		return false, Conflict("Task #%d is launching. Wait for its launch or link its session before claiming it.", t.ID)
	case t.State == StateDone && !report:
		return false, Conflict("Task #%d already finished. Report it to complete it (report_task, stage task done %d).", t.ID, t.ID)
	}
	if !slices.Contains(claimFrom, t.State) && !(report && t.State == StateDone) {
		return false, Conflict("task is %s; cannot claim", t.State)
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
	if t.TreeID == nil {
		return false, nil
	}
	if err := treeOpen(ctx, tx, *t.TreeID); err != nil {
		return false, err
	}
	if !report && t.RunBy == RunByStage && t.State == StateBacklog {
		return false, &ConflictError{Code: "tree_run_by_stage", Msg: fmt.Sprintf("Tree %d is run by Stage: Stage starts its members itself. To run its members yourself, switch the tree to run by agent first (update_tree {id: %d, runBy: \"agent\"}, stage tree edit %d --run-by agent), then claim them.", *t.TreeID, *t.TreeID, *t.TreeID)}
	}
	return t.RunBy == RunByAgent, nil
}

// claimTx inserts t's claim and moves it to running.
func (s *Store) claimTx(ctx context.Context, tx store.Tx, t Task, caller *SessionRef, viaTree, exclusive bool) (*TransitionResult, error) {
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
		Actor: actor, ViaTree: viaTree, TookOver: tookOver, Exclusive: exclusive}); err != nil {
		return nil, err
	}
	if t.State == StateDone {
		// A report on finished work records its own event.
		return nil, nil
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
	// State: done, failed, or needs_input (a question for the user).
	State    TaskState `json:"state"`
	Summary  string    `json:"summary"`
	Reason   string    `json:"reason"`
	Branch   *string   `json:"branch"`
	Worktree *string   `json:"worktree"`
	PRURL    *string   `json:"prUrl"`
	// Complete (done only, default true): also complete the task.
	Complete  *bool  `json:"complete"`
	RequestID string `json:"requestId"`
	// Question and Options (needs_input only): what the agent asks and the
	// answers it offers (free text is always accepted). omitempty keeps
	// the digest of done and failed reports unchanged.
	Question string   `json:"question,omitempty"`
	Options  []string `json:"options,omitempty"`
}

// ReportResult is a report's outcome.
type ReportResult struct {
	Task         Task
	Replayed     bool
	Change       *TransitionResult
	AcceptanceID *int64
	// Question is the question a needs_input report asked (nil otherwise).
	Question *AgentQuestion
	// ReviewRequired: a done report that would have completed the task
	// left it done because its review policy is required (ADR 0026).
	ReviewRequired bool
}

// ReviewRequiredMessage tells a reporting agent its done report did not
// complete the task.
const ReviewRequiredMessage = "Review required: the task stays done until a person reviews and completes it in Stage."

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
	case StateNeedsInput:
		return in.validateQuestion()
	default:
		return Invalid("state must be done, failed or needs_input")
	}
	if in.Question != "" || len(in.Options) > 0 {
		return Invalid("question and options apply to needs_input reports only")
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

// ReportTask records a report on task id. Without an open claim, a report
// from the task's own current session is a self-report (selfReport): no
// takeover. Any other report takes a running, needs-input, failed,
// interrupted, cancelled or done task over first.
// done records the summary (and references) and, unless complete is
// false or an agent reports on a task whose review is required (ADR 0026),
// completes the task with them as its accepted result; failed records the
// reason. The claim ends either way, withdrawing a pending question.
// needs_input asks the user a question and keeps the claim open (askTx).
// requestId replays exactly.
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
		if previous, err := tx.AgentQuestions().ByRequest(ctx, id, in.RequestID); err == nil {
			if previous.Digest != digest {
				return Conflict("requestId already used with different content")
			}
			r.Replayed, r.Question = true, &previous
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if in.State == StateNeedsInput && t.State == StateDone {
			return Conflict("Task #%d already finished; report it done or failed instead of asking.", id)
		}
		claim, err := ac.Open(ctx, id)
		self := false
		if errors.Is(err, ErrNotFound) && selfReport(t, caller) && in.State == StateNeedsInput {
			// Stage follows this session: its harness asks the user, and
			// Stage shows that request.
			return &ConflictError{Code: "self_session_question", Msg: fmt.Sprintf("This is the session Stage launched for task #%d: ask the user through your harness and Stage shows the request. To ask through Stage instead, claim the task first (it then stops following this session).", id)}
		}
		if errors.Is(err, ErrNotFound) && selfReport(t, caller) {
			// The task's own session reports: record it without a takeover.
			self = true
			if claim, err = s.selfReportTx(ctx, tx, t, in, *caller); err != nil {
				return err
			}
		} else if errors.Is(err, ErrNotFound) {
			if !slices.Contains(reportFrom, t.State) {
				if t.State == StateBacklog {
					return Conflict("Task #%d has not run. Claim it first (claim_task, stage task claim %d).", id, id)
				}
				return Conflict("task is %s; nothing to report on", t.State)
			}
			viaTree, err := claimable(ctx, tx, t, true)
			if err != nil {
				return err
			}
			// The claim ends with this report: no exclusivity to hold.
			if _, err := s.claimTx(ctx, tx, t, caller, viaTree, false); err != nil {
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
		if in.State == StateNeedsInput {
			q, change, err := s.askTx(ctx, tx, t, claim, in, digest, caller, actor)
			r.Question, r.Change = q, change
			return err
		}
		// The claim ends: a question still pending is withdrawn.
		if err := tx.AgentQuestions().Close(ctx, id, store.QuestionReported); err != nil {
			return err
		}
		// Review required holds an agent's report at done; a person's
		// report (no caller session) is the review.
		held := in.completes() && agentReport(ctx, caller) && t.EffectiveReview == ReviewRequired
		note := in.Summary
		category := "outcome"
		detail := "reported done by " + by
		if held {
			detail += "; review required"
		}
		var lastError *string
		if in.State == StateFailed {
			note, category, detail = in.Reason, "blocker", "reported failed by "+by+": "+in.Reason
			reason := in.Reason
			lastError = &reason
		}
		if _, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: note, Category: category, RequestID: "report:" + in.RequestID, SourceSession: caller}); err != nil {
			return err
		}
		requestID := in.RequestID
		if self && t.AcceptanceID != nil {
			// A self-report on work already completed (inferred from its
			// session, or by a person): the note keeps the summary; the
			// acceptance stays.
			from := t.State
			if err := addTaskEvent(ctx, tx, id, &from, t.State, detail+"; already completed"); err != nil {
				return err
			}
			return ac.End(ctx, claim.ID, store.ClaimReported, &requestID, &digest)
		}
		res, err := s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{t.State}, To: in.State, Detail: detail, LastError: lastError})
		if err != nil {
			return err
		}
		if res.Changed {
			r.Change = &res
		} else if t.State == in.State {
			// done reported on done work: the same-state event records it.
			from := t.State
			if err := addTaskEvent(ctx, tx, id, &from, in.State, detail); err != nil {
				return err
			}
		}
		if err := ac.End(ctx, claim.ID, store.ClaimReported, &requestID, &digest); err != nil {
			return err
		}
		if held {
			r.ReviewRequired = true
			return nil
		}
		if !in.completes() {
			return nil
		}
		acceptanceID, err := s.acceptReport(ctx, tx, id, in, caller, by, self)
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
		// An exact replay returns the acceptance the report made, or that
		// review held it.
		r.AcceptanceID = r.Task.AcceptanceID
		r.ReviewRequired = r.AcceptanceID == nil && agentReport(ctx, caller)
	}
	return r, err
}

// selfReport: caller is t's current session and no claim covers t's
// attempt (an attempt taken over stays taken over), so a report records
// the outcome and Stage keeps following that session (ADR 0016
// "Self-report"). An explicit claim from it still takes the session over.
func selfReport(t Task, caller *SessionRef) bool {
	return caller != nil && t.Session != nil && *caller == *t.Session && t.AgentRun == nil
}

// selfReportTx records t's self-report claim, already ended by the caller:
// it keeps the request for replay and the session's current execution,
// whose later observations change nothing. Report gates apply; a done
// report on completed work is allowed (it changes no acceptance).
func (s *Store) selfReportTx(ctx context.Context, tx store.Tx, t Task, in ReportInput, caller SessionRef) (store.AgentClaim, error) {
	viaTree := false
	late := t.AcceptanceID != nil && in.State == StateDone
	if !late {
		if !slices.Contains(reportFrom, t.State) {
			if t.State == StateBacklog {
				return store.AgentClaim{}, Conflict("Task #%d has not run. Claim it first (claim_task, stage task claim %d).", t.ID, t.ID)
			}
			return store.AgentClaim{}, Conflict("task is %s; nothing to report on", t.State)
		}
		var err error
		if viaTree, err = claimable(ctx, tx, t, true); err != nil {
			return store.AgentClaim{}, err
		}
	}
	sessionID, err := ensureSession(ctx, tx, caller)
	if err != nil {
		return store.AgentClaim{}, err
	}
	var execution *string
	if t.SessionIdentityID != nil {
		o, err := tx.Observations().Get(ctx, *t.SessionIdentityID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return store.AgentClaim{}, err
		}
		if err == nil && o.ExecutionID != "" {
			execution = &o.ExecutionID
		}
	}
	ac := tx.AgentClaims()
	if _, err := ac.Insert(ctx, store.NewAgentClaim{TaskID: t.ID, LaunchAttempt: t.LaunchAttempt, SessionID: &sessionID,
		Actor: claimActor(ctx), ViaTree: viaTree, SelfReport: true, ExecutionID: execution}); err != nil {
		return store.AgentClaim{}, err
	}
	return ac.Open(ctx, t.ID)
}

// acceptReport completes task id with the report as its accepted result:
// the summary as the reply and the reported references over observed ones.
// A session that still reads active does not block it: the report decides.
// A self-report keeps its session's link and run; a takeover drops them.
func (s *Store) acceptReport(ctx context.Context, tx store.Tx, id int64, in ReportInput, caller *SessionRef, by string, self bool) (int64, error) {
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
	e.ReplyRunID, e.ReplyItemID, e.ReplyAt = nil, nil, nil
	e.ExecutionState = StateDone
	if !self {
		e.RunID = nil
	}
	if caller != nil && !self {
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
	detail := "Completed by " + by + " from a report; accepted evidence saved in Stage."
	if by == "you" {
		detail = "Completed by you: finished elsewhere; accepted evidence saved in Stage."
	}
	return completeTx(ctx, tx, id, p.Revision+1, e, "", detail)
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
		if err := tx.AgentQuestions().Close(ctx, id, store.QuestionReleased); err != nil {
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

// SelfReportHolds reports whether observations of executionID on task id's
// launch attempt are held: the task's own session self-reported during that
// execution, so its later samples change neither state nor acceptance.
func (s *Store) SelfReportHolds(ctx context.Context, id int64, attempt int, executionID string) (bool, error) {
	if executionID == "" {
		return false, nil
	}
	return read(ctx, s, func(tx store.Tx) (bool, error) {
		held, err := tx.AgentClaims().SelfReportExecution(ctx, id, attempt)
		return held != nil && *held == executionID, err
	})
}

// TouchAgentClaim marks a report on task id's open claim (a note from an
// agent keeps it fresh). No open claim: no-op.
func (s *Store) TouchAgentClaim(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.AgentClaims().Touch(ctx, id) })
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
