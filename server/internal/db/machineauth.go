package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Machine credentials (docs/api.md "Machines"). A pairing code adds a
// remote machine once; the machine token it yields is that machine's
// worker credential on /api/worker/*. Both are selector.verifier values:
// prefix, row id, "_", random secret. Only the secret's SHA-256 is stored,
// and it is compared in constant time (secretMatches).
const (
	// MachineTokenPrefix starts every machine token.
	MachineTokenPrefix = "stage_mt_"
	pairingCodePrefix  = "stage_pc_"
	tokenSecretBytes   = 32
	pairingSecretBytes = 20
	// PairingTTL is how long a pairing code can be redeemed.
	PairingTTL = 10 * time.Minute
	// pairingKeep is how long used or expired codes stay before pruning.
	pairingKeep = 24 * time.Hour
	// MaxMachineLabel caps a machine label, in characters.
	MaxMachineLabel = 100
)

var (
	// ErrInvalidPairing: the code is unknown, wrong, used or expired. The
	// cases are indistinguishable on purpose.
	ErrInvalidPairing = errors.New("invalid or expired pairing code")
	// ErrInvalidMachineToken: the token is malformed, wrong, or its machine
	// was removed.
	ErrInvalidMachineToken = errors.New("invalid or revoked machine token")
)

var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newSecret is n random bytes, base32 (lowercase, unpadded), and its hash.
func newSecret(n int) (string, []byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	s := strings.ToLower(secretEncoding.EncodeToString(b))
	h := sha256.Sum256([]byte(s))
	return s, h[:], nil
}

func formatSecret(prefix string, id int64, secret string) string {
	return prefix + strconv.FormatInt(id, 10) + "_" + secret
}

// parseSecret splits prefix<id>_<secret>.
func parseSecret(prefix, v string) (int64, string, bool) {
	rest, ok := strings.CutPrefix(v, prefix)
	if !ok {
		return 0, "", false
	}
	idText, secret, ok := strings.Cut(rest, "_")
	if !ok || secret == "" {
		return 0, "", false
	}
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, secret, true
}

// secretMatches compares secret's hash with the stored hash in constant
// time.
func secretMatches(stored []byte, secret string) bool {
	h := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(stored, h[:]) == 1
}

// IsMachineToken reports whether v has the machine token form (not whether
// it is valid).
func IsMachineToken(v string) bool { return strings.HasPrefix(v, MachineTokenPrefix) }

// machineLabel trims and checks a label ("" allowed when optional).
func machineLabel(label string, optional bool) (string, error) {
	label = strings.TrimSpace(label)
	switch {
	case label == "" && !optional:
		return "", Invalid("A machine needs a name.")
	case utf8.RuneCountInString(label) > MaxMachineLabel:
		return "", Invalid("A machine name can be at most %d characters.", MaxMachineLabel)
	}
	return label, nil
}

// Pairing is a new one-time pairing code. Code is shown once and never
// stored.
type Pairing struct {
	ID        int64
	Code      string
	Label     string
	ExpiresAt time.Time
}

// CreatePairing creates a pairing code valid for PairingTTL, created by the
// acting user. label (optional) names the machine it adds. Codes used or
// expired over a day ago are pruned.
func (s *Store) CreatePairing(ctx context.Context, label string) (Pairing, error) {
	return s.createPairing(ctx, label, nil, nil)
}

// CreateRepairing creates a pairing code that brings removed machine back
// on join, with its id, tasks and retired connections (ADR 0032). label
// (optional) renames it. A machine not removed is 409 machine_active: remove
// it first.
func (s *Store) CreateRepairing(ctx context.Context, machine int64, label string) (Pairing, error) {
	return s.createPairing(ctx, label, &machine, nil)
}

