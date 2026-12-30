package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Goals (ADR 0037): what a person wants done, ticked by hand. A done goal
// accepts no changes until reopened, and an agent never undoes what a person
// ticked. Nothing here launches, observes or completes on its own.

type (
	Goal       = store.Goal
	GoalItem   = store.GoalItem
	GoalStatus = store.GoalStatus
	GoalFilter = store.GoalFilter
)

const (
	GoalsOpen = store.GoalsOpen
	GoalsDone = store.GoalsDone
	GoalsAll  = store.GoalsAll
)

const (
	maxGoalTitle = 500       // characters
	maxGoalNote  = 16 * 1024 // UTF-8 bytes
	maxGoalItems = 100       // per call
)

// NewGoal is a goal to create; Items are its checklist, in order.
type NewGoal struct {
	Title      string
	Note       string
	ProjectID  *int64
	Items      []string
	Visibility Visibility
}

// GoalPatch changes a goal's Set fields; Done ticks or unticks it.
type GoalPatch struct {
	Title     Optional[string] `json:"title"`
	Note      Optional[string] `json:"note"`
	ProjectID Optional[int64]  `json:"projectId"`
	Done      Optional[bool]   `json:"done"`
}

// GoalItemPatch changes an item's Set fields.
type GoalItemPatch struct {
	Title Optional[string] `json:"title"`
	Done  Optional[bool]   `json:"done"`
}

func goalTitle(name, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", Invalid("%s must be a non-empty string", name)
	}
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > maxGoalTitle {
		return "", Invalid("%s must be UTF-8, at most %d characters", name, maxGoalTitle)
	}
	return v, nil
}

func goalNote(v string) (string, error) {
	v = strings.TrimSpace(v)
	if !utf8.ValidString(v) || len(v) > maxGoalNote {
		return "", Invalid("note must be UTF-8, at most 16 KiB")
	}
	return v, nil
}

