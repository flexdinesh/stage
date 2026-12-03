package agenttools

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Agent-run tasks and trees (ADR 0016): an agent claims work, runs it
// however it likes and reports the outcome. The caller session goes with
// every write and is recorded on the claim.

// ClaimTaskArgs is claim_task.
type ClaimTaskArgs struct {
	CallerArgs
	TaskID int64 `json:"taskId" jsonschema:"task to claim and work yourself"`
}

func (o *Ops) ClaimTask(ctx context.Context, a ClaimTaskArgs) (client.TaskClaim, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.TaskClaim{}, err
	}
	return o.Client.ClaimTask(ctx, a.TaskID, c.Session)
}

// ReportTaskArgs is report_task.
type ReportTaskArgs struct {
	CallerArgs
	TaskID    int64   `json:"taskId" jsonschema:"claimed (or running) task to report on"`
	State     string  `json:"state" jsonschema:"done | failed"`
	Summary   string  `json:"summary,omitempty" jsonschema:"done: required markdown outcome (up to 16 KiB); becomes the accepted result dependents receive"`
	Reason    string  `json:"reason,omitempty" jsonschema:"failed: required reason (up to 16 KiB)"`
	Branch    *string `json:"branch,omitempty" jsonschema:"done: branch the work is on"`
	Worktree  *string `json:"worktree,omitempty" jsonschema:"done: worktree path"`
	PRURL     *string `json:"prUrl,omitempty" jsonschema:"done: pull request link"`
	Complete  *bool   `json:"complete,omitempty" jsonschema:"done: complete the task and release dependents (default true); false leaves it for review"`
	RequestID string  `json:"requestId" jsonschema:"required idempotency key; reuse only when retrying identical content"`
}

func (o *Ops) ReportTask(ctx context.Context, a ReportTaskArgs) (client.TaskReport, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.TaskReport{}, err
	}
	return o.Client.ReportTask(ctx, a.TaskID, db.ReportInput{State: db.TaskState(a.State), Summary: a.Summary, Reason: a.Reason,
		Branch: a.Branch, Worktree: a.Worktree, PRURL: a.PRURL, Complete: a.Complete, RequestID: a.RequestID}, c.Session)
}

// ReleaseTaskArgs is release_task.
type ReleaseTaskArgs struct {
	CallerArgs
	TaskID int64 `json:"taskId" jsonschema:"claimed task to hand back (returns to backlog)"`
}

func (o *Ops) ReleaseTask(ctx context.Context, a ReleaseTaskArgs) (client.Task, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.Task{}, err
	}
	return o.Client.ReleaseTask(ctx, a.TaskID, c.Session)
}

// TreeClaimArgs is claim_tree and release_tree.
type TreeClaimArgs struct {
	CallerArgs
	ID int64 `json:"id" jsonschema:"tree id"`
}

func (o *Ops) ClaimTree(ctx context.Context, a TreeClaimArgs) (client.TreeBrief, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.TreeBrief{}, err
	}
	return o.Client.ClaimTree(ctx, a.ID, c.Session)
}

func (o *Ops) ReleaseTree(ctx context.Context, a TreeClaimArgs) (client.TreeDetail, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.TreeDetail{}, err
	}
	return o.Client.ReleaseTree(ctx, a.ID, c.Session)
}
