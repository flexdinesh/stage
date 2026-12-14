package auth

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Resource access (docs/adr/0033-teams-v1.md, #893). Machines are private to
// their owner until shared: a machine grant permits using every current and
// future connection of that registration and adding and configuring
// connections on it; a connection grant permits using that connection only.
// Every decision reads the current membership, registration, connections
// and grants in the transaction that acts and goes through the #889 policy.
// Activity and reachability are separate: access never depends on whether a
// machine is online, and cached defaults or connection snapshots are never
// consulted.

// Grant sources: why an account has access.
type GrantSource string

const (
	SourceOwner            GrantSource = "owner"
	SourceMachineTeam      GrantSource = "machine_team"
	SourceMachineMember    GrantSource = "machine_member"
	SourceConnectionTeam   GrantSource = "connection_team"
	SourceConnectionMember GrantSource = "connection_member"
)

// MachineAccess is an account's effective access to one registration.
type MachineAccess struct {
	MachineID int64
	// Use: every current and future connection (owner or machine grant).
	Use bool
	// AddConnections: add, configure and list the registration's
	// connections (owner or machine grant).
	AddConnections bool
	// Share: grant and revoke access (the owner in person).
	Share bool
	// Sources are the machine-level sources (owner, machine grants).
	Sources []GrantSource
	// Owner is the registration's owner (#906: who to ask for access).
	Owner Owner
	// Shared summarizes the registration's own grants, for its owner in
	// person only (nil otherwise).
	Shared *Sharing
}

// Owner is a registration's owning member. DisplayName is filled by
// Inventory.
type Owner struct {
	UserID      int64
	DisplayName string
}

// Sharing summarizes a resource's direct grants for its owner: a whole-team
// grant and the number of member grants.
type Sharing struct {
	Team    bool
	Members int
}

func summarizeGrants(gs []store.ResourceGrant) *Sharing {
	out := &Sharing{}
	for _, g := range gs {
		if g.GranteeUserID == nil {
			out.Team = true
		} else {
			out.Members++
		}
	}
	return out
}

// ConnectionAccess is an account's effective access to one connection.
type ConnectionAccess struct {
	ConnectionID int64
	MachineID    int64
	// Use: launch on it (owner, machine grant or its connection grant).
	Use bool
	// Configure: change its settings and setup (owner or machine grant).
	Configure bool
	Sources   []GrantSource
	// Owner is the registration's owner.
	Owner Owner
	// Shared summarizes the connection's own grants (not its machine's), for
	// the owner in person only (nil otherwise).
	Shared *Sharing
}

// Inventory is an account's effective access to its team's registrations and
// connections. It holds only what the account can use: machines it reaches
// as a whole or through one of their connections, and usable connections.
type Inventory struct {
	TeamID      int64
	Machines    map[int64]MachineAccess
	Connections map[int64]ConnectionAccess
}

// Visible reports whether the machine appears to the account at all: as a
// whole, or as the parent of a connection it can use.
func (inv Inventory) Visible(machineID int64) bool {
	_, ok := inv.Machines[machineID]
	return ok
}

// resourceFacts are one team's registrations, connections and grants, loaded
// in the transaction that acts.
type resourceFacts struct {
	installation  principal.InstallationID
	team          int64
	regs          map[int64]store.Registration
	conns         map[int64]store.ConnectionScope
	machineGrants map[int64][]store.ResourceGrant
	connGrants    map[int64][]store.ResourceGrant
}

func loadResourceFacts(ctx context.Context, r store.TeamScopes, installation principal.InstallationID, team int64) (resourceFacts, error) {
	f := resourceFacts{installation: installation, team: team, regs: map[int64]store.Registration{}, conns: map[int64]store.ConnectionScope{},
		machineGrants: map[int64][]store.ResourceGrant{}, connGrants: map[int64][]store.ResourceGrant{}}
	regs, err := r.TeamRegistrations(ctx, team)
	if err != nil {
		return f, err
	}
	for _, g := range regs {
		f.regs[g.MachineID] = g
	}
	conns, err := r.TeamConnections(ctx, team)
	if err != nil {
		return f, err
	}
	for _, c := range conns {
		if _, ok := f.regs[c.MachineID]; ok {
			f.conns[c.ConnectionID] = c
		}
	}
	mg, err := r.TeamMachineGrants(ctx, team)
	if err != nil {
		return f, err
	}
	for _, g := range mg {
		f.machineGrants[g.ResourceID] = append(f.machineGrants[g.ResourceID], g)
	}
	cg, err := r.TeamConnectionGrants(ctx, team)
	if err != nil {
		return f, err
	}
	for _, g := range cg {
		f.connGrants[g.ResourceID] = append(f.connGrants[g.ResourceID], g)
	}
	return f, nil
}

func (f resourceFacts) registration(g store.Registration) principal.Registration {
	return principal.Registration{Installation: f.installation, Team: principal.TeamID(g.TeamID), Machine: principal.MachineID(g.MachineID),
		Owner: principal.AccountID(g.OwnerUserID), Device: g.IdentityKey}
}

func (f resourceFacts) grant(g store.ResourceGrant, machine, connection int64) principal.Grant {
	grantee := principal.Grantee{WholeTeam: g.GranteeUserID == nil}
	if g.GranteeUserID != nil {
		grantee.Account = principal.AccountID(*g.GranteeUserID)
	}
	return principal.Grant{Installation: f.installation, Team: principal.TeamID(g.TeamID), Machine: principal.MachineID(machine),
		Connection: principal.ConnectionID(connection), Grantee: grantee}
}

// machinePolicyGrants are the registration's machine grants as policy facts.
func (f resourceFacts) machinePolicyGrants(machine int64) []principal.Grant {
	out := []principal.Grant{}
	for _, g := range f.machineGrants[machine] {
		out = append(out, f.grant(g, machine, 0))
	}
	return out
}

// sources lists the grants among gs that name account or the whole team.
func sources(gs []store.ResourceGrant, account int64, team, member GrantSource) []GrantSource {
	var out []GrantSource
	for _, g := range gs {
		switch {
		case g.GranteeUserID == nil:
			out = append(out, team)
		case *g.GranteeUserID == account:
			out = append(out, member)
		}
	}
	return out
}

// machineAccess evaluates scope on one registration.
func (f resourceFacts) machineAccess(scope principal.Scope, g store.Registration) MachineAccess {
	reg := f.registration(g)
	out := MachineAccess{MachineID: g.MachineID, Owner: Owner{UserID: g.OwnerUserID}}
	out.AddConnections = principal.CanManageConnections(scope, reg, f.machinePolicyGrants(g.MachineID)) == nil
	out.Use = out.AddConnections
	out.Share = principal.CanShareMachine(scope, reg) == nil
	if out.Share {
		out.Shared = summarizeGrants(f.machineGrants[g.MachineID])
	}
	if out.Use {
		account := int64(scope.Account())
		if g.OwnerUserID == account {
			out.Sources = append(out.Sources, SourceOwner)
		}
		out.Sources = append(out.Sources, sources(f.machineGrants[g.MachineID], account, SourceMachineTeam, SourceMachineMember)...)
	}
	return out
}

// connectionAccess evaluates scope on one connection of its registration.
func (f resourceFacts) connectionAccess(scope principal.Scope, c store.ConnectionScope) ConnectionAccess {
	out := ConnectionAccess{ConnectionID: c.ConnectionID, MachineID: c.MachineID}
	g, ok := f.regs[c.MachineID]
	if !ok {
		return out
	}
	m := f.machineAccess(scope, g)
	out.Owner = m.Owner
	if m.Share {
		out.Shared = summarizeGrants(f.connGrants[c.ConnectionID])
	}
	grants := f.machinePolicyGrants(c.MachineID)
	for _, cg := range f.connGrants[c.ConnectionID] {
		grants = append(grants, f.grant(cg, c.MachineID, c.ConnectionID))
	}
	d := principal.Destination{Registration: f.registration(g),
		Connection: principal.Connection{ID: principal.ConnectionID(c.ConnectionID), Registration: principal.MachineID(c.MachineID)}, Grants: grants}
	out.Use = principal.CanUseDestination(scope, d) == nil
	out.Configure = m.AddConnections
	if out.Use {
		out.Sources = append(out.Sources, m.Sources...)
		out.Sources = append(out.Sources, sources(f.connGrants[c.ConnectionID], int64(scope.Account()), SourceConnectionTeam, SourceConnectionMember)...)
	}
	return out
}

// inventory evaluates scope on every registration and connection.
func (f resourceFacts) inventory(scope principal.Scope) Inventory {
	inv := Inventory{TeamID: f.team, Machines: map[int64]MachineAccess{}, Connections: map[int64]ConnectionAccess{}}
	for id, g := range f.regs {
		if m := f.machineAccess(scope, g); m.Use {
			inv.Machines[id] = m
		}
	}
	for id, c := range f.conns {
		a := f.connectionAccess(scope, c)
		if !a.Use {
			continue
		}
		inv.Connections[id] = a
		if _, ok := inv.Machines[c.MachineID]; !ok {
			inv.Machines[c.MachineID] = MachineAccess{MachineID: c.MachineID, Owner: Owner{UserID: f.regs[c.MachineID].OwnerUserID}}
		}
	}
	return inv
}

// actorScope admits the actor to team: a person (browser or CLI) as a human,
// an agent credential as its account's agent.
func actorScope(f facts, team int64) (principal.Scope, error) {
	var scope principal.Scope
	var err error
	if f.credential.Audience == principal.AudienceAgent {
		scope, err = principal.AgentScope(f.credential, principal.TeamID(team), f.memberships)
	} else {
		scope, err = principal.HumanScope(f.credential, principal.TeamID(team), f.memberships)
	}
	return scope, policyError(err)
}

// readResources loads the actor's facts and scope and team's resource facts
// in one read transaction.
func (s *Service) readResources(ctx context.Context, actor Actor, team int64, fn func(db.ResourceTx, principal.Scope, resourceFacts) error) error {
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
		return fn(tx, scope, rf)
	})
}

