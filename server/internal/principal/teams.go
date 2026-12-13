package principal

// Teams v1 authorization policy (docs/adr/0033-teams-v1.md#policy-889).
//
// The policy is pure: it evaluates facts the caller materialized inside the
// transaction that acts (current account, memberships, work, registration,
// connection, grants, run) and imports no storage. It never reads Actor,
// createdBy, attribution, machine provenance or caller-session hints: an
// Actor says who acts, a Scope says what they may do. Every input has an
// invalid zero value, so missing, unknown or mismatched facts deny.
//
// Nothing in production calls it before the Teams cutover (#911); later
// slices gate their use on rollout.Teams. Personal mode stays outside it.

import "errors"

var (
	// ErrInvalidFacts reports zero IDs, unknown values or facts that do not
	// belong together (another installation, account, team or parent).
	ErrInvalidFacts = errors.New("principal: invalid authorization facts")
	// ErrInactive reports a disabled account. Its credentials are stale.
	ErrInactive = errors.New("principal: account disabled")
	// ErrTeamForbidden reports no active membership in the team: never a
	// member, removed (stale selection) or an unknown team.
	ErrTeamForbidden = errors.New("principal: team forbidden")
	// ErrPrincipalForbidden reports an actor kind or role the operation
	// does not admit.
	ErrPrincipalForbidden = errors.New("principal: principal forbidden")
	// ErrNotVisible reports work outside the scope's team or private to
	// another owner. Callers answer as for an absent resource.
	ErrNotVisible = errors.New("principal: work not visible")
	// ErrDestinationForbidden reports a destination the account neither
	// owns nor holds a matching grant for.
	ErrDestinationForbidden = errors.New("principal: destination forbidden")
	// ErrNotInitiator reports live session access by anyone but the run's
	// recorded initiator, or a run with none.
	ErrNotInitiator = errors.New("principal: not the run initiator")
	// ErrLastAdmin refuses removing or demoting a team's last active admin.
	ErrLastAdmin = errors.New("principal: last team admin")
)

// Distinct identifiers. Zero is never valid.
type (
	InstallationID string
	TeamID         int64
	AccountID      int64
	// MachineID names one worker registration (a machine row). One device
	// serving two teams has two registrations and two MachineIDs.
	MachineID    int64
	ConnectionID int64
)

// Closed values. Each zero value is invalid; Parse* accept the ADR's
// vocabulary only.
type (
	InstanceRole     uint8
	TeamRole         uint8
	MembershipStatus uint8
	AccountStatus    uint8
	Visibility       uint8
	Audience         uint8
	Operation        uint8
	MembershipChange uint8
	ActorKind        uint8
)

const (
	InstanceMember InstanceRole = iota + 1
	InstanceAdmin
)

const (
	TeamMember TeamRole = iota + 1
	TeamAdmin
)

const (
	MembershipActive MembershipStatus = iota + 1
	MembershipRemoved
)

const (
	AccountActive AccountStatus = iota + 1
	AccountDisabled
)

const (
	VisibilityTeam Visibility = iota + 1
	VisibilityPrivate
)

const (
	AudienceBrowser Audience = iota + 1
	AudienceCLI
	AudienceAgent
)

// Operation names the internal team operation an automation scope runs.
const (
	OpScheduleFire Operation = iota + 1
	OpDependentRelease
	OpFollowUp
)

const (
	ChangeRemove MembershipChange = iota + 1
	ChangeToMember
	ChangeToAdmin
)

const (
	ActorHuman ActorKind = iota + 1
	ActorAgent
	ActorMachine
	ActorAutomation
)

func (r InstanceRole) valid() bool     { return r == InstanceMember || r == InstanceAdmin }
func (r TeamRole) valid() bool         { return r == TeamMember || r == TeamAdmin }
func (s MembershipStatus) valid() bool { return s == MembershipActive || s == MembershipRemoved }
func (s AccountStatus) valid() bool    { return s == AccountActive || s == AccountDisabled }
func (v Visibility) valid() bool       { return v == VisibilityTeam || v == VisibilityPrivate }
func (a Audience) valid() bool         { return a >= AudienceBrowser && a <= AudienceAgent }
func (o Operation) valid() bool        { return o >= OpScheduleFire && o <= OpFollowUp }
func (c MembershipChange) valid() bool { return c >= ChangeRemove && c <= ChangeToAdmin }

