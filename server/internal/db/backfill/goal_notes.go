package backfill

import (
	"context"
	"strings"
)

// GoalNotes is migration 0104: every goal becomes a note with its id (ADR
// 0043).
var GoalNotes = Step{Version: 104, Name: "goals_to_notes"}

// Goal is a goal's text as the mapping reads it.
type Goal struct {
	ID    int64
	Note  string
	Items []GoalItem
}

// GoalItem is a line of a goal's checklist, in order.
type GoalItem struct {
	Title string
	Done  bool
}

// GoalNotesPort is the query port of the goal mapping.
type GoalNotesPort interface {
	Goals(ctx context.Context) ([]Goal, error)
	// CopyGoal inserts goal id as the note with that id and text body: a done
	// goal is archived since it was done, last changed by who ticked it.
	CopyGoal(ctx context.Context, id int64, body string) error
	// KeepIDs makes new notes start after the last goal ever added, so an old
	// link never opens another note.
	KeepIDs(ctx context.Context) error
}

// CopyGoals turns goals into notes: the note text, then the checklist.
func CopyGoals(ctx context.Context, p GoalNotesPort) error {
	goals, err := p.Goals(ctx)
	if err != nil {
		return err
	}
	for _, g := range goals {
		if err := p.CopyGoal(ctx, g.ID, goalBody(g)); err != nil {
			return err
		}
	}
	return p.KeepIDs(ctx)
}

func goalBody(g Goal) string {
	var parts []string
	if note := strings.TrimSpace(g.Note); note != "" {
		parts = append(parts, note)
	}
	var list []string
	for _, it := range g.Items {
		box := "- [ ] "
		if it.Done {
			box = "- [x] "
		}
		list = append(list, box+strings.Join(strings.Fields(it.Title), " "))
	}
	if len(list) > 0 {
		parts = append(parts, strings.Join(list, "\n"))
	}
	return strings.Join(parts, "\n\n")
}
