package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Reopening work and driving another task's session (docs/api.md
// "Acceptance" and "Session interaction"). caller names the calling
// agent's session (the Stage-Caller-Session header): the server refuses a
// session action on the caller's own task or session.

// ReopenTask clears a task's acceptance, at in.Revision when set (409 when
// it changed), else at the current revision.
func (c *Client) ReopenTask(ctx context.Context, id int64, in db.AcceptanceRequest, caller *db.SessionRef) (db.AcceptanceResult, error) {
	var out db.AcceptanceResult
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "reopen"), in, caller, &out)
	return out, err
}

// OpeningItem is an adopted task's opening prompt.
type OpeningItem struct {
	execution.Reply
	Kind      string `json:"kind"`
	Inherited bool   `json:"inherited"`
}

// OpeningPrompt is GET /api/tasks/:id/opening-prompt (Item nil: none).
type OpeningPrompt struct {
	Item *OpeningItem `json:"item"`
}

// OpeningPrompt reads an adopted task's opening prompt (full: untruncated).
func (c *Client) OpeningPrompt(ctx context.Context, id int64, full bool) (OpeningPrompt, error) {
	q := url.Values{}
	if full {
		q.Set("full", "true")
	}
	var out OpeningPrompt
	err := c.do(ctx, http.MethodGet, withQuery(taskPath(id, "opening-prompt"), q), nil, &out)
	return out, err
}

// Requests lists what a task's session waits on.
func (c *Client) Requests(ctx context.Context, id int64) ([]execution.Request, error) {
	var out struct {
		Requests []execution.Request `json:"requests"`
	}
	err := c.do(ctx, http.MethodGet, taskPath(id, "requests"), nil, &out)
	return out.Requests, err
}

// SessionActivity is the recent activity in a task's session.
type SessionActivity struct {
	Activity execution.Activity `json:"activity"`
}

func (c *Client) Activity(ctx context.Context, id int64, attempt *int, q execution.ActivityQuery) (SessionActivity, error) {
	params := url.Values{}
	if attempt != nil {
		params.Set("attempt", strconv.Itoa(*attempt))
	}
	if q.Limit != 0 {
		params.Set("limit", strconv.Itoa(q.Limit))
	}
	var out SessionActivity
	err := c.do(ctx, http.MethodGet, withQuery(taskPath(id, "activity"), params), nil, &out)
	return out, err
}

// SessionQueue is the live native queue of a task's current session.
type SessionQueue struct {
	Messages []execution.QueuedMessage `json:"messages"`
}

func (c *Client) QueuedMessages(ctx context.Context, id int64) (SessionQueue, error) {
	var out SessionQueue
	err := c.do(ctx, http.MethodGet, taskPath(id, "queue"), nil, &out)
	return out, err
}

// doCaller is do naming the caller session (nil: none).
func (c *Client) doCaller(ctx context.Context, method, path string, body any, caller *db.SessionRef, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if caller != nil {
		req.Header.Set("Stage-Caller-Session", fmt.Sprintf("%d:%s", caller.ConnectionID, caller.ExternalSessionID))
	}
	_, err = c.send(req, out)
	return err
}
