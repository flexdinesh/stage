package db

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/google/uuid"
)

// SecretRun names the receipt namespace. The isolation proof binds a
// random private channel. HostSecrets uses a stable per-attempt namespace.
// Neither binding is a bearer token.
type SecretRun struct {
	Binding                    uuid.UUID
	Installation, Registration string
	ProjectID, TaskID          int64
	Attempt                    int
	AttemptRevision            int64
	Session                    SessionRef
	Owner                      AttemptIdentity
}

// SecretUseStore is internal to the trusted broker. Each call revalidates
// the run in its own transaction. Never dispatch inside a retryable Write.
type SecretUseStore struct {
	s           *Store
	run         SecretRun
	access      StartAccess
	host        *HostRun
	right       LiveRight
	workerToken int64
}

func (s *Store) SecretUses(run SecretRun, access StartAccess) SecretUseStore {
	return SecretUseStore{s: s, run: run, access: access}
}

// SecretReceipt is internal. Only Ref, State and Expires may reach an agent.
// Decision is set only while the owner can act. ExecutionID is for
// reconciliation only. Its presence never authorizes a new send.
type SecretReceipt struct {
	Ref                             uuid.UUID
	State                           string
	Expires                         time.Time
	Revision, Decision, ExecutionID uuid.UUID `json:"-"`
}

var (
	ErrSecretConflict = errors.New("secret request changed or already decided")
	ErrSecretBusy     = errors.New("secret request limit reached")
)

func (s SecretUseStore) authorize(ctx context.Context, tx store.Tx) error {
	r := s.run
	if s.host != nil {
		if s.workerToken != 0 {
			if err := tx.Machines().Lock(ctx, s.host.MachineID); err != nil {
				return err
			}
			machine, _, err := tx.Machines().Token(ctx, s.workerToken)
			if err != nil || machine != s.host.MachineID {
				return ErrSessionUnavailable
			}
		}
		if err := tx.Tasks().Lock(ctx, r.TaskID); err != nil {
			return err
		}
		if _, err := tx.Access().InstallationForShare(ctx); err != nil {
			return err
		}
		current, err := hostRun(ctx, tx, r.TaskID, r.Attempt, s.access, s.right)
		if err != nil {
			return err
		}
		if current != *s.host {
			return ErrSessionUnavailable
		}
		return nil
	}
	id, viewer, ok := requestIdentity(ctx)
	if !ok || *id != r.Owner || id.Kind != InitiatorUser || r.Binding == uuid.Nil || r.Registration == "" || s.access == nil {
		return ErrSessionUnavailable
	}
	if err := tx.Tasks().Lock(ctx, r.TaskID); err != nil {
		return err
	}
	installation, err := tx.Access().InstallationForShare(ctx)
	if err != nil {
		return err
	}
	if installation.Mode != store.AccessClaimed || r.Installation == "" || installation.ID != r.Installation {
		return ErrSessionUnavailable
	}
	t, err := tx.Tasks().Get(ctx, r.TaskID)
	if err != nil {
		return err
	}
	if t.ProjectID != r.ProjectID || t.LaunchAttempt != r.Attempt || t.Session == nil || *t.Session != r.Session ||
		connID(t.ConnectionID) != r.Session.ConnectionID ||
		t.State != StateRunning && t.State != StateNeedsInput {
		return ErrSessionUnavailable
	}
	a, err := tx.Attempts().Get(ctx, r.TaskID, r.Attempt)
	if err != nil {
		return err
	}
	if a.Phase != "confirmed" || a.Revision != r.AttemptRevision || a.Identity == nil || *a.Identity != r.Owner || a.Stop.Disposition == DispositionStop {
		return ErrSessionUnavailable
	}
	checker := newLiveChecker(tx, viewer)
	if err := checker.decide(ctx, r.TaskID, r.Attempt, r.Session.ConnectionID, LiveInteract); err != nil {
		return err
	}
	reg := checker.regs[r.Session.ConnectionID]
	if reg == nil || reg.Device != r.Registration {
		return ErrSessionUnavailable
	}
	return authorizeStoredStart(ctx, tx, s.access, a, false)
}

