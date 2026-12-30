package principal_test

import (
	"errors"
	"fmt"
	"testing"

	p "github.com/flexdinesh/stage/server/internal/principal"
)

// The ADR 0033 two-team fixture: teams Red and Blue. Bob is in both. Alice
// is a Red member who owns machine M and the private Red tree P. Charlie is
// a Red admin only. Nora is in no team. Ivan is instance admin in no team.
const inst p.InstallationID = "inst-1"

const (
	red  p.TeamID = 1
	blue p.TeamID = 2
)

const (
	alice   p.AccountID = 10
	bob     p.AccountID = 11
	charlie p.AccountID = 12
	nora    p.AccountID = 13
	ivan    p.AccountID = 14
)

var names = map[p.AccountID]string{alice: "Alice", bob: "Bob", charlie: "Charlie", nora: "Nora", ivan: "Ivan"}

var actors = []p.AccountID{alice, bob, charlie, nora, ivan}

func account(id p.AccountID) p.Account {
	role := p.InstanceMember
	if id == ivan {
		role = p.InstanceAdmin
	}
	return p.Account{Installation: inst, ID: id, Status: p.AccountActive, Role: role}
}

func membership(team p.TeamID, id p.AccountID, role p.TeamRole) p.Membership {
	return p.Membership{Installation: inst, Team: team, Account: id, Role: role, Status: p.MembershipActive}
}

func memberships(id p.AccountID) []p.Membership {
	switch id {
	case alice:
		return []p.Membership{membership(red, alice, p.TeamMember)}
	case bob:
		return []p.Membership{membership(red, bob, p.TeamMember), membership(blue, bob, p.TeamMember)}
	case charlie:
		return []p.Membership{membership(red, charlie, p.TeamAdmin)}
	}
	return nil
}

func browser(id p.AccountID) p.Credential {
	return p.Credential{Account: account(id), Audience: p.AudienceBrowser}
}

func agentCred(id p.AccountID) p.Credential {
	return p.Credential{Account: account(id), Audience: p.AudienceAgent}
}

func human(id p.AccountID, team p.TeamID) (p.Scope, error) {
	return p.HumanScope(browser(id), team, memberships(id))
}

func agent(id p.AccountID, team p.TeamID) (p.Scope, error) {
	return p.AgentScope(agentCred(id), team, memberships(id))
}

func must(t *testing.T) func(p.Scope, error) p.Scope {
	return func(s p.Scope, err error) p.Scope {
		t.Helper()
		if err != nil {
			t.Fatalf("scope: %v", err)
		}
		return s
	}
}

// Machine M serves Red through registration 100 (Alice's) and, as the same
// device, Blue through registration 101 (Bob's).
var (
	mRed  = p.Registration{Installation: inst, Team: red, Machine: 100, Owner: alice, Device: "device-m"}
	mBlue = p.Registration{Installation: inst, Team: blue, Machine: 101, Owner: bob, Device: "device-m"}
	cRed1 = p.Connection{ID: 200, Registration: 100}
	cRed2 = p.Connection{ID: 201, Registration: 100} // a sibling, or one added later
	cBlue = p.Connection{ID: 300, Registration: 101}
)

func machineGrant(reg p.Registration, to p.Grantee) p.Grant {
	return p.Grant{Installation: inst, Team: reg.Team, Machine: reg.Machine, Grantee: to}
}

func connectionGrant(reg p.Registration, conn p.Connection, to p.Grantee) p.Grant {
	g := machineGrant(reg, to)
	g.Connection = conn.ID
	return g
}

func to(id p.AccountID) p.Grantee { return p.Grantee{Account: id} }

var wholeTeam = p.Grantee{WholeTeam: true}

func dest(reg p.Registration, conn p.Connection, grants ...p.Grant) p.Destination {
	return p.Destination{Registration: reg, Connection: conn, Grants: grants}
}

var (
	redWork  = p.Work{Installation: inst, Team: red, Visibility: p.VisibilityTeam, Owner: charlie}
	blueWork = p.Work{Installation: inst, Team: blue, Visibility: p.VisibilityTeam, Owner: bob}
	treeP    = p.Tree{Installation: inst, Team: red, Visibility: p.VisibilityPrivate, Owner: alice}
	inP      = p.Work{Installation: inst, Team: red, Tree: &treeP}
)

// check reports the first error of a decision that first needs a scope.
func check(s p.Scope, err error, decide func(p.Scope) error) error {
	if err != nil {
		return err
	}
	return decide(s)
}

