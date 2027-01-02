package store

import (
	"context"
	"time"
)

// Elevated is a command a person approves to run on a machine (ADR 0048).
type Elevated struct {
	ID string
	// TaskID and Attempt are the run that asked (nil and 0: run by hand).
	TaskID    *int64
	Attempt   int
	RequestID string
	MachineID int64
	// MachineLabel is that machine's name now. Read only.
	MachineLabel string
	// AccountID typed or approved it (nil: nobody yet, or no account).
	AccountID *int64
	Argv      []string
	Root      bool
	Dir       string
	Reason    string
	User      string
	State     string
	// RunID names the run on its machine; a retry after a wrong password
	// takes a new one.
	RunID    string
	ExitCode *int
	Overtime bool
	// Told: the task's session knows how it ended.
	Told             bool
	Created, Expires time.Time
	Started, Ended   *time.Time
}

// ElevatedCommands records them. What they print is never stored.
type ElevatedCommands interface {
	Get(ctx context.Context, id string) (Elevated, error)
	// Open are the pending and running ones, and ended ones whose task's
	// session was not told yet.
	Open(ctx context.Context) ([]Elevated, error)
	ForAttempt(ctx context.Context, taskID int64, attempt int) ([]Elevated, error)
	// ForMachine are machineID's latest, newest first. account narrows them to
	// the ones it typed or approved, or whose run it started (nil: all).
	ForMachine(ctx context.Context, machineID int64, account *int64, limit int) ([]Elevated, error)
	Insert(ctx context.Context, e Elevated) error
	// Advance writes after's decision and outcome over before, false when
	// the row's state or run changed meanwhile.
	Advance(ctx context.Context, before, after Elevated) (bool, error)
	// Prune deletes the ones that ended before at.
	Prune(ctx context.Context, at time.Time) error
}
