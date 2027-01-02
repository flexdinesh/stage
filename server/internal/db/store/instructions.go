package store

import (
	"context"
	"time"
)

// Instructions is one person's shared instructions text. Revision 0: none
// saved yet.
type Instructions struct {
	Text      string
	Revision  int64
	UpdatedAt *time.Time
}

// MachineInstructions is a machine's use of its owner's text.
type MachineInstructions struct {
	MachineID   int64
	Label       string
	OwnerUserID int64
	On          bool
	// Extra goes at the end of Text there.
	Extra string
	// Text is the owner's.
	Text string
}

// InstructionsRows is the shared instructions repository (ADR 0052).
type InstructionsRows interface {
	// Get is the zero value when the user saved none.
	Get(ctx context.Context, user int64) (Instructions, error)
	// Save stores the text over the revision it was read at (0: none yet) as
	// the next one; false when the stored revision is another.
	Save(ctx context.Context, user int64, text string, revision int64) (bool, error)
	// Machines lists the machines not removed (machine 0: all), by id. An
	// unmapped machine is user 1's.
	Machines(ctx context.Context, machine int64) ([]MachineInstructions, error)
	SetMachine(ctx context.Context, machine int64, on bool, extra string) error
	// ForgetMachine turns a machine off and drops its extra text.
	ForgetMachine(ctx context.Context, machine int64) error
}
