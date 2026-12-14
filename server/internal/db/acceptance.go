package db

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

type (
	// AcceptedEvidence is copied once.
	AcceptedEvidence = store.AcceptedEvidence
	Acceptance       = store.Acceptance
	AcceptanceImpact = store.AcceptanceImpact
	AcceptanceResult = store.AcceptanceResult
)

type CompletionPreview struct {
	Revision        int64              `json:"revision"`
	EvidenceVersion string             `json:"evidenceVersion"`
	Evidence        AcceptedEvidence   `json:"evidence"`
	BlockedReason   string             `json:"blockedReason"`
	Dependents      []AcceptanceImpact `json:"dependents"`
	// Result is the published result an acceptance now pins (#901;
	// omitted when none, as on every server that never publishes).
	Result *PublishedResult `json:"result,omitempty"`
}

func completionPreview(ctx context.Context, tx store.Tx, id int64) (CompletionPreview, error) {
	var p CompletionPreview
	task, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return p, err
	}
	p.Revision = task.AcceptanceRevision
	e := &p.Evidence
	e.Session = task.Session
	e.TaskID, e.Title, e.TreeID, e.TreeTitle, e.ProjectID = id, task.Title, task.TreeID, task.TreeTitle, task.ProjectID
	e.ExternalSessionID, e.ExecutionState = task.ExternalSessionID, task.State
	if task.State.Active() {
		p.BlockedReason = "Stop execution in its harness before completing this task."
	}
	if task.AcceptanceID != nil {
		p.BlockedReason = "This task is already completed. Change its state back to accept another result."
	}
	if task.ClosedAt != nil {
		p.BlockedReason = "This task is closed. Reopen it before completing it."
	}
	if task.Session != nil {
		var observed execution.Observation
		if task.SessionIdentityID != nil {
			observed, err = tx.Observations().Get(ctx, *task.SessionIdentityID)
		} else {
			err = ErrNotFound
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return p, err
		}
		if err == nil {
			e.Branch = nullIfEmpty(observed.Branch)
			e.WorktreePath = nullIfEmpty(observed.Directory)
			e.RunID = nullIfEmpty(observed.ExecutionID)
			e.ObservedAt = &observed.UpdatedAt
			e.SessionLink = nullIfEmpty(observed.Links.Web)
			if e.SessionLink == nil {
				e.SessionLink = nullIfEmpty(observed.Links.Native)
			}
			if observed.Reply != nil {
				r := observed.Reply
				e.Reply = &r.Text
				e.ReplyRunID = nullIfEmpty(r.RunID)
				e.ReplyItemID = nullIfEmpty(r.ItemID)
				e.ReplyTruncated = r.Truncated
				e.ReplyAt = &r.UpdatedAt
			}
			// An agent-run attempt's reports decide it, not its old session.
			if observed.Active && task.AgentRun == nil {
				p.BlockedReason = "Stop execution in its harness before completing this task."
			}
		}
	}
	if e.Reply != nil {
		chars := []rune(*e.Reply)
		if len(chars) > 4000 {
			excerpt := string(chars[:4000])
			e.Reply, e.ReplyTruncated = &excerpt, true
		}
	}
	if e.JournalThroughID, err = tx.Acceptances().JournalThrough(ctx, id, task.TreeID); err != nil {
		return p, err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return p, err
	}
	// The publication an acceptance would pin is part of what is reviewed
	// (#901): a newer one changes the version. None (every server that
	// never publishes) leaves the version as before.
	candidate, err := pinCandidate(ctx, tx, task)
	if err != nil {
		return p, err
	}
	if candidate != nil {
		raw = fmt.Appendf(raw, "\npublication:%d", candidate.ID)
		p.Result = PublicationResult(*candidate)
	}
	p.EvidenceVersion = fmt.Sprintf("%x", sha256.Sum256(raw))
	p.Dependents = []AcceptanceImpact{}
	p.Dependents, err = tx.Acceptances().Dependents(ctx, id)
	return p, err
}
func (s *Store) CompletionPreview(ctx context.Context, id int64) (CompletionPreview, error) {
	var p CompletionPreview
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		p = CompletionPreview{}
		var err error
		p, err = completionPreview(ctx, tx, id)
		return err
	})
	return p, err
}