// Inventory is the actor's effective access to team's machines and
// connections (#895 destination filtering, #906 effective flags).
func (s *Service) Inventory(ctx context.Context, actor Actor, team int64) (Inventory, error) {
	var inv Inventory
	err := s.readResources(ctx, actor, team, func(tx db.ResourceTx, scope principal.Scope, f resourceFacts) error {
		inv = f.inventory(scope)
		return ownerNames(ctx, tx.Access(), inv)
	})
	return inv, err
}

// ownerNames fills each owner's display name, read once per owner. An
// account that no longer exists keeps an empty name.
func ownerNames(ctx context.Context, r store.Access, inv Inventory) error {
	names := map[int64]string{}
	name := func(id int64) (string, error) {
		if n, ok := names[id]; ok {
			return n, nil
		}
		a, err := r.Account(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			err = nil
		}
		if err != nil {
			return "", err
		}
		names[id] = a.DisplayName
		return a.DisplayName, nil
	}
	for id, m := range inv.Machines {
		n, err := name(m.Owner.UserID)
		if err != nil {
			return err
		}
		m.Owner.DisplayName = n
		inv.Machines[id] = m
	}
	for id, c := range inv.Connections {
		n, err := name(c.Owner.UserID)
		if err != nil {
			return err
		}
		c.Owner.DisplayName = n
		inv.Connections[id] = c
	}
	return nil
}