// createPairing creates a code; scope (nil: a legacy code of the acting
// user) is a Teams code's team and issuer (CreateTeamPairing).
func (s *Store) createPairing(ctx context.Context, label string, target *int64, scope *JoinScope) (Pairing, error) {
	label, err := machineLabel(label, true)
	if err != nil {
		return Pairing{}, err
	}
	secret, hash, err := newSecret(pairingSecretBytes)
	if err != nil {
		return Pairing{}, err
	}
	now := time.Now()
	p := Pairing{Label: label, ExpiresAt: now.Add(PairingTTL).UTC().Truncate(time.Microsecond)}
	err = s.e.Write(ctx, func(tx store.Tx) error {
		createdBy := ActingUser(ctx)
		if scope != nil {
			createdBy = scope.IssuerUserID
			if err := issuerMayCreate(ctx, tx, *scope); err != nil {
				return err
			}
		}
		switch {
		case target != nil && scope != nil:
			if err := teamTarget(ctx, tx, *scope, *target); err != nil {
				return err
			}
		case target != nil:
			if err := removedTarget(ctx, tx, *target); err != nil {
				return err
			}
		}
		if err := tx.Machines().PrunePairings(ctx, now.Add(-pairingKeep)); err != nil {
			return err
		}
		p.ID, err = tx.Machines().InsertPairing(ctx, hash, label, createdBy, p.ExpiresAt, target)
		if err != nil || scope == nil {
			return err
		}
		return tx.Scopes().SetPairingScope(ctx, p.ID, *scope)
	})
	if err != nil {
		return Pairing{}, err
	}
	p.Code = formatSecret(pairingCodePrefix, p.ID, secret)
	return p, nil
}

// PairingState is where a pairing code stands: waiting (redeemable),
// joined (redeemed; MachineID is the machine it added) or expired.
type PairingState struct {
	ID        int64
	State     string
	ExpiresAt time.Time
	MachineID *int64
}

// PairingStatus reads a pairing code's state by its id (ErrNotFound when
// unknown, revoked or pruned). It never reveals the code.
func (s *Store) PairingStatus(ctx context.Context, id int64) (PairingState, error) {
	return s.pairingStatus(ctx, id, nil)
}

// pairingStatus is PairingStatus; scope (nil: any code) limits it to codes
// of that team and issuer (TeamPairingStatus).
func (s *Store) pairingStatus(ctx context.Context, id int64, scope *JoinScope) (PairingState, error) {
	row, err := read(ctx, s, func(tx store.Tx) (store.PairingRow, error) {
		if err := pairingInScope(ctx, tx, id, scope); err != nil {
			return store.PairingRow{}, err
		}
		return tx.Machines().Pairing(ctx, id)
	})
	if err != nil {
		return PairingState{}, err
	}
	p := PairingState{ID: id, ExpiresAt: row.ExpiresAt, MachineID: row.MachineID}
	switch {
	case p.MachineID != nil:
		p.State = "joined"
	case row.Live:
		p.State = "waiting"
	default:
		p.State = "expired"
	}
	return p, nil
}

// RevokePairing deletes a pairing code that was not redeemed, so it can no
// longer add a machine (ErrNotFound when unknown; a redeemed code is a
// conflict: remove its machine instead).
func (s *Store) RevokePairing(ctx context.Context, id int64) error {
	return s.revokePairing(ctx, id, nil)
}

// revokePairing is RevokePairing; scope (nil: any code) limits it to codes
// of that team and issuer (RevokeTeamPairing).
func (s *Store) revokePairing(ctx context.Context, id int64, scope *JoinScope) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := pairingInScope(ctx, tx, id, scope); err != nil {
			return err
		}
		row, err := tx.Machines().Pairing(ctx, id)
		if err != nil {
			return err
		}
		if row.MachineID != nil {
			return &ConflictError{Msg: "This pairing code already added a machine. Remove the machine instead.", Code: "pairing_redeemed"}
		}
		return tx.Machines().DeleteUnredeemedPairing(ctx, id)
	})
}

// MachineGrant is a redeemed pairing: the new machine and its token. Token
// is shown once and never stored.
type MachineGrant struct {
	MachineID int64
	Label     string
	Token     string
	// Restored: the join brought a removed machine back (its fingerprint
	// or the code's target) instead of adding one.
	Restored bool
	// Rotated: an enrollment key join gave a joined machine whose worker is
	// gone a new token (ADR 0034); its connections stayed active.
	Rotated bool
}

