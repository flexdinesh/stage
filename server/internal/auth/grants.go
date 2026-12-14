package auth

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Grant management (docs/api.md "Machine and connection sharing", #893):
// the registration's owner, in person, lists, adds and revokes grants. A
// machine's grants never include its connections' grants, and a connection
// grant is never a grant on its machine.

const (
	ErrResourceUnavailable = userError("That machine or connection is unavailable.")
	ErrSharingForbidden    = userError("Only the machine's owner can share it or change who can use it.")
	ErrGrantSubject        = userError("Share with another active member of this team or with the whole team.")
	ErrGrantUnavailable    = userError("That grant is unavailable.")
	ErrGrantRetired        = userError("Share an active connection.")
	ErrDisposition         = userError("Choose stop or finish for active runs.")
)

// DispositionRequiredError refuses a revocation that would take destination
// access from active runs while the owner has not chosen whether they stop
// or finish. Nothing changed.
type DispositionRequiredError struct{ ActiveRuns int }

func (e *DispositionRequiredError) Error() string {
	return "Active runs use this access. Choose whether they stop or finish."
}

// ResourceKind is a grantable resource: a machine registration or one of its
// connections.
type ResourceKind string

const (
	ResourceMachine    ResourceKind = "machine"
	ResourceConnection ResourceKind = "connection"
)

// Resource names a machine or connection.
type Resource struct {
	Kind ResourceKind
	ID   int64
}

// Grant is a machine or connection grant as its owner sees it. UserID zero
// is the whole team.
type Grant struct {
	ID          int64
	Resource    Resource
	MachineID   int64
	UserID      int64
	DisplayName string
	Origin      string
	GrantedBy   *int64
	CreatedAt   time.Time
}

// Recipient is an active member the owner can share with: an ID and display
// name only.
type Recipient struct {
	UserID      int64
	DisplayName string
}

// target is a resource resolved in the acting team.
type target struct {
	reg  store.Registration
	conn *store.ConnectionScope
}

func (t target) machine() int64 { return t.reg.MachineID }

// grants are the target's own grants: a machine's machine grants, or a
// connection's connection grants.
func (f resourceFacts) grants(t target) []store.ResourceGrant {
	if t.conn != nil {
		return f.connGrants[t.conn.ConnectionID]
	}
	return f.machineGrants[t.reg.MachineID]
}

// resolve finds res in the team's facts. Unknown, removed, forgotten and
// other-team resources are unavailable, as are those the scope cannot use at
// all; a visible resource of another owner is ErrSharingForbidden.
func (f resourceFacts) resolve(scope principal.Scope, res Resource) (target, error) {
	var t target
	switch res.Kind {
	case ResourceMachine:
		reg, ok := f.regs[res.ID]
		if !ok {
			return t, ErrResourceUnavailable
		}
		t.reg = reg
		if !f.inventory(scope).Visible(reg.MachineID) {
			return t, ErrResourceUnavailable
		}
	case ResourceConnection:
		c, ok := f.conns[res.ID]
		if !ok {
			return t, ErrResourceUnavailable
		}
		t.reg, t.conn = f.regs[c.MachineID], &c
		if !f.connectionAccess(scope, c).Use {
			return t, ErrResourceUnavailable
		}
	default:
		return t, ErrResourceUnavailable
	}
	if principal.CanShareMachine(scope, f.registration(t.reg)) != nil {
		return t, ErrSharingForbidden
	}
	return t, nil
}

// without is f after deleting one of t's grants.
func (f resourceFacts) without(t target, grantID int64) resourceFacts {
	drop := func(m map[int64][]store.ResourceGrant, key int64) map[int64][]store.ResourceGrant {
		out := make(map[int64][]store.ResourceGrant, len(m))
		for k, v := range m {
			out[k] = v
		}
		kept := []store.ResourceGrant{}
		for _, g := range m[key] {
			if g.ID != grantID {
				kept = append(kept, g)
			}
		}
		out[key] = kept
		return out
	}
	if t.conn != nil {
		f.connGrants = drop(f.connGrants, t.conn.ConnectionID)
	} else {
		f.machineGrants = drop(f.machineGrants, t.reg.MachineID)
	}
	return f
}

func (s *Service) grantView(ctx context.Context, r store.Access, t target, g store.ResourceGrant) (Grant, error) {
	out := Grant{ID: g.ID, MachineID: t.machine(), Origin: g.Origin, GrantedBy: g.GrantedBy, CreatedAt: g.CreatedAt,
		Resource: Resource{Kind: ResourceMachine, ID: t.machine()}}
	if t.conn != nil {
		out.Resource = Resource{Kind: ResourceConnection, ID: t.conn.ConnectionID}
	}
	if g.GranteeUserID != nil {
		a, err := r.Account(ctx, *g.GranteeUserID)
		if err != nil {
			return Grant{}, err
		}
		out.UserID, out.DisplayName = a.ID, a.DisplayName
	}
	return out, nil
}

// ownerRead resolves res for its owner in a read transaction.
func (s *Service) ownerRead(ctx context.Context, actor Actor, team int64, res Resource, fn func(db.ResourceTx, resourceFacts, target) error) error {
	if err := s.teamsOnly(); err != nil {
		return err
	}
	return s.db.ReadResources(ctx, func(tx db.ResourceTx) error {
		f, err := loadFacts(ctx, tx.Access(), actor, false)
		if err != nil {
			return err
		}
		scope, err := actorScope(f, team)
		if err != nil {
			return err
		}
		rf, err := loadResourceFacts(ctx, tx.Scopes(), scope.Installation(), team)
		if err != nil {
			return err
		}
		t, err := rf.resolve(scope, res)
		if err != nil {
			return err
		}
		return fn(tx, rf, t)
	})
}

// ownerWrite locks the installation, then the resource's machine and
// connection (docs/storage.md "Transactions and locking"), loads the facts
// and resolves res for its owner in person.
func (s *Service) ownerWrite(ctx context.Context, actor Actor, team int64, res Resource, fn func(db.ResourceTx, facts, resourceFacts, target) error) error {
	return s.ownerWriteTx(ctx, actor, team, res, false, fn)
}

// ownerWriteTx is ownerWrite; revoke also pauses, in the same commit, the
// team's automation whose authorizer the change left without access (#899).
func (s *Service) ownerWriteTx(ctx context.Context, actor Actor, team int64, res Resource, revoke bool, fn func(db.ResourceTx, facts, resourceFacts, target) error) error {
	if err := s.teamsOnly(); err != nil {
		return err
	}
	return s.writeResources(ctx, revoke, []int64{team}, func(tx db.ResourceTx) error {
		f, err := loadFacts(ctx, tx.Access(), actor, true)
		if err != nil {
			return err
		}
		scope, err := actorScope(f, team)
		if err != nil {
			return err
		}
		machine := res.ID
		if res.Kind == ResourceConnection {
			machine, err = tx.Connections().MachineOf(ctx, res.ID)
			if errors.Is(err, store.ErrNotFound) {
				return ErrResourceUnavailable
			}
			if err != nil {
				return err
			}
		}
		if err := tx.Machines().Lock(ctx, machine); err != nil {
			return err
		}
		if res.Kind == ResourceConnection {
			if err := tx.Connections().Lock(ctx, res.ID); err != nil {
				return err
			}
		}
		rf, err := loadResourceFacts(ctx, tx.Scopes(), scope.Installation(), team)
		if err != nil {
			return err
		}
		t, err := rf.resolve(scope, res)
		if err != nil {
			return err
		}
		return fn(tx, f, rf, t)
	})
}

// ListGrants lists a resource's own grants for its owner, by ID.
func (s *Service) ListGrants(ctx context.Context, actor Actor, team int64, res Resource) ([]Grant, error) {
	var out []Grant
	err := s.ownerRead(ctx, actor, team, res, func(tx db.ResourceTx, f resourceFacts, t target) error {
		out = []Grant{}
		for _, g := range f.grants(t) {
			v, err := s.grantView(ctx, tx.Access(), t, g)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// GrantRecipients lists the members the owner can share res with: the
// registration team's active members who can sign in, other than the owner.
func (s *Service) GrantRecipients(ctx context.Context, actor Actor, team int64, res Resource) ([]Recipient, error) {
	var out []Recipient
	err := s.ownerRead(ctx, actor, team, res, func(tx db.ResourceTx, f resourceFacts, t target) error {
		state, err := tx.Access().Installation(ctx)
		if err != nil {
			return err
		}
		members, err := memberScopes(ctx, tx.Access(), state, f.installation, team)
		if err != nil {
			return err
		}
		stored, err := tx.Access().TeamMemberships(ctx, team)
		if err != nil {
			return err
		}
		out = []Recipient{}
		for _, m := range stored {
			if _, ok := members[m.UserID]; !ok || m.UserID == t.reg.OwnerUserID {
				continue
			}
			a, err := tx.Access().Account(ctx, m.UserID)
			if err != nil {
				return err
			}
			out = append(out, Recipient{UserID: a.ID, DisplayName: a.DisplayName})
		}
		return nil
	})
	return out, err
}

// PutGrant grants res to userID (zero: the whole team) as the owner. It is
// idempotent: an identical grant is returned with created false. The grantee
// must be another active member of the registration's team, and a
// connection must be active.
func (s *Service) PutGrant(ctx context.Context, actor Actor, team int64, res Resource, userID int64) (Grant, bool, error) {
	var out Grant
	var created bool
	err := s.ownerWrite(ctx, actor, team, res, func(tx db.ResourceTx, f facts, rf resourceFacts, t target) error {
		r := tx.Access()
		var grantee *int64
		if userID != 0 {
			if userID < 0 || userID == t.reg.OwnerUserID {
				return ErrGrantSubject
			}
			state, err := r.Installation(ctx)
			if err != nil {
				return err
			}
			members, err := memberScopes(ctx, r, state, rf.installation, team)
			if err != nil {
				return err
			}
			if _, ok := members[userID]; !ok {
				return ErrGrantSubject
			}
			grantee = &userID
		}
		if t.conn != nil && !t.conn.Active {
			return ErrGrantRetired
		}
		before := len(rf.grants(t))
		now := s.now()
		by := f.account.ID
		g := store.ResourceGrant{TeamID: team, ResourceID: res.ID, GranteeUserID: grantee, GrantedBy: &by}
		var err error
		action := "machine_grant_added"
		if t.conn != nil {
			action = "connection_grant_added"
			g, err = tx.Scopes().PutConnectionGrant(ctx, g, now)
		} else {
			g, err = tx.Scopes().PutMachineGrant(ctx, g, now)
		}
		if err != nil {
			return err
		}
		after, err := s.ownGrants(ctx, tx, t)
		if err != nil {
			return err
		}
		created = after > before
		if created {
			if err := auditTeam(ctx, r, now, action, &by, grantee, nil, &team); err != nil {
				return err
			}
		}
		out, err = s.grantView(ctx, r, t, g)
		return err
	})
	if err != nil {
		return Grant{}, false, err
	}
	return out, created, nil
}

func (s *Service) ownGrants(ctx context.Context, tx db.ResourceTx, t target) (int, error) {
	var gs []store.ResourceGrant
	var err error
	if t.conn != nil {
		gs, err = tx.Scopes().ConnectionGrants(ctx, t.conn.ConnectionID)
	} else {
		gs, err = tx.Scopes().MachineGrants(ctx, t.reg.MachineID)
	}
	return len(gs), err
}

// RevokeGrant deletes one of res's own grants as the owner and returns who
// actually lost use, computed from the remaining grants inside the commit.
// When active runs would lose their destination access and disposition is
// none, it changes nothing and returns *DispositionRequiredError. The
// disposition is carried in the result for #900, which acts on it after
// commit; nothing here stops a run.
func (s *Service) RevokeGrant(ctx context.Context, actor Actor, team int64, res Resource, grantID int64, disposition Disposition) (AccessLoss, error) {
	if _, err := ParseDisposition(string(disposition)); err != nil {
		return AccessLoss{}, err
	}
	var loss AccessLoss
	err := s.ownerWriteTx(ctx, actor, team, res, true, func(tx db.ResourceTx, f facts, rf resourceFacts, t target) error {
		var found *store.ResourceGrant
		for _, g := range rf.grants(t) {
			if g.ID == grantID {
				found = &g
				break
			}
		}
		if found == nil {
			return ErrGrantUnavailable
		}
		r := tx.Access()
		members, err := memberScopes(ctx, r, f.state, rf.installation, team)
		if err != nil {
			return err
		}
		next := rf.without(t, grantID)
		l, err := accessLoss(ctx, tx.Scopes(), team, t.machine(), rf.uses(t.machine(), members), next.uses(t.machine(), members))
		if err != nil {
			return err
		}
		if len(l.ActiveRuns) > 0 && disposition == DispositionNone {
			return &DispositionRequiredError{ActiveRuns: len(l.ActiveRuns)}
		}
		action := "machine_grant_revoked"
		if t.conn != nil {
			action = "connection_grant_revoked"
			_, err = tx.Scopes().DeleteConnectionGrant(ctx, t.conn.ConnectionID, grantID)
		} else {
			_, err = tx.Scopes().DeleteMachineGrant(ctx, t.reg.MachineID, grantID)
		}
		if err != nil {
			return err
		}
		by := f.account.ID
		if err := auditTeam(ctx, r, s.now(), action, &by, found.GranteeUserID, nil, &team); err != nil {
			return err
		}
		l.Cause, l.Disposition = LossGrantRevoked, disposition
		loss = l
		return nil
	})
	if err != nil {
		return AccessLoss{}, err
	}
	return loss, nil
}

// memberRemovalLoss deletes target's direct grants in team, so they never
// return on a rejoin, and reports every registration on which target loses
// use. Called inside the removal's transaction, before the membership row
// changes.
func memberRemovalLoss(ctx context.Context, tx db.ResourceTx, f facts, team, target int64) ([]AccessLoss, error) {
	installation := f.credential.Account.Installation
	members, err := memberScopes(ctx, tx.Access(), f.state, installation, team)
	if err != nil {
		return nil, err
	}
	rf, err := loadResourceFacts(ctx, tx.Scopes(), installation, team)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Scopes().DeleteMemberGrants(ctx, team, target); err != nil {
		return nil, err
	}
	out := []AccessLoss{}
	scope, ok := members[target]
	if !ok {
		return out, nil
	}
	only := map[int64]principal.Scope{target: scope}
	for machine := range rf.regs {
		l, err := accessLoss(ctx, tx.Scopes(), team, machine, rf.uses(machine, only), map[int64][]int64{})
		if err != nil {
			return nil, err
		}
		if !l.Empty() {
			l.Cause = LossMemberRemoved
			out = append(out, l)
		}
	}
	sortLosses(out)
	return out, nil
}

// writeResources runs fn as a resource write. revoke: fn may take access
// away, so the automation of teams whose authorizer lost it is paused in
// the same transaction (db.Store.WriteResourcesPausing, #899).
func (s *Service) writeResources(ctx context.Context, revoke bool, teams []int64, fn func(db.ResourceTx) error) error {
	if !revoke {
		return s.db.WriteResources(ctx, fn)
	}
	return s.db.WriteResourcesPausing(ctx, s.StartAccess, func(tx db.ResourceTx) ([]int64, error) {
		return teams, fn(tx)
	})
}
