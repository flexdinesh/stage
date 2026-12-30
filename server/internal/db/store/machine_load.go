package store

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	LoadSum    = contract.LoadSum
	LoadMinute = contract.LoadMinute
	LoadBucket = contract.LoadBucket
)

// MachineLoad stores machines' load by the minute (ADR 0038).
type MachineLoad interface {
	// Add stores m, adding to what its machine and minute already hold.
	Add(ctx context.Context, m LoadMinute) error
	// List is a machine's minutes from from (inclusive) to to, oldest first.
	List(ctx context.Context, machine int64, from, to time.Time) ([]LoadMinute, error)
	// Prune deletes minutes before the given time.
	Prune(ctx context.Context, before time.Time) error
}
