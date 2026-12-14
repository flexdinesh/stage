package auth

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// joinTeam has team's admin invite an existing account, which accepts.
func joinTeam(t *testing.T, f *fixture, team, admin int64, who SignInResult) {
	t.Helper()
	ctx := t.Context()
	invite := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(admin), team, *who.Account.Email, store.TeamMember))
	_ = require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(who.Account.ID), inviteToken(t, invite)))
}

func resolve(t *testing.T, f *fixture, actor Actor, token string, selected int64) (RequestTeam, error) {
	t.Helper()
	return f.ResolveRequestTeam(t.Context(), actor, token, selected)
}

// The ADR 0033 wire contract, decided in the service: selection by ID,
// sole-team compatibility that never survives a removal, no access for
// instance authority alone, and no metadata for unknown or stale teams.
func TestTeamsResolveRequestTeam(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture)
	def := defaultTeamID(t, f.fixture)
	red, redAdmin := newTeamWithAdmin(t, f.fixture, owner.Account.ID, "Red", "red@example.test")
	blue, blueAdmin := newTeamWithAdmin(t, f.fixture, owner.Account.ID, "Blue", "blue@example.test")
	bob := person(t, f.fixture, owner.Account.ID, "bob@example.test", "Bob")
	removeMember(t, f.fixture, owner.Account.ID, def, bob.Account.ID)
	joinTeam(t, f.fixture, red, redAdmin.Account.ID, bob)
	joinTeam(t, f.fixture, blue, blueAdmin.Account.ID, bob)
	carolInvite := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(redAdmin.Account.ID), red, "carol@example.test", store.TeamMember))
	carol := require[SignInResult](t)(f.RedeemTeamInvite(ctx, inviteToken(t, carolInvite), "Carol", firstPass))
	ivanInvite := require[IssuedGrant](t)(f.Invite(ctx, owner.Account.ID, "ivan@example.test"))
	ivan := require[SignInResult](t)(f.RedeemInvite(ctx, linkToken(t, ivanInvite.Link, store.GrantInvite), "Ivan", firstPass))
	checkErr(t, f.SetRole(ctx, owner.Account.ID, ivan.Account.ID, store.RoleAdmin), nil)
	removeMember(t, f.fixture, owner.Account.ID, def, ivan.Account.ID)

	got := require[RequestTeam](t)(resolve(t, f.fixture, browser(carol.Account.ID), carol.Token.Reveal(), 0))
	if got.TeamID != red || got.TeamName != "Red" || got.Role != store.TeamMember || got.Default {
		t.Fatalf("Carol's sole team = %+v", got)
	}
	got = require[RequestTeam](t)(resolve(t, f.fixture, browser(owner.Account.ID), "", def))
	if got.TeamID != def || !got.Default || got.Role != store.TeamAdmin {
		t.Fatalf("owner's default team = %+v", got)
	}
	got = require[RequestTeam](t)(resolve(t, f.fixture, browser(bob.Account.ID), "", blue))
	if got.TeamID != blue {
		t.Fatalf("Bob selecting Blue = %+v", got)
	}
	for label, c := range map[string]struct {
		actor    Actor
		selected int64
		want     error
	}{
		"two teams, no selector":       {browser(bob.Account.ID), 0, ErrTeamRequired},
		"selector for another team":    {browser(carol.Account.ID), blue, ErrTeamForbidden},
		"unknown team":                 {browser(carol.Account.ID), 9999, ErrTeamForbidden},
		"left default team":            {browser(bob.Account.ID), def, ErrTeamForbidden},
		"instance admin, no team":      {browser(ivan.Account.ID), 0, ErrTeamForbidden},
		"instance admin selects Red":   {browser(ivan.Account.ID), red, ErrTeamForbidden},
		"negative selector":            {browser(carol.Account.ID), -1, ErrTeamForbidden},
		"instance admin selects Blue":  {Actor{ivan.Account.ID, store.SessionCLI}, blue, ErrTeamForbidden},
		"removed account, no selector": {browser(9999), 0, ErrForbidden},
	} {
		_, err := resolve(t, f.fixture, c.actor, "", c.selected)
		if err != c.want {
			t.Errorf("%s = %v, want %v", label, err, c.want)
		}
	}

	// Removal from Blue leaves Bob one team, but a request without a
	// selector never picks the remaining team for him.
	removeMember(t, f.fixture, blueAdmin.Account.ID, blue, bob.Account.ID)
	_, err := resolve(t, f.fixture, browser(bob.Account.ID), "", 0)
	checkErr(t, err, ErrTeamRequired)
	_, err = resolve(t, f.fixture, browser(bob.Account.ID), "", blue)
	checkErr(t, err, ErrTeamForbidden)
	got = require[RequestTeam](t)(resolve(t, f.fixture, browser(bob.Account.ID), "", red))
	if got.TeamID != red {
		t.Fatalf("Bob selecting Red after Blue removal = %+v", got)
	}

}

