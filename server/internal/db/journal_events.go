package db

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// RecordSessionAction records a successful dispatch. The adapter call is
// outside this write, including when the database retries a transaction.
func (s *Store) RecordSessionAction(ctx context.Context, taskID int64, ref SessionRef, action string, caller execution.Caller, source *SessionRef) error {
	_, err := write(ctx, s, func(tx store.Tx) (struct{}, error) {
		t, err := tx.Tasks().Get(ctx, taskID)
		if err != nil {
			return struct{}{}, err
		}
		var sourceID *int64
		if source != nil {
			exists, err := tx.Connections().Exists(ctx, source.ConnectionID)
			if err != nil {
				return struct{}{}, err
			}
			if exists {
				id, err := ensureSession(ctx, tx, *source)
				if err != nil {
					return struct{}{}, err
				}
				sourceID = &id
			}
		}
		attempt := t.LaunchAttempt
		if t.Session == nil || *t.Session != ref {
			return struct{}{}, Conflict("The task's linked session changed during the action.")
		}
		return struct{}{}, tx.Journal().InsertEvent(ctx, store.JournalEvent{
			TaskID: &taskID, TreeID: t.TreeID, SourceSessionID: sourceID, Attempt: &attempt,
			EventType:   "session_action",
			Text:        fmt.Sprintf("Action %q ran on session %q (connection %d), called by %s.", action, ref.ExternalSessionID, ref.ConnectionID, caller),
			Attribution: WorkAttribution(ctx),
		})
	})
	return err
}

// RecordTaskOperation records a dispatched operation against the same task
// session and re-arms polling. The harness call itself happens before this write.
func (s *Store) RecordTaskOperation(ctx context.Context, id int64, ref SessionRef, event, detail string) error {
	return s.RecordTaskAnswer(ctx, id, ref, event, detail, nil)
}

// RecordTaskAnswer is RecordTaskOperation that also records answered (when
// set) as the task's answered state revision, in the same write (ADR 0018
// first answer wins).
func (s *Store) RecordTaskAnswer(ctx context.Context, id int64, ref SessionRef, event, detail string, answered *int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		task, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		if task.Session == nil || *task.Session != ref {
			return Conflict("The task's linked session changed during the action.")
		}
		if _, err := tx.Tasks().Touch(ctx, id); err != nil {
			return err
		}
		if answered != nil {
			if err := tx.Tasks().SetAnswered(ctx, id, *answered); err != nil {
				return err
			}
		}
		return addTaskEventType(ctx, tx, id, &task.State, task.State, detail, nil, event)
	})
}

// Derived writes (docs/storage.md "Journal events"). Every change that
// implies a journal event or another derived row goes through one helper
// here, in the caller's Write, so the derived rows commit and roll back with
// their cause. Former SQLite triggers (migration 0026 dropped them); their
// event creator default remains for compatibility. The actor stamp identifies
// new writes. TestDerivedWritesBoundary keeps raw derived writes here.

// workStates record work on the task that enters them.
var workStates = []TaskState{StateLaunching, StateRunning, StateNeedsInput, StateDone, StateFailed, StateInterrupted}

// addTaskEvent appends a task event and journals it in the task and its
// tree at the event's time, under the task's session and attempt; work
// recorded by the task protects it and its tree.
func addTaskEvent(ctx context.Context, tx store.Tx, taskID int64, from *TaskState, to TaskState, detail string) error {
	return addTaskEventAt(ctx, tx, taskID, from, to, detail, nil)
}

func addTaskEventAt(ctx context.Context, tx store.Tx, taskID int64, from *TaskState, to TaskState, detail string, observedAt *time.Time) error {
	return addTaskEventType(ctx, tx, taskID, from, to, detail, observedAt, "")
}

func addTaskEventType(ctx context.Context, tx store.Tx, taskID int64, from *TaskState, to TaskState, detail string, observedAt *time.Time, eventType string) error {
	attribution := WorkAttribution(ctx)
	at, err := tx.Tasks().AddEvent(ctx, taskID, from, to, detail, observedAt, attribution)
	if err != nil {
		return err
	}
	st, err := tx.Tasks().JournalState(ctx, taskID)
	if err != nil {
		return err
	}
	kind, text := "task_event", detail
	switch {
	case from == nil:
		kind = "task_created"
	case *from != to:
		kind = "task_state_changed"
		text += fmt.Sprintf(" (%s -> %s)", *from, to)
		// Every state write journals here, so this counts each real
		// transition once (first answer wins).
		if err := tx.Tasks().BumpStateRevision(ctx, taskID); err != nil {
			return err
		}
	}
	if eventType != "" {
		kind = eventType
	}
	attempt := st.LaunchAttempt
	if err := tx.Journal().InsertEvent(ctx, store.JournalEvent{TaskID: &taskID, TreeID: st.TreeID, SourceSessionID: st.SessionID,
		Attempt: &attempt, EventType: kind, Text: text, At: &at, Attribution: attribution}); err != nil {
		return err
	}
	if !st.RecordedWork && (st.LaunchAttempt > 0 || st.SessionID != nil || slices.Contains(workStates, to)) {
		if err := tx.Tasks().MarkRecordedWork(ctx, taskID); err != nil {
			return err
		}
		st.RecordedWork = true
	}
	if st.RecordedWork && st.TreeID != nil {
		return tx.Trees().MarkRecordedWork(ctx, *st.TreeID, nil)
	}
	return nil
}