func TestTeamsMatrix(t *testing.T) {
	bobOnM := dest(mRed, cRed1, machineGrant(mRed, to(bob)))
	bobOnMFuture := dest(mRed, cRed2, machineGrant(mRed, to(bob)))
	bobRun := p.Run{Installation: inst, Team: red, Initiator: bob, Registration: mRed}
	type outcome map[p.AccountID]error
	rows := []struct {
		action string
		decide func(id p.AccountID) error
		want   outcome
	}{
		{"see and edit Red team work", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, redWork) })
		}, outcome{nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"see Blue team work", func(id p.AccountID) error {
			s, err := human(id, blue)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, blueWork) })
		}, outcome{alice: p.ErrTeamForbidden, charlie: p.ErrTeamForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"Blue work seen through a Red selection", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, blueWork) })
		}, outcome{alice: p.ErrNotVisible, bob: p.ErrNotVisible, charlie: p.ErrNotVisible, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"see private tree P", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, inP) })
		}, outcome{bob: p.ErrNotVisible, charlie: p.ErrNotVisible, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"agent claims private tree P", func(id p.AccountID) error {
			s, err := agent(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, inP) })
		}, outcome{bob: p.ErrNotVisible, charlie: p.ErrNotVisible, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"start Red task on M, no grant", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanStart(s, redWork, dest(mRed, cRed1)) })
		}, outcome{bob: p.ErrDestinationForbidden, charlie: p.ErrDestinationForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"start Red task on M after Alice grants Bob M", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanStart(s, redWork, bobOnM) })
		}, outcome{charlie: p.ErrDestinationForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"start Red task on a future Red connection on M", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanStart(s, redWork, bobOnMFuture) })
		}, outcome{charlie: p.ErrDestinationForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"use M's Blue registration for Blue work", func(id p.AccountID) error {
			s, err := human(id, blue)
			return check(s, err, func(s p.Scope) error {
				return p.CanStart(s, blueWork, dest(mBlue, cBlue, machineGrant(mRed, to(bob))))
			})
		}, outcome{alice: p.ErrTeamForbidden, charlie: p.ErrTeamForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"Blue work on M's Red registration through the Red grant", func(id p.AccountID) error {
			s, err := human(id, blue)
			return check(s, err, func(s p.Scope) error { return p.CanStart(s, blueWork, bobOnM) })
		}, outcome{alice: p.ErrTeamForbidden, bob: p.ErrDestinationForbidden, charlie: p.ErrTeamForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"agent claims visible Red task without destination", func(id p.AccountID) error {
			s, err := agent(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, redWork) })
		}, outcome{nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"see Bob's live session", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanReadLive(s, bobRun, redWork) })
		}, outcome{alice: p.ErrNotInitiator, charlie: p.ErrNotInitiator, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"steer Bob's live session", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanInteractLive(s, bobRun, redWork) })
		}, outcome{alice: p.ErrNotInitiator, charlie: p.ErrNotInitiator, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"stop Bob's run on M", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanStopRun(s, bobRun, redWork) })
		}, outcome{charlie: p.ErrNotInitiator, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"receive Bob's structured result", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error { return p.CanViewWork(s, redWork) })
		}, outcome{nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"manage Red memberships", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, p.CanManageMembers)
		}, outcome{alice: p.ErrPrincipalForbidden, bob: p.ErrPrincipalForbidden, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
		{"create team", func(id p.AccountID) error {
			a, err := p.NewInstanceAuthority(browser(id))
			if err != nil {
				return err
			}
			return p.CanCreateTeam(a)
		}, outcome{alice: p.ErrPrincipalForbidden, bob: p.ErrPrincipalForbidden, charlie: p.ErrPrincipalForbidden, nora: p.ErrPrincipalForbidden}},
		{"invite a new team's first admin", func(id p.AccountID) error {
			a, err := p.NewInstanceAuthority(browser(id))
			if err != nil {
				return err
			}
			return p.CanInviteFirstAdmin(a, inst, 3, 0)
		}, outcome{alice: p.ErrPrincipalForbidden, bob: p.ErrPrincipalForbidden, charlie: p.ErrPrincipalForbidden, nora: p.ErrPrincipalForbidden}},
		{"remove Red's last admin", func(id p.AccountID) error {
			s, err := human(id, red)
			return check(s, err, func(s p.Scope) error {
				return p.CanChangeMembership(s, membership(red, charlie, p.TeamAdmin), p.ChangeRemove, 1)
			})
		}, outcome{alice: p.ErrPrincipalForbidden, bob: p.ErrPrincipalForbidden, charlie: p.ErrLastAdmin, nora: p.ErrTeamForbidden, ivan: p.ErrTeamForbidden}},
	}
	for _, row := range rows {
		for _, id := range actors {
			t.Run(fmt.Sprintf("%s/%s", row.action, names[id]), func(t *testing.T) {
				want := row.want[id]
				if got := row.decide(id); !errors.Is(got, want) || (want == nil) != (got == nil) {
					t.Fatalf("got %v, want %v", got, want)
				}
			})
		}
	}
}

