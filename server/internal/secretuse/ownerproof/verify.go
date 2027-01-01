package ownerproof

import (
	"encoding/json"
	"path"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/secretuse"
)

// Access is rebuilt from the admitted browser and current server facts on
// both calls. Never decode it or the reviewed transaction from the client.
type Access struct {
	Mode        contract.AccessMode
	Origin      string
	Credential  principal.Credential
	Memberships []principal.Membership
	Work        principal.Work
	Destination principal.Destination
	Run         db.SecretRun
	Attempt     contract.Attempt
}

type Operation string

const (
	SupplyOnly Operation = "supply-only"
	Use        Operation = "use"
	Save       Operation = "save"
	Replace    Operation = "replace"
	Delete     Operation = "delete"
)

// Transaction is the exact server review. An existing saved entry always
// requires both an opaque ID and its current version. Only Use can run.
type Transaction struct {
	Review       secretuse.Review
	Revision     uuid.UUID
	Operation    Operation
	Allow        bool // Bind the choice as well as the operation.
	EntryID      string
	EntryVersion int64
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

func (t Transaction) valid() bool {
	r := t.Review
	if !validID(r.Decision) || t.Revision == uuid.Nil || !validID(r.Receipt.Ref) || r.Key == "" || r.Reason == "" {
		return false
	}
	existing := t.EntryID != "" && t.EntryVersion > 0
	absent := t.EntryID == "" && t.EntryVersion == 0
	if t.Operation == Use {
		return (r.Receipt.State == secretuse.Pending && (absent || existing) ||
			r.Receipt.State == secretuse.Approval && absent) &&
			r.Command != nil && path.IsAbs(r.Command.Executable) && path.IsAbs(r.Command.Dir)
	}
	if r.Command != nil || r.Receipt.State != secretuse.Pending {
		return false
	}
	switch t.Operation {
	case SupplyOnly, Save:
		return absent
	case Replace, Delete:
		return existing
	}
	return false
}

func (p Pin) admits(a Access, s secretuse.Scope) bool {
	id := a.Attempt.LiveIdentity()
	run := a.Run
	if run.Binding == uuid.Nil || run.Installation != s.Installation || run.Owner != s.Owner ||
		run.TaskID != s.TaskID || run.Attempt != s.Attempt || run.ProjectID != s.ProjectID ||
		run.Session != s.Session || run.Registration != s.Registration ||
		run.Registration != a.Destination.Registration.Device || run.AttemptRevision != a.Attempt.Revision ||
		a.Attempt.Phase != "confirmed" || a.Attempt.Stop.Disposition == db.DispositionStop {
		return false
	}
	if a.Mode != contract.AccessClaimed || a.Origin != p.Origin || a.Credential.Audience != principal.AudienceBrowser ||
		s.Installation != p.Installation || s.Owner.TeamID != p.TeamID || s.Owner.InitiatorUserID != p.AccountID ||
		id == nil || *id != s.Owner || id.Kind != db.InitiatorUser ||
		s.TaskID <= 0 || s.TaskID != a.Attempt.TaskID || s.Attempt <= 0 || s.Attempt != a.Attempt.Number ||
		s.ProjectID <= 0 || s.Registration == "" || s.Sandbox == "" ||
		s.Session.ExternalSessionID == "" || s.Session.ConnectionID != int64(a.Destination.Connection.ID) {
		return false
	}
	scope, err := principal.HumanScope(a.Credential, principal.TeamID(p.TeamID), a.Memberships)
	live := principal.Run{
		Installation: principal.InstallationID(p.Installation), Team: principal.TeamID(p.TeamID),
		Initiator: principal.AccountID(p.AccountID), Registration: a.Destination.Registration,
	}
	return err == nil && principal.CanInteractLive(scope, live, a.Work) == nil &&
		principal.CanUseDestination(scope, a.Destination) == nil
}

// Verifier operates on public metadata and an assertion only. Begin returns
// WebAuthn options. Verify a fresh review before calling
// SecretUseStore.Decide with those exact IDs. Never retry a success.
type Verifier interface {
	Begin(Access, Transaction) (json.RawMessage, error)
	Verify(Access, Transaction, []byte) error
	Revoke()
}

type verifier struct {
	mu        sync.Mutex
	pin       Pin
	rp        *webauthn.WebAuthn
	user      owner
	decisions map[string]decision
}

type decision struct {
	transaction Transaction
	run         db.SecretRun
	machine     principal.MachineID
	session     *webauthn.SessionData
	spent       bool
}

func (v *verifier) Revoke() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.decisions = nil
}