// insertNote writes a note; it protects its task and tree, and stamps the
// tree's updated_at with the note's time.
func insertNote(ctx context.Context, tx store.Tx, o JournalOwner, in AppendNoteInput, sourceID *int64) (JournalEntry, error) {
	e, err := tx.Journal().InsertNote(ctx, o, in, sourceID, ActingUser(ctx), ActingMachine(ctx), WorkAttribution(ctx))
	if err != nil {
		return JournalEntry{}, err
	}
	tree := e.TreeID
	if e.TaskID != nil {
		if err := tx.Tasks().MarkRecordedWork(ctx, *e.TaskID); err != nil {
			return JournalEntry{}, err
		}
		if tree, err = tx.Tasks().TreeID(ctx, *e.TaskID); err != nil {
			return JournalEntry{}, err
		}
	}
	if tree != nil {
		at := e.CreatedAt
		if err := tx.Trees().MarkRecordedWork(ctx, *tree, &at); err != nil {
			return JournalEntry{}, err
		}
	}
	return e, nil
}

// treeEvent journals event on tree.
func treeEvent(ctx context.Context, tx store.Tx, tree int64, event, text string) error {
	return tx.Journal().InsertEvent(ctx, store.JournalEvent{TreeID: &tree, EventType: event, Text: text, Attribution: WorkAttribution(ctx)})
}

// insertTree creates a tree and journals it. On a Teams request the tree is
// placed in the viewer's team with place's visibility and owner (nil: Team
// work); otherwise it keeps the legacy default scope.
func insertTree(ctx context.Context, tx store.Tx, title string, runBy RunBy, review Review, place *WorkScope) (int64, error) {
	id, err := tx.Trees().Insert(ctx, title, runBy, review, ActingUser(ctx), ActingMachine(ctx))
	if err != nil {
		return 0, err
	}
	if v, ok := WorkViewerFrom(ctx); ok {
		if err := tx.Scopes().PlaceTree(ctx, id, v.TeamID); err != nil {
			return 0, err
		}
	}
	if place != nil {
		if err := setCreatedScope(ctx, tx, WorkTree, id, place.Visibility, place.OwnerUserID); err != nil {
			return 0, err
		}
	}
	return id, treeEvent(ctx, tx, id, "tree_created", title)
}

// updateTree sets the tree's title, run-by and review when set, journaling
// a change of any.
func updateTree(ctx context.Context, tx store.Tx, id int64, title Optional[string], runBy Optional[RunBy], review Optional[Review]) error {
	oldTitle, oldMode, oldReview, err := tx.Trees().Config(ctx, id)
	if err != nil {
		return err
	}
	if err := tx.Trees().Update(ctx, id, title, runBy, review); err != nil {
		return err
	}
	newTitle, newMode, newReview := oldTitle, oldMode, oldReview
	if title.Set {
		newTitle = title.V
	}
	if runBy.Set {
		newMode = runBy.V
	}
	if review.Set {
		newReview = review.V
	}
	if newTitle == oldTitle && newMode == oldMode && newReview == oldReview {
		return nil
	}
	text := fmt.Sprintf("Title: %s -> %s; run by: %s -> %s", oldTitle, newTitle, oldMode, newMode)
	if newReview != oldReview {
		text += fmt.Sprintf("; review: %s -> %s", oldReview, newReview)
	}
	return treeEvent(ctx, tx, id, "tree_config_changed", text)
}

// archiveDissolved archives a dissolved tree, journaling a change.
func archiveDissolved(ctx context.Context, tx store.Tx, id int64) error {
	changed, err := tx.Trees().SetArchived(ctx, id, true)
	if err != nil || !changed {
		return err
	}
	return treeEvent(ctx, tx, id, "tree_archived", "dissolved")
}

// setMembership puts the task in tree (nil: none). A change is journaled in
// both trees, counted in their membership revisions (carrying the task's
// recorded work), and archives the tree it emptied.
func setMembership(ctx context.Context, tx store.Tx, taskID int64, tree *int64) error {
	st, err := tx.Tasks().JournalState(ctx, taskID)
	if err != nil {
		return err
	}
	if err := tx.Trees().SetMembership(ctx, taskID, tree); err != nil {
		return err
	}
	if err := linkTask(ctx, tx, taskID); err != nil {
		return err
	}
	old := st.TreeID
	if equalPtr(old, tree) {
		return nil
	}
	var touched []int64
	for _, owner := range []*int64{old, tree} {
		if owner == nil {
			continue
		}
		touched = append(touched, *owner)
		if err := tx.Journal().InsertEvent(ctx, store.JournalEvent{TreeID: owner, SourceTaskID: &taskID, EventType: "task_moved",
			Text: st.Title, FromTreeID: old, ToTreeID: tree, Attribution: WorkAttribution(ctx)}); err != nil {
			return err
		}
	}
	if err := tx.Trees().BumpMembership(ctx, touched, st.RecordedWork); err != nil {
		return err
	}
	if old == nil {
		return nil
	}
	archived, err := tx.Trees().ArchiveIfEmpty(ctx, *old)
	if err != nil || !archived {
		return err
	}
	return treeEvent(ctx, tx, *old, "tree_archived", "emptied")
}