func parse[T ~uint8](values map[string]T, s string) (T, error) {
	if v, ok := values[s]; ok {
		return v, nil
	}
	return 0, ErrInvalidFacts
}

func ParseInstanceRole(s string) (InstanceRole, error) {
	return parse(map[string]InstanceRole{"admin": InstanceAdmin, "member": InstanceMember}, s)
}

func ParseTeamRole(s string) (TeamRole, error) {
	return parse(map[string]TeamRole{"admin": TeamAdmin, "member": TeamMember}, s)
}

func ParseMembershipStatus(s string) (MembershipStatus, error) {
	return parse(map[string]MembershipStatus{"active": MembershipActive, "removed": MembershipRemoved}, s)
}

func ParseAccountStatus(s string) (AccountStatus, error) {
	return parse(map[string]AccountStatus{"active": AccountActive, "disabled": AccountDisabled}, s)
}

// ParseVisibility reads a stored visibility. An empty or unknown stored
// value denies; only creation defaults (CreationVisibility).
func ParseVisibility(s string) (Visibility, error) {
	return parse(map[string]Visibility{"team": VisibilityTeam, "private": VisibilityPrivate}, s)
}

// CreationVisibility is the visibility of new work: Team when the request
// names none, else the requested value.
func CreationVisibility(requested string) (Visibility, error) {
	if requested == "" {
		return VisibilityTeam, nil
	}
	return ParseVisibility(requested)
}

// Account is the current state of one instance login.
type Account struct {
	Installation InstallationID
	ID           AccountID
	Status       AccountStatus
	Role         InstanceRole
}

func (a Account) check() error {
	if a.Installation == "" || a.ID <= 0 || !a.Status.valid() || !a.Role.valid() {
		return ErrInvalidFacts
	}
	if a.Status != AccountActive {
		return ErrInactive
	}
	return nil
}

// Credential is an admitted, verified credential and its account's current
// state. Browser and CLI audiences are people; the agent audience is an
// agent bound to the account that issued it.
type Credential struct {
	Account  Account
	Audience Audience
}

func (c Credential) check() error {
	if !c.Audience.valid() {
		return ErrInvalidFacts
	}
	return c.Account.check()
}

func (c Credential) human() bool { return c.Audience == AudienceBrowser || c.Audience == AudienceCLI }

// Membership is one account's current membership in one team.
type Membership struct {
	Installation InstallationID
	Team         TeamID
	Account      AccountID
	Role         TeamRole
	Status       MembershipStatus
}

func (m Membership) check() error {
	if m.Installation == "" || m.Team <= 0 || m.Account <= 0 || !m.Role.valid() || !m.Status.valid() {
		return ErrInvalidFacts
	}
	return nil
}

// Scope is an authorization context: installationId, teamId, accountId and
// the acting kind. Only the constructors below build a valid one; the zero
// Scope denies everything.
type Scope struct {
	installation InstallationID
	team         TeamID
	account      AccountID
	kind         ActorKind
	role         TeamRole
	machine      MachineID
	operation    Operation
}

func (s Scope) Installation() InstallationID { return s.installation }
func (s Scope) Team() TeamID                 { return s.team }
func (s Scope) Account() AccountID           { return s.account }
func (s Scope) Kind() ActorKind              { return s.kind }

// member finds the account's active membership in team among all of the
// account's current memberships.
func member(account Account, team TeamID, memberships []Membership) (TeamRole, error) {
	if team <= 0 {
		return 0, ErrInvalidFacts
	}
	var found *Membership
	for i := range memberships {
		m := memberships[i]
		if err := m.check(); err != nil {
			return 0, err
		}
		if m.Installation != account.Installation || m.Account != account.ID {
			return 0, ErrInvalidFacts
		}
		if m.Team != team {
			continue
		}
		if found != nil {
			return 0, ErrInvalidFacts
		}
		found = &memberships[i]
	}
	if found == nil || found.Status != MembershipActive {
		return 0, ErrTeamForbidden
	}
	return found.Role, nil
}