func TestTeamsParse(t *testing.T) {
	for _, s := range []string{"", "Team", "public", "owner"} {
		if _, err := p.ParseVisibility(s); !errors.Is(err, p.ErrInvalidFacts) {
			t.Errorf("stored visibility %q: %v", s, err)
		}
	}
	if v, err := p.CreationVisibility(""); err != nil || v != p.VisibilityTeam {
		t.Errorf("creation default: %v %v", v, err)
	}
	if v, err := p.CreationVisibility("private"); err != nil || v != p.VisibilityPrivate {
		t.Errorf("creation private: %v %v", v, err)
	}
	if _, err := p.CreationVisibility("secret"); !errors.Is(err, p.ErrInvalidFacts) {
		t.Errorf("creation unknown: %v", err)
	}
	checks := []struct {
		name string
		ok   []string
		err  func(string) error
	}{
		{"instance role", []string{"admin", "member"}, func(s string) error { _, err := p.ParseInstanceRole(s); return err }},
		{"team role", []string{"admin", "member"}, func(s string) error { _, err := p.ParseTeamRole(s); return err }},
		{"membership status", []string{"active", "removed"}, func(s string) error { _, err := p.ParseMembershipStatus(s); return err }},
		{"account status", []string{"active", "disabled"}, func(s string) error { _, err := p.ParseAccountStatus(s); return err }},
	}
	for _, c := range checks {
		for _, s := range c.ok {
			if err := c.err(s); err != nil {
				t.Errorf("%s %q: %v", c.name, s, err)
			}
		}
		for _, s := range []string{"", "owner", "ADMIN"} {
			if err := c.err(s); !errors.Is(err, p.ErrInvalidFacts) {
				t.Errorf("%s %q: %v", c.name, s, err)
			}
		}
	}
}

func TestTeamsScopeConstruction(t *testing.T) {
	disabled := browser(alice)
	disabled.Account.Status = p.AccountDisabled
	removed := []p.Membership{membership(red, alice, p.TeamMember)}
	removed[0].Status = p.MembershipRemoved
	otherInst := []p.Membership{membership(red, alice, p.TeamMember)}
	otherInst[0].Installation = "inst-2"
	unknownRole := []p.Membership{membership(red, alice, 9)}
	cases := []struct {
		name  string
		build func() (p.Scope, error)
		want  error
	}{
		{"active member", func() (p.Scope, error) { return human(alice, red) }, nil},
		{"zero credential", func() (p.Scope, error) { return p.HumanScope(p.Credential{}, red, memberships(alice)) }, p.ErrInvalidFacts},
		{"zero team", func() (p.Scope, error) { return human(alice, 0) }, p.ErrInvalidFacts},
		{"zero membership", func() (p.Scope, error) {
			return p.HumanScope(browser(alice), red, []p.Membership{{}})
		}, p.ErrInvalidFacts},
		{"unknown team role", func() (p.Scope, error) { return p.HumanScope(browser(alice), red, unknownRole) }, p.ErrInvalidFacts},
		{"unknown audience", func() (p.Scope, error) {
			return p.HumanScope(p.Credential{Account: account(alice), Audience: 9}, red, memberships(alice))
		}, p.ErrInvalidFacts},
		{"membership from another installation", func() (p.Scope, error) { return p.HumanScope(browser(alice), red, otherInst) }, p.ErrInvalidFacts},
		{"duplicate membership", func() (p.Scope, error) {
			return p.HumanScope(browser(alice), red, append(memberships(alice), memberships(alice)...))
		}, p.ErrInvalidFacts},
		{"disabled account is stale", func() (p.Scope, error) { return p.HumanScope(disabled, red, memberships(alice)) }, p.ErrInactive},
		{"removed member is stale", func() (p.Scope, error) { return p.HumanScope(browser(alice), red, removed) }, p.ErrTeamForbidden},
		{"nonmember", func() (p.Scope, error) { return human(nora, red) }, p.ErrTeamForbidden},
		{"unknown team", func() (p.Scope, error) { return human(bob, 99) }, p.ErrTeamForbidden},
		{"instance admin with no memberships", func() (p.Scope, error) { return human(ivan, red) }, p.ErrTeamForbidden},
		{"agent credential is not a person", func() (p.Scope, error) { return p.HumanScope(agentCred(alice), red, memberships(alice)) }, p.ErrPrincipalForbidden},
		{"forged delegation: Charlie's agent with Alice's membership", func() (p.Scope, error) {
			return p.AgentScope(agentCred(charlie), red, memberships(alice))
		}, p.ErrInvalidFacts},
		{"agent of a removed member", func() (p.Scope, error) { return p.AgentScope(agentCred(alice), red, removed) }, p.ErrTeamForbidden},
		{"automation needs a named operation", func() (p.Scope, error) {
			return p.AutomationScope(0, red, account(alice), memberships(alice))
		}, p.ErrInvalidFacts},
		{"automation authorizer disabled", func() (p.Scope, error) {
			return p.AutomationScope(p.OpScheduleFire, red, disabled.Account, memberships(alice))
		}, p.ErrInactive},
		{"machine with zero owner", func() (p.Scope, error) {
			return p.MachineScope(p.Registration{Installation: inst, Team: red, Machine: 100})
		}, p.ErrInvalidFacts},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := c.build()
			if !errors.Is(err, c.want) || (c.want == nil) != (err == nil) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if err != nil && s != (p.Scope{}) {
				t.Fatalf("denied construction returned %+v", s)
			}
		})
	}
	// The zero Scope denies every decision.
	var zero p.Scope
	for name, err := range map[string]error{
		"view":    p.CanViewWork(zero, redWork),
		"use":     p.CanUseDestination(zero, dest(mRed, cRed1)),
		"start":   p.CanStart(zero, redWork, dest(mRed, cRed1)),
		"members": p.CanManageMembers(zero),
		"share":   p.CanShareMachine(zero, mRed),
		"act":     p.CanActForRegistration(zero, cRed1),
	} {
		if !errors.Is(err, p.ErrInvalidFacts) {
			t.Errorf("zero scope %s: %v", name, err)
		}
	}
	if err := p.CanCreateTeam(p.InstanceAuthority{}); !errors.Is(err, p.ErrInvalidFacts) {
		t.Errorf("zero instance authority: %v", err)
	}
}