// ConnectionUse is the actor's use of team's connections as a storage
// evaluator (#895): the catalog, destinations, defaults and group edits run
// it inside the transaction that acts, so revocation is honored at commit.
func (s *Service) ConnectionUse(actor Actor, team int64) db.ConnectionUse {
	return func(ctx context.Context, tx db.ResourceTx) (db.Usable, error) {
		if err := s.teamsOnly(); err != nil {
			return db.Usable{}, err
		}
		f, err := loadFacts(ctx, tx.Access(), actor, false)
		if err != nil {
			return db.Usable{}, err
		}
		scope, err := actorScope(f, team)
		if err != nil {
			return db.Usable{}, err
		}
		rf, err := loadResourceFacts(ctx, tx.Scopes(), scope.Installation(), team)
		if err != nil {
			return db.Usable{}, err
		}
		var ids []int64
		for id, c := range rf.conns {
			if rf.connectionAccess(scope, c).Use {
				ids = append(ids, id)
			}
		}
		return db.UsableConnections(ids...), nil
	}
}

// StartAccess is an account's use of team's connections for start
// authorization (#898): the same evaluation as a request's ConnectionUse,
// from stored IDs, so a launch claim and every later checkpoint recheck
// the initiator's current membership and grants. agent: the account acts
// through its agent credential. An account that can no longer act in team
// (removed, disabled) has no use; other errors are returned.
func (s *Service) StartAccess(team, account int64, agent bool) db.ConnectionUse {
	actor := Actor{UserID: account, Audience: store.SessionBrowser}
	if agent {
		actor.Audience = store.SessionAgent
	}
	use := s.ConnectionUse(actor, team)
	return func(ctx context.Context, tx db.ResourceTx) (db.Usable, error) {
		u, err := use(ctx, tx)
		var denied userError
		if errors.As(err, &denied) {
			return db.UsableConnections(), nil
		}
		return u, err
	}
}

