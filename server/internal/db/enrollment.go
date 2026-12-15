package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Enrollment keys (ADR 0034, docs/api.md "Enrollment keys"): reusable
// credentials that join unattended workers. A key is
// stage_ek_<id>_<secret>; only the secret's SHA-256 is stored. A join with a
// key adds a machine (one use), restores the removed machine its fingerprint
// names, or gives a new token to the joined machine its fingerprint names
// when that machine's worker is gone (both free).
const (
	enrollmentKeyPrefix   = "stage_ek_"
	enrollmentSecretBytes = 32
	// MaxEnrollmentKeyLabel caps an enrollment key's label, in characters.
	MaxEnrollmentKeyLabel = 100
)

// ErrInvalidEnrollmentKey: the key is malformed, unknown, wrong, revoked or
// expired. The cases are indistinguishable on purpose.
var ErrInvalidEnrollmentKey = errors.New("invalid, revoked or expired enrollment key")

// EnrollmentKey is a stored enrollment key, never its secret.
type EnrollmentKey = store.EnrollmentKeyRow

// NewEnrollmentKey is a created key; Key is shown once and never stored.
type NewEnrollmentKey struct {
	EnrollmentKey
	Key string
}

// EnrollmentKeyInput creates a key. ExpiresAt nil never expires; MaxUses
// nil adds any number of machines; UpdatePolicy "" keeps the default for the
// machines it adds.
type EnrollmentKeyInput struct {
	Label        string
	ExpiresAt    *time.Time
	MaxUses      *int64
	UpdatePolicy string
}

// IsEnrollmentKey reports whether v has the enrollment key form (not
// whether it is valid).
func IsEnrollmentKey(v string) bool { return strings.HasPrefix(v, enrollmentKeyPrefix) }

// CreateEnrollmentKey creates a key, created by the acting user.
func (s *Store) CreateEnrollmentKey(ctx context.Context, in EnrollmentKeyInput) (NewEnrollmentKey, error) {
	return s.createEnrollmentKey(ctx, in, nil)
}

// createEnrollmentKey creates a key; scope (nil: a legacy key of the acting
// user) is a Teams key's team and issuer (CreateTeamEnrollmentKey).
func (s *Store) createEnrollmentKey(ctx context.Context, in EnrollmentKeyInput, scope *JoinScope) (NewEnrollmentKey, error) {
	label := strings.TrimSpace(in.Label)
	if utf8.RuneCountInString(label) > MaxEnrollmentKeyLabel {
		return NewEnrollmentKey{}, Invalid("An enrollment key name can be at most %d characters.", MaxEnrollmentKeyLabel)
	}
	var expires *time.Time
	if in.ExpiresAt != nil {
		t := in.ExpiresAt.UTC().Truncate(time.Microsecond)
		if !t.After(time.Now()) {
			return NewEnrollmentKey{}, Invalid("An enrollment key must expire in the future.")
		}
		expires = &t
	}
	if in.MaxUses != nil && *in.MaxUses <= 0 {
		return NewEnrollmentKey{}, Invalid("An enrollment key's maximum uses must be at least 1.")
	}
	switch in.UpdatePolicy {
	case "", UpdatePolicyOff, UpdatePolicyNotify, UpdatePolicyAuto:
	default:
		return NewEnrollmentKey{}, Invalid("An update policy must be %s, %s or %s.", UpdatePolicyOff, UpdatePolicyNotify, UpdatePolicyAuto)
	}
	secret, hash, err := newSecret(enrollmentSecretBytes)
	if err != nil {
		return NewEnrollmentKey{}, err
	}
	var k EnrollmentKey
	err = s.e.Write(ctx, func(tx store.Tx) error {
		m := tx.Machines()
		createdBy := ActingUser(ctx)
		if scope != nil {
			createdBy = scope.IssuerUserID
			if err := issuerMayCreate(ctx, tx, *scope); err != nil {
				return err
			}
		}
		id, err := m.InsertEnrollmentKey(ctx, hash, label, createdBy, expires, in.MaxUses, in.UpdatePolicy)
		if err != nil {
			return err
		}
		if scope != nil {
			if err := tx.Scopes().SetEnrollmentKeyScope(ctx, id, *scope); err != nil {
				return err
			}
		}
		ks, err := m.EnrollmentKeys(ctx, id)
		if err != nil {
			return err
		}
		if len(ks) != 1 {
			return fmt.Errorf("enrollment key %d: read back %d rows", id, len(ks))
		}
		k = ks[0]
		return nil
	})
	if err != nil {
		return NewEnrollmentKey{}, err
	}
	return NewEnrollmentKey{EnrollmentKey: k, Key: formatSecret(enrollmentKeyPrefix, k.ID, secret)}, nil
}

