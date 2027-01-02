// Package store holds the storage ports below db.Store: the unit of work,
// one repository per aggregate, the capability ports, and the Go types they
// exchange (docs/storage.md "Ports"). It imports no driver and no adapter;
// port signatures use Go types only, never an engine encoding.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// ErrNotFound: the row does not exist. db.ErrNotFound is this value.
var ErrNotFound = contract.ErrNotFound

// Engine is one storage engine (SQLite today; Postgres in Docker builds).
type Engine interface {
	UnitOfWork
	Migrator() Migrator
	Backup() Backup
	Ownership() Ownership
	Errors() ErrorClassifier
}

// UnitOfWork runs fn with a transaction handle. Every statement of one Read
// sees one snapshot; Read never takes the write lock or blocks a Write, and
// a write inside it fails. Write runs fn in one write transaction,
// committing when fn returns nil and rolling back on error or panic.
// Nothing writes outside a Write.
type UnitOfWork interface {
	Read(ctx context.Context, fn func(Tx) error) error
	Write(ctx context.Context, fn func(Tx) error) error
}

// Tx is a transaction handle: every repository is reached through it, so
// every repository call runs in its unit of work.
type Tx interface {
	Snippets() Snippets
	Notes() Notes
	Push() Push
	Preferences() Preferences
	Users() Users
	Access() Access
	Attachments() Attachments
	Notifications() Notifications
	Sessions() Sessions
	Connections() Connections
	HarnessSetup() HarnessSetup
	Machines() Machines
	Projects() Projects
	Tasks() Tasks
	Attempts() Attempts
	Observations() Observations
	ObservationProducers() ObservationProducers
	Journal() Journal
	Acceptances() Acceptances
	Schedules() Schedules
	Trees() Trees
	AgentClaims() AgentClaims
	AgentQuestions() AgentQuestions
	SecretUses() SecretUses
	ElevatedCommands() ElevatedCommands
	Scopes() TeamScopes
	Publications() Publications
	WorkDetails() WorkDetailsRows
	Stats() StatsReads
	Jobs() Jobs
	MachineLoad() MachineLoad
	Instructions() InstructionsRows
	Skills() SkillRows
}

// Migrator applies the engine's embedded migrations (same version numbers
// on every engine).
type Migrator interface {
	// Current is the highest applied version (0 for a fresh database);
	// versions this binary does not embed count.
	Current(ctx context.Context) (int64, error)
	// Max is the highest embedded version.
	Max() int64
	// Up applies every pending migration.
	Up(ctx context.Context) error
}

// Backup copies the database before migrating from version.
type Backup interface {
	// Backup returns where the copy went ("" when the engine takes none).
	Backup(ctx context.Context, version int64, now time.Time) (string, error)
}

// Ownership makes this process the database's single owner
// (docs/storage.md "Single owner").
type Ownership interface {
	// Acquire takes ownership. Held by another owner: *OwnedError.
	Acquire(ctx context.Context) (Lease, error)
}

// Lease is held ownership.
type Lease interface {
	// Release gives ownership up.
	Release() error
	// Lost is closed when ownership is lost while held (the engine can no
	// longer prove it owns the database); the owner must stop. Nil when the
	// engine cannot lose it.
	Lost() <-chan struct{}
}

// OwnedError: another process owns the database (exit 75, like a held data
// dir).
type OwnedError struct {
	// Holder names the owner as the engine reports it ("" when unknown).
	Holder string
}

func (e *OwnedError) Error() string {
	if e.Holder == "" {
		return "database is owned by another stage server"
	}
	return "database is owned by another stage server (" + e.Holder + ")"
}

// ErrOwnershipLost: a held Lease reported Lost; the server stops (exit 1).
var ErrOwnershipLost = errors.New("database ownership lost: stopping")

// ErrorClassifier maps engine errors to the conditions rules decide on
// (docs/storage.md "Errors").
type ErrorClassifier interface {
	IsUniqueViolation(err error) bool
	IsForeignKeyViolation(err error) bool
}
