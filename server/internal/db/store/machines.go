package store

import (
	"context"
	"time"
)

// Machine runs harnesses: their connections, workspaces and processes.
// One local machine exists until workers do (migration 0015).
type Machine struct {
	ID        int64  `json:"id"`
	Label     string `json:"label"`
	CreatedBy int64  `json:"createdBy"` // user who added it (the local machine: the default user)
}

// MachineInfo is a machine as listed: its row, what its worker last
// reported, and its active connections.
type MachineInfo struct {
	Machine
	CreatedAt    time.Time
	LastSeenAt   *time.Time
	Version      string
	UpdatePolicy string // worker update policy: off, notify or auto (migration 0058)
	// UpdateAlert is the update target its owner was last told needs them
	// ("" none; migration 0106).
	UpdateAlert   string
	OS            string // macos, linux or other; "" unknown (migration 0076)
	CLI           string // the Stage CLI name its worker last reported; "" unknown (migration 0077)
	Color         string // effective preset, including any override
	ColorOverride string // empty for the original automatic assignment
	// Distro is the os-release ID a Linux machine reports; "" unknown
	// (migration 0093).
	Distro string
	// FormFactor is effective (laptop, desktop or server; "" unknown): the
	// override when it is one, else what the machine reports (migration 0091).
	FormFactor string
	// IconOverride is the owner's icon (migration 0093); empty picks it from
	// what the machine reports.
	IconOverride string
	// RunLimit is how many runs hold back Auto starts here (nil: no limit;
	// migration 0098, ADR 0040).
	RunLimit *int
	// Elevated is whether commands can be requested here: ask or off
	// (migration 0108, ADR 0048).
	Elevated    string
	Connections []MachineConnection
}

// MachineConnection is an active harness connection of a machine.
type MachineConnection struct {
	ID      int64  `json:"id"`
	Harness string `json:"harness"`
	Label   string `json:"label"`
}

// PairingRow is a stored pairing code: Live while unexpired.
type PairingRow struct {
	ExpiresAt time.Time
	MachineID *int64
	Live      bool
}

// PairingSecret is a redeemable pairing code's stored hash and owner.
type PairingSecret struct {
	Hash      []byte
	Label     string
	CreatedBy int64
	// Target is the removed machine the code re-pairs (nil: a new machine).
	Target *int64
}

// RemovedMachine is a removed machine a pairing code can re-pair.
type RemovedMachine struct {
	ID         int64      `json:"id"`
	Label      string     `json:"label"`
	OS         string     `json:"os"`
	LastSeenAt *time.Time `json:"lastSeenAt"`
	RemovedAt  time.Time  `json:"removedAt"`
}

// EnrollmentKeyRow is a stored enrollment key (ADR 0034), never its secret.
type EnrollmentKeyRow struct {
	ID           int64
	Label        string
	CreatedBy    int64
	CreatedAt    time.Time
	ExpiresAt    *time.Time
	MaxUses      *int64
	Uses         int64
	UpdatePolicy string
	LastUsedAt   *time.Time
}

// EnrollmentKeySecret is an unexpired enrollment key's stored hash and
// policy.
type EnrollmentKeySecret struct {
	Hash         []byte
	CreatedBy    int64
	MaxUses      *int64
	Uses         int64
	UpdatePolicy string
}

// FingerprintOwner is the machine that holds a fingerprint.
type FingerprintOwner struct {
	ID      int64
	Label   string
	Removed bool
}