func accountScope(kind ActorKind, account Account, team TeamID, memberships []Membership) (Scope, error) {
	if err := account.check(); err != nil {
		return Scope{}, err
	}
	role, err := member(account, team, memberships)
	if err != nil {
		return Scope{}, err
	}
	return Scope{installation: account.Installation, team: team, account: account.ID, kind: kind, role: role}, nil
}

// HumanScope admits a person (browser or CLI credential) to the selected
// team. memberships are all of the account's current memberships.
func HumanScope(cred Credential, team TeamID, memberships []Membership) (Scope, error) {
	if err := cred.check(); err != nil {
		return Scope{}, err
	}
	if !cred.human() {
		return Scope{}, ErrPrincipalForbidden
	}
	return accountScope(ActorHuman, cred.Account, team, memberships)
}

// AgentScope admits an agent acting for the account that delegated it. The
// only proof is the verified credential: an agent credential bound to the
// account, or a person's own credential invoking agent tools. Initiator IDs,
// machine provenance and caller sessions are never delegation.
func AgentScope(cred Credential, team TeamID, memberships []Membership) (Scope, error) {
	if err := cred.check(); err != nil {
		return Scope{}, err
	}
	return accountScope(ActorAgent, cred.Account, team, memberships)
}

// AutomationScope admits an internal team operation under its authorizer's
// current access: the account whose access admitted the automation, never
// whoever triggered this fire.
func AutomationScope(op Operation, team TeamID, authorizer Account, memberships []Membership) (Scope, error) {
	if !op.valid() {
		return Scope{}, ErrInvalidFacts
	}
	s, err := accountScope(ActorAutomation, authorizer, team, memberships)
	if err != nil {
		return Scope{}, err
	}
	s.operation = op
	return s, nil
}

// Registration is one machine's worker registration for one team.
// Device is the host fingerprint: identification only, never authority.
type Registration struct {
	Installation InstallationID
	Team         TeamID
	Machine      MachineID
	Owner        AccountID
	Device       string
}

func (r Registration) check() error {
	if r.Installation == "" || r.Team <= 0 || r.Machine <= 0 || r.Owner <= 0 {
		return ErrInvalidFacts
	}
	return nil
}

// MachineScope admits an authenticated machine to its own registration only.
func MachineScope(reg Registration) (Scope, error) {
	if err := reg.check(); err != nil {
		return Scope{}, err
	}
	return Scope{installation: reg.Installation, team: reg.Team, kind: ActorMachine, machine: reg.Machine}, nil
}

func (s Scope) check() error {
	if s.installation == "" || s.team <= 0 || s.kind < ActorHuman || s.kind > ActorAutomation {
		return ErrInvalidFacts
	}
	if s.kind == ActorMachine {
		if s.machine <= 0 || s.account != 0 {
			return ErrInvalidFacts
		}
		return nil
	}
	if s.account <= 0 || !s.role.valid() || (s.kind == ActorAutomation) != s.operation.valid() {
		return ErrInvalidFacts
	}
	return nil
}

// require checks the scope and admits only the given kinds.
func (s Scope) require(kinds ...ActorKind) error {
	if err := s.check(); err != nil {
		return err
	}
	for _, k := range kinds {
		if s.kind == k {
			return nil
		}
	}
	return ErrPrincipalForbidden
}

// Tree is the owner and visibility a tree gives all its members.
type Tree struct {
	Installation InstallationID
	Team         TeamID
	Visibility   Visibility
	Owner        AccountID
}

// Work is a task, tree or schedule. A member of a tree inherits the tree's
// owner and visibility: its own may be zero or must equal the tree's.
type Work struct {
	Installation InstallationID
	Team         TeamID
	Visibility   Visibility
	Owner        AccountID
	Tree         *Tree
}

