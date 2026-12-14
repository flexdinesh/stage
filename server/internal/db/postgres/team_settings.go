//go:build postgres

package postgres

import (
	"context"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Team settings (#895): team snippets and a team's default connection.

const teamSnippetReturning = `id, name, body, project_id, created_at, updated_at`

func (r snippets) TeamList(ctx context.Context, team int64) ([]store.Snippet, error) {
	rows, err := r.Query(ctx, `
SELECT `+snippetCols+` FROM team_snippets s LEFT JOIN projects p ON p.id = s.project_id
WHERE s.team_id = $1
ORDER BY s.project_id IS NOT NULL, lower(p.title), s.project_id, lower(s.name), s.id`, team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Snippet{}
	for rows.Next() {
		sn, err := scanSnippet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sn)
	}
	return out, rows.Err()
}

func (r snippets) TeamGet(ctx context.Context, team, id int64) (store.Snippet, error) {
	return scanSnippet(r.QueryRow(ctx, `SELECT `+snippetCols+` FROM team_snippets s WHERE s.team_id = $1 AND s.id = $2`, team, id))
}

func (r snippets) TeamCreate(ctx context.Context, team int64, p store.SnippetPatch) (store.Snippet, error) {
	return scanSnippet(r.QueryRow(ctx, `
INSERT INTO team_snippets (team_id, name, body, project_id, origin, created_at, updated_at)
VALUES ($1, $2, $3, $4, 'team', `+nowSQL+`, `+nowSQL+`) RETURNING `+teamSnippetReturning,
		team, p.Name.V, p.Body.V, p.ProjectID.Ptr()))
}

// legacyOf is a team snippet's mirrored global snippet (nil: the team's own).
func (r snippets) legacyOf(ctx context.Context, team, id int64) (*int64, error) {
	var legacy *int64
	err := r.QueryRow(ctx, `SELECT legacy_snippet_id FROM team_snippets WHERE team_id = $1 AND id = $2`, team, id).Scan(&legacy)
	return legacy, notFound(err)
}

func (r snippets) TeamUpdate(ctx context.Context, team, id int64, p store.SnippetPatch) (store.Snippet, error) {
	legacy, err := r.legacyOf(ctx, team, id)
	if err != nil {
		return store.Snippet{}, err
	}
	var w where
	w.arg(team)
	w.arg(id)
	var sets []string
	set := func(col string, v any) { sets = append(sets, col+" = "+w.arg(v)) }
	if p.Name.Set {
		set("name", p.Name.V)
	}
	if p.Body.Set {
		set("body", p.Body.V)
	}
	if p.ProjectID.Set {
		set("project_id", p.ProjectID.Ptr())
	}
	if len(sets) == 0 {
		return r.TeamGet(ctx, team, id)
	}
	sets = append(sets, "updated_at = "+nowSQL)
	sn, err := scanSnippet(r.QueryRow(ctx,
		`UPDATE team_snippets SET `+strings.Join(sets, ", ")+` WHERE team_id = $1 AND id = $2 RETURNING `+teamSnippetReturning, w.args...))
	if err != nil || legacy == nil {
		return sn, err
	}
	// The mirror's global snippet follows, so reconciliation keeps the edit.
	if _, err := r.Exec(ctx, `UPDATE snippets SET name = $2, body = $3, project_id = $4, updated_at = `+nowSQL+` WHERE id = $1`,
		*legacy, sn.Name, sn.Body, sn.ProjectID); err != nil {
		return store.Snippet{}, err
	}
	return sn, nil
}

func (r snippets) TeamDelete(ctx context.Context, team, id int64) error {
	legacy, err := r.legacyOf(ctx, team, id)
	if err != nil {
		return err
	}
	if _, err := r.Exec(ctx, `DELETE FROM team_snippets WHERE team_id = $1 AND id = $2`, team, id); err != nil {
		return err
	}
	if legacy != nil {
		// Reconciliation would otherwise mirror the global snippet again.
		_, err = r.Exec(ctx, `DELETE FROM snippets WHERE id = $1`, *legacy)
	}
	return err
}

func (r preferences) SetTeamDefaultConnection(ctx context.Context, team int64, id *int64) error {
	if id == nil {
		_, err := r.Exec(ctx, `DELETE FROM team_default_connections WHERE team_id = $1`, team)
		return err
	}
	_, err := r.Exec(ctx, `INSERT INTO team_default_connections (team_id, connection_id, origin) VALUES ($1, $2, 'team')
ON CONFLICT (team_id) DO UPDATE SET connection_id = excluded.connection_id, origin = 'team'`, team, *id)
	return err
}
