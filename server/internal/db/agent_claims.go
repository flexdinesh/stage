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

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Agent-run tasks (ADR 0016, docs/api.md "Agent-run tasks"): an agent
// claims a task and reports its outcome; Stage launches and observes
// nothing for it. A person reports work finished elsewhere the same way.

type (
	AgentRun     = store.AgentRun
	Reporter     = store.Reporter
	ReportLink   = store.ReportLink
	ClaimSession = store.ClaimSession
)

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

// claimBinding is the verified account and team a Teams v1 claim is bound
// to (#902): the request's work viewer when it acts for an account. Legacy
// servers, machine agents and team-bound internal work bind none (both
// nil), and claims stay bound by session as before.
func claimBinding(ctx context.Context) (account, team *int64) {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.System || v.AccountID == 0 || v.TeamID == 0 {
		return nil, nil
	}
	return &v.AccountID, &v.TeamID
}

// sameBinding: the caller acts for the account and team claim is bound to
// (nil and nil match: neither is bound). A session hint never stands in
// for an account: another account is never the claimant.
func sameBinding(ctx context.Context, claim store.AgentClaim) bool {
	account, team := claimBinding(ctx)
	return equalID(account, claim.AccountUserID) && equalID(team, claim.TeamID)
}

func equalID(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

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
	// Next: task_claim_next takes only ready work: a backlog task run by agent
	// whose needs are completed, with no open claim (ErrNotReady otherwise).
	Next bool
	// Reporter: who the caller says it is (nil: none), recorded on a new
	// claim, or listing the caller on an open one it shares or holds.
	Reporter *Reporter
}

// ErrNotReady: task_claim_next's candidate is no longer ready to take (claimed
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
	// Redacted: another account holds the claim (Teams v1, #902); Holder
	// names none of its sessions or reporters.
	Redacted bool
}

