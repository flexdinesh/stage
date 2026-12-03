package client

import (
	"context"
	"net/http"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Agent-run tasks and trees (ADR 0016). Every write names the caller
// session, which Stage records on the claim.

// TaskClaim is POST /api/tasks/:id/claim.
type TaskClaim struct {
	Task    Task   `json:"task"`
	Brief   string `json:"brief"`
	Created bool   `json:"created"`
}

// TaskReport is POST /api/tasks/:id/report.
type TaskReport struct {
	Task         Task   `json:"task"`
	AcceptanceID *int64 `json:"acceptanceId"`
	Replayed     bool   `json:"replayed"`
}

// TreeBrief is a tree with the agent brief (claim, or GET ?brief=1).
type TreeBrief struct {
	TreeDetail
	Brief string `json:"brief,omitempty"`
}

// ClaimTask claims a task for the caller and returns its brief.
func (c *Client) ClaimTask(ctx context.Context, id int64, caller *db.SessionRef) (TaskClaim, error) {
	var out TaskClaim
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "claim"), struct{}{}, caller, &out)
	return out, err
}

// ReportTask reports a claimed (or running) task done or failed.
func (c *Client) ReportTask(ctx context.Context, id int64, in db.ReportInput, caller *db.SessionRef) (TaskReport, error) {
	var out TaskReport
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "report"), in, caller, &out)
	return out, err
}

// ReleaseTask ends a task's claim (back to backlog).
func (c *Client) ReleaseTask(ctx context.Context, id int64, caller *db.SessionRef) (Task, error) {
	var out Task
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "release"), struct{}{}, caller, &out)
	return out, err
}

// ClaimTree claims a tree (Stage launches none of its members on its own).
func (c *Client) ClaimTree(ctx context.Context, id int64, caller *db.SessionRef) (TreeBrief, error) {
	var out TreeBrief
	err := c.doCaller(ctx, http.MethodPost, treePath(id, "claim"), struct{}{}, caller, &out)
	return out, err
}

// ReleaseTree ends a tree's claim (automatic starts resume).
func (c *Client) ReleaseTree(ctx context.Context, id int64, caller *db.SessionRef) (TreeDetail, error) {
	var out TreeDetail
	err := c.doCaller(ctx, http.MethodPost, treePath(id, "release"), struct{}{}, caller, &out)
	return out, err
}

// TreeWithBrief reads a tree with its agent brief.
func (c *Client) TreeWithBrief(ctx context.Context, id int64) (TreeBrief, error) {
	var out TreeBrief
	err := c.do(ctx, http.MethodGet, treePath(id, "")+"?brief=1", nil, &out)
	return out, err
}
