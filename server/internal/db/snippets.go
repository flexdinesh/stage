package db

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type (
	Snippet      = store.Snippet
	SnippetPatch = store.SnippetPatch
)

// snippetWriteErr maps constraint violations to API errors.
func (s *Store) snippetWriteErr(sn Snippet, err error, name string) (Snippet, error) {
	switch {
	case s.e.Errors().IsUniqueViolation(err):
		return Snippet{}, Conflict("snippet %q already exists", name)
	case s.e.Errors().IsForeignKeyViolation(err):
		return Snippet{}, Invalid("unknown projectId")
	}
	return sn, err
}

// Team snippets (#895): on a Teams request snippets are the viewer's team's
// (team_snippets), global and project snippets alike; another team's ID
// reads as absent. A default-team legacy mirror's edits also apply to its
// global snippet. Without a viewer the global snippets table serves, as
// before.

// snippetTeam is ctx's viewer's team, rechecked in tx (ok false: legacy).
func snippetTeam(ctx context.Context, tx store.Tx) (int64, bool, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok {
		return 0, false, nil
	}
	if _, err := currentScope(ctx, tx, v); err != nil {
		return 0, true, err
	}
	return v.TeamID, true, nil
}

// ListSnippets orders global snippets first, then by project title, then name.
func (s *Store) ListSnippets(ctx context.Context) ([]Snippet, error) {
	return read(ctx, s, func(tx store.Tx) ([]Snippet, error) {
		team, ok, err := snippetTeam(ctx, tx)
		if err != nil || !ok {
			if err != nil {
				return nil, err
			}
			return tx.Snippets().List(ctx)
		}
		return tx.Snippets().TeamList(ctx, team)
	})
}

func (s *Store) GetSnippet(ctx context.Context, id int64) (Snippet, error) {
	return read(ctx, s, func(tx store.Tx) (Snippet, error) {
		team, ok, err := snippetTeam(ctx, tx)
		if err != nil || !ok {
			if err != nil {
				return Snippet{}, err
			}
			return tx.Snippets().Get(ctx, id)
		}
		return tx.Snippets().TeamGet(ctx, team, id)
	})
}

func (s *Store) CreateSnippet(ctx context.Context, p SnippetPatch) (Snippet, error) {
	sn, err := write(ctx, s, func(tx store.Tx) (Snippet, error) {
		team, ok, err := snippetTeam(ctx, tx)
		if err != nil || !ok {
			if err != nil {
				return Snippet{}, err
			}
			return tx.Snippets().Create(ctx, p)
		}
		return tx.Snippets().TeamCreate(ctx, team, p)
	})
	return s.snippetWriteErr(sn, err, p.Name.V)
}

func (s *Store) UpdateSnippet(ctx context.Context, id int64, p SnippetPatch) (Snippet, error) {
	sn, err := write(ctx, s, func(tx store.Tx) (Snippet, error) {
		team, ok, err := snippetTeam(ctx, tx)
		if err != nil || !ok {
			if err != nil {
				return Snippet{}, err
			}
			return tx.Snippets().Update(ctx, id, p)
		}
		return tx.Snippets().TeamUpdate(ctx, team, id, p)
	})
	return s.snippetWriteErr(sn, err, p.Name.V)
}

func (s *Store) DeleteSnippet(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		team, ok, err := snippetTeam(ctx, tx)
		if err != nil || !ok {
			if err != nil {
				return err
			}
			return tx.Snippets().Delete(ctx, id)
		}
		return tx.Snippets().TeamDelete(ctx, team, id)
	})
}