// MachineConnectionUse is a worker-gateway machine agent's use: the team's
// connections of its own live registration.
func MachineConnectionUse(team, machine int64) db.ConnectionUse {
	return func(ctx context.Context, tx db.ResourceTx) (db.Usable, error) {
		reg, err := tx.Scopes().Registration(ctx, machine)
		if errors.Is(err, store.ErrNotFound) || err == nil && reg.TeamID != team {
			return db.UsableConnections(), nil
		}
		if err != nil {
			return db.Usable{}, err
		}
		cs, err := tx.Scopes().TeamConnections(ctx, team)
		if err != nil {
			return db.Usable{}, err
		}
		var ids []int64
		for _, c := range cs {
			if c.MachineID == machine {
				ids = append(ids, c.ConnectionID)
			}
		}
		return db.UsableConnections(ids...), nil
	}
}

// ConnectionAccess is the actor's current access to one connection of team,
// read fresh for a launch (#898). An unknown connection, one in another team
// or one on a removed machine has no access.
func (s *Service) ConnectionAccess(ctx context.Context, actor Actor, team, connection int64) (ConnectionAccess, error) {
	out := ConnectionAccess{ConnectionID: connection}
	err := s.readResources(ctx, actor, team, func(_ db.ResourceTx, scope principal.Scope, f resourceFacts) error {
		if c, ok := f.conns[connection]; ok {
			out = f.connectionAccess(scope, c)
		}
		return nil
	})
	return out, err
}

// MachineAccess is the actor's current access to one registration of team.
// Use false with a visible machine means connection grants only.
func (s *Service) MachineAccess(ctx context.Context, actor Actor, team, machine int64) (MachineAccess, error) {
	out := MachineAccess{MachineID: machine}
	err := s.readResources(ctx, actor, team, func(_ db.ResourceTx, scope principal.Scope, f resourceFacts) error {
		if g, ok := f.regs[machine]; ok {
			out = f.machineAccess(scope, g)
		}
		return nil
	})
	return out, err
}

