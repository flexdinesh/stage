package db

import (
	"context"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Launch blocks (docs/execution.md "Blocked automatic starts"): why Stage
// could not start a task on its own. The release and schedule runners record a
// launch that failed before its claim, RejectAttempt one refused after it. A
// confirmed or manual launch, an edit of what the launch reads and the ready
// pass's sweep drop them.

type (
	// LaunchBlock is a task's automatic start block, as clients read it.
	LaunchBlock = store.LaunchBlock
	// LaunchBlockState is a stored launch block with its backoff inputs.
	LaunchBlockState = store.LaunchBlockState
)

// Launch block codes for failures without a conflict code of their own. A
// conflict's code (destination_unavailable, connection_unavailable,
// operation_unavailable, ...) is used as is.
const (
	BlockConnectionUnavailable = "connection_unavailable"
	BlockInvalidConfig         = "invalid_config"
	BlockHarnessError          = "harness_error"
	BlockLaunchUnavailable     = "launch_unavailable"
	BlockInternal              = "internal"
	// BlockMachinesBusy: every machine an Auto task can run on is busy. It
	// waits for one to free up; BlockNoMachine: none can run it (ADR 0040).
	BlockMachinesBusy = "machines_busy"
	BlockNoMachine    = "no_machine"
	// BlockLaunchRejected: the claimed attempt was refused before it ran.
	BlockLaunchRejected = "launch_rejected"
	// BlockRestricted replaces the code and reason for a viewer who may not
	// use the task's destination.
	BlockRestricted = "restricted"
)

// LaunchBlocked is an automatic launch that failed before its claim: nothing
// was written or sent. The runner that asked for it records the block.
type LaunchBlocked struct {
	Code, Reason string
	// Transient: a failed read of the harness or Stage's own storage, which
	// can pass without anyone repairing anything.
	Transient bool
	// Task is the task as the launch read it.
	Task Task
	Err  error
}

func (e *LaunchBlocked) Error() string { return e.Err.Error() }
func (e *LaunchBlocked) Unwrap() error { return e.Err }

// Backoff between automatic starts of a blocked task: 30s doubling to 10m.
const (
	launchRetryBase = 30 * time.Second
	launchRetryMax  = 10 * time.Minute
)

func launchRetryDelay(failures int) time.Duration {
	delay := launchRetryBase
	for ; failures > 1 && delay < launchRetryMax; failures-- {
		delay *= 2
	}
	return min(delay, launchRetryMax)
}

// BlockLaunch records b on its task with the next retry, and returns the
// block (nil: the task started, stopped qualifying or changed since the
// launch read it, so nothing is recorded). A block that starts or changes
// reason adds one task event; a retry that fails the same way adds none.
func (s *Store) BlockLaunch(ctx context.Context, b *LaunchBlocked, now time.Time) (*LaunchBlock, error) {
	return s.recordLaunchBlock(ctx, b, now, false)
}

// HoldScheduled holds a scheduled run that could not launch: it clears its
// timer, not its work. A repair cannot start it as a delayed surprise, and
// the pending occurrence suppresses further schedule fires.
func (s *Store) HoldScheduled(ctx context.Context, b *LaunchBlocked, now time.Time) error {
	_, err := s.recordLaunchBlock(ctx, b, now, true)
	return err
}

func (s *Store) recordLaunchBlock(ctx context.Context, b *LaunchBlocked, now time.Time, hold bool) (*LaunchBlock, error) {
	return write(ctx, s, func(tx store.Tx) (*LaunchBlock, error) {
		if err := tx.Tasks().Lock(ctx, b.Task.ID); err != nil {
			return nil, err
		}
		return recordLaunchBlockTx(ctx, tx, b, now, hold)
	})
}

// recordLaunchBlockTx is recordLaunchBlock with the task locked by the caller.
func recordLaunchBlockTx(ctx context.Context, tx store.Tx, b *LaunchBlocked, now time.Time, hold bool) (*LaunchBlock, error) {
	id := b.Task.ID
	t, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.State != StateBacklog || connID(t.ConnectionID) != connID(b.Task.ConnectionID) ||
		!equalPtr(t.WorkspacePin, b.Task.WorkspacePin) || !sameLaunchConfig(t.ExecutionConfig, b.Task.ExecutionConfig) {
		return nil, nil
	}
	next := LaunchBlockState{TaskID: id, LaunchBlock: LaunchBlock{Code: b.Code, Reason: b.Reason, Since: now}}
	stored, err := tx.Tasks().LaunchBlocks(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	changed := len(stored) == 0
	if !changed {
		cur := stored[0]
		next.Since, next.Failures = cur.Since, cur.Failures
		changed = cur.Code != b.Code || cur.Reason != b.Reason && !harnessWorded(b.Code)
		if !hold && cur.RetryAt != nil && now.Before(*cur.RetryAt) {
			// Another pass, or an early retry, failed inside the backoff.
			next.RetryAt = cur.RetryAt
			if !changed && cur.Reason == b.Reason {
				return &cur.LaunchBlock, nil
			}
		}
	}
	if hold {
		held, err := tx.Tasks().HoldScheduled(ctx, id, b.Reason)
		if err != nil || !held {
			return nil, err
		}
		next.Failures++
	} else if next.RetryAt == nil {
		next.Failures++
		at := now.Add(launchRetryDelay(next.Failures))
		next.RetryAt = &at
	}
	if err := tx.Tasks().SetLaunchBlock(ctx, next); err != nil {
		return nil, err
	}
	if !changed && !hold {
		return &next.LaunchBlock, nil
	}
	// The read shows a block only while Stage would start the task.
	if t, err = tx.Tasks().Get(ctx, id); err != nil {
		return nil, err
	}
	if t.LaunchBlock == nil {
		return nil, tx.Tasks().ClearLaunchBlock(ctx, id, true)
	}
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil {
		return nil, err
	}
	eventCtx, err := automaticAttribution(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	from := StateBacklog
	if err := addTaskEvent(eventCtx, tx, id, &from, StateBacklog, blockDetail(next.LaunchBlock, f.personal)); err != nil {
		return nil, err
	}
	if _, err := tx.Tasks().Touch(ctx, id); err != nil {
		return nil, err
	}
	return &next.LaunchBlock, nil
}

// blockRejected records attempt a's refusal as its task's launch block when
// Stage would start the task again on its own, so the next try waits out the
// backoff. The caller holds the task and returned it to backlog.
func blockRejected(ctx context.Context, tx store.Tx, a Attempt, reason string) error {
	t, err := tx.Tasks().Get(ctx, a.TaskID)
	if err != nil {
		return err
	}
	_, err = recordLaunchBlockTx(ctx, tx, &LaunchBlocked{Code: BlockLaunchRejected, Reason: reason, Task: t}, time.Now().UTC(), false)
	return err
}

// automaticAttribution is t's automatic start as an event cause: its
// schedule's fire, else its needs' completion.
func automaticAttribution(ctx context.Context, tx store.Tx, t Task) (context.Context, error) {
	if t.TreeID == nil {
		return scheduledStart(ctx, tx, t.ID)
	}
	return releaseAttribution(ctx, tx, t.ID)
}

// harnessWorded: the reason under code is the harness's own text, or names
// each machine's load now. It can vary between identical failures, so a new
// wording is not a new block.
func harnessWorded(code string) bool {
	return code == BlockMachinesBusy || code == BlockNoMachine || code == BlockConnectionUnavailable || code == BlockHarnessError || code == BlockLaunchRejected
}

// blockDetail is the block's task event. Events and the journal are never
// rewritten per reader, so on a shared server the text names no reason: it
// can carry a destination or path only some readers may see.
func blockDetail(b LaunchBlock, personal bool) string {
	reason := b.Reason
	if !personal {
		switch b.Code {
		case "destination_required", "destination_unavailable", "binding_unavailable":
			reason = "Its workspace is unavailable."
		case BlockConnectionUnavailable, "connection_retired":
			reason = "Its connection is unavailable."
		case BlockInvalidConfig:
			reason = "Its model or options are not available."
		case "operation_unavailable", BlockLaunchUnavailable:
			reason = "Its harness cannot start tasks now."
		case BlockMachinesBusy:
			reason = "All machines are busy."
		case BlockNoMachine:
			reason = "No machine can run it now."
		case BlockLaunchRejected:
			reason = "Its launch was refused before it ran."
		default:
			reason = "Stage could not check it before launching."
		}
	}
	next := " Stage will try again."
	if b.Code == BlockMachinesBusy {
		return "Waiting for a machine: " + strings.TrimSuffix(reason, ".") + ". Stage starts it when one is free."
	}
	if b.RetryAt == nil {
		next = " Start it manually after repairing it."
	}
	reason = strings.TrimSpace(reason)
	if !strings.HasSuffix(reason, ".") {
		reason += "."
	}
	return "Automatic start blocked: " + reason + next
}

// restrictLaunchBlock hides why t is blocked from a viewer who may not use
// its destination (Teams v1): the reason, and the last error repeating it.
func restrictLaunchBlock(t *Task) {
	if t.LaunchBlock == nil {
		return
	}
	if t.LastError != nil && *t.LastError == t.LaunchBlock.Reason {
		t.LastError = nil
	}
	b := *t.LaunchBlock
	b.Code, b.Reason = BlockRestricted, "Stage can't start this task on its own. Someone who can use its destination can see why."
	t.LaunchBlock = &b
}

// DueLaunches splits ids, tasks Stage would start on its own, into the ones
// to try at now and the blocked ones still waiting for their retry.
func (s *Store) DueLaunches(ctx context.Context, ids []int64, now time.Time) (due []int64, waiting []LaunchBlockState, err error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	blocks, err := read(ctx, s, func(tx store.Tx) ([]LaunchBlockState, error) { return tx.Tasks().LaunchBlocks(ctx, ids) })
	if err != nil {
		return nil, nil, err
	}
	held := map[int64]bool{}
	for _, b := range blocks {
		if b.RetryAt != nil && now.Before(*b.RetryAt) {
			waiting = append(waiting, b)
			held[b.TaskID] = true
		}
	}
	for _, id := range ids {
		if !held[id] {
			due = append(due, id)
		}
	}
	return due, waiting, nil
}
