package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/contract"
)

func notePath(id int64) string { return fmt.Sprintf("/api/notes/%d", id) }

// NoteQuery filters Notes; zero fields do not filter (Status: open ones).
type NoteQuery struct {
	Status   string
	Project  *int64
	Task     *int64
	Query    string
	Unticked bool
}

// Notes lists notes without their text.
func (c *Client) Notes(ctx context.Context, f NoteQuery) ([]contract.NoteSummary, error) {
	q := url.Values{}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if f.Project != nil {
		q.Set("project", strconv.FormatInt(*f.Project, 10))
	}
	if f.Task != nil {
		q.Set("task", strconv.FormatInt(*f.Task, 10))
	}
	if f.Query != "" {
		q.Set("q", f.Query)
	}
	if f.Unticked {
		q.Set("unticked", "true")
	}
	path := "/api/notes"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out struct {
		Notes []contract.NoteSummary `json:"notes"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Notes, err
}

func (c *Client) note(ctx context.Context, method, path string, body any) (contract.Note, error) {
	var out contract.Note
	err := c.do(ctx, method, path, body, &out)
	return out, err
}

// Note reads a note by id.
func (c *Client) Note(ctx context.Context, id int64) (contract.Note, error) {
	return c.note(ctx, http.MethodGet, notePath(id), nil)
}

// CreateNote creates a note (title, body, projectId, taskId, pinned, visibility).
func (c *Client) CreateNote(ctx context.Context, p Patch) (contract.Note, error) {
	return c.note(ctx, http.MethodPost, "/api/notes", p)
}

// UpdateNote applies the set fields (docs/reference/note.md).
func (c *Client) UpdateNote(ctx context.Context, id int64, p Patch) (contract.Note, error) {
	return c.note(ctx, http.MethodPatch, notePath(id), p)
}

// TickNote ticks (done) or unticks checklist items by number.
func (c *Client) TickNote(ctx context.Context, id int64, p Patch) (contract.Note, error) {
	return c.note(ctx, http.MethodPost, notePath(id)+"/tick", p)
}

// DeleteNote deletes a note for good.
func (c *Client) DeleteNote(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, notePath(id), nil, nil)
}