func (e *ClaimHeldError) Error() string {
	who := "no session"
	if e.Redacted {
		who = "another member's session"
	}
	if e.Holder.Session != nil {
		who = fmt.Sprintf("connection %d session %s", e.Holder.Session.ConnectionID, e.Holder.Session.ExternalSessionID)
		if e.Holder.SessionTitle != nil && *e.Holder.SessionTitle != "" {
			who = fmt.Sprintf("session %q, %s", *e.Holder.SessionTitle, who)
		}
	}
	if r := e.Holder.Reporter; r != nil {
		if e.Holder.Session == nil {
			who = r.String()
		} else {
			who = r.String() + ", " + who
		}
	}
	by := "a person"
	if e.Holder.Actor == store.ClaimByAgent {
		by = "an agent"
	}
	return fmt.Sprintf("Task #%d is claimed by %s (%s) since %s, last note or report %s. Take other work (task_claim_next, stage next --claim), or release it if it is abandoned (task_release {taskId: %d}, stage task release %d), then claim it.",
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
	reporter, err := normalizeReporter(opts.Reporter)
	if err != nil {
		return r, err
	}
	caller := CallerRef(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller})
	err = s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		r = ClaimResult{}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		if open, err := tx.AgentClaims().Open(ctx, id); err == nil {
			if opts.Next {
				return ErrNotReady
			}
			if err := heldOrOwn(ctx, tx, id, open, caller, opts.Exclusive); err != nil {
				return err
			}
			// Shared or held: the caller works it too.
			return listCaller(ctx, tx, open, caller, reporter)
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
		change, err := s.claimTx(ctx, tx, t, caller, viaTree, opts.Exclusive, reporter)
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
// exclusive when asked; a session listed on an exclusive claim works under
// it; another session's is refused when either side is exclusive (only the
// holder makes a claim exclusive). On Teams v1 (#902) own and listed both
// need the claim's verified account and team; a refusal to another account
// names none of the holder's sessions or reporters.
func heldOrOwn(ctx context.Context, tx store.Tx, id int64, open store.AgentClaim, caller *SessionRef, exclusive bool) error {
	var callerID *int64
	if caller != nil {
		sid, err := ensureSession(ctx, tx, *caller)
		if err != nil {
			return err
		}
		callerID = &sid
	}
	bound := sameBinding(ctx, open)
	own := bound && ((open.SessionID == nil && callerID == nil) || (open.SessionID != nil && callerID != nil && *open.SessionID == *callerID))
	if own {
		if exclusive && !open.Exclusive {
			return tx.AgentClaims().SetExclusive(ctx, open.ID)
		}
		return nil
	}
	if !open.Exclusive && !exclusive {
		return nil
	}
	if open.Exclusive && callerID != nil && bound {
		// A session listed on the claim works it too, for the same account.
		if _, err := tx.AgentClaims().SessionReporter(ctx, open.ID, *callerID); err == nil {
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	t, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return err
	}
	held := &ClaimHeldError{TaskID: id, State: t.State}
	if t.AgentRun != nil {
		held.Holder = *t.AgentRun
	}
	if !bound {
		// Another account holds it (Teams): name no session or reporter.
		held.Holder.Session, held.Holder.SessionTitle, held.Holder.Reporter, held.Holder.Sessions = nil, nil, nil, nil
		held.Redacted = true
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
	if err := taskClosed(ctx, tx, t.ID); err != nil {
		return false, err
	}
	switch {
	case t.State == StateLaunching:
		return false, Conflict("Task #%d is launching. Wait for its launch or link its session before claiming it.", t.ID)
	case t.State == StateDone && !report:
		return false, Conflict("Task #%d already finished. Report it to complete it (task_report, stage task complete %d).", t.ID, t.ID)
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
	if err := treeFinished(ctx, tx, *t.TreeID); err != nil {
		return false, err
	}
	if !report && t.State != StateRunning && t.State != StateNeedsInput {
		if err := treePaused(ctx, tx, *t.TreeID); err != nil {
			return false, err
		}
	}
	if !report && t.RunBy == RunByStage && t.State == StateBacklog {
		return false, &ConflictError{Code: "tree_run_by_stage", Msg: fmt.Sprintf("Tree %d is run by Stage: Stage starts its members itself. To run its members yourself, switch the tree to run by agent first (tree_edit {id: %d, runBy: \"agent\"}, stage tree edit %d --run-by agent), then claim them.", *t.TreeID, *t.TreeID, *t.TreeID)}
	}
	return t.RunBy == RunByAgent, nil
}

// claimTx inserts t's claim, with the claimant's reporter, and moves it to
// running.
func (s *Store) claimTx(ctx context.Context, tx store.Tx, t Task, caller *SessionRef, viaTree, exclusive bool, reporter Reporter) (*TransitionResult, error) {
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
	account, team := claimBinding(ctx)
	if _, err := tx.AgentClaims().Insert(ctx, store.NewAgentClaim{TaskID: t.ID, LaunchAttempt: t.LaunchAttempt, SessionID: sessionID,
		Actor: actor, ViaTree: viaTree, TookOver: tookOver, Exclusive: exclusive, Reporter: reporter, AccountUserID: account, TeamID: team}); err != nil {
		return nil, err
	}
	// Stage no longer follows a session of it: nothing is left to pause.
	if err := tx.Tasks().ClearPause(ctx, t.ID); err != nil {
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

// ReportClosed is the report state that closes the task (ADR 0031): the
// summary is the reason. It is not a task state.
const ReportClosed TaskState = "closed"

// ReportCompleted is the wire state of a done report (ADR 0031); the API
// maps it to StateDone.
const ReportCompleted TaskState = "completed"

// ReportInput adds server validation and normalization to the wire format.
type ReportInput contract.ReportInput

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
	// Superseded: the caller's session belongs to an earlier or discarded
	// attempt; the report was kept in the journal and changed nothing (ADR 0029).
	Superseded bool
	// Replaced: a done report on completed work replaced its accepted
	// result as a new revision (ADR 0030).
	Replaced bool
}

// SupersededMessage tells a reporting agent its report only left a journal entry.
const SupersededMessage = "Stage no longer follows this session for the task: its run was discarded or a newer attempt replaced it. The report was kept in the task's journal and changed nothing."

// ReviewRequiredMessage tells a reporting agent its done report did not
// complete the task.
const ReviewRequiredMessage = "Review required: the task stays done until a person reviews and completes it in Stage."

// CloseReviewMessage: review required held an agent's close for a person.
const CloseReviewMessage = "Review required: the close is proposed in a note; the task stays open until a person closes it in Stage."

const reportMaxBytes = 16 * 1024

// Reporter and evidence limits (bytes, links).
const (
	refMaxBytes      = 2048
	reporterLabelMax = 200
	reporterNameMax  = 100
	linksMax         = 20
	linkLabelMax     = 200
)

// normalizeReporter trims r's fields and checks them; nil is no reporter.
// A reporter must name a label, harness or url.
func normalizeReporter(r *Reporter) (Reporter, error) {
	if r == nil {
		return Reporter{}, nil
	}
	out := Reporter{Label: strings.TrimSpace(r.Label), Harness: strings.TrimSpace(r.Harness), URL: strings.TrimSpace(r.URL)}
	if out.Empty() {
		return out, Invalid("reporter needs a label, harness or url")
	}
	for _, f := range []struct {
		name, v string
		max     int
	}{{"label", out.Label, reporterLabelMax}, {"harness", out.Harness, reporterNameMax}, {"url", out.URL, refMaxBytes}} {
		if !utf8.ValidString(f.v) || len(f.v) > f.max {
			return out, Invalid("reporter %s must be UTF-8, at most %d bytes", f.name, f.max)
		}
	}
	return out, nil
}

// normalize trims the reporter, commit and links and checks them.
func (in *ReportInput) normalize() error {
	if in.Reporter != nil {
		r, err := normalizeReporter(in.Reporter)
		if err != nil {
			return err
		}
		in.Reporter = &r
	}
	if in.Commit != nil {
		c := strings.TrimSpace(*in.Commit)
		in.Commit = &c
	}
	if len(in.Links) > linksMax {
		return Invalid("at most %d links", linksMax)
	}
	for i, l := range in.Links {
		l = ReportLink{Label: strings.TrimSpace(l.Label), URL: strings.TrimSpace(l.URL)}
		if l.Label == "" || l.URL == "" {
			return Invalid("each link needs a label and a url")
		}
		if !utf8.ValidString(l.Label) || len(l.Label) > linkLabelMax || !utf8.ValidString(l.URL) || len(l.URL) > refMaxBytes {
			return Invalid("a link label must be UTF-8, at most %d bytes, and its url at most %d bytes", linkLabelMax, refMaxBytes)
		}
		in.Links[i] = l
	}
	return nil
}

func (in ReportInput) validate() error {
	if strings.TrimSpace(in.RequestID) == "" {
		return Invalid("requestId is required")
	}
	switch in.State {
	case StateDone:
		if strings.TrimSpace(in.Summary) == "" {
			return Invalid("summary is required to report completed")
		}
		if in.Reason != "" {
			return Invalid("reason applies to failed reports only")
		}
	case ReportClosed:
		if strings.TrimSpace(in.Summary) == "" {
			return &InvalidError{Code: "reason_required", Msg: "summary is required to report closed: say why the work will not be done"}
		}
		if in.Reason != "" || in.Complete != nil {
			return Invalid("reason and complete apply to failed and completed reports only")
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
		return Invalid("state must be completed, closed, failed or needs_input")
	}
	if in.Question != "" || len(in.Options) > 0 {
		return Invalid("question and options apply to needs_input reports only")
	}
	for _, f := range []string{in.Summary, in.Reason} {
		if !utf8.ValidString(f) || len(f) > reportMaxBytes {
			return Invalid("summary and reason must be UTF-8, at most 16 KiB")
		}
	}
	if in.PRState != "" && !slices.Contains(contract.PullRequestStates, in.PRState) {
		return Invalid("prState must be draft, open, merged or closed")
	}
	if in.PRState != "" && in.PRURL == nil {
		return Invalid("prState needs prUrl")
	}
	for _, f := range []*string{in.Branch, in.Worktree, in.PRURL, in.Commit} {
		if f != nil && (!utf8.ValidString(*f) || len(*f) > refMaxBytes) {
			return Invalid("branch, worktree, prUrl and commit must be UTF-8, at most 2 KiB")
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
// requestId replays exactly. A done report also publishes its shareable
// result (#901, publishTx) after the replay, superseded and closed checks
// and before review or complete=false holds it, so a held result is visible
// without releasing dependents.
func (s *Store) ReportTask(ctx context.Context, id int64, in ReportInput) (ReportResult, error) {
	var r ReportResult
	if err := in.normalize(); err != nil {
		return r, err
	}
	if err := in.validate(); err != nil {
		return r, err
	}
	reporter := Reporter{}
	if in.Reporter != nil {
		reporter = *in.Reporter
	}
	raw, _ := json.Marshal(in)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	caller := CallerRef(ctx)
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller, RequestID: in.RequestID})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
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
		if attempt, err := supersededAttempt(ctx, tx, t, caller); err != nil {
			return err
		} else if attempt > 0 {
			// A session Stage no longer follows for this task (an earlier or
			// discarded attempt) reports: a note, never a state change
			// (ADR 0029).
			r.Superseded = true
			_, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: supersededNote(attempt, in), Category: supersededCategory(in.State), RequestID: "report:" + in.RequestID, SourceSession: caller})
			return err
		}
		// A closed task, or a member of a finished tree, accepts no reports
		// (ADR 0031).
		if err := taskClosed(ctx, tx, id); err != nil {
			return err
		}
		if t.TreeID != nil {
			if err := treeFinished(ctx, tx, *t.TreeID); err != nil {
				return err
			}
		}
		if in.State == ReportClosed && t.AcceptanceID != nil {
			return Conflict("Task #%d is completed. Reopen it before closing it.", id)
		}
		if in.State == StateNeedsInput && t.State == StateDone {
			return Conflict("Task #%d already finished; report it completed or failed instead of asking.", id)
		}
		claim, err := ac.Open(ctx, id)
		self := false
		// Done reported on completed work replaces its accepted result
		// (ADR 0030): no claim on the work, no takeover, no state change.
		late := t.AcceptanceID != nil && in.State == StateDone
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
		} else if errors.Is(err, ErrNotFound) && late {
			if claim, err = s.lateReportTx(ctx, tx, t, caller); err != nil {
				return err
			}
		} else if errors.Is(err, ErrNotFound) {
			if !slices.Contains(reportFrom, t.State) {
				if t.State == StateBacklog {
					return Conflict("Task #%d has not run. Claim it first (task_claim, stage task claim %d).", id, id)
				}
				return Conflict("task is %s; nothing to report on", t.State)
			}
			viaTree, err := claimable(ctx, tx, t, true)
			if err != nil {
				return err
			}
			// The claim ends with this report: no exclusivity to hold.
			if _, err := s.claimTx(ctx, tx, t, caller, viaTree, false, reporter); err != nil {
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
		// Who reports: listed on the claim (a self-report is no claim on
		// the work), and the reporter the accepted result records.
		evidenceReporter := reporterOrNil(reporter)
		if !self && !late {
			if err := listCaller(ctx, tx, claim, caller, reporter); err != nil {
				return err
			}
			if evidenceReporter, err = listedReporter(ctx, tx, claim, caller, reporter); err != nil {
				return err
			}
		}
		if in.State == StateNeedsInput {
			q, change, err := s.askTx(ctx, tx, t, claim, in, digest, caller, actor)
			r.Question, r.Change = q, change
			return err
		}
		// The report decides the task: a requested pause no longer applies.
		if err := tx.Tasks().ClearPause(ctx, id); err != nil {
			return err
		}
		// The claim ends: a question still pending is withdrawn.
		if err := tx.AgentQuestions().Close(ctx, id, store.QuestionReported); err != nil {
			return err
		}
		var private []string
		if reporter.URL != "" {
			private = append(private, reporter.URL)
		}
		// Any final report records the work details it names (ADR 0039).
		if err := putWorkDetails(ctx, tx, t, reportWork(in), private, false); err != nil {
			return err
		}
		if in.State == ReportClosed {
			return s.reportClosedTx(ctx, tx, t, in, claim, caller, digest, &r)
		}
		if in.State == StateDone {
			// Explicit shareable metadata only: never the reporter, worktree
			// or branch; the reporter's URL is a session link to leave out.
			var e AcceptedEvidence
			if err := reportEvidence(ctx, tx, id, in, &e); err != nil {
				return err
			}
			share := Shareable{Summary: in.Summary, Links: e.Links}
			if e.PRURL != nil {
				share.PRURL = *e.PRURL
			}
			if e.Commit != nil {
				share.Commit = *e.Commit
			}
			if _, err := publishTx(ctx, tx, t, store.PublicationReport, share, private); err != nil {
				return err
			}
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
		if late {
			// Completion is terminal (ADR 0030): the state stays; the report
			// replaces the accepted result as a new revision. Review
			// required holds an agent's: the note keeps its summary.
			from := t.State
			if held {
				if err := addTaskEvent(ctx, tx, id, &from, t.State, "reported done by "+by+"; already completed; review required"); err != nil {
					return err
				}
				r.ReviewRequired = true
				return ac.End(ctx, claim.ID, store.ClaimReported, &requestID, &digest)
			}
			replaced := fmt.Sprintf("%s; result replaced (revision %d)", detail, t.AcceptanceRevision+1)
			if err := addTaskEvent(ctx, tx, id, &from, t.State, replaced); err != nil {
				return err
			}
			if err := ac.End(ctx, claim.ID, store.ClaimReported, &requestID, &digest); err != nil {
				return err
			}
			acceptanceID, err := s.acceptReport(ctx, tx, id, in, evidenceReporter, caller, by, self, true)
			if err != nil {
				return err
			}
			r.AcceptanceID, r.Replaced = &acceptanceID, true
			return nil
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
		acceptanceID, err := s.acceptReport(ctx, tx, id, in, evidenceReporter, caller, by, self, false)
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

// reportClosedTx closes t on a closed report (ADR 0031): the summary is the
// reason and a decision note; an active run is recorded cancelled first. The
// claim ends. Review required holds an agent's close: the note proposes it
// and the task stays open for a person.
func (s *Store) reportClosedTx(ctx context.Context, tx store.Tx, t Task, in ReportInput, claim store.AgentClaim, caller *SessionRef, digest string, r *ReportResult) error {
	id := t.ID
	agent := agentReport(ctx, caller)
	held := agent && t.EffectiveReview == ReviewRequired
	by := ByUser
	if agent {
		by = ByAgent
	}
	reason := strings.TrimSpace(in.Summary)
	text := reason
	if held {
		text = "Close proposed by agent: " + reason
	}
	if _, err := appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: text, Category: "decision", RequestID: "report:" + in.RequestID, SourceSession: caller}); err != nil {
		return err
	}
	if t.State.Active() {
		detail := "reported closed by " + detailLabel(by)
		if held {
			detail += "; review required"
		}
		res, err := s.transitionTx(ctx, tx, Transition{TaskID: id, From: []TaskState{t.State}, To: StateCancelled, Detail: detail})
		if err != nil {
			return err
		}
		if res.Changed {
			r.Change = &res
		}
	}
	requestID := in.RequestID
	if err := tx.AgentClaims().End(ctx, claim.ID, store.ClaimReported, &requestID, &digest); err != nil {
		return err
	}
	if held {
		r.ReviewRequired = true
		return tx.Acceptances().JournalEvent(ctx, id, "task_close_proposed", "close proposed by agent; review required", ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx))
	}
	return closeTaskTx(ctx, tx, id, by, &reason)
}

// supersededAttempt is the attempt of task t whose session caller is, when
// Stage no longer follows it: recorded on t but not t's current session (an
// earlier attempt, or one whose run was discarded). 0: caller is t's current
// session, another task's or no task's.
func supersededAttempt(ctx context.Context, tx store.Tx, t Task, caller *SessionRef) (int, error) {
	if caller == nil || (t.Session != nil && *t.Session == *caller) {
		return 0, nil
	}
	owner, err := tx.Tasks().SessionOwner(ctx, *caller)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if owner.TaskID != t.ID {
		return 0, nil
	}
	return owner.Attempt, nil
}

// supersededNote is the note a superseded session's report leaves.
func supersededNote(attempt int, in ReportInput) string {
	lead := fmt.Sprintf("Report from attempt %d, which Stage no longer follows", attempt)
	switch in.State {
	case StateDone:
		return lead + ". Done: " + in.Summary
	case StateFailed:
		return lead + ". Failed: " + in.Reason
	default:
		return lead + ". Asked: " + in.Question
	}
}

func supersededCategory(state TaskState) string {
	switch state {
	case StateDone:
		return "outcome"
	case StateFailed:
		return "blocker"
	}
	return ""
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
// report on completed work is allowed (it replaces the accepted result,
// ADR 0030).
func (s *Store) selfReportTx(ctx context.Context, tx store.Tx, t Task, in ReportInput, caller SessionRef) (store.AgentClaim, error) {
	viaTree := false
	late := t.AcceptanceID != nil && in.State == StateDone
	if !late {
		if !slices.Contains(reportFrom, t.State) {
			if t.State == StateBacklog {
				return store.AgentClaim{}, Conflict("Task #%d has not run. Claim it first (task_claim, stage task claim %d).", t.ID, t.ID)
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
	account, team := claimBinding(ctx)
	if _, err := ac.Insert(ctx, store.NewAgentClaim{TaskID: t.ID, LaunchAttempt: t.LaunchAttempt, SessionID: &sessionID,
		Actor: claimActor(ctx), ViaTree: viaTree, SelfReport: true, ExecutionID: execution, AccountUserID: account, TeamID: team}); err != nil {
		return store.AgentClaim{}, err
	}
	return ac.Open(ctx, t.ID)
}

// lateReportTx records a done report on t's completed work (ADR 0030), ended
// by the caller: it keeps the request for replay. It is no claim on the work
// (stored as a self-report, so it never reads as agentRun) and takes no
// session over.
func (s *Store) lateReportTx(ctx context.Context, tx store.Tx, t Task, caller *SessionRef) (store.AgentClaim, error) {
	var sessionID *int64
	if caller != nil {
		id, err := ensureSession(ctx, tx, *caller)
		if err != nil {
			return store.AgentClaim{}, err
		}
		sessionID = &id
	}
	ac := tx.AgentClaims()
	account, team := claimBinding(ctx)
	if _, err := ac.Insert(ctx, store.NewAgentClaim{TaskID: t.ID, LaunchAttempt: t.LaunchAttempt, SessionID: sessionID,
		Actor: claimActor(ctx), SelfReport: true, AccountUserID: account, TeamID: team}); err != nil {
		return store.AgentClaim{}, err
	}
	return ac.Open(ctx, t.ID)
}

// acceptReport completes task id with the report as its accepted result:
// the summary as the reply and the reported references over observed ones.
// A session that still reads active does not block it: the report decides.
// A self-report keeps its session's link and run; a takeover drops them.
func (s *Store) acceptReport(ctx context.Context, tx store.Tx, id int64, in ReportInput, reporter *Reporter, caller *SessionRef, by string, self, replace bool) (int64, error) {
	p, err := completionPreview(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	current, err := tx.Acceptances().Current(ctx, id)
	if err != nil {
		return 0, err
	}
	if current != nil && !replace {
		return 0, Conflict("This task is already completed. Change its state back to accept another result.")
	}
	e := p.Evidence
	summary := in.Summary
	reportedBy := by
	e.Reply, e.ReplyTruncated, e.ReportedBy = &summary, false, &reportedBy
	e.ReplyRunID, e.ReplyItemID, e.ReplyAt = nil, nil, nil
	e.ExecutionState = StateDone
	if !self {
		e.RunID = nil
	}
	if caller != nil && !self {
		session := *caller
		e.Session, e.ExternalSessionID, e.SessionLink = &session, &session.ExternalSessionID, nil
	}
	if err := reportEvidence(ctx, tx, id, in, &e); err != nil {
		return 0, err
	}
	e.Reporter = reporter
	detail := "Completed by " + by + " from a report; accepted evidence saved in Stage."
	if by == "you" {
		detail = "Completed by you: finished elsewhere; accepted evidence saved in Stage."
	}
	if replace {
		detail = "Result replaced by " + by + " from a later report; accepted evidence saved in Stage."
	}
	return completeTx(ctx, tx, id, p.Revision+1, e, "", detail)
}

// reportEvidence sets e's work references: what report in names, completed
// by the work details recorded for the task before it.
func reportEvidence(ctx context.Context, tx store.Tx, id int64, in ReportInput, e *AcceptedEvidence) error {
	if err := addWorkEvidence(ctx, tx, id, e); err != nil {
		return err
	}
	if in.Branch != nil {
		e.Branch = nullIfEmpty(*in.Branch)
		e.ReportedBranch = e.Branch
	}
	if in.Worktree != nil {
		e.WorktreePath = nullIfEmpty(*in.Worktree)
	}
	if in.PRURL != nil {
		e.PRURL = nullIfEmpty(*in.PRURL)
	}
	if in.Commit != nil {
		e.Commit = nullIfEmpty(*in.Commit)
	}
	if len(in.Links) > 0 {
		e.Links = addLinks(in.Links, e.Links)
	}
	return nil
}

// ReleaseTask ends task id's open claim and returns it to backlog (ready
// again where its needs allow). A claim taken over from a session leaves
// that session unfollowed for the attempt.
func (s *Store) ReleaseTask(ctx context.Context, id int64) (Task, *TransitionResult, error) {
	var change *TransitionResult
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: CallerRef(ctx)})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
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

// listCaller lists the caller (its session, reporter or both) on open
// claim: the claimant keeps its row and takes a new nonempty reporter;
// anyone else is attached, once per session or, with none, per reporter
// (a repeat takes a new nonempty reporter). A caller with no session and
// no reporter lists nothing.
func listCaller(ctx context.Context, tx store.Tx, claim store.AgentClaim, caller *SessionRef, reporter Reporter) error {
	if caller == nil && reporter.Empty() {
		return nil
	}
	sid, err := callerSessionID(ctx, tx, caller)
	if err != nil {
		return err
	}
	ac := tx.AgentClaims()
	if isClaimant(ctx, claim, sid, reporter) {
		if reporter.Empty() || reporter == claim.Reporter {
			return nil
		}
		return ac.SetReporter(ctx, claim.ID, reporter)
	}
	return ac.AttachSession(ctx, store.NewClaimSession{ClaimID: claim.ID, SessionID: sid, Reporter: reporter, Actor: claimActor(ctx)})
}

// listedReporter is the reporter an accepted result records: the one the
// caller gave, else the one listed for it on claim (nil: none).
func listedReporter(ctx context.Context, tx store.Tx, claim store.AgentClaim, caller *SessionRef, reporter Reporter) (*Reporter, error) {
	if !reporter.Empty() {
		return &reporter, nil
	}
	sid, err := callerSessionID(ctx, tx, caller)
	if err != nil {
		return nil, err
	}
	if isClaimant(ctx, claim, sid, reporter) {
		return reporterOrNil(claim.Reporter), nil
	}
	if sid == nil {
		return nil, nil
	}
	listed, err := tx.AgentClaims().SessionReporter(ctx, claim.ID, *sid)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return reporterOrNil(listed), err
}

// isClaimant: the caller is claim's claimant: the same verified account
// and team on Teams v1 (#902), and the same session, or neither names one
// and the same actor gives the claimant's reporter (or the claimant gave
// none). Identical or absent session hints never make another account the
// claimant.
func isClaimant(ctx context.Context, claim store.AgentClaim, sid *int64, reporter Reporter) bool {
	if !sameBinding(ctx, claim) {
		return false
	}
	if sid != nil || claim.SessionID != nil {
		return sid != nil && claim.SessionID != nil && *sid == *claim.SessionID
	}
	return claim.Actor == claimActor(ctx) && (claim.Reporter.Empty() || reporter.Empty() || claim.Reporter == reporter)
}

func callerSessionID(ctx context.Context, tx store.Tx, caller *SessionRef) (*int64, error) {
	if caller == nil {
		return nil, nil
	}
	sid, err := ensureSession(ctx, tx, *caller)
	return &sid, err
}

func reporterOrNil(r Reporter) *Reporter {
	if r.Empty() {
		return nil
	}
	return &r
}

// AttachSession lists the caller (its session, reporter or both) on task
// id's open claim, for a subagent or another session working it (ADR 0016
// "Reporters, sessions and evidence"). Anyone may attach, an exclusive
// claim included; a repeat updates the reporter. It refreshes the claim.
func (s *Store) AttachSession(ctx context.Context, id int64, r *Reporter) (Task, error) {
	reporter, err := normalizeReporter(r)
	if err != nil {
		return Task{}, err
	}
	caller := CallerRef(ctx)
	if caller == nil && reporter.Empty() {
		return Task{}, Invalid("attach needs a caller session or a reporter (label, harness or url)")
	}
	ctx = WithWorkCause(ctx, Cause{Kind: "agent_run", TaskID: id, Session: caller})
	err = s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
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
		if err := listCaller(ctx, tx, claim, caller, reporter); err != nil {
			return err
		}
		return tx.AgentClaims().Touch(ctx, id)
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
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
