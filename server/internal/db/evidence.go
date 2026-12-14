package db

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Scoped evidence (ADR 0033 "Evidence", docs/storage.md "Scoped evidence",
// #897). Accepted results, handoffs and the results dependents read follow
// the visibility of the task or tree they belong to. OpenEvidence resolves
// and authorizes the parent once, inside the acting transaction; every read
// through it validates each source task against the parent's team,
// visibility and private owner. Loading (ScopedEvidence) is separate from
// output (ProjectResult): callers never serialize raw rows to a new
// audience. #901 (result publication) reads through Store.ScopedEvidence.

// ScopedEvidence reads the evidence of one authorized task or tree in tx.
type ScopedEvidence struct {
	tx   store.Tx
	kind WorkKind
	id   int64
	// scope is the parent's stored scope (nil: an unscoped legacy row
	// awaiting reconciliation, read only without a viewer).
	scope *WorkScope
	// viewer: opened under a request's work viewer.
	viewer bool
}

// errEvidenceConflict: a source task's audience differs from its
// dependent's. It names no source and nothing about it.
var errEvidenceConflict = Conflict("A needed task's accepted result is outside this task's audience (team, visibility or private owner). Edit its needs before it starts.")

// OpenEvidence opens task or tree id's evidence. Under a work viewer the
// parent must be visible (VisibleWork: hidden reads as absent); without one
// (background work over stored scope) it must exist.
func OpenEvidence(ctx context.Context, tx store.Tx, kind WorkKind, id int64) (ScopedEvidence, error) {
	e := ScopedEvidence{tx: tx, kind: kind, id: id}
	var owner JournalOwner
	switch kind {
	case WorkTask:
		owner.TaskID = &id
	case WorkTree:
		owner.TreeID = &id
	default:
		return e, Invalid("evidence belongs to a task or a tree")
	}
	if _, ok := WorkViewerFrom(ctx); ok {
		w, err := VisibleWork(ctx, tx, kind, id)
		if err != nil {
			return e, err
		}
		e.scope, e.viewer = &w, true
		return e, nil
	}
	if _, err := tx.Journal().OwnerRevision(ctx, owner); err != nil {
		if errors.Is(err, ErrNotFound) {
			return e, workNotFound(kind, id)
		}
		return e, err
	}
	w, err := sourceScope(ctx, tx, kind, id)
	e.scope = w
	return e, err
}

// Store.ScopedEvidence runs fn over task or tree id's evidence in one read
// transaction: the single scoped path for evidence readers (#901).
func (s *Store) ScopedEvidence(ctx context.Context, kind WorkKind, id int64, fn func(ScopedEvidence) error) error {
	return s.e.Read(ctx, func(tx store.Tx) error {
		e, err := OpenEvidence(ctx, tx, kind, id)
		if err != nil {
			return err
		}
		return fn(e)
	})
}

// Scope is the parent's stored scope (ok false: an unscoped legacy row).
func (e ScopedEvidence) Scope() (WorkScope, bool) {
	if e.scope == nil {
		return WorkScope{}, false
	}
	return *e.scope, true
}

// CheckSource validates source task id against the parent: the same team,
// visibility and private owner. A source deleted since keeps the parent's
// captured history; an unscoped live source is refused under a viewer and
// allowed without one (legacy rows awaiting reconciliation).
func (e ScopedEvidence) CheckSource(ctx context.Context, id int64) error {
	if e.scope == nil {
		return nil
	}
	w, err := sourceScope(ctx, e.tx, WorkTask, id)
	if err != nil {
		return err
	}
	if w == nil {
		if !e.viewer {
			return nil
		}
		if _, err := e.tx.Tasks().TreeID(ctx, id); errors.Is(err, ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		return errEvidenceConflict
	}
	if !sameScope(*e.scope, *w) {
		return errEvidenceConflict
	}
	return nil
}

func (e ScopedEvidence) task() error {
	if e.kind != WorkTask {
		return Invalid("accepted results belong to a task")
	}
	return nil
}

// Acceptances are the task's own accepted results, newest first.
func (e ScopedEvidence) Acceptances(ctx context.Context) ([]Acceptance, error) {
	if err := e.task(); err != nil {
		return nil, err
	}
	return e.tx.Acceptances().List(ctx, e.id)
}

// Current is the task's current accepted result (nil: open).
func (e ScopedEvidence) Current(ctx context.Context) (*Acceptance, error) {
	if err := e.task(); err != nil {
		return nil, err
	}
	id, err := e.tx.Acceptances().Current(ctx, e.id)
	if err != nil || id == nil {
		return nil, err
	}
	list, err := e.tx.Acceptances().List(ctx, e.id)
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		if a.ID == *id {
			return &a, nil
		}
	}
	return nil, nil
}

// NeedAcceptances are the current accepted results of the task's needs, by
// need id. Any need outside the task's audience aborts the read before a
// result is returned.
func (e ScopedEvidence) NeedAcceptances(ctx context.Context) ([]Acceptance, error) {
	if err := e.task(); err != nil {
		return nil, err
	}
	t, err := e.tx.Tasks().Get(ctx, e.id)
	if err != nil {
		return nil, err
	}
	for _, need := range t.Needs {
		if err := e.CheckSource(ctx, need); err != nil {
			return nil, err
		}
	}
	out := []Acceptance{}
	for _, need := range t.Needs {
		list, err := e.tx.Acceptances().List(ctx, need)
		if err != nil {
			return nil, err
		}
		nt, err := e.tx.Tasks().Get(ctx, need)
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
}

// LaunchInputs are the acceptances the attempt read, by source task; a
// source outside the task's audience aborts the read.
func (e ScopedEvidence) LaunchInputs(ctx context.Context, attempt int) ([]Acceptance, error) {
	if err := e.task(); err != nil {
		return nil, err
	}
	list, err := e.tx.Acceptances().LaunchInputs(ctx, e.id, attempt)
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		if err := e.CheckSource(ctx, a.TaskID); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// Handoffs are the attempt's handoff records whose source is in the task's
// audience (captured text unchanged), and errEvidenceConflict when a record
// was left out.
func (e ScopedEvidence) Handoffs(ctx context.Context, attempt int) ([]Handoff, error) {
	if err := e.task(); err != nil {
		return nil, err
	}
	list, err := e.tx.Attempts().Handoffs(ctx, e.id, attempt)
	if err != nil {
		return nil, err
	}
	out := make([]Handoff, 0, len(list))
	var conflict error
	for _, h := range list {
		if h.SourceTaskID != nil {
			if err := e.CheckSource(ctx, *h.SourceTaskID); err != nil {
				var c *ConflictError
				if !errors.As(err, &c) {
					return nil, err
				}
				conflict = err
				continue
			}
		}
		out = append(out, h)
	}
	return out, conflict
}

// ResultEvidence is an accepted result projected for a new audience (a
// dependent's handoff on a Teams server, #901's structured result): what the
// work produced, never live session content. It omits the session, its link
// and external ID, the worktree path, run IDs, an observed (unreported)
// final reply and the reporter's URL.
type ResultEvidence struct {
	AcceptanceID     int64         `json:"acceptanceId"`
	TaskID           int64         `json:"taskId"`
	Title            string        `json:"title"`
	TreeID           *int64        `json:"treeId"`
	ProjectID        int64         `json:"projectId"`
	Provenance       string        `json:"provenance"`
	AcceptedAt       time.Time     `json:"acceptedAt"`
	CapturedAt       time.Time     `json:"capturedAt"`
	JournalThroughID int64         `json:"journalThroughId"`
	Summary          *string       `json:"summary"`
	SummaryBy        *string       `json:"summaryBy,omitempty"`
	Branch           *string       `json:"branch,omitempty"`
	PRURL            *string       `json:"prUrl,omitempty"`
	Commit           *string       `json:"commit,omitempty"`
	Links            []ReportLink  `json:"links,omitempty"`
	Reporter         *ResultAuthor `json:"reporter,omitempty"`
	Note             string        `json:"note,omitempty"`
}

// ResultAuthor is a reporter's label and harness (no session URL).
type ResultAuthor struct {
	Label   string `json:"label,omitempty"`
	Harness string `json:"harness,omitempty"`
}

// ProjectResult projects accepted result a (an explicit allow list).
func ProjectResult(a Acceptance) ResultEvidence {
	e := a.Evidence
	r := ResultEvidence{
		AcceptanceID: a.ID, TaskID: e.TaskID, Title: e.Title, TreeID: e.TreeID, ProjectID: e.ProjectID,
		Provenance: a.Provenance, AcceptedAt: a.AcceptedAt, CapturedAt: a.CapturedAt, JournalThroughID: e.JournalThroughID,
		Branch: e.Branch, PRURL: e.PRURL, Commit: e.Commit, Note: a.Note,
	}
	if e.ReportedBy != nil && e.Reply != nil {
		summary, by := *e.Reply, *e.ReportedBy
		r.Summary, r.SummaryBy = &summary, &by
	}
	if len(e.Links) > 0 {
		r.Links = append([]ReportLink(nil), e.Links...)
	}
	if e.Reporter != nil && (e.Reporter.Label != "" || e.Reporter.Harness != "") {
		r.Reporter = &ResultAuthor{Label: e.Reporter.Label, Harness: e.Reporter.Harness}
	}
	return r
}

func (s *Store) Acceptances(ctx context.Context, id int64) ([]Acceptance, error) {
	var out []Acceptance
	err := s.ScopedEvidence(ctx, WorkTask, id, func(e ScopedEvidence) (err error) {
		out, err = e.Acceptances(ctx)
		return err
	})
	return out, err
}

// NeedAcceptances are the current accepted results of task id's needs, by
// need id (a claim's handoff); Conflict when a need is outside its audience.
func (s *Store) NeedAcceptances(ctx context.Context, id int64) ([]Acceptance, error) {
	var out []Acceptance
	err := s.ScopedEvidence(ctx, WorkTask, id, func(e ScopedEvidence) (err error) {
		out, err = e.NeedAcceptances(ctx)
		return err
	})
	return out, err
}

func (s *Store) AcceptedLaunchInputs(ctx context.Context, id int64, attempt int) ([]Acceptance, error) {
	var out []Acceptance
	err := s.ScopedEvidence(ctx, WorkTask, id, func(e ScopedEvidence) (err error) {
		out, err = e.LaunchInputs(ctx, attempt)
		return err
	})
	return out, err
}

// GetHandoffs are attempt's handoff records in the task's audience, by
// source task id ([] when none): a display read leaves out-of-audience
// records out.
func (s *Store) GetHandoffs(ctx context.Context, taskID int64, attempt int) ([]Handoff, error) {
	var out []Handoff
	err := s.ScopedEvidence(ctx, WorkTask, taskID, func(e ScopedEvidence) error {
		list, err := e.Handoffs(ctx, attempt)
		var c *ConflictError
		if err != nil && !errors.As(err, &c) {
			return err
		}
		out = list
		return nil
	})
	return out, err
}

// LaunchHandoffs are attempt's handoff records for composing a prompt:
// Conflict, before anything is composed, when a record's source is outside
// the task's audience.
func (s *Store) LaunchHandoffs(ctx context.Context, taskID int64, attempt int) ([]Handoff, error) {
	var out []Handoff
	err := s.ScopedEvidence(ctx, WorkTask, taskID, func(e ScopedEvidence) (err error) {
		out, err = e.Handoffs(ctx, attempt)
		return err
	})
	return out, err
}
