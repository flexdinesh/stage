package store

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	Goal       = contract.Goal
	GoalItem   = contract.GoalItem
	GoalStatus = contract.GoalStatus
)

const (
	GoalsOpen = contract.GoalsOpen
	GoalsDone = contract.GoalsDone
	GoalsAll  = contract.GoalsAll
)

// GoalFilter selects goals; Viewer nil is unrestricted.
type GoalFilter struct {
	Status    GoalStatus // "" = open
	ProjectID *int64
	Viewer    *WorkViewer
}

// GoalInsert is a new goal's row; TeamID nil is the default team.
type GoalInsert struct {
	TeamID      *int64
	Visibility  Visibility
	OwnerUserID *int64
	ProjectID   *int64
	Title       string
	Note        string
	CreatedBy   int64
	Attribution Attribution
}

// GoalUpdate sets a goal's Set fields.
type GoalUpdate struct {
	Title     Optional[string]
	Note      Optional[string]
	ProjectID Optional[int64]
}

// Goals is the goals repository (goals, goal_items; ADR 0037). It holds no
// rules; a write to an item also sets its goal's updated_at.
type Goals interface {
	// Lock serializes read-check-write use cases on one goal (a no-op on
	// SQLite); a missing goal is skipped.
	Lock(ctx context.Context, id int64) error
	// List orders open goals newest first, then done goals latest first.
	List(ctx context.Context, f GoalFilter) ([]Goal, error)
	Get(ctx context.Context, id int64) (Goal, error)
	Insert(ctx context.Context, in GoalInsert) (int64, error)
	Update(ctx context.Context, id int64, u GoalUpdate) error
	// SetDone ticks a goal by by; nil unticks it.
	SetDone(ctx context.Context, id int64, by *By) error
	Delete(ctx context.Context, id int64) error

	InsertItem(ctx context.Context, goal int64, title string) error
	SetItemTitle(ctx context.Context, goal, item int64, title string) error
	// SetItemDone ticks an item by by; nil unticks it.
	SetItemDone(ctx context.Context, goal, item int64, by *By) error
	DeleteItem(ctx context.Context, goal, item int64) error
}
