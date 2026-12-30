package sqlite

import (
	"context"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type goals struct{ *runner }

func (t *tx) Goals() store.Goals { return goals{t.r} }

var goalSelect = `SELECT g.id, g.title, g.note, g.project_id, p.title, g.done_at, g.done_by, g.created_at, g.updated_at,
 g.created_by_user_id, g.team_id, g.visibility, g.owner_user_id, ` + attributionColumns("g.attribution") + `
FROM goals g LEFT JOIN projects p ON p.id = g.project_id`

func scanGoal(row rowScanner) (store.Goal, error) {
	g := store.Goal{Items: []store.GoalItem{}}
	err := row.Scan(&g.ID, &g.Title, &g.Note, &g.ProjectID, &g.ProjectTitle, &g.DoneAt, &g.DoneBy, &g.CreatedAt, &g.UpdatedAt,
		&g.CreatedBy, &g.TeamID, &g.Visibility, &g.OwnerID, &g.Attribution, &g.Actor.DisplayName)
	return g, notFound(err)
}

// goalItemRow is an item with its goal.
type goalItemRow struct {
	goal int64
	item store.GoalItem
}

// find reads the goals w matches, with their items.
func (r goals) find(ctx context.Context, w where) ([]store.Goal, error) {
	rows, err := r.Query(ctx, goalSelect+w.sql()+` ORDER BY g.done_at IS NOT NULL, g.done_at DESC, g.id DESC`, w.args...)
	if err != nil {
		return nil, err
	}
	out, err := collectRows(rows, scanGoal)
	if err != nil {
		return nil, err
	}
	at := make(map[int64]int, len(out))
	for i, g := range out {
		at[g.ID] = i
	}
	rows, err = r.Query(ctx, `SELECT i.goal_id, i.id, i.title, i.done_at, i.done_by FROM goal_items i JOIN goals g ON g.id = i.goal_id`+w.sql()+` ORDER BY i.id`, w.args...)
	if err != nil {
		return nil, err
	}
	items, err := collectRows(rows, func(row rowScanner) (goalItemRow, error) {
		var v goalItemRow
		return v, row.Scan(&v.goal, &v.item.ID, &v.item.Title, &v.item.DoneAt, &v.item.DoneBy)
	})
	if err != nil {
		return nil, err
	}
	for _, v := range items {
		// A goal added between the two reads is not in out.
		if i, ok := at[v.goal]; ok {
			out[i].Items = append(out[i].Items, v.item)
		}
	}
	return out, nil
}

func (r goals) List(ctx context.Context, f store.GoalFilter) ([]store.Goal, error) {
	var w where
	if f.Viewer != nil {
		w.add(visibleSQL(&w, f.Viewer, "goals", "id", "g.id"))
	}
	if f.ProjectID != nil {
		w.add("g.project_id = " + w.arg(*f.ProjectID))
	}
	switch f.Status {
	case store.GoalsAll:
	case store.GoalsDone:
		w.add("g.done_at IS NOT NULL")
	default:
		w.add("g.done_at IS NULL")
	}
	return r.find(ctx, w)
}

func (r goals) Get(ctx context.Context, id int64) (store.Goal, error) {
	var w where
	w.add("g.id = " + w.arg(id))
	found, err := r.find(ctx, w)
	if err != nil {
		return store.Goal{}, err
	}
	if len(found) == 0 {
		return store.Goal{}, store.ErrNotFound
	}
	return found[0], nil
}

func (r goals) Insert(ctx context.Context, in store.GoalInsert) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `
INSERT INTO goals (team_id, visibility, owner_user_id, project_id, title, note, created_by_user_id, attribution)
VALUES (COALESCE($1, `+defaultTeamSQL+`), $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		in.TeamID, string(in.Visibility), in.OwnerUserID, in.ProjectID, in.Title, in.Note, in.CreatedBy, in.Attribution).Scan(&id)
	return id, err
}

func (r goals) Update(ctx context.Context, id int64, u store.GoalUpdate) error {
	var w where
	w.arg(id)
	sets := []string{"updated_at = " + nowSQL}
	set := func(col string, v any) { sets = append(sets, col+" = "+w.arg(v)) }
	if u.Title.Set {
		set("title", u.Title.V)
	}
	if u.Note.Set {
		set("note", u.Note.V)
	}
	if u.ProjectID.Set {
		set("project_id", u.ProjectID.Ptr())
	}
	return r.one(ctx, `UPDATE goals SET `+strings.Join(sets, ", ")+` WHERE id = $1`, w.args...)
}

func (r goals) SetDone(ctx context.Context, id int64, by *store.By) error {
	return r.one(ctx, `UPDATE goals SET done_by = $2, done_at = CASE WHEN $2 IS NULL THEN NULL ELSE `+nowSQL+` END,
 updated_at = `+nowSQL+` WHERE id = $1`, id, byText(by))
}

func (r goals) Delete(ctx context.Context, id int64) error {
	return r.one(ctx, `DELETE FROM goals WHERE id = $1`, id)
}

func (r goals) InsertItem(ctx context.Context, goal int64, title string) error {
	if _, err := r.Exec(ctx, `INSERT INTO goal_items (goal_id, title) VALUES ($1, $2)`, goal, title); err != nil {
		return err
	}
	return r.touch(ctx, goal)
}

func (r goals) SetItemTitle(ctx context.Context, goal, item int64, title string) error {
	if err := r.one(ctx, `UPDATE goal_items SET title = $3 WHERE goal_id = $1 AND id = $2`, goal, item, title); err != nil {
		return err
	}
	return r.touch(ctx, goal)
}

func (r goals) SetItemDone(ctx context.Context, goal, item int64, by *store.By) error {
	if err := r.one(ctx, `UPDATE goal_items SET done_by = $3, done_at = CASE WHEN $3 IS NULL THEN NULL ELSE `+nowSQL+` END
 WHERE goal_id = $1 AND id = $2`, goal, item, byText(by)); err != nil {
		return err
	}
	return r.touch(ctx, goal)
}

func (r goals) DeleteItem(ctx context.Context, goal, item int64) error {
	if err := r.one(ctx, `DELETE FROM goal_items WHERE goal_id = $1 AND id = $2`, goal, item); err != nil {
		return err
	}
	return r.touch(ctx, goal)
}

func (r goals) touch(ctx context.Context, id int64) error {
	return r.one(ctx, `UPDATE goals SET updated_at = `+nowSQL+` WHERE id = $1`, id)
}

// one runs a statement that must change a row.
func (r goals) one(ctx context.Context, q string, args ...any) error {
	res, err := r.Exec(ctx, q, args...)
	if err == nil && res.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return err
}

// byText is by as its column value.
func byText(by *store.By) *string {
	if by == nil {
		return nil
	}
	v := string(*by)
	return &v
}

// Lock is a no-op: BEGIN IMMEDIATE already serializes writes.
func (goals) Lock(context.Context, int64) error { return nil }