func TestTeamsVisibility(t *testing.T) {
	aliceRed := must(t)(human(alice, red))
	charlieRed := must(t)(human(charlie, red))
	ownTeam := p.Work{Installation: inst, Team: red, Tree: &p.Tree{Installation: inst, Team: red, Visibility: p.VisibilityTeam, Owner: charlie}}
	cases := []struct {
		name string
		s    p.Scope
		w    p.Work
		want error
	}{
		{"private owner", aliceRed, p.Work{Installation: inst, Team: red, Visibility: p.VisibilityPrivate, Owner: alice}, nil},
		{"private, team admin denied", charlieRed, p.Work{Installation: inst, Team: red, Visibility: p.VisibilityPrivate, Owner: alice}, p.ErrNotVisible},
		{"member inherits private tree", aliceRed, inP, nil},
		{"team admin denied inherited private tree", charlieRed, inP, p.ErrNotVisible},
		{"member inherits team tree", aliceRed, ownTeam, nil},
		{"member restating the tree's values", aliceRed, p.Work{Installation: inst, Team: red, Visibility: p.VisibilityPrivate, Owner: alice, Tree: &treeP}, nil},
		{"member claiming team visibility in a private tree", charlieRed, p.Work{Installation: inst, Team: red, Visibility: p.VisibilityTeam, Tree: &treeP}, p.ErrInvalidFacts},
		{"member claiming another owner", charlieRed, p.Work{Installation: inst, Team: red, Owner: charlie, Tree: &treeP}, p.ErrInvalidFacts},
		{"tree in another team", aliceRed, p.Work{Installation: inst, Team: blue, Tree: &treeP}, p.ErrInvalidFacts},
		{"unknown stored visibility", aliceRed, p.Work{Installation: inst, Team: red, Visibility: 0, Owner: alice}, p.ErrInvalidFacts},
		{"missing owner", aliceRed, p.Work{Installation: inst, Team: red, Visibility: p.VisibilityTeam}, p.ErrInvalidFacts},
		{"another installation", aliceRed, p.Work{Installation: "inst-2", Team: red, Visibility: p.VisibilityTeam, Owner: alice}, p.ErrInvalidFacts},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := p.CanViewWork(c.s, c.w); !errors.Is(got, c.want) || (c.want == nil) != (got == nil) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	// Machine access never implies visibility: Bob holds M and still cannot
	// see Alice's private tree, on M or anywhere.
	bobRed := must(t)(human(bob, red))
	if err := p.CanStart(bobRed, inP, dest(mRed, cRed1, machineGrant(mRed, to(bob)))); !errors.Is(err, p.ErrNotVisible) {
		t.Fatalf("grant implied visibility: %v", err)
	}
	if err := p.CanStart(aliceRed, inP, dest(mRed, cRed1)); err != nil {
		t.Fatalf("owner start on own machine: %v", err)
	}
}

func TestTeamsDestinations(t *testing.T) {
	bobRed := must(t)(human(bob, red))
	bobAgent := must(t)(agent(bob, red))
	aliceRed := must(t)(human(alice, red))
	cases := []struct {
		name string
		s    p.Scope
		d    p.Destination
		want error
	}{
		{"owner", aliceRed, dest(mRed, cRed2), nil},
		{"machine grant", bobRed, dest(mRed, cRed2, machineGrant(mRed, to(bob))), nil},
		{"whole-team machine grant", bobRed, dest(mRed, cRed2, machineGrant(mRed, wholeTeam)), nil},
		{"connection grant, its connection", bobRed, dest(mRed, cRed1, connectionGrant(mRed, cRed1, to(bob))), nil},
		{"connection grant, sibling", bobRed, dest(mRed, cRed2, connectionGrant(mRed, cRed1, to(bob))), p.ErrDestinationForbidden},
		{"grant to someone else", bobRed, dest(mRed, cRed1, machineGrant(mRed, to(charlie))), p.ErrDestinationForbidden},
		{"grant on another registration", bobRed, dest(mRed, cRed1, machineGrant(mBlue, to(bob))), p.ErrDestinationForbidden},
		{"grant recorded for another team", bobRed, dest(mRed, cRed1, p.Grant{Installation: inst, Team: blue, Machine: 100, Grantee: to(bob)}), p.ErrDestinationForbidden},
		{"agent uses delegator's grant", bobAgent, dest(mRed, cRed1, machineGrant(mRed, to(bob))), nil},
		{"connection under another parent", bobRed, dest(mRed, cBlue, machineGrant(mRed, to(bob))), p.ErrInvalidFacts},
		{"grantee both account and team", bobRed, dest(mRed, cRed1, machineGrant(mRed, p.Grantee{Account: bob, WholeTeam: true})), p.ErrInvalidFacts},
		{"grantee neither", bobRed, dest(mRed, cRed1, machineGrant(mRed, p.Grantee{})), p.ErrInvalidFacts},
		{"zero connection", aliceRed, dest(mRed, p.Connection{Registration: 100}), p.ErrInvalidFacts},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := p.CanUseDestination(c.s, c.d); !errors.Is(got, c.want) || (c.want == nil) != (got == nil) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}

	t.Run("overlapping grants removed successively", func(t *testing.T) {
		grants := []p.Grant{
			machineGrant(mRed, wholeTeam),
			machineGrant(mRed, to(bob)),
			connectionGrant(mRed, cRed1, to(bob)),
		}
		steps := []struct{ cRed1, cRed2, manage error }{
			{nil, nil, nil},
			{nil, nil, nil},
			{nil, p.ErrDestinationForbidden, p.ErrDestinationForbidden},
			{p.ErrDestinationForbidden, p.ErrDestinationForbidden, p.ErrDestinationForbidden},
		}
		for i, want := range steps {
			left := grants[i:]
			for name, got := range map[string]error{
				"use cRed1": p.CanUseDestination(bobRed, dest(mRed, cRed1, left...)),
				"use cRed2": p.CanUseDestination(bobRed, dest(mRed, cRed2, left...)),
				"manage":    p.CanManageConnections(bobRed, mRed, left),
			} {
				w := map[string]error{"use cRed1": want.cRed1, "use cRed2": want.cRed2, "manage": want.manage}[name]
				if !errors.Is(got, w) || (w == nil) != (got == nil) {
					t.Errorf("after removing %d grants, %s: got %v, want %v", i, name, got, w)
				}
			}
		}
	})

	t.Run("adding, configuring and discovering connections", func(t *testing.T) {
		if err := p.CanManageConnections(aliceRed, mRed, nil); err != nil {
			t.Errorf("owner: %v", err)
		}
		if err := p.CanManageConnections(bobRed, mRed, []p.Grant{machineGrant(mRed, to(bob))}); err != nil {
			t.Errorf("machine grant: %v", err)
		}
		if err := p.CanManageConnections(bobRed, mRed, []p.Grant{connectionGrant(mRed, cRed1, to(bob))}); !errors.Is(err, p.ErrDestinationForbidden) {
			t.Errorf("single-connection grant discovers siblings: %v", err)
		}
		automation := must(t)(p.AutomationScope(p.OpScheduleFire, red, account(alice), memberships(alice)))
		if err := p.CanManageConnections(automation, mRed, nil); !errors.Is(err, p.ErrPrincipalForbidden) {
			t.Errorf("automation configures connections: %v", err)
		}
	})

	t.Run("only the owner reshares", func(t *testing.T) {
		if err := p.CanShareMachine(aliceRed, mRed); err != nil {
			t.Errorf("owner: %v", err)
		}
		if err := p.CanShareMachine(bobRed, mRed); !errors.Is(err, p.ErrDestinationForbidden) {
			t.Errorf("grantee reshares: %v", err)
		}
		aliceAgent := must(t)(agent(alice, red))
		if err := p.CanShareMachine(aliceAgent, mRed); !errors.Is(err, p.ErrPrincipalForbidden) {
			t.Errorf("owner's agent reshares: %v", err)
		}
	})
}

func TestTeamsOneDeviceSeparateRegistrations(t *testing.T) {
	if mRed.Device != mBlue.Device {
		t.Fatal("fixture: registrations must share a device")
	}
	redMachine := must(t)(p.MachineScope(mRed))
	blueMachine := must(t)(p.MachineScope(mBlue))
	if err := p.CanActForRegistration(redMachine, cRed1); err != nil {
		t.Errorf("own connection: %v", err)
	}
	if err := p.CanActForRegistration(redMachine, cBlue); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("Red registration acts for Blue: %v", err)
	}
	if err := p.CanActForRegistration(blueMachine, cRed2); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("Blue registration acts for Red: %v", err)
	}
	// A machine principal is not a person, agent or authorizer.
	if err := p.CanViewWork(redMachine, redWork); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("machine views work: %v", err)
	}
	if err := p.CanUseDestination(redMachine, dest(mRed, cRed1)); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("machine uses destination: %v", err)
	}
	// Owning the Red registration gives Alice nothing on the Blue one.
	aliceRed := must(t)(human(alice, red))
	if err := p.CanUseDestination(aliceRed, dest(mBlue, cBlue)); !errors.Is(err, p.ErrDestinationForbidden) {
		t.Errorf("Red owner uses Blue registration: %v", err)
	}
}