// JoinRequest is a worker's join: a pairing code or an enrollment key (one
// of them), its suggested label, build version and host fingerprint (""
// when the host has none). Live reports whether a machine's worker channel
// is still live; a key join rotates the token of a joined machine only when
// it is not (nil: never live). Shared (a shared server) joins into the
// code's or key's team and issuer (redeemTeamPairing, redeemTeamKey);
// false (personal pairing) keeps the plain join.
type JoinRequest struct {
	Code, Key, Label, Version, Fingerprint string
	Live                                   func(machine int64) bool
	Shared                                 bool
}

// RedeemPairing exchanges a pairing code for a new remote machine and its
// token, once (RedeemJoin without a fingerprint).
func (s *Store) RedeemPairing(ctx context.Context, code, label, version string) (MachineGrant, error) {
	return s.RedeemJoin(ctx, JoinRequest{Code: code, Label: label, Version: version})
}

// machineActive refuses a join for a machine that is still joined.
func machineActive(label string) error {
	return &ConflictError{Code: "machine_active", Msg: fmt.Sprintf("This host is already joined as %s. Remove %s in Machines, or run `stage worker leave` there, then join again.", label, label)}
}

// removedTarget checks that machine can be re-paired: a removed remote
// machine. A joined one is 409 machine_active.
func removedTarget(ctx context.Context, tx store.Tx, machine int64) error {
	if machine == LocalMachine {
		return &ConflictError{Msg: "This computer runs the Stage server and cannot be re-paired.", Code: "local_machine"}
	}
	rs, err := tx.Machines().Removed(ctx, machine)
	if err != nil {
		return err
	}
	if len(rs) == 1 {
		return nil
	}
	m, err := tx.Machines().Get(ctx, machine)
	if err != nil {
		return err
	}
	return &ConflictError{Code: "machine_active", Msg: fmt.Sprintf("%s is still joined. Remove it in Machines first, then re-pair it.", m.Label)}
}

