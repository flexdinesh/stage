package t3

import (
	"context"
	"slices"
	"strings"
)

// FakeQueueActions are the t3_queue actions T3 0.1.13 advertises.
var FakeQueueActions = []string{"list", "read", "edit", "cancel", "reorder", "promote_to_steer"}

func (f *Fake) ListQueued(_ context.Context, threadID string) ([]QueuedRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.threads[threadID]; !ok {
		return nil, ErrNotFound
	}
	return slices.Clone(f.queued[threadID]), nil
}

func (f *Fake) CancelQueued(_ context.Context, threadID, queuedRunID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	queued := f.queued[threadID]
	i := queuedIndex(queued, queuedRunID)
	if i < 0 {
		return ErrNotFound
	}
	f.queued[threadID] = slices.Delete(queued, i, i+1)
	return nil
}

func (f *Fake) PromoteQueued(_ context.Context, threadID, queuedRunID, targetRunID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	queued := f.queued[threadID]
	i := queuedIndex(queued, queuedRunID)
	if i < 0 {
		return ErrNotFound
	}
	thread := f.threads[threadID]
	if thread.Archived {
		return &ToolError{Tool: queueTool, Code: "orchestration_error", Message: "Thread " + threadID + " is not active."}
	}
	if targetRunID == "" || thread.ActiveRunID != targetRunID || thread.Status != StatusRunning {
		return &ToolError{Tool: queueTool, Code: "orchestration_error", Message: "Target run " + targetRunID + " was not found."}
	}
	f.Sent = append(f.Sent, FakeSend{ThreadID: threadID, Message: queued[i].Text, Mode: SendSteer})
	f.queued[threadID] = slices.Delete(queued, i, i+1)
	return nil
}

// EditQueued and ReorderQueued answer with T3 0.1.13's native errors.
func (f *Fake) EditQueued(_ context.Context, threadID, queuedRunID, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	queued := f.queued[threadID]
	i := queuedIndex(queued, queuedRunID)
	if i < 0 {
		return ErrNotFound
	}
	if strings.TrimSpace(text) == "" {
		return &ToolError{Tool: queueTool, Code: "orchestration_error", Message: "Queued run " + queuedRunID + " cannot be edited to an empty message."}
	}
	queued[i].Text = text
	return nil
}

func (f *Fake) ReorderQueued(_ context.Context, threadID, queuedRunID, beforeRunID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	queued := f.queued[threadID]
	i := queuedIndex(queued, queuedRunID)
	if i < 0 {
		return ErrNotFound
	}
	target := len(queued)
	if beforeRunID != "" {
		target = queuedIndex(queued, beforeRunID)
		if target < 0 || target == i {
			return &ToolError{Tool: queueTool, Code: "orchestration_error", Message: "Queue target " + beforeRunID + " is not queued."}
		}
	}
	if target == i+1 {
		return &ToolError{Tool: queueTool, Code: "orchestration_error", Message: "Command produced no domain events."}
	}
	run := queued[i]
	rest := slices.Delete(slices.Clone(queued), i, i+1)
	if target > i {
		target--
	}
	f.queued[threadID] = slices.Insert(rest, target, run)
	return nil
}

func queuedIndex(queued []QueuedRun, id string) int {
	return slices.IndexFunc(queued, func(run QueuedRun) bool { return run.ID == id })
}