// Machines is the machines repository: machines, pairing codes and
// machine tokens (secrets stored as hashes only).
type Machines interface {
	// Lock locks the machine rows id until the unit of work ends, on engines
	// with row locks (Postgres FOR NO KEY UPDATE, ascending id; a missing row
	// is skipped). SQLite's single writer already serializes writes: no-op.
	// Take locks in the order of docs/storage.md "Transactions and locking":
	// machine, connection, tree, task, schedule.
	Lock(ctx context.Context, id int64) error
	Get(ctx context.Context, id int64) (Machine, error)
	// List lists machines not removed (only id when nonzero), by id, with
	// their active connections.
	List(ctx context.Context, id int64) ([]MachineInfo, error)
	// PrunePairings deletes codes redeemed or expired before t.
	PrunePairings(ctx context.Context, before time.Time) error
	// InsertPairing adds a code; target (nil: a new machine) names the
	// removed machine it re-pairs.
	InsertPairing(ctx context.Context, hash []byte, label string, createdBy int64, expiresAt time.Time, target *int64) (int64, error)
	// Pairing reads a code (ErrNotFound when unknown).
	Pairing(ctx context.Context, id int64) (PairingRow, error)
	// DeleteUnredeemedPairing deletes a code not redeemed.
	DeleteUnredeemedPairing(ctx context.Context, id int64) error
	// RedeemablePairing reads an unredeemed, unexpired code (ErrNotFound
	// otherwise).
	RedeemablePairing(ctx context.Context, id int64) (PairingSecret, error)
	// MarkRedeemed redeems an unredeemed code for machine; false when it
	// was already redeemed.
	MarkRedeemed(ctx context.Context, id, machine int64) (bool, error)
	// ColorsForUpdate serializes new assignments within the team and lists
	// its nonremoved machines' effective colors.
	ColorsForUpdate(ctx context.Context, teamID int64) ([]string, error)
	// InsertMachine adds a remote machine on the auto update policy, with its original automatic color
	// and host fingerprint ("" when none), heard from now.
	InsertMachine(ctx context.Context, label string, createdBy int64, version, fingerprint, autoColor string) (int64, error)
	// Removed lists removed remote machines, most recently removed first
	// (only id when nonzero).
	Removed(ctx context.Context, id int64) ([]RemovedMachine, error)
	// FingerprintOwner reads the machine holding a non-empty fingerprint
	// (ErrNotFound when none).
	FingerprintOwner(ctx context.Context, fingerprint string) (FingerprintOwner, error)
	// ClearFingerprint drops a machine's fingerprint.
	ClearFingerprint(ctx context.Context, id int64) error
	// Restore brings a removed remote machine back, heard from now, with
	// version and fingerprint (kept when ""); false when it is not removed.
	Restore(ctx context.Context, id int64, version, fingerprint string) (bool, error)
	// SetOS records the OS a machine reports; false when it is removed or
	// unchanged.
	SetOS(ctx context.Context, id int64, os string) (bool, error)
	// SetFormFactor records the form factor a machine reports; false when it
	// is removed or unchanged.
	SetFormFactor(ctx context.Context, id int64, formFactor string) (bool, error)
	// SetDistro records the distribution a machine reports; false when it is
	// removed or unchanged.
	SetDistro(ctx context.Context, id int64, distro string) (bool, error)
	// SetIconOverride sets or clears a machine's override, false if absent or removed.
	SetIconOverride(ctx context.Context, id int64, icon string) (bool, error)
	// SetRunLimit sets or clears (nil) a machine's run limit, false if absent
	// or removed.
	SetRunLimit(ctx context.Context, id int64, limit *int) (bool, error)
	// SetElevated sets a machine's elevated command policy, false if absent
	// or removed.
	SetElevated(ctx context.Context, id int64, policy string) (bool, error)
	SetLabel(ctx context.Context, id int64, label string) error
	// SetLabelIfEmpty sets an empty label; false when it was set.
	SetLabelIfEmpty(ctx context.Context, id int64, label string) (bool, error)
	// Rename sets a label of a machine not removed; false when none.
	Rename(ctx context.Context, id int64, label string) (bool, error)
	// SetColorOverride sets or clears a machine's override, false if absent or removed.
	SetColorOverride(ctx context.Context, id int64, color string) (bool, error)
	// SetUpdatePolicy sets the update policy of a machine not removed;
	// false when none.
	SetUpdatePolicy(ctx context.Context, id int64, policy string) (bool, error)
	// SetUpdateAlert records the update target the machine's owner is told
	// about; false when it already was that (or the machine is gone).
	SetUpdateAlert(ctx context.Context, id int64, target string) (bool, error)
	// InsertEnrollmentKey adds an enrollment key (expiresAt and maxUses nil:
	// never and unlimited).
	InsertEnrollmentKey(ctx context.Context, hash []byte, label string, createdBy int64, expiresAt *time.Time, maxUses *int64, updatePolicy string) (int64, error)
	// EnrollmentKeys lists enrollment keys, newest first (only id when
	// nonzero).
	EnrollmentKeys(ctx context.Context, id int64) ([]EnrollmentKeyRow, error)
	// DeleteEnrollmentKey deletes a key; false when none.
	DeleteEnrollmentKey(ctx context.Context, id int64) (bool, error)
	// UsableEnrollmentKey reads an unexpired key (ErrNotFound otherwise),
	// used up or not.
	UsableEnrollmentKey(ctx context.Context, id int64) (EnrollmentKeySecret, error)
	// UseEnrollmentKey records a join with a key: counted adds a use, only
	// while uses are left (false when used up).
	UseEnrollmentKey(ctx context.Context, id int64, counted bool) (bool, error)
	InsertToken(ctx context.Context, machine int64, hash []byte) (int64, error)
	// Token reads a token of a machine not removed (ErrNotFound otherwise).
	Token(ctx context.Context, id int64) (machine int64, hash []byte, err error)
	// MarkRemoved hides a machine not removed; false when none.
	MarkRemoved(ctx context.Context, id int64) (bool, error)
	DeleteTokens(ctx context.Context, machine int64) error
	// Touch records a remote machine heard from at (never moving back), and
	// version and cli (its Stage CLI name) when not empty; removed and local
	// machines are left alone.
	Touch(ctx context.Context, id int64, at time.Time, version, cli string) error
}
