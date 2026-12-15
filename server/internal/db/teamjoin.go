package db

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Teams worker registrations (#894, ADR 0033 "One device, many teams"). A
// Teams pairing code or enrollment key joins machines into one team for its
// issuer: each join is one registration (one machines.id) of that team, and a
// worker's host identity is matched by the team's identity keys
// (machine_registrations.identity_key) only, never machines.fingerprint, so
// nothing about another team's registrations is revealed, moved or revived.

// JoinScope is a Teams pairing code's or enrollment key's team and issuer.
type JoinScope = store.JoinScope

// CreateTeamPairing creates a pairing code (CreatePairing) that joins a
// machine into scope.TeamID for scope.IssuerUserID, who must be an active
// member (403 team_forbidden otherwise). target (nil: a new machine) names
// a removed registration of the team the issuer owns to bring back (a
// legacy registration: one the issuer created); any other machine is
// ErrNotFound, an owned one still joined is 409 machine_active and the local
// machine is 409 local_machine.
func (s *Store) CreateTeamPairing(ctx context.Context, scope JoinScope, label string, target *int64) (Pairing, error) {
	return s.createPairing(ctx, label, target, &scope)
}

// TeamPairingStatus is PairingStatus for a code of scope's team and issuer
// (ErrNotFound for any other code).
func (s *Store) TeamPairingStatus(ctx context.Context, scope JoinScope, id int64) (PairingState, error) {
	return s.pairingStatus(ctx, id, &scope)
}

// RevokeTeamPairing is RevokePairing for a code of scope's team and issuer
// (ErrNotFound for any other code).
func (s *Store) RevokeTeamPairing(ctx context.Context, scope JoinScope, id int64) error {
	return s.revokePairing(ctx, id, &scope)
}

// CreateTeamEnrollmentKey creates an enrollment key (CreateEnrollmentKey)
// that joins machines into scope.TeamID for scope.IssuerUserID, who must be
// an active member (403 team_forbidden otherwise).
func (s *Store) CreateTeamEnrollmentKey(ctx context.Context, scope JoinScope, in EnrollmentKeyInput) (NewEnrollmentKey, error) {
	return s.createEnrollmentKey(ctx, in, &scope)
}

// ListTeamEnrollmentKeys lists the keys of scope's team and issuer, newest
// first.
func (s *Store) ListTeamEnrollmentKeys(ctx context.Context, scope JoinScope) ([]EnrollmentKey, error) {
	return read(ctx, s, func(tx store.Tx) ([]EnrollmentKey, error) { return tx.Scopes().TeamEnrollmentKeys(ctx, scope, 0) })
}

// RevokeTeamEnrollmentKey is RevokeEnrollmentKey for a key of scope's team
// and issuer (ErrNotFound for any other key).
func (s *Store) RevokeTeamEnrollmentKey(ctx context.Context, scope JoinScope, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		ks, err := tx.Scopes().TeamEnrollmentKeys(ctx, scope, id)
		if err != nil {
			return err
		}
		if len(ks) != 1 {
			return ErrNotFound
		}
		deleted, err := tx.Machines().DeleteEnrollmentKey(ctx, id)
		if err == nil && !deleted {
			err = ErrNotFound
		}
		return err
	})
}

// ListTeamRemovedMachines lists the removed registrations of scope.TeamID
// that scope.IssuerUserID owns (legacy ones: created), most recently removed
// first: what a Teams code of scope can re-pair.
func (s *Store) ListTeamRemovedMachines(ctx context.Context, scope JoinScope) ([]RemovedMachine, error) {
	return read(ctx, s, func(tx store.Tx) ([]RemovedMachine, error) {
		return tx.Scopes().TeamRemovedMachines(ctx, scope.TeamID, scope.IssuerUserID, 0)
	})
}