// Agent credentials are bound to one team and membership generation when
// issued. A selector never overrides the binding, a membership change
// retires the credential, and rejoining does not revive it.
func TestTeamsAgentCredentialBinding(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture)
	def := defaultTeamID(t, f.fixture)
	red, redAdmin := newTeamWithAdmin(t, f.fixture, owner.Account.ID, "Red", "red@example.test")
	bob := person(t, f.fixture, owner.Account.ID, "bob@example.test", "Bob")
	issuer := bob.Token.Reveal()

	// One team: the legacy form binds the sole team.
	sole := require[SignInResult](t)(f.RotateTeamAgent(ctx, issuer, store.SessionBrowser, 0))
	if sole.Session.TeamID == nil || *sole.Session.TeamID != def || sole.Session.MembershipGeneration == nil {
		t.Fatalf("sole-team agent credential = %+v", sole.Session)
	}
	agent := Actor{bob.Account.ID, store.SessionAgent}
	got := require[RequestTeam](t)(resolve(t, f.fixture, agent, sole.Token.Reveal(), 0))
	if got.TeamID != def {
		t.Fatalf("bound agent resolves to %+v", got)
	}

	joinTeam(t, f.fixture, red, redAdmin.Account.ID, bob)
	_, err := f.RotateTeamAgent(ctx, issuer, store.SessionBrowser, 0)
	checkErr(t, err, ErrTeamRequired)
	redAgent := require[SignInResult](t)(f.RotateTeamAgent(ctx, issuer, store.SessionBrowser, red))
	_, err = f.RotateTeamAgent(ctx, issuer, store.SessionBrowser, 9999)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.RotateTeamAgent(ctx, redAgent.Token.Reveal(), store.SessionAgent, red)
	checkErr(t, err, ErrSession)

	// Each team's credential is independent and pinned to its team.
	if got := require[RequestTeam](t)(resolve(t, f.fixture, agent, sole.Token.Reveal(), def)); got.TeamID != def {
		t.Fatalf("Red rotation touched the default team credential: %+v", got)
	}
	_, err = resolve(t, f.fixture, agent, redAgent.Token.Reveal(), def)
	checkErr(t, err, ErrTeamForbidden)
	if got := require[RequestTeam](t)(resolve(t, f.fixture, agent, redAgent.Token.Reveal(), 0)); got.TeamID != red {
		t.Fatalf("Red agent = %+v", got)
	}
	a := f.audits.last(t, "agent_credential_rotated")
	if a.TeamID == nil || *a.TeamID != red || a.ActorUserID == nil || *a.ActorUserID != bob.Account.ID {
		t.Fatalf("rotation audit = %+v", a)
	}

	// An unbound (legacy) agent credential has no team.
	legacy := require[SignInResult](t)(unboundAgent(t, f.fixture, issuer))
	_, err = resolve(t, f.fixture, agent, legacy.Token.Reveal(), def)
	checkErr(t, err, ErrTeamForbidden)

	// Removal retires the Red credential; rejoining does not revive it.
	removeMember(t, f.fixture, redAdmin.Account.ID, red, bob.Account.ID)
	_, err = f.Authenticate(ctx, redAgent.Token.Reveal(), store.SessionAgent, false)
	checkErr(t, err, ErrSession)
	joinTeam(t, f.fixture, red, redAdmin.Account.ID, bob)
	_, err = resolve(t, f.fixture, agent, redAgent.Token.Reveal(), red)
	if err == nil {
		t.Fatal("rejoining revived a removed membership's agent credential")
	}

	// Revocation is per team.
	fresh := require[SignInResult](t)(f.RotateTeamAgent(ctx, issuer, store.SessionBrowser, red))
	if team := require[int64](t)(f.RevokeTeamAgent(ctx, issuer, store.SessionBrowser, red)); team != red {
		t.Fatalf("revoked team %d", team)
	}
	_, err = f.Authenticate(ctx, fresh.Token.Reveal(), store.SessionAgent, false)
	checkErr(t, err, ErrSession)
	if team := require[int64](t)(f.RevokeTeamAgent(ctx, issuer, store.SessionBrowser, 9999)); team != 9999 {
		t.Fatalf("revoking an unknown team = %d", team)
	}
	_, err = f.RevokeTeamAgent(ctx, issuer, store.SessionBrowser, 0)
	checkErr(t, err, ErrTeamRequired)
}

// unboundAgent mints an agent credential with no team binding, as a
// pre-Teams installation issued them, for issuer's account.
func unboundAgent(t *testing.T, f *fixture, issuer string) (SignInResult, error) {
	t.Helper()
	return withAccess(f.db.WriteAccess, t.Context(), func(r store.Access) (SignInResult, error) {
		account, err := f.lockAgentAccount(t.Context(), r, issuer, store.SessionBrowser)
		if err != nil {
			return SignInResult{}, err
		}
		return insertSession(t.Context(), r, account, store.SessionAgent, f.now())
	})
}

func removeMember(t *testing.T, f *fixture, admin, team, user int64) {
	t.Helper()
	_ = require[MembershipChange](t)(f.RemoveMember(t.Context(), browser(admin), team, user))
}
