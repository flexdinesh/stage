package db

import (
	"context"
	"fmt"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/google/uuid"
)

// HostRun is the current trusted-host execution, resolved from Stage records. It
// deliberately carries no claim of an isolated launcher or human presence.
type HostRun struct {
	SecretRun
	MachineID, MachineOwner, Generation int64
	Registered                          time.Time
	Personal                            bool
}

// HostSecrets rechecks the same snapshot inside every receipt transaction.
// LiveRead is sufficient for public proposals. Only LiveInteract can spend.
func (s *Store) HostSecrets(ctx context.Context, id int64, attempt int, access StartAccess, right LiveRight) (HostRun, SecretUseStore, error) {
	run, err := read(ctx, s, func(tx store.Tx) (HostRun, error) {
		return hostRun(ctx, tx, id, attempt, access, right)
	})
	if err != nil {
		return HostRun{}, SecretUseStore{}, err
	}
	return run, SecretUseStore{s: s, run: run.SecretRun, access: access, host: &run, right: right}, nil
}

func hostRun(ctx context.Context, tx store.Tx, id int64, attempt int, access StartAccess, right LiveRight) (HostRun, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.System || v.TeamID <= 0 || (right != LiveRead && right != LiveInteract) {
		return HostRun{}, ErrSessionUnavailable
	}
	inst, err := tx.Access().Installation(ctx)
	if err != nil {
		return HostRun{}, err
	}
	t, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return HostRun{}, err
	}
	if inst.ID == "" || attempt <= 0 || t.LaunchAttempt != attempt || t.RunBy != RunByStage || t.ScheduleID != nil ||
		t.ArchivedAt != nil || t.Pause != nil || t.ClosedAt != nil || t.CompletedAt != nil ||
		t.State != StateRunning && t.State != StateNeedsInput || !t.ConnectionActive || t.Session == nil ||
		t.Session.ExternalSessionID == "" || t.Session.ConnectionID != connID(t.ConnectionID) {
		return HostRun{}, ErrSessionUnavailable
	}
	a, err := tx.Attempts().Get(ctx, id, attempt)
	if err != nil {
		return HostRun{}, err
	}
	if a.Phase != "confirmed" || a.Stop.Disposition == DispositionStop {
		return HostRun{}, ErrSessionUnavailable
	}
	dst, err := tx.Attempts().Destination(ctx, id, attempt)
	if err != nil {
		return HostRun{}, err
	}
	if dst.ConnectionID != t.Session.ConnectionID {
		return HostRun{}, ErrSessionUnavailable
	}
	machine, err := tx.Connections().MachineOf(ctx, dst.ConnectionID)
	if err != nil {
		return HostRun{}, err
	}
	if machine != LocalMachine && inst.Mode != store.AccessClaimed {
		return HostRun{}, ErrSessionUnavailable
	}
	reg, err := tx.Scopes().Registration(ctx, machine)
	if err != nil {
		return HostRun{}, err
	}
	if reg.TeamID != v.TeamID || reg.OwnerUserID <= 0 || machine != LocalMachine && reg.IdentityKey == "" {
		return HostRun{}, ErrSessionUnavailable
	}
	// A stable namespace fences retries across process restarts. Revisions
	// remain random and their contents never go into the receipt table.
	binding := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("stage/host/%s/%d/%d", inst.ID, id, attempt)))
	run := HostRun{SecretRun: SecretRun{Binding: binding, Installation: inst.ID, Registration: reg.IdentityKey,
		ProjectID: t.ProjectID, TaskID: id, Attempt: attempt, AttemptRevision: a.Revision, Session: *t.Session},
		MachineID: machine, MachineOwner: reg.OwnerUserID, Registered: reg.CreatedAt, Personal: inst.Mode == store.AccessPersonal}
	if run.Personal {
		if a.Identity != nil || right == LiveInteract && (v.Agent || v.AccountID != DefaultUser) {
			return HostRun{}, ErrSessionUnavailable
		}
		if _, err := VisibleWork(ctx, tx, WorkTask, id); err != nil {
			return HostRun{}, err
		}
		run.Owner = AttemptIdentity{TeamID: v.TeamID, InitiatorUserID: DefaultUser, Kind: InitiatorUser}
		return run, nil
	}
	owner := a.LiveIdentity()
	if inst.Mode != store.AccessClaimed || access == nil || owner == nil || owner.TeamID != v.TeamID ||
		owner.InitiatorUserID != v.AccountID || v.AccountID <= 0 || right == LiveInteract && v.Agent {
		return HostRun{}, ErrSessionUnavailable
	}
	if err := newLiveChecker(tx, v).decide(ctx, id, attempt, dst.ConnectionID, right); err != nil {
		return HostRun{}, err
	}
	if err := authorizeStoredStart(ctx, tx, access, a, false); err != nil {
		return HostRun{}, err
	}
	membership, err := tx.Access().ActiveMembership(ctx, v.TeamID, v.AccountID)
	if err != nil {
		return HostRun{}, err
	}
	run.Owner, run.Generation = *owner, membership.Generation
	return run, nil
}
