package store

import (
	"context"
	"time"
)

// Snippet is reusable prompt text; ProjectID nil = global.
type Snippet struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Body      string    `json:"body"`
	ProjectID *int64    `json:"projectId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SnippetPatch is the POST/PATCH body for snippets.
type SnippetPatch struct {
	Name      Optional[string] `json:"name"`
	Body      Optional[string] `json:"body"`
	ProjectID Optional[int64]  `json:"projectId"`
}

// Snippets is the snippets repository. Writes return the engine's
// constraint errors unchanged (ErrorClassifier decides).
type Snippets interface {
	// List orders global snippets first, then by project title, then name.
	List(ctx context.Context) ([]Snippet, error)
	Get(ctx context.Context, id int64) (Snippet, error)
	Create(ctx context.Context, p SnippetPatch) (Snippet, error)
	// Update applies the set fields (none: Get).
	Update(ctx context.Context, id int64, p SnippetPatch) (Snippet, error)
	Delete(ctx context.Context, id int64) error
	// EnsureByName returns the snippet named name, creating a global one
	// with body when none exists (names are unique across scopes).
	EnsureByName(ctx context.Context, name, body string) (Snippet, error)

	// Team snippets (team_snippets, #895): names are unique per team. A
	// legacy mirror's writes also apply to its global snippet, so a later
	// reconciliation never reverts them; new rows are the team's own.

	// TeamList orders the team's global snippets first, then by project
	// title, then name.
	TeamList(ctx context.Context, team int64) ([]Snippet, error)
	TeamGet(ctx context.Context, team, id int64) (Snippet, error)
	TeamCreate(ctx context.Context, team int64, p SnippetPatch) (Snippet, error)
	TeamUpdate(ctx context.Context, team, id int64, p SnippetPatch) (Snippet, error)
	TeamDelete(ctx context.Context, team, id int64) error
}