// validFingerprint: a host fingerprint is "" or 64 lowercase hex characters
// (a SHA-256 HMAC).
func validFingerprint(fp string) bool {
	if fp == "" {
		return true
	}
	if len(fp) != 64 {
		return false
	}
	for _, c := range fp {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// RedeemJoin exchanges a pairing code for a machine token, once (ADR 0032).
// A code with a target restores that removed machine. Otherwise a
// fingerprint held by a removed machine restores it, and one held by a
// joined machine is 409 machine_active (remove it first). Otherwise it adds
// a machine named by the pairing's label, else the worker's suggestion, else
// "Machine <id>"; its creator is the code's creator. A restored machine
// keeps its label unless the code names one. Any unusable code is
// ErrInvalidPairing; a refused join leaves the code unredeemed. A join with
// an enrollment key instead follows redeemKey (ADR 0034).
func (s *Store) RedeemJoin(ctx context.Context, j JoinRequest) (MachineGrant, error) {
	code, key := strings.TrimSpace(j.Code), strings.TrimSpace(j.Key)
	switch {
	case code != "" && key != "":
		return MachineGrant{}, Invalid("Send a pairing code or an enrollment key, not both.")
	case key != "":
		return s.redeemKey(ctx, key, j)
	}
	id, secret, ok := parseSecret(pairingCodePrefix, code)
	if !ok {
		return MachineGrant{}, ErrInvalidPairing
	}
	if j.Shared {
		return s.redeemTeamPairing(ctx, id, secret, j)
	}
	label, fingerprint, version, tokenSecret, tokenHash, err := joinInputs(j)
	if err != nil {
		return MachineGrant{}, err
	}
	var g MachineGrant
	var tokenID int64
	err = s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		g, tokenID = MachineGrant{}, 0
		m := tx.Machines()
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
		restore := pair.Target
		if fingerprint != "" {
			owner, err := m.FingerprintOwner(ctx, fingerprint)
			switch {
			case errors.Is(err, ErrNotFound):
			case err != nil:
				return err
			case !owner.Removed:
				return machineActive(owner.Label)
			case restore == nil:
				restore = &owner.ID
			case owner.ID != *restore:
				// The code names another machine: the fingerprint moves to it.
				if err := m.ClearFingerprint(ctx, owner.ID); err != nil {
					return err
				}
			}
		}
		if restore != nil {
			if err := m.Lock(ctx, *restore); err != nil {
				return err
			}
			if err := removedTarget(ctx, tx, *restore); err != nil {
				return err
			}
			if _, err := m.Restore(ctx, *restore, version, fingerprint); err != nil {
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
			if g.MachineID, err = insertMachine(ctx, tx, 0, g.Label, pair.CreatedBy, version, fingerprint); err != nil {
				return err
			}
		}
		if g.Label == "" {
			g.Label = "Machine " + strconv.FormatInt(g.MachineID, 10)
			if err := m.SetLabel(ctx, g.MachineID, g.Label); err != nil {
				return err
			}
		}
		redeemed, err := m.MarkRedeemed(ctx, id, g.MachineID)
		if err != nil {
			return err
		}
		if !redeemed {
			return ErrInvalidPairing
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

// joinInputs checks a join's label and fingerprint and mints its token.
func joinInputs(j JoinRequest) (label, fingerprint, version, tokenSecret string, tokenHash []byte, err error) {
	if label, err = machineLabel(j.Label, true); err != nil {
		return
	}
	fingerprint = strings.TrimSpace(j.Fingerprint)
	if !validFingerprint(fingerprint) {
		err = Invalid("A machine fingerprint is 64 lowercase hex characters.")
		return
	}
	version = strings.TrimSpace(j.Version)
	tokenSecret, tokenHash, err = newSecret(tokenSecretBytes)
	return
}

// AuthenticateMachine is the machine a token belongs to. A malformed or
// wrong token, or one whose machine was removed, is ErrInvalidMachineToken.
func (s *Store) AuthenticateMachine(ctx context.Context, token string) (int64, error) {
	id, secret, ok := parseSecret(MachineTokenPrefix, token)
	if !ok {
		return 0, ErrInvalidMachineToken
	}
	var machine int64
	var stored []byte
	err := s.e.Read(ctx, func(tx store.Tx) error {
		var err error
		machine, stored, err = tx.Machines().Token(ctx, id)
		return err
	})
	if errors.Is(err, ErrNotFound) {
		return 0, ErrInvalidMachineToken
	}
	if err != nil {
		return 0, err
	}
	if !secretMatches(stored, secret) {
		return 0, ErrInvalidMachineToken
	}
	return machine, nil
}

// Machine OS values (machines.os, ADR 0032); "" is unknown.
const (
	OSMacOS = "macos"
	OSLinux = "linux"
	OSOther = "other"
)

// SetMachineOS records the OS a machine reports (macos, linux or other).
// It reports whether the stored OS changed; a removed machine is left alone.
func (s *Store) SetMachineOS(ctx context.Context, id int64, os string) (bool, error) {
	switch os {
	case OSMacOS, OSLinux, OSOther:
	default:
		return false, Invalid("A machine OS is macos, linux or other.")
	}
	return write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetOS(ctx, id, os) })
}

// machineFormFactors are the form factors a machine reports or its owner
// picks (machines.form_factor, ADR 0032); "" is unknown.
var machineFormFactors = []string{"laptop", "desktop", "server"}

// SetMachineFormFactor records the form factor a machine reports. It reports
// whether the stored one changed; a removed machine is left alone.
func (s *Store) SetMachineFormFactor(ctx context.Context, id int64, formFactor string) (bool, error) {
	if !slices.Contains(machineFormFactors, formFactor) {
		return false, Invalid("A machine form factor is laptop, desktop or server.")
	}
	return write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetFormFactor(ctx, id, formFactor) })
}

// validDistro is an os-release ID (os-release(5)).
var validDistro = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

// SetMachineDistro records the Linux distribution a machine reports, as its
// os-release ID. Any ID is stored, with or without an icon of its own. It
// reports whether the stored one changed; a removed machine is left alone.
func (s *Store) SetMachineDistro(ctx context.Context, id int64, distro string) (bool, error) {
	if !validDistro.MatchString(distro) {
		return false, Invalid("A machine distro is an os-release ID.")
	}
	return write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetDistro(ctx, id, distro) })
}

// The icons migration 0093 allows: machineDistroIcons and the other operating
// systems, then machineFormFactors. Their shapes are the app's (DESIGN.md).
var (
	machineDistroIcons = []string{"arch", "debian", "ubuntu"}
	machineIcons       = slices.Concat([]string{"macos"}, machineDistroIcons, []string{"windows"}, machineFormFactors)
)

