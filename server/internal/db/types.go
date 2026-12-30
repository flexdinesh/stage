package db

import (
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// TaskState values (docs/api.md TaskState).
type TaskState = store.TaskState

// TaskStatus is a task's one status; SessionActivity a completed task's
// session working on (ADR 0030).
type (
	PauseWhen       = store.PauseWhen
	TaskPause       = store.TaskPause
	TaskStatus      = store.TaskStatus
	SessionActivity = store.SessionActivity
)

const (
	StatusBacklog     = store.StatusBacklog
	StatusRunning     = store.StatusRunning
	StatusNeedsInput  = store.StatusNeedsInput
	StatusToReview    = store.StatusToReview
	StatusFailed      = store.StatusFailed
	StatusPaused      = store.StatusPaused
	StatusCompleted   = store.StatusCompleted
	StatusClosed      = store.StatusClosed
	SessionActive     = store.SessionActive
	SessionNeedsInput = store.SessionNeedsInput
	PauseTurn         = store.PauseTurn
	PauseNow          = store.PauseNow
)

const (
	StateBacklog     = store.StateBacklog
	StateLaunching   = store.StateLaunching
	StateRunning     = store.StateRunning
	StateNeedsInput  = store.StateNeedsInput
	StateDone        = store.StateDone
	StateFailed      = store.StateFailed
	StateInterrupted = store.StateInterrupted
	StateCancelled   = store.StateCancelled
)

var TaskStates = store.TaskStates

type (
	Project       = store.Project
	ImportSummary = store.ImportSummary
)

type (
	Task      = store.Task
	TaskEvent = store.TaskEvent
)