// activeIssuer reports whether the issuer is an active member of the team
// with an active account (TeamAccess.ActiveMembership).
func activeIssuer(ctx context.Context, tx store.Tx, scope JoinScope) (bool, error) {
	_, err := tx.Access().ActiveMembership(ctx, scope.TeamID, scope.IssuerUserID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// issuerMayCreate refuses a Teams code or key whose issuer is not an
// active member of its team.
func issuerMayCreate(ctx context.Context, tx store.Tx, scope JoinScope) error {
	ok, err := activeIssuer(ctx, tx, scope)
	if err != nil {
		return err
	}
	if !ok {
		return &ForbiddenError{Code: "team_forbidden", Msg: "Only an active member of this team can add machines to it."}
	}
	return nil
}

// pairingInScope: code id is of scope's team and issuer (nil scope: any
// code); ErrNotFound otherwise.
func pairingInScope(ctx context.Context, tx store.Tx, id int64, scope *JoinScope) error {
	if scope == nil {
		return nil
	}
	got, err := tx.Scopes().PairingScope(ctx, id)
	if err != nil {
		return err
	}
	if got != *scope {
		return ErrNotFound
	}
	return nil
}

// owns: issuer owns a registration of origin with owner, on a machine
// created by createdBy. A legacy registration (owned by user 1 until
// claimed) is its creator's.
func owns(issuer int64, origin string, owner, createdBy int64) bool {
	if origin == store.RegistrationLegacy {
		return createdBy == issuer
	}
	return owner == issuer
}

func ownsHolder(scope JoinScope, h store.IdentityHolder) bool {
	return owns(scope.IssuerUserID, h.Origin, h.OwnerUserID, h.CreatedBy)
}

// ownedRegistration reports whether machine is a registration of
// scope.TeamID that scope.IssuerUserID owns.
func ownedRegistration(ctx context.Context, tx store.Tx, scope JoinScope, machine int64) (bool, error) {
	reg, err := tx.Scopes().Registration(ctx, machine)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil || reg.TeamID != scope.TeamID {
		return false, err
	}
	m, err := tx.Machines().Get(ctx, machine)
	if err != nil {
		return false, err
	}
	return owns(scope.IssuerUserID, reg.Origin, reg.OwnerUserID, m.CreatedBy), nil
}

// teamTarget checks that a Teams code of scope can re-pair machine: a
// removed registration of the team the issuer owns. Any other machine is
// ErrNotFound (never revealed); an owned one still joined is 409
// machine_active.
func teamTarget(ctx context.Context, tx store.Tx, scope JoinScope, machine int64) error {
	if machine == LocalMachine {
		return removedTarget(ctx, tx, machine)
	}
	owned, err := ownedRegistration(ctx, tx, scope, machine)
	if err != nil {
		return err
	}
	if !owned {
		return ErrNotFound
	}
	return removedTarget(ctx, tx, machine)
}

// teamMachineActive refuses a Teams join for a host joined to the team. It
// names the machine only to its owner.
func teamMachineActive(scope JoinScope, h store.IdentityHolder) error {
	if ownsHolder(scope, h) {
		return machineActive(h.Label)
	}
	return &ConflictError{Code: "machine_active", Msg: "This host is already joined to this team as another person's machine. Ask them to remove it in Settings > Connections, or run `stage worker leave` there, then join again."}
}

// joinIssuer reads a Teams code's or key's scope and checks its issuer is
// still an active member; false when not (or unscoped).
func joinIssuer(ctx context.Context, tx store.Tx, read func(context.Context, int64) (JoinScope, error), id int64) (JoinScope, bool, error) {
	scope, err := read(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return scope, false, nil
	}
	if err != nil {
		return scope, false, err
	}
	ok, err := activeIssuer(ctx, tx, scope)
	return scope, ok, err
}

// addTeamMachine inserts a machine created by the issuer and registers it
// in the team for the issuer. Teams joins never write machines.fingerprint.
func addTeamMachine(ctx context.Context, tx store.Tx, scope JoinScope, label, version string) (int64, error) {
	id, err := insertMachine(ctx, tx, scope.TeamID, label, scope.IssuerUserID, version, "")
	if err != nil {
		return 0, err
	}
	return id, tx.Scopes().SetRegistration(ctx, id, scope.TeamID, scope.IssuerUserID)
}

// redeemTeamPairing is a Teams join with a pairing code, in one write
// transaction. The code must be redeemable, its secret match, and its issuer
// still an active member of its team; a target must still be a removed
// registration of the team the issuer owns. Any failure is
// ErrInvalidPairing and writes nothing. The fingerprint is looked up among
// the team's identity keys only: a joined holder is 409 machine_active
// (named only to its owner); a removed holder the issuer owns is restored
// (unless the code names a target, which then takes the identity); a
// removed holder of someone else keeps its row but loses the identity.
// Otherwise a new machine is added. The machine ends a registered
// registration of the team owned by the issuer, holding the identity.
func (s *Store) redeemTeamPairing(ctx context.Context, id int64, secret string, j JoinRequest) (MachineGrant, error) {
	label, fingerprint, version, tokenSecret, tokenHash, err := joinInputs(j)
	if err != nil {
		return MachineGrant{}, err
	}
	var g MachineGrant
	var tokenID int64
	err = s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		g, tokenID = MachineGrant{}, 0
		m, sc := tx.Machines(), tx.Scopes()
		pair, err := m.RedeemablePairing(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return ErrInvalidPairing
		}
		if err != nil {
			return err
		}
		if !secretMatches(pair.Hash, secret) {
			return ErrInvalidPairing
		}
		scope, ok, err := joinIssuer(ctx, tx, sc.PairingScope, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidPairing
		}
		restore := pair.Target
		if restore != nil {
			if err := m.Lock(ctx, *restore); err != nil {
				return err
			}
			if err := teamTarget(ctx, tx, scope, *restore); err != nil {
				var c *ConflictError
				if errors.Is(err, ErrNotFound) || errors.As(err, &c) {
					return ErrInvalidPairing
				}
				return err
			}
		}
		var holder store.IdentityHolder
		if fingerprint != "" {
			holder, err = sc.RegistrationByIdentity(ctx, scope.TeamID, fingerprint)
			switch {
			case errors.Is(err, ErrNotFound):
			case err != nil:
				return err
			case restore != nil && holder.MachineID == *restore:
			case !holder.Removed:
				return teamMachineActive(scope, holder)
			case restore == nil && ownsHolder(scope, holder):
				restore = &holder.MachineID
				if err := m.Lock(ctx, *restore); err != nil {
					return err
				}
			default:
				// The identity moves to the code's target or a new machine.
				if err := sc.SetIdentityKey(ctx, holder.MachineID, ""); err != nil {
					return err
				}
			}
		}
		if restore != nil {
			restored, err := m.Restore(ctx, *restore, version, "")
			if err != nil {
				return err
			}
			if !restored {
				// Joined meanwhile: a target code is spent, a held identity
				// is the issuer's joined machine.
				if pair.Target != nil {
					return ErrInvalidPairing
				}
				return teamMachineActive(scope, holder)
			}
			if err := sc.SetRegistration(ctx, *restore, scope.TeamID, scope.IssuerUserID); err != nil {
				return err
			}
			cur, err := m.Get(ctx, *restore)
			if err != nil {
				return err
			}
			g.MachineID, g.Label, g.Restored = cur.ID, cur.Label, true
			if pair.Label != "" && pair.Label != cur.Label {
				g.Label = pair.Label
				if err := m.SetLabel(ctx, g.MachineID, g.Label); err != nil {
					return err
				}
			}
		} else {
			g.Label = pair.Label
			if g.Label == "" {
				g.Label = label
			}
			if g.MachineID, err = addTeamMachine(ctx, tx, scope, g.Label, version); err != nil {
				return err
			}
		}
		if g.Label == "" {
			g.Label = "Machine " + strconv.FormatInt(g.MachineID, 10)
			if err := m.SetLabel(ctx, g.MachineID, g.Label); err != nil {
				return err
			}
		}
		// Redeem before taking the identity: a concurrent redemption of the
		// code waits here and fails as ErrInvalidPairing.
		redeemed, err := m.MarkRedeemed(ctx, id, g.MachineID)
		if err != nil {
			return err
		}
		if !redeemed {
			return ErrInvalidPairing
		}
		if fingerprint != "" {
			if err := sc.SetIdentityKey(ctx, g.MachineID, fingerprint); err != nil {
				return err
			}
		}
		tokenID, err = m.InsertToken(ctx, g.MachineID, tokenHash)
		return err
	})
	if err != nil {
		return MachineGrant{}, err
	}
	g.Token = formatSecret(MachineTokenPrefix, tokenID, tokenSecret)
	return g, nil
}

