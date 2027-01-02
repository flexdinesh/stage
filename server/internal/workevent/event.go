// Package workevent defines the work changes Stage publishes, and how one
// that notifies is recorded with the change itself.
package workevent

import (
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Notice is one change that may notify. Exactly one of Task, Session, Ready,
// Completed, Schedule, Review, Update and Message is set.
type Notice struct {
	Task    *TaskChange
	Session *SessionChange
	// Ready is a task that became ready for an agent: a tree member whose
	// needs completed, or the spawn of Run now on a schedule run by agent.
	Ready int64
	// Completed is a task this unit of work accepted by inference or for an
	// agent. A person's own completion never notifies.
	Completed int64
	Schedule  *ScheduleRun
	Update    *UpdateBlocked
	Review    *PrivateReview
	Message   *AgentMessage
	// At is when a harness observed the change (zero: now).
	At time.Time
}

// PrivateReview carries only a public navigation marker.
// Command: an elevated command waits, not a private request.
type PrivateReview struct {
	Command bool
	TaskID  int64
	Attempt int
	ID      string
}

// AgentMessage is what an agent told the user from its task.
type AgentMessage struct {
	TaskID    int64
	Text      string
	RequestID string
}

type TaskChange struct {
	db.Attribution
	TaskID int64
	From   db.TaskState
	To     db.TaskState
	Detail string
	// Followup: a completed task's session moved to To after completion;
	// the task's state did not change (ADR 0030). It notifies, and nothing
	// else reacts to it.
	Followup bool
}

// SessionChange is emitted by a harness-specific observer for a session on its connection.
type SessionChange struct {
	db.Attribution
	Session   *db.SessionRef
	ProjectID string
	Title     string
	From      *db.TaskState
	To        db.TaskState
}

// ScheduleRun is a recorded cron fire: its outcome (db.RunStarted, RunReady,
// RunSkipped or RunMissed) and the task it spawned (started and ready).
type ScheduleRun struct {
	ScheduleID int64
	Outcome    string
	TaskID     *int64
}

// UpdateBlocked is a worker that cannot update until the user fixes Summary
// (workerchan.Blocker).
type UpdateBlocked struct {
	MachineID int64
	Summary   string
}

// TaskNotifiable: a task transition into needs_input or failed notifies. A
// finished run does not; acceptance notifies as completed instead.
func TaskNotifiable(s db.TaskState) bool {
	return s == db.StateNeedsInput || s == db.StateFailed
}

// SessionNotifiable: an untracked session's change into needs_input, done
// ("Session finished") or failed notifies.
func SessionNotifiable(s db.TaskState) bool {
	return s == db.StateNeedsInput || s == db.StateDone || s == db.StateFailed
}