// effective resolves the owner and visibility that govern the work.
func (w Work) effective() (Visibility, AccountID, error) {
	if w.Installation == "" || w.Team <= 0 {
		return 0, 0, ErrInvalidFacts
	}
	if w.Tree == nil {
		if !w.Visibility.valid() || w.Owner <= 0 {
			return 0, 0, ErrInvalidFacts
		}
		return w.Visibility, w.Owner, nil
	}
	t := *w.Tree
	if t.Installation != w.Installation || t.Team != w.Team || !t.Visibility.valid() || t.Owner <= 0 {
		return 0, 0, ErrInvalidFacts
	}
	if w.Visibility != 0 && w.Visibility != t.Visibility || w.Owner != 0 && w.Owner != t.Owner {
		return 0, 0, ErrInvalidFacts
	}
	return t.Visibility, t.Owner, nil
}

// CanViewWork is the one visibility decision for seeing, editing and agent
// pickup (claim), and for receiving the work's structured results. Team work
// admits every member of its team; private work only its owner and the
// owner's agents and automation. Admin roles grant nothing here, and
// destination access is never consulted.
func CanViewWork(s Scope, w Work) error {
	if err := s.require(ActorHuman, ActorAgent, ActorAutomation); err != nil {
		return err
	}
	visibility, owner, err := w.effective()
	if err != nil {
		return err
	}
	if w.Installation != s.installation {
		return ErrInvalidFacts
	}
	if w.Team != s.team {
		return ErrNotVisible
	}
	if visibility == VisibilityPrivate && owner != s.account {
		return ErrNotVisible
	}
	return nil
}

// Grantee is an account or the whole team; exactly one.
type Grantee struct {
	Account   AccountID
	WholeTeam bool
}

// Grant shares a registration with a grantee in one team: a machine grant
// (Connection zero) or a connection grant.
type Grant struct {
	Installation InstallationID
	Team         TeamID
	Machine      MachineID
	Connection   ConnectionID
	Grantee      Grantee
}

func (g Grant) check() error {
	if g.Installation == "" || g.Team <= 0 || g.Machine <= 0 || g.Connection < 0 ||
		g.Grantee.WholeTeam == (g.Grantee.Account > 0) || g.Grantee.Account < 0 {
		return ErrInvalidFacts
	}
	return nil
}

// Connection is a harness connection and its actual parent registration.
type Connection struct {
	ID           ConnectionID
	Registration MachineID
}

// Destination is a connection with its registration and the grants recorded
// on that registration. Grants for another team or machine never match.
type Destination struct {
	Registration Registration
	Connection   Connection
	Grants       []Grant
}

type reach uint8

const (
	reachNone reach = iota
	reachConnection
	reachMachine
)

// machineReach is the scope's reach on a registration: owner or machine
// grant (reachMachine), else whether a grant names conn.
func machineReach(s Scope, reg Registration, grants []Grant, conn ConnectionID) (reach, error) {
	if err := reg.check(); err != nil {
		return reachNone, err
	}
	if reg.Installation != s.installation {
		return reachNone, ErrInvalidFacts
	}
	result := reachNone
	for _, g := range grants {
		if err := g.check(); err != nil {
			return reachNone, err
		}
		if g.Installation != s.installation || g.Team != reg.Team || g.Machine != reg.Machine ||
			!g.Grantee.WholeTeam && g.Grantee.Account != s.account {
			continue
		}
		switch {
		case g.Connection == 0:
			result = reachMachine
		case g.Connection == conn && conn > 0 && result == reachNone:
			result = reachConnection
		}
	}
	if reg.Team != s.team {
		return reachNone, nil
	}
	if reg.Owner == s.account {
		return reachMachine, nil
	}
	return result, nil
}