// ListEnrollmentKeys lists enrollment keys, newest first.
func (s *Store) ListEnrollmentKeys(ctx context.Context) ([]EnrollmentKey, error) {
	return read(ctx, s, func(tx store.Tx) ([]EnrollmentKey, error) { return tx.Machines().EnrollmentKeys(ctx, 0) })
}

// RevokeEnrollmentKey deletes a key: it can no longer join a machine.
// Machines it joined keep their own tokens (ErrNotFound when unknown).
func (s *Store) RevokeEnrollmentKey(ctx context.Context, id int64) error {
	deleted, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().DeleteEnrollmentKey(ctx, id) })
	if err == nil && !deleted {
		err = ErrNotFound
	}
	return err
}

// keyMachineActive refuses a key join for a machine whose worker is still
// connected; the worker retries until that channel ends.
func keyMachineActive(label string) error {
	return &ConflictError{Code: "machine_active", Msg: fmt.Sprintf("%s is joined and its worker is still connected. A second worker with this identity cannot take it over; stop the other worker, or give this one another --id.", label)}
}

// redeemKey is a join with an enrollment key (ADR 0034). A fingerprint held
// by a removed machine restores it; one held by a joined machine whose
// worker channel is not live gives it a new token (the old one is revoked,
// its connections stay active); one held by a machine still connected is
// 409 machine_active. Otherwise it adds a machine named by the worker's
// suggestion, else "Machine <id>", created by the key's creator, with the
// key's update policy, and uses the key once (409 enrollment_key_used_up
// when none are left).
func (s *Store) redeemKey(ctx context.Context, key string, j JoinRequest) (MachineGrant, error) {
	id, secret, ok := parseSecret(enrollmentKeyPrefix, key)
	if !ok {
		return MachineGrant{}, ErrInvalidEnrollmentKey
	}
	if j.Shared {
		return s.redeemTeamKey(ctx, id, secret, j)
	}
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
		m := tx.Machines()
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
		var owner store.FingerprintOwner
		known := false
		if fingerprint != "" {
			owner, err = m.FingerprintOwner(ctx, fingerprint)
			switch {
			case errors.Is(err, ErrNotFound):
			case err != nil:
				return err
			default:
				known = true
			}
		}
		switch {
		case known && owner.Removed:
			if err := m.Lock(ctx, owner.ID); err != nil {
				return err
			}
			restored, err := m.Restore(ctx, owner.ID, version, fingerprint)
			if err != nil {
				return err
			}
			if !restored {
				return keyMachineActive(owner.Label)
			}
			g.MachineID, g.Label, g.Restored = owner.ID, owner.Label, true
		case known:
			if live(owner.ID) {
				return keyMachineActive(owner.Label)
			}
			if err := m.Lock(ctx, owner.ID); err != nil {
				return err
			}
			if err := m.DeleteTokens(ctx, owner.ID); err != nil {
				return err
			}
			if err := m.Touch(ctx, owner.ID, time.Now(), version, ""); err != nil {
				return err
			}
			g.MachineID, g.Label, g.Rotated = owner.ID, owner.Label, true
		default:
			used, err := m.UseEnrollmentKey(ctx, id, true)
			if err != nil {
				return err
			}
			if !used {
				return &ConflictError{Code: "enrollment_key_used_up", Msg: "This enrollment key has added as many machines as it allows. Create a new key, or remove the limit on a new one."}
			}
			g.Label = label
			if g.MachineID, err = insertMachine(ctx, tx, 0, g.Label, k.CreatedBy, version, fingerprint); err != nil {
				return err
			}
			if k.UpdatePolicy != "" {
				if _, err := m.SetUpdatePolicy(ctx, g.MachineID, k.UpdatePolicy); err != nil {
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