// needsChanged journals each edge in its dependent's tree ("Added" or
// "Removed need #N"); a standalone dependent journals nothing.
func needsChanged(ctx context.Context, tx store.Tx, verb string, edges []store.TreeEdge) error {
	for _, e := range edges {
		tree, err := tx.Tasks().TreeID(ctx, e.TaskID)
		if err != nil {
			return err
		}
		if tree == nil {
			continue
		}
		if err := tx.Journal().InsertEvent(ctx, store.JournalEvent{TreeID: tree, SourceTaskID: &e.TaskID, EventType: "needs_changed",
			Text: fmt.Sprintf("%s need #%d", verb, e.NeedID), Attribution: WorkAttribution(ctx)}); err != nil {
			return err
		}
	}
	return nil
}

func addNeed(ctx context.Context, tx store.Tx, taskID, need int64) error {
	if err := tx.Trees().AddNeed(ctx, taskID, need); err != nil {
		return err
	}
	if err := scopeEdges(ctx, tx, []store.TreeEdge{{TaskID: taskID, NeedID: need}}); err != nil {
		return err
	}
	return needsChanged(ctx, tx, "Added", []store.TreeEdge{{TaskID: taskID, NeedID: need}})
}

// keepNeeds drops the task's needs not in keep.
func keepNeeds(ctx context.Context, tx store.Tx, taskID int64, keep []int64) error {
	gone, err := tx.Trees().KeepNeeds(ctx, taskID, keep)
	if err != nil {
		return err
	}
	return needsChanged(ctx, tx, "Removed", gone)
}

// inheritNeeds gives the task's dependents its needs.
func inheritNeeds(ctx context.Context, tx store.Tx, taskID int64) error {
	added, err := tx.Trees().InheritNeeds(ctx, taskID)
	if err != nil {
		return err
	}
	if err := scopeEdges(ctx, tx, added); err != nil {
		return err
	}
	return needsChanged(ctx, tx, "Added", added)
}

// dropNeeds removes every need edge of the task, both ways.
func dropNeeds(ctx context.Context, tx store.Tx, taskID int64) error {
	gone, err := tx.Trees().DropNeeds(ctx, taskID)
	if err != nil {
		return err
	}
	return needsChanged(ctx, tx, "Removed", gone)
}

// detachMembers drops the members' needs and takes them out of the tree,
// by id (the last one archives it).
func detachMembers(ctx context.Context, tx store.Tx, id int64) error {
	gone, err := tx.Trees().DropMemberNeeds(ctx, id)
	if err != nil {
		return err
	}
	if err := needsChanged(ctx, tx, "Removed", gone); err != nil {
		return err
	}
	members, err := tx.Trees().MemberIDs(ctx, id)
	if err != nil {
		return err
	}
	for _, m := range members {
		if err := setMembership(ctx, tx, m, nil); err != nil {
			return err
		}
	}
	return nil
}

// insertAcceptance records an acceptance with the task's session as its
// source.
func insertAcceptance(ctx context.Context, tx store.Tx, taskID int64, provenance string, evidence AcceptedEvidence, note string) (int64, error) {
	st, err := tx.Tasks().JournalState(ctx, taskID)
	if err != nil {
		return 0, err
	}
	id, err := tx.Acceptances().Insert(ctx, taskID, provenance, evidence, note, st.SessionID, WorkAttribution(ctx))
	if err != nil {
		return 0, err
	}
	// The acceptance pins the publication it saw (#901): the task's
	// newest of its current attempt. Servers that never publish pin none.
	t, err := tx.Tasks().Get(ctx, taskID)
	if err != nil {
		return 0, err
	}
	p, err := pinCandidate(ctx, tx, t)
	if err != nil || p == nil {
		return id, err
	}
	return id, tx.Publications().Pin(ctx, id, p.ID)
}

// recordHandoff stores the handoff with its source session: the evidence's
// session, else none.
func recordHandoff(ctx context.Context, tx store.Tx, taskID int64, h Handoff) error {
	var sourceID *int64
	if ref := h.Session; ref != nil {
		id, err := ensureSession(ctx, tx, *ref)
		if err != nil {
			return err
		}
		sourceID = &id
	}
	return tx.Attempts().RecordHandoff(ctx, taskID, h, sourceID)
}

// ReadyDetail is the task event detail of a readiness episode (MarkReady).
const ReadyDetail = "ready: needs completed"
