package sqlite

import (
	"context"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type notes struct{ *runner }

func (t *tx) Notes() store.Notes { return notes{t.r} }

func scanNote(row rowScanner) (store.Note, error) {
	var n store.Note
	err := row.Scan(&n.ID, &n.Title, &n.Body, &n.ProjectID, &n.ProjectTitle, &n.TaskID, &n.TaskTitle, &n.Pinned, &n.ArchivedAt,
		&n.Revision, &n.CreatedAt, &n.UpdatedAt, &n.UpdatedBy, &n.CreatedBy, &n.TeamID, &n.Visibility, &n.OwnerID, &n.Attribution, &n.Actor.DisplayName)
	return n, notFound(err)
}

// find reads the notes that fill's conditions match, for viewer.
func (r notes) find(ctx context.Context, viewer *store.WorkViewer, fill func(*where)) ([]store.Note, error) {
	var w where
	task := "t.id = n.task_id"
	if viewer != nil {
		task += " AND " + visibleSQL(&w, viewer, "task_scopes", "task_id", "t.id")
	}
	fill(&w)
	rows, err := r.Query(ctx, `SELECT n.id, n.title, n.body, n.project_id, p.title, t.id, t.title, n.pinned, n.archived_at,
 n.revision, n.created_at, n.updated_at, n.updated_by, n.created_by_user_id, n.team_id, n.visibility, n.owner_user_id, `+attributionColumns("n.attribution")+`
FROM notes n LEFT JOIN projects p ON p.id = n.project_id LEFT JOIN tasks t ON `+task+w.sql()+`
ORDER BY n.pinned DESC, n.updated_at DESC, n.id DESC`, w.args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanNote)
}

func (r notes) List(ctx context.Context, f store.NoteFilter) ([]store.Note, error) {
	return r.find(ctx, f.Viewer, func(w *where) {
		if f.Viewer != nil {
			w.add(visibleSQL(w, f.Viewer, "notes", "id", "n.id"))
		}
		if f.ProjectID != nil {
			w.add("n.project_id = " + w.arg(*f.ProjectID))
		}
		if f.TaskID != nil {
			w.add("t.id = " + w.arg(*f.TaskID))
		}
		if f.Query != "" {
			pattern := w.arg(likePattern(f.Query))
			w.add("(" + likeSQL("n.title", pattern) + " OR " + likeSQL("n.body", pattern) + ")")
		}
		switch f.Status {
		case store.NotesAll:
		case store.NotesArchived:
			w.add("n.archived_at IS NOT NULL")
		default:
			w.add("n.archived_at IS NULL")
		}
	})
}

func (r notes) Get(ctx context.Context, id int64, viewer *store.WorkViewer) (store.Note, error) {
	found, err := r.find(ctx, viewer, func(w *where) { w.add("n.id = " + w.arg(id)) })
	if err != nil {
		return store.Note{}, err
	}
	if len(found) == 0 {
		return store.Note{}, store.ErrNotFound
	}
	return found[0], nil
}

func (r notes) Insert(ctx context.Context, in store.NoteInsert) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `
INSERT INTO notes (team_id, visibility, owner_user_id, project_id, task_id, title, body, pinned, updated_by, created_by_user_id, attribution)
VALUES (COALESCE($1, `+defaultTeamSQL+`), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
		in.TeamID, string(in.Visibility), in.OwnerUserID, in.ProjectID, in.TaskID, in.Title, in.Body, in.Pinned, string(in.By), in.CreatedBy, in.Attribution).Scan(&id)
	return id, err
}

func (r notes) Update(ctx context.Context, id int64, u store.NoteUpdate) error {
	var w where
	w.arg(id)
	var sets []string
	set := func(col string, v any) { sets = append(sets, col+" = "+w.arg(v)) }
	if u.Edits() {
		sets = append(sets, "revision = revision + 1", "updated_at = "+nowSQL)
		set("updated_by", string(u.By))
	}
	if u.Title.Set {
		set("title", u.Title.V)
	}
	if u.Body.Set {
		set("body", u.Body.V)
	}
	if u.ProjectID.Set {
		set("project_id", u.ProjectID.Ptr())
	}
	if u.TaskID.Set {
		set("task_id", u.TaskID.Ptr())
	}
	if u.Pinned.Set {
		set("pinned", u.Pinned.V)
	}
	if u.Archived.Set {
		at := "NULL"
		if u.Archived.V {
			at = "COALESCE(archived_at, " + nowSQL + ")"
		}
		sets = append(sets, "archived_at = "+at)
	}
	if len(sets) == 0 {
		return nil
	}
	return r.one(ctx, `UPDATE notes SET `+strings.Join(sets, ", ")+` WHERE id = $1`, w.args...)
}

func (r notes) Delete(ctx context.Context, id int64) error {
	return r.one(ctx, `DELETE FROM notes WHERE id = $1`, id)
}

// one runs a statement that must change a row.
func (r notes) one(ctx context.Context, q string, args ...any) error {
	res, err := r.Exec(ctx, q, args...)
	if err == nil && res.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return err
}

// Lock is a no-op: BEGIN IMMEDIATE already serializes writes.
func (notes) Lock(context.Context, int64) error { return nil }