func TestTeamsStartRules(t *testing.T) {
	onM := dest(mRed, cRed1)
	granted := dest(mRed, cRed1, machineGrant(mRed, to(bob)))
	scopes := map[string]func() (p.Scope, error){
		"direct, Alice":    func() (p.Scope, error) { return human(alice, red) },
		"direct, Charlie":  func() (p.Scope, error) { return human(charlie, red) },
		"agent of Alice":   func() (p.Scope, error) { return agent(alice, red) },
		"agent of Charlie": func() (p.Scope, error) { return agent(charlie, red) },
		"schedule fire, Alice": func() (p.Scope, error) {
			return p.AutomationScope(p.OpScheduleFire, red, account(alice), memberships(alice))
		},
		"schedule fire, Charlie": func() (p.Scope, error) {
			return p.AutomationScope(p.OpScheduleFire, red, account(charlie), memberships(charlie))
		},
		"dependent, Alice": func() (p.Scope, error) {
			return p.AutomationScope(p.OpDependentRelease, red, account(alice), memberships(alice))
		},
		"dependent, Charlie": func() (p.Scope, error) {
			return p.AutomationScope(p.OpDependentRelease, red, account(charlie), memberships(charlie))
		},
		"follow-up, Bob, granted": func() (p.Scope, error) { return p.AutomationScope(p.OpFollowUp, red, account(bob), memberships(bob)) },
	}
	want := map[string]error{
		"direct, Charlie":        p.ErrDestinationForbidden,
		"agent of Charlie":       p.ErrDestinationForbidden,
		"schedule fire, Charlie": p.ErrDestinationForbidden,
		"dependent, Charlie":     p.ErrDestinationForbidden,
	}
	for name, build := range scopes {
		t.Run(name, func(t *testing.T) {
			s := must(t)(build())
			d := onM
			if name == "follow-up, Bob, granted" {
				d = granted
			}
			if got := p.CanStart(s, redWork, d); !errors.Is(got, want[name]) || (want[name] == nil) != (got == nil) {
				t.Fatalf("got %v, want %v", got, want[name])
			}
		})
	}

	t.Run("dependent runs under its authorizer, whoever triggered it", func(t *testing.T) {
		// Alice (owner of M) accepts the prerequisite of a dependent Charlie
		// authorized: Charlie's current rights decide, and he has none on M.
		fire := must(t)(p.AutomationScope(p.OpDependentRelease, red, account(charlie), memberships(charlie)))
		if err := p.CanStart(fire, redWork, onM); !errors.Is(err, p.ErrDestinationForbidden) {
			t.Fatalf("trigger's rights leaked into the fire: %v", err)
		}
	})

	t.Run("fire revalidates the authorizer's current membership", func(t *testing.T) {
		removed := memberships(bob)
		removed[0].Status = p.MembershipRemoved
		if _, err := p.AutomationScope(p.OpScheduleFire, red, account(bob), removed); !errors.Is(err, p.ErrTeamForbidden) {
			t.Fatalf("removed authorizer fired: %v", err)
		}
	})

	t.Run("claim allowed, start denied", func(t *testing.T) {
		s := must(t)(agent(charlie, red))
		if err := p.CanViewWork(s, redWork); err != nil {
			t.Fatalf("claim: %v", err)
		}
		if err := p.CanStart(s, redWork, onM); !errors.Is(err, p.ErrDestinationForbidden) {
			t.Fatalf("start: %v", err)
		}
	})
}