// redeemTeamKey is a Teams join with an enrollment key (redeemKey within
// one team). The key must be usable, its secret match, and its issuer still
// an active member of its team (ErrInvalidEnrollmentKey otherwise). The
// fingerprint is looked up among the team's identity keys only. A removed
// holder the issuer owns is restored; a removed holder of someone else loses
// the identity to a new machine. A joined holder the issuer owns whose
// worker is not live gets a new token (ADR 0034); any other joined holder is
// 409 machine_active. A new machine uses the key once.
func (s *Store) redeemTeamKey(ctx context.Context, id int64, secret string, j JoinRequest) (MachineGrant, error) {
	label, fingerprint, version, tokenSecret, tokenHash, err := joinInputs(j)
	if err != nil {
		return MachineGrant{}, err
	}
	live := j.Live
	if live == nil {
		live = func(int64) bool { return false }
	}
	var g MachineGrant
	var tokenID int64
	err = s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		g, tokenID = MachineGrant{}, 0
		m, sc := tx.Machines(), tx.Scopes()
		k, err := m.UsableEnrollmentKey(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return ErrInvalidEnrollmentKey
		}
		if err != nil {
			return err
		}
		if !secretMatches(k.Hash, secret) {
			return ErrInvalidEnrollmentKey
		}
		scope, ok, err := joinIssuer(ctx, tx, sc.EnrollmentKeyScope, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalidEnrollmentKey
		}
		var holder store.IdentityHolder
		known := false
		if fingerprint != "" {
			holder, err = sc.RegistrationByIdentity(ctx, scope.TeamID, fingerprint)
			switch {
			case errors.Is(err, ErrNotFound):
			case err != nil:
				return err
			default:
				known = true
			}
		}
		owned := known && ownsHolder(scope, holder)
		switch {
		case owned && holder.Removed:
			if err := m.Lock(ctx, holder.MachineID); err != nil {
				return err
			}
			restored, err := m.Restore(ctx, holder.MachineID, version, "")
			if err != nil {
				return err
			}
			if !restored {
				return keyMachineActive(holder.Label)
			}
			if err := sc.SetRegistration(ctx, holder.MachineID, scope.TeamID, scope.IssuerUserID); err != nil {
				return err
			}
			g.MachineID, g.Label, g.Restored = holder.MachineID, holder.Label, true
		case owned:
			if live(holder.MachineID) {
				return keyMachineActive(holder.Label)
			}
			if err := m.Lock(ctx, holder.MachineID); err != nil {
				return err
			}
			if err := m.DeleteTokens(ctx, holder.MachineID); err != nil {
				return err
			}
			if err := m.Touch(ctx, holder.MachineID, time.Now(), version, ""); err != nil {
				return err
			}
			g.MachineID, g.Label, g.Rotated = holder.MachineID, holder.Label, true
		case known && !holder.Removed:
			return teamMachineActive(scope, holder)
		default:
			if known {
				// Someone else's removed registration: the identity moves to
				// the new machine, the row stays theirs.
				if err := sc.SetIdentityKey(ctx, holder.MachineID, ""); err != nil {
					return err
				}
			}
			used, err := m.UseEnrollmentKey(ctx, id, true)
			if err != nil {
				return err
			}
			if !used {
				return &ConflictError{Code: "enrollment_key_used_up", Msg: "This enrollment key has added as many machines as it allows. Create a new key, or remove the limit on a new one."}
			}
			g.Label = label
			if g.MachineID, err = addTeamMachine(ctx, tx, scope, g.Label, version); err != nil {
				return err
			}
			if k.UpdatePolicy != "" {
				if _, err := m.SetUpdatePolicy(ctx, g.MachineID, k.UpdatePolicy); err != nil {
					return err
				}
			}
			if fingerprint != "" {
				if err := sc.SetIdentityKey(ctx, g.MachineID, fingerprint); err != nil {
					return err
				}
			}
		}
		if g.Restored || g.Rotated {
			if _, err := m.UseEnrollmentKey(ctx, id, false); err != nil {
				return err
			}
		}
		if g.Label == "" {
			g.Label = "Machine " + strconv.FormatInt(g.MachineID, 10)
			if err := m.SetLabel(ctx, g.MachineID, g.Label); err != nil {
				return err
			}
		}
		tokenID, err = m.InsertToken(ctx, g.MachineID, tokenHash)
		return err
	})
	if err != nil {
		return MachineGrant{}, err
	}
	g.Token = formatSecret(MachineTokenPrefix, tokenID, tokenSecret)
	return g, nil
}