// MachineIcon is the icon a machine shows: the owner's choice, else its
// operating system when it has an icon, else its form factor ("" unknown).
func MachineIcon(m MachineInfo) string {
	switch {
	case m.IconOverride != "":
		return m.IconOverride
	case m.OS == OSMacOS:
		return "macos"
	case m.OS == OSLinux && slices.Contains(machineDistroIcons, m.Distro):
		return m.Distro
	}
	return m.FormFactor
}

// MachineFormFactorOverride is the owner's icon when it is a form factor,
// else "".
func MachineFormFactorOverride(m MachineInfo) string {
	if slices.Contains(machineFormFactors, m.IconOverride) {
		return m.IconOverride
	}
	return ""
}

// SetMachineIcon overrides a machine's icon. "auto" picks it from what the
// machine reports again.
func (s *Store) SetMachineIcon(ctx context.Context, id int64, icon string) error {
	if icon == "auto" {
		icon = ""
	} else if !slices.Contains(machineIcons, icon) {
		return Invalid("A machine icon must be %s or auto.", strings.Join(machineIcons, ", "))
	}
	set, err := write(ctx, s, func(tx store.Tx) (bool, error) {
		return tx.Machines().SetIconOverride(ctx, id, icon)
	})
	if err == nil && !set {
		return ErrNotFound
	}
	return err
}

// MaxRunLimit bounds a machine's run limit.
const MaxRunLimit = 1000

// SetMachineRunLimit sets how many runs hold back Auto starts on a machine
// (nil: no limit, ADR 0040).
func (s *Store) SetMachineRunLimit(ctx context.Context, id int64, limit *int) error {
	if limit != nil && (*limit < 1 || *limit > MaxRunLimit) {
		return Invalid("A run limit must be 1 to %d, or null for no limit.", MaxRunLimit)
	}
	set, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetRunLimit(ctx, id, limit) })
	if err == nil && !set {
		return ErrNotFound
	}
	return err
}

// SetMachineFormFactorOverride sets the icon to a form factor, or "auto".
func (s *Store) SetMachineFormFactorOverride(ctx context.Context, id int64, formFactor string) error {
	if formFactor != "auto" && !slices.Contains(machineFormFactors, formFactor) {
		return Invalid("A machine form factor must be laptop, desktop, server or auto.")
	}
	return s.SetMachineIcon(ctx, id, formFactor)
}

// RemovedMachine is a removed remote machine a pairing code can re-pair.
type RemovedMachine = store.RemovedMachine

// ListRemovedMachines lists removed remote machines, most recently removed
// first.
func (s *Store) ListRemovedMachines(ctx context.Context) ([]RemovedMachine, error) {
	return read(ctx, s, func(tx store.Tx) ([]RemovedMachine, error) { return tx.Machines().Removed(ctx, 0) })
}

// TouchMachine records that a remote machine's worker was heard from at
// at (never moving last_seen_at back) and, when not empty, the build it
// runs and its Stage CLI name. Removed machines and the local machine are
// left alone.
func (s *Store) TouchMachine(ctx context.Context, id int64, at time.Time, version, cli string) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		return tx.Machines().Touch(ctx, id, at, strings.TrimSpace(version), strings.TrimSpace(cli))
	})
}

type (
	MachineInfo       = store.MachineInfo
	MachineConnection = store.MachineConnection
)

// ListMachines lists machines not removed, local first.
func (s *Store) ListMachines(ctx context.Context) ([]MachineInfo, error) {
	return read(ctx, s, func(tx store.Tx) ([]MachineInfo, error) { return tx.Machines().List(ctx, 0) })
}

// GetMachineInfo reads a machine not removed (ErrNotFound otherwise).
func (s *Store) GetMachineInfo(ctx context.Context, id int64) (MachineInfo, error) {
	ms, err := read(ctx, s, func(tx store.Tx) ([]MachineInfo, error) { return tx.Machines().List(ctx, id) })
	if err != nil {
		return MachineInfo{}, err
	}
	if len(ms) == 0 {
		return MachineInfo{}, ErrNotFound
	}
	return ms[0], nil
}