func goalItemTitles(titles []string) ([]string, error) {
	if len(titles) > maxGoalItems {
		return nil, Invalid("items: add at most %d at a time", maxGoalItems)
	}
	out := make([]string, 0, len(titles))
	for _, t := range titles {
		v, err := goalTitle("item title", t)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// goalProject is id's canonical project in the viewer's team.
func goalProject(ctx context.Context, tx store.Tx, id int64) (int64, error) {
	p, err := projectID(ctx, tx, id)
	if errors.Is(err, ErrNotFound) {
		return 0, Invalid("unknown projectId")
	}
	return p, err
}

// undoForbidden: an agent may not undo, change or delete what a person
// ticked.
func undoForbidden(ctx context.Context, subject string, by *By) error {
	if actingBy(ctx) == ByAgent && by != nil && *by == ByUser {
		return &ForbiddenError{Code: "reopen_forbidden", Msg: subject + " was done by a person; only a person can undo or change it."}
	}
	return nil
}

// openGoal locks goal id the viewer sees and refuses a done one.
func openGoal(ctx context.Context, tx store.Tx, id int64) (Goal, error) {
	g, err := lockGoal(ctx, tx, id)
	if err == nil && g.DoneAt != nil {
		err = goalFinished(g)
	}
	return g, err
}

func goalFinished(g Goal) error {
	return &ConflictError{Code: CodeFinished, Msg: fmt.Sprintf("Goal %d was done by %s on %s. It accepts no changes. Reopen it first.", g.ID, byLabel(g.DoneBy), g.DoneAt.UTC().Format("2006-01-02"))}
}

func lockGoal(ctx context.Context, tx store.Tx, id int64) (Goal, error) {
	if err := guardWork(ctx, tx, WorkGoal, id); err != nil {
		return Goal{}, err
	}
	if err := tx.Goals().Lock(ctx, id); err != nil {
		return Goal{}, err
	}
	return getGoal(ctx, tx, id)
}

func getGoal(ctx context.Context, tx store.Tx, id int64) (Goal, error) {
	g, err := tx.Goals().Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Goal{}, workNotFound(WorkGoal, id)
	}
	return g, err
}

// ListGoals lists the goals the viewer sees: open newest first, then done
// latest first.
func (s *Store) ListGoals(ctx context.Context, f GoalFilter) ([]Goal, error) {
	f.Viewer = viewerFilter(ctx)
	return read(ctx, s, func(tx store.Tx) ([]Goal, error) {
		if v, ok := WorkViewerFrom(ctx); ok {
			if _, err := currentScope(ctx, tx, v); err != nil {
				return nil, err
			}
		}
		return tx.Goals().List(ctx, f)
	})
}

func (s *Store) GetGoal(ctx context.Context, id int64) (Goal, error) {
	return read(ctx, s, func(tx store.Tx) (Goal, error) {
		if err := guardWork(ctx, tx, WorkGoal, id); err != nil {
			return Goal{}, err
		}
		return getGoal(ctx, tx, id)
	})
}

func (s *Store) CreateGoal(ctx context.Context, in NewGoal) (Goal, error) {
	title, err := goalTitle("title", in.Title)
	if err != nil {
		return Goal{}, err
	}
	note, err := goalNote(in.Note)
	if err != nil {
		return Goal{}, err
	}
	items, err := goalItemTitles(in.Items)
	if err != nil {
		return Goal{}, err
	}
	visibility, owner, err := creationScope(ctx, in.Visibility)
	if err != nil {
		return Goal{}, err
	}
	return write(ctx, s, func(tx store.Tx) (Goal, error) {
		row := store.GoalInsert{Visibility: visibility, OwnerUserID: owner, Title: title, Note: note,
			CreatedBy: ActingUser(ctx), Attribution: WorkAttribution(ctx)}
		if v, ok := WorkViewerFrom(ctx); ok {
			if _, err := currentScope(ctx, tx, v); err != nil {
				return Goal{}, err
			}
			row.TeamID = &v.TeamID
		}
		if in.ProjectID != nil {
			p, err := goalProject(ctx, tx, *in.ProjectID)
			if err != nil {
				return Goal{}, err
			}
			row.ProjectID = &p
		}
		id, err := tx.Goals().Insert(ctx, row)
		if err != nil {
			return Goal{}, err
		}
		for _, t := range items {
			if err := tx.Goals().InsertItem(ctx, id, t); err != nil {
				return Goal{}, err
			}
		}
		return tx.Goals().Get(ctx, id)
	})
}

// UpdateGoal edits goal id and ticks or unticks it. A done goal accepts only
// a reopen (done false), alone or with edits; ticking it again replays.
func (s *Store) UpdateGoal(ctx context.Context, id int64, p GoalPatch) (Goal, error) {
	u := store.GoalUpdate{Title: p.Title, Note: p.Note, ProjectID: p.ProjectID}
	if p.Done.Null {
		return Goal{}, Invalid("done must be true or false")
	}
	var err error
	if u.Title.Set {
		if u.Title.V, err = goalTitle("title", u.Title.V); err != nil {
			return Goal{}, err
		}
	}
	if u.Note.Set {
		if u.Note.V, err = goalNote(u.Note.V); err != nil {
			return Goal{}, err
		}
	}
	edits := u.Title.Set || u.Note.Set || u.ProjectID.Set
	return write(ctx, s, func(tx store.Tx) (Goal, error) {
		g, err := lockGoal(ctx, tx, id)
		if err != nil {
			return Goal{}, err
		}
		u := u
		if u.ProjectID.Set && !u.ProjectID.Null {
			if u.ProjectID.V, err = goalProject(ctx, tx, u.ProjectID.V); err != nil {
				return Goal{}, err
			}
		}
		if g.DoneAt != nil && (edits || p.Done.Set) {
			if p.Done.Set && p.Done.V && !edits {
				return g, nil
			}
			if !p.Done.Set || p.Done.V {
				return Goal{}, goalFinished(g)
			}
			if err := undoForbidden(ctx, fmt.Sprintf("Goal %d", id), g.DoneBy); err != nil {
				return Goal{}, err
			}
			if err := tx.Goals().SetDone(ctx, id, nil); err != nil {
				return Goal{}, err
			}
		}
		if edits {
			if err := tx.Goals().Update(ctx, id, u); err != nil {
				return Goal{}, err
			}
		}
		if p.Done.V {
			by := actingBy(ctx)
			if err := tx.Goals().SetDone(ctx, id, &by); err != nil {
				return Goal{}, err
			}
		}
		return tx.Goals().Get(ctx, id)
	})
}

// DeleteGoal deletes goal id and its items; an agent cannot delete one a
// person finished or ticked an item of.
func (s *Store) DeleteGoal(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		g, err := lockGoal(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := undoForbidden(ctx, fmt.Sprintf("Goal %d", id), g.DoneBy); err != nil {
			return err
		}
		for _, it := range g.Items {
			if err := undoForbidden(ctx, fmt.Sprintf("Item %d", it.ID), it.DoneBy); err != nil {
				return err
			}
		}
		return tx.Goals().Delete(ctx, id)
	})
}