// Keep the challenge and its immutable review together on the server.
// Reissuing replaces the earlier challenge. Keep successful decisions until
// their non-sliding request deadline, even on uncertain downstream failure.
func (v *verifier) Begin(a Access, t Transaction) (json.RawMessage, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := &t.Review
	now := time.Now()
	end := r.Receipt.Expires
	if v.decisions == nil || !t.valid() || !v.pin.admits(a, r.Scope) ||
		!now.Before(end) || end.After(now.Add(10*time.Minute)) {
		return nil, ErrDenied
	}
	for id, d := range v.decisions {
		if !now.Before(d.transaction.Review.Receipt.Expires) {
			delete(v.decisions, id)
		}
	}
	if d, ok := v.decisions[r.Receipt.Ref]; ok {
		// Receipt revisions are opaque UUIDs. The only forward step
		// is a distinct command approval after a verified supply.
		prev := d.transaction
		retry := !d.spent && reflect.DeepEqual(prev, t)
		proposal := d.spent && prev.Allow && prev.Operation == SupplyOnly && r.Receipt.State == secretuse.Approval &&
			t.Revision != prev.Revision && r.Decision != prev.Review.Decision &&
			r.Scope == prev.Review.Scope && r.Key == prev.Review.Key && r.Reason == prev.Review.Reason &&
			r.Receipt.Expires.Equal(prev.Review.Receipt.Expires)
		if d.run != a.Run || d.machine != a.Destination.Registration.Machine || !retry && !proposal {
			return nil, ErrDenied
		}
	} else if r.Receipt.State == secretuse.Approval || len(v.decisions) >= 128 {
		return nil, ErrDenied
	}
	options, session, err := v.rp.BeginLogin(v.user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, ErrDenied
	}
	session.Expires = now.Add(time.Minute)
	if end.Before(session.Expires) {
		session.Expires = end
	}
	options.Response.Timeout = int(session.Expires.Sub(now).Milliseconds())
	payload, err := json.Marshal(options)
	if err != nil {
		return nil, ErrDenied
	}
	if r.Command != nil {
		command := *r.Command
		command.Args = slices.Clone(command.Args)
		r.Command = &command
	}
	v.decisions[r.Receipt.Ref] = decision{transaction: t, run: a.Run, machine: a.Destination.Registration.Machine, session: session}
	return payload, nil
}

func (v *verifier) Verify(a Access, current Transaction, assertion []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	id := current.Review.Receipt.Ref
	d := v.decisions[id]
	if d.session == nil {
		return ErrDenied
	}
	session := d.session
	d.session = nil
	v.decisions[id] = d
	if !v.pin.admits(a, current.Review.Scope) || !time.Now().Before(session.Expires) || len(assertion) > 16<<10 ||
		d.run != a.Run || d.machine != a.Destination.Registration.Machine || !reflect.DeepEqual(d.transaction, current) {
		return ErrDenied
	}
	response, err := protocol.ParseCredentialRequestResponseBytes(assertion)
	if err != nil || response.Response.CollectedClientData.Origin != v.pin.Origin {
		return ErrDenied
	}
	credential, err := v.rp.ValidateLogin(v.user, *session, response)
	if err != nil || credential.Authenticator.CloneWarning || !time.Now().Before(session.Expires) {
		return ErrDenied
	}
	v.user.credential = *credential
	d.spent = true
	v.decisions[id] = d
	return nil
}
