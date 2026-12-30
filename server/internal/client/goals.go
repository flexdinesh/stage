package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/contract"
)

func goalPath(id int64) string { return fmt.Sprintf("/api/goals/%d", id) }

func goalItemPath(id, item int64) string { return fmt.Sprintf("/api/goals/%d/items/%d", id, item) }

// Goals lists goals by status (empty = open), in one project if set.
func (c *Client) Goals(ctx context.Context, status string, project *int64) ([]contract.Goal, error) {
	q := url.Values{}
	if status != "" {
		q.Set("status", status)
	}
	if project != nil {
		q.Set("project", strconv.FormatInt(*project, 10))
	}
	path := "/api/goals"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out struct {
		Goals []contract.Goal `json:"goals"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Goals, err
}

func (c *Client) goal(ctx context.Context, method, path string, body any) (contract.Goal, error) {
	var out contract.Goal
	err := c.do(ctx, method, path, body, &out)
	return out, err
}

// Goal reads a goal by id.
func (c *Client) Goal(ctx context.Context, id int64) (contract.Goal, error) {
	return c.goal(ctx, http.MethodGet, goalPath(id), nil)
}

// CreateGoal creates a goal (title, note, projectId, items, visibility).
func (c *Client) CreateGoal(ctx context.Context, p Patch) (contract.Goal, error) {
	return c.goal(ctx, http.MethodPost, "/api/goals", p)
}

// UpdateGoal applies the set fields (projectId nil: no project; done).
func (c *Client) UpdateGoal(ctx context.Context, id int64, p Patch) (contract.Goal, error) {
	return c.goal(ctx, http.MethodPatch, goalPath(id), p)
}

// DeleteGoal deletes a goal and its items.
func (c *Client) DeleteGoal(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, goalPath(id), nil, nil)
}

// AddGoalItems appends items to a goal's checklist.
func (c *Client) AddGoalItems(ctx context.Context, id int64, items []string) (contract.Goal, error) {
	return c.goal(ctx, http.MethodPost, goalPath(id)+"/items", Patch{"items": items})
}

// UpdateGoalItem applies the set fields (title, done) to an item.
func (c *Client) UpdateGoalItem(ctx context.Context, id, item int64, p Patch) (contract.Goal, error) {
	return c.goal(ctx, http.MethodPatch, goalItemPath(id, item), p)
}

// DeleteGoalItem takes an item off a goal's checklist.
func (c *Client) DeleteGoalItem(ctx context.Context, id, item int64) (contract.Goal, error) {
	return c.goal(ctx, http.MethodDelete, goalItemPath(id, item), nil)
}