// CanUseDestination admits launching on the connection: its registration's
// owner, a machine grant, or a connection grant for this connection only,
// all within the scope's team. Agents and automation use their delegator's
// or authorizer's rights.
func CanUseDestination(s Scope, d Destination) error {
	if err := s.require(ActorHuman, ActorAgent, ActorAutomation); err != nil {
		return err
	}
	if d.Connection.ID <= 0 || d.Connection.Registration != d.Registration.Machine {
		return ErrInvalidFacts
	}
	r, err := machineReach(s, d.Registration, d.Grants, d.Connection.ID)
	if err != nil {
		return err
	}
	if r == reachNone {
		return ErrDestinationForbidden
	}
	return nil
}

// CanManageConnections admits adding connections on a registration,
// configuring them and listing its sibling connections: owner or machine
// grant. A connection grant reveals and uses only its own connection.
func CanManageConnections(s Scope, reg Registration, grants []Grant) error {
	if err := s.require(ActorHuman, ActorAgent); err != nil {
		return err
	}
	r, err := machineReach(s, reg, grants, 0)
	if err != nil {
		return err
	}
	if r != reachMachine {
		return ErrDestinationForbidden
	}
	return nil
}

// CanShareMachine admits granting or revoking access to a registration: its
// owner in person only. Grantees cannot reshare.
func CanShareMachine(s Scope, reg Registration) error {
	if err := s.require(ActorHuman); err != nil {
		return err
	}
	if err := reg.check(); err != nil {
		return err
	}
	if reg.Installation != s.installation {
		return ErrInvalidFacts
	}
	if reg.Team != s.team || reg.Owner != s.account {
		return ErrDestinationForbidden
	}
	return nil
}

// CanStart is the one start rule for direct starts and every automation
// fire: visible work and an accessible destination. An automation scope
// carries its authorizer's current access, whoever triggered the fire.
func CanStart(s Scope, w Work, d Destination) error {
	if err := CanViewWork(s, w); err != nil {
		return err
	}
	return CanUseDestination(s, d)
}

// EditOutcome reports what an admitted edit does to the work's automation.
type EditOutcome struct {
	// PauseAutomation: the edit changed execution fields without destination
	// access. The edit stands; automation waits for someone with access.
	PauseAutomation bool
}

// EditWork admits an edit by anyone who can see the work. execution is the
// destination an edit to execution fields selects, nil for edits that
// change only instructions.
func EditWork(s Scope, w Work, execution *Destination) (EditOutcome, error) {
	if err := s.require(ActorHuman, ActorAgent); err != nil {
		return EditOutcome{}, err
	}
	if err := CanViewWork(s, w); err != nil {
		return EditOutcome{}, err
	}
	if execution == nil {
		return EditOutcome{}, nil
	}
	err := CanUseDestination(s, *execution)
	if errors.Is(err, ErrDestinationForbidden) {
		return EditOutcome{PauseAutomation: true}, nil
	}
	return EditOutcome{}, err
}

// Run is one launched run: its team, recorded initiator (zero when none was
// recorded) and the registration it runs on.
type Run struct {
	Installation InstallationID
	Team         TeamID
	Initiator    AccountID
	Registration Registration
}

func (r Run) check(w Work) error {
	if r.Installation == "" || r.Team <= 0 || r.Initiator < 0 {
		return ErrInvalidFacts
	}
	if err := r.Registration.check(); err != nil {
		return err
	}
	if r.Registration.Installation != r.Installation || r.Registration.Team != r.Team ||
		w.Installation != r.Installation || w.Team != r.Team {
		return ErrInvalidFacts
	}
	return nil
}

func initiator(s Scope, r Run, w Work) error {
	if err := r.check(w); err != nil {
		return err
	}
	if err := CanViewWork(s, w); err != nil {
		return err
	}
	if r.Initiator == 0 || r.Initiator != s.account {
		return ErrNotInitiator
	}
	return nil
}

// CanReadLive admits reading a run's live session (activity, requests,
// queue, messages): the recorded initiator and agents the initiator
// delegated, while the work stays visible to them. Destination access is
// not needed, so a destination-only revocation whose owner lets runs finish
// keeps the initiator's view.
func CanReadLive(s Scope, r Run, w Work) error {
	if err := s.require(ActorHuman, ActorAgent); err != nil {
		return err
	}
	return initiator(s, r, w)
}