// The task lock serializes capacity and replay checks as well as decisions.
// A failed or ambiguous commit must never return an effect permit.
func secretWrite[T any](ctx context.Context, s SecretUseStore, fn func(store.SecretUses, []store.SecretUse, time.Time) (T, error)) (T, error) {
	var zero T
	var refused error
	result, err := write(ctx, s.s, func(tx store.Tx) (T, error) {
		refused = nil
		if err := s.authorize(ctx, tx); err != nil {
			if errors.Is(err, ErrStartDenied) || errors.Is(err, ErrNotFound) {
				return zero, ErrSessionUnavailable
			}
			return zero, err
		}
		repo := tx.SecretUses()
		rows, err := repo.ForAttempt(ctx, s.run.TaskID, s.run.Attempt)
		if err != nil {
			return zero, err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		for i, r := range rows {
			if now.Before(r.Expires) {
				continue
			}
			switch r.State {
			case "pending_input", "ready", "pending_approval":
				rows[i].State = "expired"
			case "running":
				if r.Received {
					continue
				}
				rows[i].State = "unknown"
			default:
				continue
			}
			if err := advanceSecret(ctx, repo, r, rows[i]); err != nil {
				return zero, err
			}
		}
		// Commit observed expiry even when the requested action is stale.
		out, err := fn(repo, rows, now)
		if err == ErrSecretConflict || err == ErrSecretBusy || err == ErrSessionUnavailable {
			refused = err
			return zero, nil
		}
		return out, err
	})
	if err != nil {
		return zero, err
	}
	return result, refused
}

func advanceSecret(ctx context.Context, repo store.SecretUses, before, after store.SecretUse) error {
	ok, err := repo.Advance(ctx, before, after)
	if err != nil {
		return err
	}
	if !ok {
		return ErrSecretConflict
	}
	return nil
}

func secretReceipt(r store.SecretUse) SecretReceipt {
	out := SecretReceipt{Ref: r.Ref, State: r.State, Expires: r.Expires, Revision: r.Revision, ExecutionID: r.ExecutionID}
	if r.Proposal != uuid.Nil {
		out.Revision = r.Proposal
	}
	switch r.State {
	case "pending_input":
		out.Decision = r.Decision
	case "pending_approval":
		out.Decision = r.Approval
	}
	return out
}

// Request takes opaque, stable IDs from the broker. Revision names one
// immutable in-memory snapshot, never a digest of the request or input.
func (s SecretUseStore) Request(ctx context.Context, id, revision uuid.UUID, deferred bool) (SecretReceipt, error) {
	if id == uuid.Nil || revision == uuid.Nil {
		return SecretReceipt{}, ErrSecretConflict
	}
	return secretWrite(ctx, s, func(repo store.SecretUses, rows []store.SecretUse, now time.Time) (SecretReceipt, error) {
		busy := len(rows) >= 32
		for _, r := range rows {
			if r.Binding == s.run.Binding && r.RequestID == id {
				if r.Revision != revision || r.Deferred != deferred {
					return SecretReceipt{}, ErrSecretConflict
				}
				return secretReceipt(r), nil
			}
			switch r.State {
			case "pending_input", "ready", "pending_approval", "running":
				busy = true
			}
		}
		if busy {
			return SecretReceipt{}, ErrSecretBusy
		}
		r := store.SecretUse{TaskID: s.run.TaskID, Attempt: s.run.Attempt, Binding: s.run.Binding, RequestID: id,
			Ref: uuid.New(), Revision: revision, Deferred: deferred, Decision: uuid.New(), State: "pending_input", Expires: now.Add(10 * time.Minute)}
		return secretReceipt(r), repo.Insert(ctx, r)
	})
}

// change applies at most one transition to a request on this channel.
func (s SecretUseStore) change(ctx context.Context, ref uuid.UUID, apply func(*store.SecretUse) error) (SecretReceipt, error) {
	return secretWrite(ctx, s, func(repo store.SecretUses, rows []store.SecretUse, _ time.Time) (SecretReceipt, error) {
		for _, before := range rows {
			if before.Binding != s.run.Binding || before.Ref != ref {
				continue
			}
			after := before
			if apply != nil {
				if err := apply(&after); err != nil {
					return SecretReceipt{}, err
				}
			}
			if after != before {
				if err := advanceSecret(ctx, repo, before, after); err != nil {
					return SecretReceipt{}, err
				}
			}
			return secretReceipt(after), nil
		}
		return SecretReceipt{}, ErrSessionUnavailable
	})
}

func (s SecretUseStore) Status(ctx context.Context, ref uuid.UUID) (SecretReceipt, error) {
	return s.change(ctx, ref, nil)
}

func (s SecretUseStore) Propose(ctx context.Context, ref, original, proposal uuid.UUID) (SecretReceipt, error) {
	return s.change(ctx, ref, func(r *store.SecretUse) error {
		if !r.Deferred || original != r.Revision || proposal == uuid.Nil || proposal == original {
			return ErrSecretConflict
		}
		if r.Proposal == proposal {
			return nil
		}
		if r.State != "ready" {
			return ErrSecretConflict
		}
		r.Proposal, r.Approval, r.State = proposal, uuid.New(), "pending_approval"
		return nil
	})
}

// Decide consumes the exact review. Only a successful transition to running
// permits dispatch. On a lost reply poll Status, never resend.
func (s SecretUseStore) Decide(ctx context.Context, ref, revision, decision uuid.UUID, allow bool) (SecretReceipt, error) {
	if s.host != nil && s.right != LiveInteract {
		return SecretReceipt{}, ErrSessionUnavailable
	}
	return s.change(ctx, ref, func(r *store.SecretUse) error {
		current := secretReceipt(*r)
		if decision == uuid.Nil || current.Decision != decision || current.Revision != revision {
			return ErrSecretConflict
		}
		switch {
		case !allow:
			r.State = "denied"
		case r.Deferred && r.Proposal == uuid.Nil:
			r.State = "ready"
		default:
			r.State, r.ExecutionID = "running", uuid.New()
		}
		return nil
	})
}

// Receive fences the adapter's effect. Only true with nil error permits
// execution, once. A duplicate (including unknown) never acquires a permit.
func (s SecretUseStore) Receive(ctx context.Context, ref, revision, executionID uuid.UUID) (bool, error) {
	if s.host != nil && s.host.MachineID != LocalMachine && s.workerToken == 0 {
		return false, ErrSessionUnavailable
	}
	if s.host != nil && s.right != LiveInteract {
		return false, ErrSessionUnavailable
	}
	_, err := s.change(ctx, ref, func(r *store.SecretUse) error {
		if executionID == uuid.Nil || r.ExecutionID != executionID || secretReceipt(*r).Revision != revision || r.State != "running" || r.Received {
			return ErrSecretConflict
		}
		r.Received = true
		return nil
	})
	return err == nil, err
}

// Finish accepts only coarse receiver outcomes. Repeating an identical
// receipt is safe, but a terminal outcome cannot be rewritten.
// A sender can close an uncertain send as unknown before receipt, fencing late delivery.
func (s SecretUseStore) Finish(ctx context.Context, ref, executionID uuid.UUID, state string) (SecretReceipt, error) {
	if s.host != nil && s.right != LiveInteract {
		return SecretReceipt{}, ErrSessionUnavailable
	}
	return s.change(ctx, ref, func(r *store.SecretUse) error {
		if state != "succeeded" && state != "failed" && state != "unknown" {
			return ErrSecretConflict
		}
		if executionID == uuid.Nil || r.ExecutionID != executionID || (!r.Received && state != "unknown") ||
			(r.State != "running" && r.State != state) {
			return ErrSecretConflict
		}
		r.State = state
		return nil
	})
}

// ExpireHost closes an invalidated in-memory review without granting
// anything. A stale watcher can never interfere with a later dispatch.
func (s SecretUseStore) ExpireHost(ctx context.Context, ref uuid.UUID) error {
	if s.host == nil || s.right != LiveInteract {
		return ErrSessionUnavailable
	}
	_, err := s.change(ctx, ref, func(r *store.SecretUse) error {
		switch r.State {
		case "pending_input", "ready", "pending_approval":
			r.State = "expired"
		}
		return nil
	})
	return err
}

// RecoverSecretUses runs before admitting channels after restart or restore.
// No private input survives. Without a committed result even a dispatch
// that might never have reached the receiver is permanently unknown.
func (s *Store) RecoverSecretUses(ctx context.Context) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.SecretUses().Recover(ctx) })
}

// ReceiveWorker orders the permit against removal and token rotation.
// The authenticated worker route supplies the token row ID. Keep the
// bearer out of the owner's context and the receipt.
func (s SecretUseStore) ReceiveWorker(ctx context.Context, ref, revision, execution uuid.UUID, tokenID int64) (bool, error) {
	if s.host == nil || s.host.MachineID == LocalMachine || tokenID <= 0 {
		return false, ErrSessionUnavailable
	}
	s.workerToken = tokenID
	return s.Receive(ctx, ref, revision, execution)
}
