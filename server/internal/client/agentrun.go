package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// Agent-run tasks (ADR 0016). Every write names the caller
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
	// Question: what a needs_input report asked (nil otherwise).
	Question *contract.AgentQuestion `json:"question"`
	// ReviewRequired: the done report left the task complete for a person to
	// review (ADR 0026); Message says so.
	ReviewRequired bool `json:"reviewRequired"`
	// Superseded: the caller's session belongs to an earlier or discarded
	// attempt; the report only left a note (ADR 0029). Message says so.
	Superseded bool `json:"superseded"`
	// Replaced: the task was completed already; this done report replaced
	// its accepted result (ADR 0030).
	Replaced bool   `json:"replaced,omitempty"`
	Message  string `json:"message,omitempty"`
}

// UserNotified is POST /api/tasks/:id/notify.
type UserNotified struct {
	// Notified: false when the user turned agent messages off; Message says so.
	Notified bool   `json:"notified"`
	Message  string `json:"message,omitempty"`
}

// TreeBrief is a tree with the agent brief (GET ?brief=1).
type TreeBrief struct {
	TreeDetail
	Brief string `json:"brief,omitempty"`
}

// ClaimInput is POST /api/tasks/:id/claim's body. Exclusive holds the task
// for the caller's session (ADR 0025); Reporter says who the caller is.
type ClaimInput struct {
	Exclusive bool               `json:"exclusive"`
	Reporter  *contract.Reporter `json:"reporter,omitempty"`
}

// ClaimTask claims a task for the caller and returns its brief.
func (c *Client) ClaimTask(ctx context.Context, id int64, in ClaimInput, caller *contract.SessionRef) (TaskClaim, error) {
	var out TaskClaim
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "claim"), in, caller, &out)
	return out, err
}

// AttachSession lists the caller (session, reporter or both) on a task's
// open claim.
func (c *Client) AttachSession(ctx context.Context, id int64, reporter *contract.Reporter, caller *contract.SessionRef) (Task, error) {
	var out Task
	body := map[string]any{}
	if reporter != nil {
		body["reporter"] = reporter
	}
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "claim/sessions"), body, caller, &out)
	return out, err
}

// NotifyUser tells the user text about a task from the session working on it.
func (c *Client) NotifyUser(ctx context.Context, id int64, text, requestID string, caller *contract.SessionRef) (UserNotified, error) {
	var out UserNotified
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "notify"), map[string]string{"text": text, "requestId": requestID}, caller, &out)
	return out, err
}

// ReadyQuery scopes ready work (ADR 0025). Project is a project id, "all"
// or "" (the caller session's project).
type ReadyQuery struct {
	Project string
	TreeID  *int64
	Limit   int
	Briefs  bool
}

// ReadyScope is the scope the server used.
type ReadyScope struct {
	ProjectID *int64 `json:"projectId"`
	TreeID    *int64 `json:"treeId"`
	Source    string `json:"source"`
}

// ReadyTask is a ready task, with its brief when asked.
type ReadyTask struct {
	Task
	ReadySince time.Time `json:"readySince"`
	Brief      string    `json:"brief,omitempty"`
}

// ReadyTasks is GET /api/tasks/ready.
type ReadyTasks struct {
	Scope ReadyScope  `json:"scope"`
	Tasks []ReadyTask `json:"tasks"`
}

// ReadyTasks lists the work the caller may take, oldest ready first.
func (c *Client) ReadyTasks(ctx context.Context, f ReadyQuery, caller *contract.SessionRef) (ReadyTasks, error) {
	q := url.Values{}
	if f.Project != "" {
		q.Set("project", f.Project)
	}
	setID(q, "tree", f.TreeID)
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	if f.Briefs {
		q.Set("brief", "1")
	}
	var out ReadyTasks
	err := c.doCaller(ctx, http.MethodGet, withQuery("/api/tasks/ready", q), nil, caller, &out)
	return out, err
}

// ClaimNextInput is POST /api/tasks/claim-next. Project is a project id,
// "all" or "" (the caller session's project).
type ClaimNextInput struct {
	Project   string
	TreeID    *int64
	Exclusive bool
	Reporter  *contract.Reporter
}

// ClaimNext is task_claim_next's result: Task nil when nothing is ready.
type ClaimNext struct {
	Task    *Task      `json:"task"`
	Brief   string     `json:"brief"`
	Created bool       `json:"created"`
	Scope   ReadyScope `json:"scope"`
}

// ClaimNext claims the first ready task in scope for the caller.
func (c *Client) ClaimNext(ctx context.Context, in ClaimNextInput, caller *contract.SessionRef) (ClaimNext, error) {
	body := map[string]any{"exclusive": in.Exclusive}
	if in.Reporter != nil {
		body["reporter"] = in.Reporter
	}
	if in.Project == "all" {
		body["project"] = "all"
	} else if in.Project != "" {
		id, err := strconv.ParseInt(in.Project, 10, 64)
		if err != nil {
			return ClaimNext{}, fmt.Errorf("project must be a project id or all")
		}
		body["project"] = id
	}
	if in.TreeID != nil {
		body["treeId"] = *in.TreeID
	}
	var out ClaimNext
	err := c.doCaller(ctx, http.MethodPost, "/api/tasks/claim-next", body, caller, &out)
	return out, err
}

// ReportTask reports a claimed (or running) task complete or failed.
func (c *Client) ReportTask(ctx context.Context, id int64, in contract.ReportInput, caller *contract.SessionRef) (TaskReport, error) {
	var out TaskReport
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "report"), in, caller, &out)
	return out, err
}

// SetWorkDetails merges in into a task's work details.
func (c *Client) SetWorkDetails(ctx context.Context, id int64, in contract.WorkDetailsInput, caller *contract.SessionRef) (contract.WorkDetails, error) {
	var out contract.WorkDetails
	err := c.doCaller(ctx, http.MethodPatch, taskPath(id, "work"), in, caller, &out)
	return out, err
}

// ReleaseTask ends a task's claim (back to backlog).
func (c *Client) ReleaseTask(ctx context.Context, id int64, caller *contract.SessionRef) (Task, error) {
	var out Task
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "release"), struct{}{}, caller, &out)
	return out, err
}

// TaskDiscard is POST /api/tasks/:id/discard-run (ADR 0029).
type TaskDiscard struct {
	Task     Task `json:"task"`
	Replayed bool `json:"replayed"`
}

// DiscardRun discards a task's run and moves it back to backlog.
func (c *Client) DiscardRun(ctx context.Context, id int64, in contract.DiscardRunInput, caller *contract.SessionRef) (TaskDiscard, error) {
	var out TaskDiscard
	err := c.doCaller(ctx, http.MethodPost, taskPath(id, "discard-run"), in, caller, &out)
	return out, err
}

// TreeWithBrief reads a tree with its agent brief.
func (c *Client) TreeWithBrief(ctx context.Context, id int64) (TreeBrief, error) {
	var out TreeBrief
	err := c.do(ctx, http.MethodGet, treePath(id, "")+"?brief=1", nil, &out)
	return out, err
}