func TestTeamsEditWork(t *testing.T) {
	charlieRed := must(t)(human(charlie, red))
	aliceRed := must(t)(human(alice, red))
	onM := dest(mRed, cRed1)
	cases := []struct {
		name  string
		s     p.Scope
		w     p.Work
		exec  *p.Destination
		pause bool
		want  error
	}{
		{"instruction edit by a visible editor", charlieRed, redWork, nil, false, nil},
		{"execution edit without access pauses, edit kept", charlieRed, redWork, &onM, true, nil},
		{"execution edit with access", aliceRed, redWork, &onM, false, nil},
		{"invisible work", charlieRed, inP, nil, false, p.ErrNotVisible},
		{"invalid destination facts", aliceRed, redWork, &p.Destination{Registration: mRed, Connection: cBlue}, false, p.ErrInvalidFacts},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := p.EditWork(c.s, c.w, c.exec)
			if !errors.Is(err, c.want) || (c.want == nil) != (err == nil) || out.PauseAutomation != c.pause {
				t.Fatalf("got %+v %v, want pause=%v %v", out, err, c.pause, c.want)
			}
		})
	}
}

func TestTeamsLiveSession(t *testing.T) {
	bobRun := p.Run{Installation: inst, Team: red, Initiator: bob, Registration: mRed}
	bobRed := must(t)(human(bob, red))
	bobAgent := must(t)(agent(bob, red))
	aliceRed := must(t)(human(alice, red))
	aliceAgent := must(t)(agent(alice, red))
	charlieAgent := must(t)(agent(charlie, red))

	t.Run("initiator's agents read but never interact", func(t *testing.T) {
		if err := p.CanReadLive(bobAgent, bobRun, redWork); err != nil {
			t.Errorf("read: %v", err)
		}
		if err := p.CanInteractLive(bobAgent, bobRun, redWork); !errors.Is(err, p.ErrPrincipalForbidden) {
			t.Errorf("interact: %v", err)
		}
	})

	t.Run("other agents denied reads", func(t *testing.T) {
		for name, s := range map[string]p.Scope{"Alice's agent": aliceAgent, "Charlie's agent": charlieAgent} {
			if err := p.CanReadLive(s, bobRun, redWork); !errors.Is(err, p.ErrNotInitiator) {
				t.Errorf("%s: %v", name, err)
			}
		}
		automation := must(t)(p.AutomationScope(p.OpFollowUp, red, account(bob), memberships(bob)))
		if err := p.CanReadLive(automation, bobRun, redWork); !errors.Is(err, p.ErrPrincipalForbidden) {
			t.Errorf("automation: %v", err)
		}
	})

	t.Run("machine owner stops without disclosure", func(t *testing.T) {
		if err := p.CanStopRun(aliceRed, bobRun, redWork); err != nil {
			t.Errorf("stop: %v", err)
		}
		if err := p.CanReadLive(aliceRed, bobRun, redWork); !errors.Is(err, p.ErrNotInitiator) {
			t.Errorf("read: %v", err)
		}
		// Bob's run on Alice's machine of work private to Bob: Alice still stops it.
		bobPrivate := p.Work{Installation: inst, Team: red, Visibility: p.VisibilityPrivate, Owner: bob}
		if err := p.CanStopRun(aliceRed, bobRun, bobPrivate); err != nil {
			t.Errorf("stop private: %v", err)
		}
		if err := p.CanReadLive(aliceRed, bobRun, bobPrivate); !errors.Is(err, p.ErrNotVisible) {
			t.Errorf("read private: %v", err)
		}
	})

	t.Run("machine owner removed from the team cannot stop", func(t *testing.T) {
		removed := memberships(alice)
		removed[0].Status = p.MembershipRemoved
		if _, err := p.HumanScope(browser(alice), red, removed); !errors.Is(err, p.ErrTeamForbidden) {
			t.Fatalf("removed owner admitted: %v", err)
		}
	})

	t.Run("destination-only revocation with finish selected", func(t *testing.T) {
		// Bob started on M with a machine grant; Alice revoked it and let
		// the run finish. Bob keeps live control but cannot relaunch.
		if err := p.CanReadLive(bobRed, bobRun, redWork); err != nil {
			t.Errorf("read: %v", err)
		}
		if err := p.CanInteractLive(bobRed, bobRun, redWork); err != nil {
			t.Errorf("interact: %v", err)
		}
		if err := p.CanStopRun(bobRed, bobRun, redWork); err != nil {
			t.Errorf("stop: %v", err)
		}
		if err := p.CanStart(bobRed, redWork, dest(mRed, cRed1)); !errors.Is(err, p.ErrDestinationForbidden) {
			t.Errorf("relaunch: %v", err)
		}
	})

	t.Run("missing initiator", func(t *testing.T) {
		run := bobRun
		run.Initiator = 0
		for name, err := range map[string]error{
			"read":     p.CanReadLive(bobRed, run, redWork),
			"interact": p.CanInteractLive(bobRed, run, redWork),
			"stop":     p.CanStopRun(bobRed, run, redWork),
		} {
			if !errors.Is(err, p.ErrNotInitiator) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := p.CanStopRun(aliceRed, run, redWork); err != nil {
			t.Errorf("owner stop: %v", err)
		}
	})

	t.Run("run facts must agree", func(t *testing.T) {
		run := bobRun
		run.Registration = mBlue
		if err := p.CanReadLive(bobRed, run, redWork); !errors.Is(err, p.ErrInvalidFacts) {
			t.Errorf("run on another team's registration: %v", err)
		}
		if err := p.CanReadLive(bobRed, bobRun, blueWork); !errors.Is(err, p.ErrInvalidFacts) {
			t.Errorf("run of another team's work: %v", err)
		}
	})

	t.Run("initiator who lost visibility", func(t *testing.T) {
		alicePrivate := p.Work{Installation: inst, Team: red, Visibility: p.VisibilityPrivate, Owner: alice}
		if err := p.CanReadLive(bobRed, bobRun, alicePrivate); !errors.Is(err, p.ErrNotVisible) {
			t.Errorf("read: %v", err)
		}
	})
}

func TestTeamsMembershipAdministration(t *testing.T) {
	charlieRed := must(t)(human(charlie, red))
	charlieAgent := must(t)(agent(charlie, red))
	if err := p.CanManageMembers(charlieAgent); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("admin's agent manages members: %v", err)
	}
	cases := []struct {
		name   string
		target p.Membership
		change p.MembershipChange
		admins int
		want   error
	}{
		{"remove a member", membership(red, bob, p.TeamMember), p.ChangeRemove, 1, nil},
		{"promote a member", membership(red, bob, p.TeamMember), p.ChangeToAdmin, 1, nil},
		{"demote one of two admins", membership(red, charlie, p.TeamAdmin), p.ChangeToMember, 2, nil},
		{"demote the last admin", membership(red, charlie, p.TeamAdmin), p.ChangeToMember, 1, p.ErrLastAdmin},
		{"remove the last admin", membership(red, charlie, p.TeamAdmin), p.ChangeRemove, 1, p.ErrLastAdmin},
		{"membership of another team", membership(blue, bob, p.TeamMember), p.ChangeRemove, 1, p.ErrTeamForbidden},
		{"unknown change", membership(red, bob, p.TeamMember), 0, 1, p.ErrInvalidFacts},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := p.CanChangeMembership(charlieRed, c.target, c.change, c.admins); !errors.Is(got, c.want) || (c.want == nil) != (got == nil) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}

	ivanAdmin, err := p.NewInstanceAuthority(browser(ivan))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.CanInviteFirstAdmin(ivanAdmin, inst, red, 1); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("instance admin invites into a team that has an admin: %v", err)
	}
	if err := p.CanInviteFirstAdmin(ivanAdmin, "inst-2", 3, 0); !errors.Is(err, p.ErrInvalidFacts) {
		t.Errorf("another installation: %v", err)
	}
	if _, err := p.NewInstanceAuthority(agentCred(ivan)); !errors.Is(err, p.ErrPrincipalForbidden) {
		t.Errorf("instance authority from an agent credential: %v", err)
	}
	disabled := browser(ivan)
	disabled.Account.Status = p.AccountDisabled
	if _, err := p.NewInstanceAuthority(disabled); !errors.Is(err, p.ErrInactive) {
		t.Errorf("disabled instance admin: %v", err)
	}
	// Instance administration is no team scope: Ivan, self-invited as the
	// first admin of a new team, is a member only once that membership is
	// active, and even then sees no private work.
	team3 := p.TeamID(3)
	ivanMember := []p.Membership{membership(team3, ivan, p.TeamAdmin)}
	ivanTeam := must(t)(p.HumanScope(browser(ivan), team3, ivanMember))
	private3 := p.Work{Installation: inst, Team: team3, Visibility: p.VisibilityPrivate, Owner: alice}
	if err := p.CanViewWork(ivanTeam, private3); !errors.Is(err, p.ErrNotVisible) {
		t.Errorf("instance and team admin sees private work: %v", err)
	}
}
