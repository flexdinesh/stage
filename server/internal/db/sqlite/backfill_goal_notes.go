package sqlite

import (
	"context"
	"database/sql"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

func runGoalNotes(ctx context.Context, tx *sql.Tx) error {
	return backfill.CopyGoals(ctx, goalNotesPort{tx})
}

type goalNotesPort struct{ tx *sql.Tx }

func (p goalNotesPort) Goals(ctx context.Context) ([]backfill.Goal, error) {
	rows, err := p.tx.QueryContext(ctx, `SELECT g.id, g.note, i.title, i.done_at IS NOT NULL
 FROM goals g LEFT JOIN goal_items i ON i.goal_id = g.id ORDER BY g.id, i.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []backfill.Goal
	for rows.Next() {
		var g backfill.Goal
		var title sql.NullString
		var done bool
		if err := rows.Scan(&g.ID, &g.Note, &title, &done); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != g.ID {
			out = append(out, g)
		}
		if title.Valid {
			last := &out[len(out)-1]
			last.Items = append(last.Items, backfill.GoalItem{Title: title.String, Done: done})
		}
	}
	return out, rows.Err()
}

func (p goalNotesPort) CopyGoal(ctx context.Context, id int64, body string) error {
	_, err := p.tx.ExecContext(ctx, `INSERT INTO notes (id, team_id, visibility, owner_user_id, project_id, title, body, archived_at, updated_by,
  created_by_user_id, attribution, created_at, updated_at)
 SELECT id, team_id, visibility, owner_user_id, project_id, title, $2, done_at, COALESCE(done_by, 'user'),
  created_by_user_id, attribution, created_at, updated_at FROM goals WHERE id = $1`, id, body)
	return err
}

func (p goalNotesPort) KeepIDs(ctx context.Context) error {
	for _, q := range []string{
		`DELETE FROM sqlite_sequence WHERE name = 'notes'`,
		`INSERT INTO sqlite_sequence (name, seq) SELECT 'notes', seq FROM sqlite_sequence WHERE name = 'goals'`,
	} {
		if _, err := p.tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