type AcceptanceRequest struct {
	RequestID string `json:"requestId"`
	// Revision is the acceptance revision the caller saw. Complete requires
	// it; reopen without it (0) acts on the current revision.
	Revision        int64  `json:"revision"`
	EvidenceVersion string `json:"evidenceVersion"`
	Note            string `json:"note"`
	// CallerSession is the agent session that reopens (attribution only; not
	// part of the request body or its requestId replay check).
	CallerSession *SessionRef `json:"-"`
}

func (s *Store) ChangeAcceptance(ctx context.Context, id int64, in AcceptanceRequest, reopen bool) (AcceptanceResult, error) {
	var result AcceptanceResult
	if strings.TrimSpace(in.RequestID) == "" {
		return result, Invalid("requestId is required")
	}
	if !utf8.ValidString(in.Note) || len(in.Note) > 16*1024 {
		return result, Invalid("note must be UTF-8, at most 16 KiB")
	}
	if reopen && (in.Note != "" || in.EvidenceVersion != "") {
		return result, Invalid("reopen accepts requestId and revision only")
	}
	ctx = WithWorkCause(ctx, Cause{Kind: "acceptance_request", RequestID: in.RequestID, Session: in.CallerSession})
	by := "user"
	if WorkAttribution(ctx).Actor.Kind == "agent" {
		by = "agent"
	}
	raw, _ := json.Marshal(struct {
		AcceptanceRequest
		Reopen bool
	}{in, reopen})
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
		result = AcceptanceResult{}
		// One revision sequence per task; requestId replays see the first.
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		ac := tx.Acceptances()
		previous, recorded, err := ac.Request(ctx, id, in.RequestID)
		if err == nil {
			if previous != string(raw) {
				return Conflict("requestId already used with different content")
			}
			result = recorded
			result.Replayed = true
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		p, err := completionPreview(ctx, tx, id)
		if err != nil {
			return err
		}
		// Reopen without a revision (0: a completed task's is at least 1)
		// acts on the current one; requestId still replays.
		if p.Revision != in.Revision && (!reopen || in.Revision != 0) {
			return Conflict("Acceptance changed. Refresh and review it again.")
		}
		current, err := ac.Current(ctx, id)
		if err != nil {
			return err
		}
		result.Revision = p.Revision + 1
		if reopen {
			if current == nil {
				return Conflict("Task is already open. Refresh its acceptance.")
			}
			// A session still closed in its harness must not re-complete this execution.
			if err = ac.MarkReopened(ctx, id); err != nil {
				return err
			}
			if err = recordAcceptance(ctx, tx, id, result.Revision, nil, "task_reopened", "Reopened by "+by+"; unclaimed dependents wait for acceptance again."); err != nil {
				return err
			}
		} else {
			if p.BlockedReason != "" {
				return Conflict("%s", p.BlockedReason)
			}
			if p.EvidenceVersion != in.EvidenceVersion {
				return Conflict("Evidence changed. Refresh and review it again.")
			}
			if strings.TrimSpace(in.Note) != "" {
				if _, err = appendNote(ctx, tx, JournalOwner{TaskID: &id}, AppendNoteInput{Text: in.Note, Category: "outcome", RequestID: "acceptance:" + in.RequestID}); err != nil {
					return err
				}
			}
			acceptanceID, err := completeTx(ctx, tx, id, result.Revision, p.Evidence, in.Note, "Completed by "+by+"; accepted evidence saved in Stage.")
			if err != nil {
				return err
			}
			result.AcceptanceID = &acceptanceID
		}
		return ac.SaveRequest(ctx, id, in.RequestID, string(raw), result)
	})
	return result, err
}