// SetDefaultLocalLabel names the local machine only while its label is
// unset (empty, migration 0022); a name the user gave is kept. It reports
// whether it set the label.
func (s *Store) SetDefaultLocalLabel(ctx context.Context, label string) (bool, error) {
	label, err := machineLabel(label, false)
	if err != nil {
		return false, err
	}
	return write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetLabelIfEmpty(ctx, LocalMachine, label) })
}

// RenameMachine sets a machine's label.
func (s *Store) RenameMachine(ctx context.Context, id int64, label string) error {
	label, err := machineLabel(label, false)
	if err != nil {
		return err
	}
	renamed, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().Rename(ctx, id, label) })
	if err == nil && !renamed {
		err = ErrNotFound
	}
	return err
}

// Worker update policies (machines.update_policy, migration 0058).
const (
	UpdatePolicyOff    = "off"    // never update
	UpdatePolicyNotify = "notify" // report an available update
	UpdatePolicyAuto   = "auto"   // the worker updates itself (default)
)

// SetMachineUpdatePolicy sets a machine's worker update policy (an
// UpdatePolicy* value; ErrNotFound when the machine is unknown or removed).
func (s *Store) SetMachineUpdatePolicy(ctx context.Context, id int64, policy string) error {
	switch policy {
	case UpdatePolicyOff, UpdatePolicyNotify, UpdatePolicyAuto:
	default:
		return Invalid("An update policy must be %s, %s or %s.", UpdatePolicyOff, UpdatePolicyNotify, UpdatePolicyAuto)
	}
	set, err := write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetUpdatePolicy(ctx, id, policy) })
	if err == nil && !set {
		err = ErrNotFound
	}
	return err
}

// SetMachineUpdateAlert records target as the update the machine's owner is
// told about ("": none pending) and reports whether it is new.
func (s *Store) SetMachineUpdateAlert(ctx context.Context, id int64, target string) (bool, error) {
	return write(ctx, s, func(tx store.Tx) (bool, error) { return tx.Machines().SetUpdateAlert(ctx, id, target) })
}

// RemoveMachine removes a remote machine: its token is revoked and its
// active connections retire as history, under the rules of a replaced
// instance (a connection nothing references is deleted). Unlaunched tasks
// and schedules stay on the retired connections. The row stays, hidden, so
// history keeps its label. The local machine cannot be removed (409
// local_machine).
func (s *Store) RemoveMachine(ctx context.Context, id int64) error {
	if id == LocalMachine {
		return &ConflictError{Msg: "This computer runs the Stage server and cannot be removed.", Code: "local_machine"}
	}
	err := s.writeConnectionIdentity(ctx, func(tx store.Tx) error {
		removed, err := tx.Machines().MarkRemoved(ctx, id)
		if err != nil {
			return err
		}
		if !removed {
			return ErrNotFound
		}
		if err := tx.Machines().DeleteTokens(ctx, id); err != nil {
			return err
		}
		if err := tx.Instructions().ForgetMachine(ctx, id); err != nil {
			return err
		}
		if err := tx.Skills().ForgetMachine(ctx, id); err != nil {
			return err
		}
		c := tx.Connections()
		ids, err := c.ActiveOnMachine(ctx, id)
		if err != nil {
			return err
		}
		for _, conn := range ids {
			referenced, err := connectionReferenced(ctx, tx, conn)
			if err != nil {
				return err
			}
			if !referenced {
				if err := c.Delete(ctx, conn); err != nil {
					return err
				}
				continue
			}
			if err := c.Retire(ctx, conn); err != nil {
				return err
			}
			if err := c.ClearDefault(ctx, conn); err != nil {
				return err
			}
		}
		return nil
	})
	s.dropConnections()
	return err
}

// connectionReferenced: relations (HasRelations) or unlaunched tasks and
// schedules point at the connection, so it must stay as history.
func connectionReferenced(ctx context.Context, tx store.Tx, id int64) (bool, error) {
	related, err := tx.Connections().HasRelations(ctx, id)
	if err != nil || related {
		return related, err
	}
	return tx.Connections().HasWork(ctx, id)
}

// MachineTokenID identifies the row to recheck after authentication.
// The number alone grants no access.
func MachineTokenID(token string) int64 {
	id, _, _ := parseSecret(MachineTokenPrefix, token)
	return id
}