// CanInteractLive admits answering requests, sending and steering messages
// and editing the queue: the initiator in person only.
func CanInteractLive(s Scope, r Run, w Work) error {
	if err := s.require(ActorHuman); err != nil {
		return err
	}
	return initiator(s, r, w)
}

// CanStopRun admits stopping a run: its initiator, or the owner of the
// registration it runs on (an active member of its team), in person or
// through their agents. The owner's stop discloses nothing about the work.
func CanStopRun(s Scope, r Run, w Work) error {
	if err := s.require(ActorHuman, ActorAgent); err != nil {
		return err
	}
	if err := r.check(w); err != nil {
		return err
	}
	if r.Installation != s.installation {
		return ErrInvalidFacts
	}
	if r.Team == s.team && r.Registration.Owner == s.account {
		return nil
	}
	return initiator(s, r, w)
}

// CanActForRegistration admits a machine reporting for a connection: only
// one whose actual parent is the machine's own registration.
func CanActForRegistration(s Scope, conn Connection) error {
	if err := s.require(ActorMachine); err != nil {
		return err
	}
	if conn.ID <= 0 || conn.Registration <= 0 {
		return ErrInvalidFacts
	}
	if conn.Registration != s.machine {
		return ErrPrincipalForbidden
	}
	return nil
}

// CanManageMembers admits inviting to, and managing memberships of, the
// scope's team: an active team admin in person. It grants nothing else.
func CanManageMembers(s Scope) error {
	if err := s.require(ActorHuman); err != nil {
		return err
	}
	if s.role != TeamAdmin {
		return ErrPrincipalForbidden
	}
	return nil
}

// CanChangeMembership admits one change to a membership of the scope's team.
// activeAdmins is the team's current count of active admins.
func CanChangeMembership(s Scope, target Membership, change MembershipChange, activeAdmins int) error {
	if err := CanManageMembers(s); err != nil {
		return err
	}
	if err := target.check(); err != nil {
		return err
	}
	if !change.valid() || activeAdmins < 1 || target.Installation != s.installation {
		return ErrInvalidFacts
	}
	if target.Team != s.team || target.Status != MembershipActive {
		return ErrTeamForbidden
	}
	if target.Role == TeamAdmin && change != ChangeToAdmin && activeAdmins <= 1 {
		return ErrLastAdmin
	}
	return nil
}

// InstanceAuthority is a person's verified instance administration. It is a
// separate type from Scope: it admits instance operations only and never
// team data or private work.
type InstanceAuthority struct {
	installation InstallationID
	account      AccountID
}

// NewInstanceAuthority admits an active instance admin in person.
func NewInstanceAuthority(cred Credential) (InstanceAuthority, error) {
	if err := cred.check(); err != nil {
		return InstanceAuthority{}, err
	}
	if !cred.human() || cred.Account.Role != InstanceAdmin {
		return InstanceAuthority{}, ErrPrincipalForbidden
	}
	return InstanceAuthority{installation: cred.Account.Installation, account: cred.Account.ID}, nil
}

func (a InstanceAuthority) check() error {
	if a.installation == "" || a.account <= 0 {
		return ErrInvalidFacts
	}
	return nil
}

// CanCreateTeam admits creating a team.
func CanCreateTeam(a InstanceAuthority) error { return a.check() }

// CanInviteFirstAdmin admits inviting a team's first admin, the instance
// admin themselves included, while the team has no active admin. After
// that, team admins manage memberships.
func CanInviteFirstAdmin(a InstanceAuthority, installation InstallationID, team TeamID, activeAdmins int) error {
	if err := a.check(); err != nil {
		return err
	}
	if installation != a.installation || team <= 0 || activeAdmins < 0 {
		return ErrInvalidFacts
	}
	if activeAdmins > 0 {
		return ErrPrincipalForbidden
	}
	return nil
}