// completeTx completes task id with evidence at revision: it saves the
// acceptance, journals detail and releases dependents. A person's
// completion and a report's share it.
func completeTx(ctx context.Context, tx store.Tx, id, revision int64, evidence AcceptedEvidence, note, detail string) (int64, error) {
	acceptanceID, err := insertAcceptance(ctx, tx, id, "user", evidence, note)
	if err != nil {
		return 0, err
	}
	return acceptanceID, recordAcceptance(ctx, tx, id, revision, &acceptanceID, "task_completed", detail)
}

// recordAcceptance sets (or, with a nil acceptance, clears) the task's current
// acceptance at revision, journals it and refreshes dependents' readiness.
func recordAcceptance(ctx context.Context, tx store.Tx, id, revision int64, acceptanceID *int64, event, detail string) error {
	ac := tx.Acceptances()
	if err := ac.SetCurrent(ctx, id, revision, acceptanceID); err != nil {
		return err
	}
	attribution := WorkAttribution(ctx)
	if err := ac.JournalEvent(ctx, id, event, detail, ActingUser(ctx), ActingMachine(ctx), attribution); err != nil {
		return err
	}
	return ac.ResetDependentsReady(ctx, id)
}

// InferCompletion completes a done task whose session was closed in its
// harness, when the task's connection allows it and its review is optional
// (review required leaves it done for a person, ADR 0026). closure is the harness
// descriptor's entry for o's signal (provenance and event text). It decides
// once per execution: an earlier inference or a user reopen for
// o.ExecutionID suppresses it. Reports whether it completed the task.
func (s *Store) InferCompletion(ctx context.Context, id int64, o execution.Observation, closure harness.Closure) (bool, error) {
	if o.Closed == nil || o.Active || o.ExecutionID == "" || closure.Signal != o.Closed.Signal || closure.Provenance == "" {
		return false, nil
	}
	provenance, detail := closure.Provenance, closure.Event
	inferred := false
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		inferred = false
		// Serializes with a report completing the same task.
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		ac := tx.Acceptances()
		eligible, err := ac.InferenceEligible(ctx, id, o.Session, o.ExecutionID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil || !eligible {
			return err
		}
		p, err := completionPreview(ctx, tx, id)
		if err != nil || p.BlockedReason != "" {
			return err
		}
		acceptanceID, err := insertAcceptance(ctx, tx, id, provenance, p.Evidence, "")
		if err != nil {
			return err
		}
		if err = recordAcceptance(ctx, tx, id, p.Revision+1, &acceptanceID, "task_completed", detail); err != nil {
			return err
		}
		if err = ac.RecordInference(ctx, id, o.ExecutionID, o.Closed.Signal, acceptanceID); err != nil {
			return err
		}
		inferred = true
		return nil
	})
	return inferred, err
}

func checkLaunchClaim(ctx context.Context, tx store.Tx, t Transition, attempt int) error {
	ac := tx.Acceptances()
	c, err := ac.ClaimState(ctx, t.TaskID, attempt)
	if err != nil {
		return err
	}
	if c.Accepted != nil {
		return Conflict("Task is completed. Reopen it before starting work.")
	}
	if c.TreeID != nil {
		if err := treeFinished(ctx, tx, *c.TreeID); err != nil {
			return err
		}
	}
	needs, err := ac.UnacceptedNeeds(ctx, t.TaskID)
	if err != nil {
		return err
	}
	if len(needs) > 0 {
		return Conflict("Prerequisites %v need user completion in Stage. Complete them or edit dependencies before starting.", needs)
	}
	if t.RequireAuto {
		eligible, err := ac.Released(ctx, t.TaskID)
		if err != nil {
			return err
		}
		if !eligible || c.TreeID == nil || c.RunBy != RunByStage {
			return Conflict("Task no longer qualifies for automatic release. Refresh its dependencies and its tree's run by.")
		}
	}
	return nil
}
