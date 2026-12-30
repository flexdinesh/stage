package store

import "github.com/flexdinesh/stage/server/internal/contract"

type TaskState = contract.TaskState

const (
	StateBacklog     = contract.StateBacklog
	StateLaunching   = contract.StateLaunching
	StateRunning     = contract.StateRunning
	StateNeedsInput  = contract.StateNeedsInput
	StateDone        = contract.StateDone
	StateFailed      = contract.StateFailed
	StateInterrupted = contract.StateInterrupted
	StateCancelled   = contract.StateCancelled
)

var TaskStates = contract.TaskStates
