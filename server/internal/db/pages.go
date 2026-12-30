package db

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// ListSort orders a paged task or tree list, newest first.
type ListSort = store.ListSort

const (
	SortCreated   = store.SortCreated
	SortCompleted = store.SortCompleted
)

// MaxPageLimit caps a page of tasks or trees.
const MaxPageLimit = 200

// TaskPage is one page of tasks (docs/api.md "GET /api/tasks").
type TaskPage struct {
	Tasks []Task
	// NextCursor reads the next page; nil on the last.
	NextCursor *string
	// Total counts every row the filter matches.
	Total int
}

// TreePage is one page of trees (docs/api.md "Trees").
type TreePage struct {
	Trees      []TreeSummary
	NextCursor *string
	Total      int
}

// listCursor is an opaque keyset cursor: the last row's id, bound to the
// filter and sort it was issued for.
type listCursor struct {
	After int64  `json:"after"`
	Scope string `json:"scope"`
}

func listScope(kind string, filter any) string {
	data, _ := json.Marshal(struct {
		Kind   string
		Filter any
	}{kind, filter})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func decodeListCursor(cursor, scope string) (*int64, error) {
	if cursor == "" {
		return nil, nil
	}
	var c listCursor
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || json.Unmarshal(data, &c) != nil || c.After <= 0 || c.Scope != scope {
		return nil, Invalid("invalid cursor")
	}
	return &c.After, nil
}

func encodeListCursor(after int64, scope string) *string {
	data, _ := json.Marshal(listCursor{After: after, Scope: scope})
	s := base64.RawURLEncoding.EncodeToString(data)
	return &s
}

func validPage(sort ListSort, limit int) error {
	if limit < 1 || limit > MaxPageLimit {
		return Invalid("limit must be between 1 and %d", MaxPageLimit)
	}
	if sort != "" && sort != SortCreated && sort != SortCompleted {
		return Invalid("invalid sort %q (want created|completed)", sort)
	}
	return nil
}

// ListTaskPage reads up to limit tasks matching f after cursor ("" = the
// first page) in f.Sort order, with the filter's total. f.After and f.Limit
// are set from cursor and limit.
func (s *Store) ListTaskPage(ctx context.Context, f TaskFilter, cursor string, limit int) (TaskPage, error) {
	page := TaskPage{Tasks: []Task{}}
	if err := validPage(f.Sort, limit); err != nil {
		return page, err
	}
	if f.Sort == SortCompleted && f.FinishedView() != "true" && (f.Completed == nil || !*f.Completed) {
		return page, Invalid("sort completed needs finished=true")
	}
	f.After, f.Limit, f.Viewer = nil, 0, viewerFilter(ctx)
	scope := listScope("tasks", f)
	after, err := decodeListCursor(cursor, scope)
	if err != nil {
		return page, err
	}
	f.After, f.Limit = after, limit+1
	err = s.e.Read(ctx, func(tx store.Tx) error {
		page = TaskPage{Tasks: []Task{}}
		rows, err := tx.Tasks().List(ctx, f)
		if err != nil {
			return err
		}
		if page.Total, err = tx.Tasks().Count(ctx, f); err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			page.NextCursor = encodeListCursor(rows[len(rows)-1].ID, scope)
		}
		page.Tasks = rows
		return markTasks(ctx, tx, rows)
	})
	return page, err
}

// ListTreePage reads up to limit trees matching f after cursor ("" = the
// first page) in f.Sort order, with their roll-up and the filter's total.
func (s *Store) ListTreePage(ctx context.Context, f TreeFilter, cursor string, limit int) (TreePage, error) {
	page := TreePage{Trees: []TreeSummary{}}
	if err := validPage(f.Sort, limit); err != nil {
		return page, err
	}
	f.After, f.Limit, f.Viewer = nil, 0, viewerFilter(ctx)
	scope := listScope("trees", f)
	after, err := decodeListCursor(cursor, scope)
	if err != nil {
		return page, err
	}
	f.After, f.Limit = after, limit+1
	err = s.e.Read(ctx, func(tx store.Tx) error {
		page = TreePage{Trees: []TreeSummary{}}
		trees, err := listTreeSummaries(ctx, tx, f)
		if err != nil {
			return err
		}
		if page.Total, err = tx.Trees().Count(ctx, f); err != nil {
			return err
		}
		if len(trees) > limit {
			trees = trees[:limit]
			page.NextCursor = encodeListCursor(trees[len(trees)-1].ID, scope)
		}
		page.Trees = trees
		return nil
	})
	return page, err
}