// AddGoalItems appends items to an open goal's checklist.
func (s *Store) AddGoalItems(ctx context.Context, id int64, titles []string) (Goal, error) {
	items, err := goalItemTitles(titles)
	if err != nil {
		return Goal{}, err
	}
	if len(items) == 0 {
		return Goal{}, Invalid("items: name at least one")
	}
	return write(ctx, s, func(tx store.Tx) (Goal, error) {
		if _, err := openGoal(ctx, tx, id); err != nil {
			return Goal{}, err
		}
		for _, t := range items {
			if err := tx.Goals().InsertItem(ctx, id, t); err != nil {
				return Goal{}, err
			}
		}
		return tx.Goals().Get(ctx, id)
	})
}

// goalItem locks open goal id and finds its item.
func goalItem(ctx context.Context, tx store.Tx, id, item int64) (GoalItem, error) {
	g, err := openGoal(ctx, tx, id)
	if err != nil {
		return GoalItem{}, err
	}
	for _, it := range g.Items {
		if it.ID == item {
			return it, nil
		}
	}
	return GoalItem{}, fmt.Errorf("item %d of goal %d: %w", item, id, ErrNotFound)
}

// UpdateGoalItem renames an item of an open goal, ticks or unticks it. An
// agent may not rename or untick one a person ticked; ticking a done item
// again replays.
func (s *Store) UpdateGoalItem(ctx context.Context, id, item int64, p GoalItemPatch) (Goal, error) {
	if p.Done.Null {
		return Goal{}, Invalid("done must be true or false")
	}
	title := p.Title.V
	if p.Title.Set {
		var err error
		if title, err = goalTitle("title", title); err != nil {
			return Goal{}, err
		}
	}
	return write(ctx, s, func(tx store.Tx) (Goal, error) {
		it, err := goalItem(ctx, tx, id, item)
		if err != nil {
			return Goal{}, err
		}
		untick := p.Done.Set && !p.Done.V && it.DoneAt != nil
		if p.Title.Set || untick {
			if err := undoForbidden(ctx, fmt.Sprintf("Item %d", item), it.DoneBy); err != nil {
				return Goal{}, err
			}
		}
		if p.Title.Set {
			if err := tx.Goals().SetItemTitle(ctx, id, item, title); err != nil {
				return Goal{}, err
			}
		}
		if untick {
			if err := tx.Goals().SetItemDone(ctx, id, item, nil); err != nil {
				return Goal{}, err
			}
		}
		if p.Done.V && it.DoneAt == nil {
			by := actingBy(ctx)
			if err := tx.Goals().SetItemDone(ctx, id, item, &by); err != nil {
				return Goal{}, err
			}
		}
		return tx.Goals().Get(ctx, id)
	})
}

// DeleteGoalItem takes an item off an open goal; an agent cannot delete one
// a person ticked.
func (s *Store) DeleteGoalItem(ctx context.Context, id, item int64) (Goal, error) {
	return write(ctx, s, func(tx store.Tx) (Goal, error) {
		it, err := goalItem(ctx, tx, id, item)
		if err != nil {
			return Goal{}, err
		}
		if err := undoForbidden(ctx, fmt.Sprintf("Item %d", item), it.DoneBy); err != nil {
			return Goal{}, err
		}
		if err := tx.Goals().DeleteItem(ctx, id, item); err != nil {
			return Goal{}, err
		}
		return tx.Goals().Get(ctx, id)
	})
}