// memberScopes are the human scopes of the team's active members whose
// accounts can act now, keyed by account. Each is evaluated as that member
// would be, so AccessLoss compares the policy's own answers.
func memberScopes(ctx context.Context, r store.Access, state store.InstallationAccess, installation principal.InstallationID, team int64) (map[int64]principal.Scope, error) {
	stored, err := r.TeamMemberships(ctx, team)
	if err != nil {
		return nil, err
	}
	out := map[int64]principal.Scope{}
	for _, m := range stored {
		if m.Status != store.MembershipActive {
			continue
		}
		a, err := r.Account(ctx, m.UserID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if a.Email == nil && !(state.Mode == store.AccessPersonal && a.ID == db.DefaultUser) {
			continue
		}
		cred := principal.Credential{Audience: principal.AudienceBrowser, Account: principal.Account{Installation: installation,
			ID: principal.AccountID(a.ID), Status: accountStatus(a.Status), Role: instanceRole(a.Role)}}
		scope, err := principal.HumanScope(cred, principal.TeamID(team), []principal.Membership{membershipFact(installation, m)})
		if err != nil {
			continue
		}
		out[a.ID] = scope
	}
	return out, nil
}

// uses maps each of the machine's connections to the members who can use it.
func (f resourceFacts) uses(machine int64, members map[int64]principal.Scope) map[int64][]int64 {
	out := map[int64][]int64{}
	for id, c := range f.conns {
		if c.MachineID != machine {
			continue
		}
		for user, scope := range members {
			if f.connectionAccess(scope, c).Use {
				out[id] = append(out[id], user)
			}
		}
	}
	return out
}

// Disposition is the machine owner's choice for active runs that lose their
// destination access: stop them or let them finish (#900 carries it out).
type Disposition string

const (
	DispositionNone   Disposition = ""
	DispositionStop   Disposition = "stop"
	DispositionFinish Disposition = "finish"
)

// ParseDisposition accepts "", "stop" and "finish".
func ParseDisposition(s string) (Disposition, error) {
	switch d := Disposition(s); d {
	case DispositionNone, DispositionStop, DispositionFinish:
		return d, nil
	}
	return "", ErrDisposition
}

// Loss causes.
const (
	LossGrantRevoked  = "grant_revoked"
	LossMemberRemoved = "member_removed"
)

// ConnectionLoss is a connection and the members who can no longer use it.
type ConnectionLoss struct {
	ConnectionID int64
	Users        []int64
}

// AccessLoss is one registration's loss of effective use after a committed
// change, for execution reconciliation (#900): only members who actually
// lost use of a connection, never those who keep it through another grant
// or ownership. Deleting one of several grants loses nothing. Historical
// attribution is untouched.
type AccessLoss struct {
	TeamID      int64
	MachineID   int64
	Cause       string
	Users       []int64
	Connections []ConnectionLoss
	// ActiveRuns are runs on lost connections whose initiator lost use or
	// is unknown (a legacy run).
	ActiveRuns  []store.ActiveRun
	Disposition Disposition
	// Handles are the affected runs' opaque handles (#900), in ActiveRuns
	// order; set by RevokeGrant.
	Handles []string
}

// Empty reports that nobody lost use.
func (l AccessLoss) Empty() bool { return len(l.Users) == 0 }

// accessLoss compares connection uses before and after a change.
func accessLoss(ctx context.Context, r store.TeamScopes, team, machine int64, before, after map[int64][]int64) (AccessLoss, error) {
	loss := AccessLoss{TeamID: team, MachineID: machine, Connections: []ConnectionLoss{}, Users: []int64{}, ActiveRuns: []store.ActiveRun{}}
	lost := map[int64][]int64{}
	for conn, users := range before {
		for _, u := range users {
			if !slices.Contains(after[conn], u) {
				lost[conn] = append(lost[conn], u)
				if !slices.Contains(loss.Users, u) {
					loss.Users = append(loss.Users, u)
				}
			}
		}
	}
	if len(lost) == 0 {
		return loss, nil
	}
	for conn, users := range lost {
		slices.Sort(users)
		loss.Connections = append(loss.Connections, ConnectionLoss{ConnectionID: conn, Users: users})
	}
	slices.SortFunc(loss.Connections, func(a, b ConnectionLoss) int { return cmp.Compare(a.ConnectionID, b.ConnectionID) })
	slices.Sort(loss.Users)
	runs, err := r.ActiveRuns(ctx, machine)
	if err != nil {
		return loss, err
	}
	for _, run := range runs {
		users, ok := lost[run.ConnectionID]
		if ok && (run.InitiatorUserID == nil || slices.Contains(users, *run.InitiatorUserID)) {
			loss.ActiveRuns = append(loss.ActiveRuns, run)
		}
	}
	return loss, nil
}

func sortLosses(ls []AccessLoss) {
	slices.SortFunc(ls, func(a, b AccessLoss) int { return cmp.Compare(a.MachineID, b.MachineID) })
}

// OwnsMachine reports whether the actor, in person, owns the machine's
// registration in team, removed machines included (re-pairing a removed
// machine is its owner's).
func (s *Service) OwnsMachine(ctx context.Context, actor Actor, team, machine int64) (bool, error) {
	var owns bool
	err := s.readResources(ctx, actor, team, func(tx db.ResourceTx, scope principal.Scope, f resourceFacts) error {
		g, err := tx.Scopes().Registration(ctx, machine)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		owns = principal.CanShareMachine(scope, f.registration(g)) == nil
		return nil
	})
	return owns, err
}
