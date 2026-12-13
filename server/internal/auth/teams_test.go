package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/rollout"
)

// auditEngine records every audit row a write attempts and can fail one
// action, so a test can check attribution and rollback.
type auditEngine struct {
	store.Engine
	mu     sync.Mutex
	rows   []store.AccessAudit
	failOn string
}

func (e *auditEngine) Write(ctx context.Context, fn func(store.Tx) error) error {
	return e.Engine.Write(ctx, func(tx store.Tx) error { return fn(auditTx{tx, e}) })
}

type auditTx struct {
	store.Tx
	e *auditEngine
}

func (tx auditTx) Access() store.Access { return auditAccess{tx.Tx.Access(), tx.e} }

type auditAccess struct {
	store.Access
	e *auditEngine
}

func (r auditAccess) InsertAccessAudit(ctx context.Context, a store.AccessAudit) error {
	r.e.mu.Lock()
	fail := r.e.failOn != "" && a.Action == r.e.failOn
	if !fail {
		r.e.rows = append(r.e.rows, a)
	}
	r.e.mu.Unlock()
	if fail {
		return errAuditWrite
	}
	return r.Access.InsertAccessAudit(ctx, a)
}

func (e *auditEngine) last(t *testing.T, action string) store.AccessAudit {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.rows) - 1; i >= 0; i-- {
		if e.rows[i].Action == action {
			return e.rows[i]
		}
	}
	t.Fatalf("no %s audit", action)
	return store.AccessAudit{}
}

type teamsFixture struct {
	*fixture
	audits *auditEngine
}

func newTeamsFixture(t *testing.T) *teamsFixture {
	t.Helper()
	engine := &auditEngine{Engine: dbtest.FreshEngine(t)}
	f := &fixture{database: db.NewStore(engine), nowAt: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), teams: rollout.EnableTeams()}
	f.restart()
	return &teamsFixture{f, engine}
}

func browser(id int64) Actor { return Actor{UserID: id, Audience: store.SessionBrowser} }

func defaultTeamID(t *testing.T, f *fixture) int64 {
	t.Helper()
	var id int64
	checkErr(t, f.database.ReadAccess(t.Context(), func(r store.Access) error {
		team, err := r.DefaultTeam(t.Context())
		id = team.ID
		return err
	}), nil)
	return id
}

// person adds an account through the instance invitation path: on a Teams
// server it becomes a default team member.
func person(t *testing.T, f *fixture, admin int64, email, name string) SignInResult {
	t.Helper()
	issued := require[IssuedGrant](t)(f.Invite(t.Context(), admin, email))
	return require[SignInResult](t)(f.RedeemInvite(t.Context(), linkToken(t, issued.Link, store.GrantInvite), name, firstPass))
}

func teamRoles(t *testing.T, f *fixture, id int64) map[int64]store.TeamRole {
	t.Helper()
	mine := require[MyTeams](t)(f.ListMyTeams(t.Context(), browser(id)))
	out := map[int64]store.TeamRole{}
	for _, m := range mine.Teams {
		out[m.TeamID] = m.Role
	}
	return out
}

// newTeamWithAdmin creates a team and makes a new account its first admin.
func newTeamWithAdmin(t *testing.T, f *fixture, owner int64, name, email string) (int64, SignInResult) {
	t.Helper()
	ctx := t.Context()
	team := require[TeamSummary](t)(f.CreateTeam(ctx, browser(owner), name)).ID
	invite := require[IssuedTeamInvite](t)(f.InviteFirstAdmin(ctx, browser(owner), team, email))
	admin := require[SignInResult](t)(f.RedeemTeamInvite(ctx, linkToken(t, invite.Link, store.GrantInvite), name+" Admin", firstPass))
	return team, admin
}

func inviteToken(t *testing.T, issued IssuedTeamInvite) string {
	t.Helper()
	return linkToken(t, issued.Link, store.GrantInvite)
}

func TestLegacyServerRefusesTeamOperationsAndKeepsDisable(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := claim(t, f).Account.ID
	member := inviteMember(t, f).Account.ID
	_, err := f.ListMyTeams(ctx, browser(owner))
	checkErr(t, err, ErrForbidden)
	_, err = f.CreateTeam(ctx, browser(owner), "Red")
	checkErr(t, err, ErrForbidden)
	_, err = f.InspectTeamInvite(ctx, "x")
	checkErr(t, err, ErrForbidden)
	// Legacy paths write no memberships and never consult them: the owner
	// is still the default team's only admin row, yet can be disabled once
	// another instance admin exists.
	checkErr(t, f.SetRole(ctx, owner, member, store.RoleAdmin), nil)
	checkErr(t, f.Disable(ctx, member, owner), nil)
	checkErr(t, f.database.ReadAccess(ctx, func(r store.Access) error {
		_, err := r.Membership(ctx, defaultTeamID(t, f), member)
		return err
	}), store.ErrNotFound)
}

func TestTeamsClaimAdministersInstanceAndDefaultTeam(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	token := linkToken(t, startSetup(t, f.fixture), store.GrantSetup)
	_, err := f.ListMyTeams(ctx, browser(db.DefaultUser))
	checkErr(t, err, ErrForbidden)
	results, errs := raceTwo(func(int) (SignInResult, error) {
		return f.ClaimSetup(ctx, token, ownerEmail, "Owner", firstPass)
	})
	owner := results[winner(t, errs, ErrPending)].Account.ID
	def := defaultTeamID(t, f.fixture)
	mine := require[MyTeams](t)(f.ListMyTeams(ctx, browser(owner)))
	if !mine.InstanceAdmin || len(mine.Teams) != 1 || mine.Teams[0].TeamID != def || mine.Teams[0].Role != store.TeamAdmin ||
		mine.Teams[0].Status != store.MembershipActive || mine.Teams[0].TeamName != "Default" {
		t.Fatalf("claimant teams = %+v", mine)
	}
	a := f.audits.last(t, "setup_claimed")
	if a.TeamID == nil || *a.TeamID != def || a.GrantID == nil || a.ActorUserID == nil || *a.ActorUserID != owner {
		t.Fatalf("setup audit = %+v", a)
	}
	got := require[TeamMembership](t)(f.ResolveMembership(ctx, Actor{owner, store.SessionAgent}, def))
	if got.Role != store.TeamAdmin {
		t.Fatalf("agent resolution = %+v", got)
	}
	// The claimed restart keeps the claimant's administration.
	f.restart()
	state, link, err := f.Start(ctx, nil)
	checkErr(t, err, nil)
	if state.Mode != store.AccessClaimed || link.URL() != "" || teamRoles(t, f.fixture, owner)[def] != store.TeamAdmin {
		t.Fatal("restart changed the claim")
	}
}

func TestTeamsAuditFailureRollsBackClaim(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	token := linkToken(t, startSetup(t, f.fixture), store.GrantSetup)
	f.audits.failOn = "setup_claimed"
	_, err := f.ClaimSetup(ctx, token, ownerEmail, "Owner", firstPass)
	checkErr(t, err, errAuditWrite)
	_, err = f.ListMyTeams(ctx, browser(db.DefaultUser))
	checkErr(t, err, ErrForbidden)
	f.audits.failOn = ""
	_ = require[SignInResult](t)(f.ClaimSetup(ctx, token, ownerEmail, "Owner", firstPass))
}

func TestTeamsPersonalModeIsTheImplicitTeam(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	state, link, err := f.Start(ctx, nil)
	checkErr(t, err, nil)
	if state.Mode != store.AccessPersonal || link.URL() != "" {
		t.Fatal("personal startup changed")
	}
	def := defaultTeamID(t, f.fixture)
	mine := require[MyTeams](t)(f.ListMyTeams(ctx, browser(db.DefaultUser)))
	if mine.InstanceAdmin || len(mine.Teams) != 1 || mine.Teams[0].TeamID != def || mine.Teams[0].Role != store.TeamAdmin {
		t.Fatalf("personal teams = %+v", mine)
	}
	_ = require[TeamMembership](t)(f.ResolveMembership(ctx, browser(db.DefaultUser), def))
	_, err = f.CreateTeam(ctx, browser(db.DefaultUser), "Red")
	checkErr(t, err, ErrForbidden)
	_, err = f.ListMembers(ctx, browser(db.DefaultUser), def)
	checkErr(t, err, ErrForbidden)
}

func TestTeamsInstanceAdminProvisionsWithoutJoining(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	member := person(t, f.fixture, owner, memberEmail, "Member").Account.ID
	_, err := f.CreateTeam(ctx, browser(owner), " ")
	checkErr(t, err, ErrTeamName)
	_, err = f.CreateTeam(ctx, browser(member), "Red")
	checkErr(t, err, ErrForbidden)
	_, err = f.CreateTeam(ctx, Actor{owner, store.SessionAgent}, "Red")
	checkErr(t, err, ErrForbidden)
	red := require[TeamSummary](t)(f.CreateTeam(ctx, browser(owner), " Red "))
	if red.Name != "Red" || red.Activated {
		t.Fatalf("new team = %+v", red)
	}
	if a := f.audits.last(t, "team_created"); a.TeamID == nil || *a.TeamID != red.ID || a.TargetUserID != nil {
		t.Fatalf("team audit = %+v", a)
	}
	if _, ok := teamRoles(t, f.fixture, owner)[red.ID]; ok {
		t.Fatal("creating a team joined it")
	}
	_, err = f.ResolveMembership(ctx, browser(owner), red.ID)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.ResolveMembership(ctx, browser(owner), 9999)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.ListTeams(ctx, browser(member), 0, 10)
	checkErr(t, err, ErrForbidden)
	_, err = f.InviteFirstAdmin(ctx, browser(member), red.ID, "ada@example.test")
	checkErr(t, err, ErrForbidden)
	_, err = f.InviteFirstAdmin(ctx, browser(owner), 9999, "ada@example.test")
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.InviteFirstAdmin(ctx, browser(owner), defaultTeamID(t, f.fixture), "ada@example.test")
	checkErr(t, err, ErrTeamActive)

	first := require[IssuedTeamInvite](t)(f.InviteFirstAdmin(ctx, browser(owner), red.ID, "ada@example.test"))
	if first.Role != store.TeamAdmin || first.TeamID != red.ID || !first.ExpiresAt.Equal(f.nowAt.AddDate(0, 0, 7)) {
		t.Fatalf("first admin invitation = %+v", first)
	}
	invites := require[[]TeamInvitation](t)(f.ListTeamInvites(ctx, browser(owner), red.ID, 0, 10))
	if len(invites) != 1 || invites[0].Status != "pending" {
		t.Fatalf("instance admin sees first admin invitations = %+v", invites)
	}
	// One outstanding first-admin invitation: a new one replaces it.
	second := require[IssuedTeamInvite](t)(f.InviteFirstAdmin(ctx, browser(owner), red.ID, "ada@example.test"))
	_, err = f.InspectTeamInvite(ctx, inviteToken(t, first))
	checkErr(t, err, ErrInvite)
	info := require[TeamInviteInfo](t)(f.InspectTeamInvite(ctx, inviteToken(t, second)))
	if info.TeamName != "Red" || info.Role != store.TeamAdmin || info.Email != "ada@example.test" {
		t.Fatalf("inspection = %+v", info)
	}
	ada := require[SignInResult](t)(f.RedeemTeamInvite(ctx, inviteToken(t, second), "Ada", firstPass))
	if ada.Account.Role != store.RoleMember || ada.Account.EmailVerifiedAt != nil {
		t.Fatalf("first admin account = %+v", ada.Account)
	}
	if roles := teamRoles(t, f.fixture, ada.Account.ID); len(roles) != 1 || roles[red.ID] != store.TeamAdmin {
		t.Fatalf("first admin roles = %v", roles)
	}
	teams := require[[]TeamSummary](t)(f.ListTeams(ctx, browser(owner), 0, 10))
	if len(teams) != 2 || teams[0].ID != red.ID || !teams[0].Activated || !teams[1].Activated {
		t.Fatalf("teams = %+v", teams)
	}
	// Activated: the first-admin route is closed and instance authority
	// reaches no members or invitations.
	_, err = f.InviteFirstAdmin(ctx, browser(owner), red.ID, "other@example.test")
	checkErr(t, err, ErrTeamActive)
	_, err = f.ListTeamInvites(ctx, browser(owner), red.ID, 0, 10)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.ListMembers(ctx, browser(owner), red.ID)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.RemoveMember(ctx, browser(owner), red.ID, ada.Account.ID)
	checkErr(t, err, ErrTeamForbidden)

	// An instance admin may name themselves; joining still takes their
	// explicit acceptance.
	blue := require[TeamSummary](t)(f.CreateTeam(ctx, browser(owner), "Blue")).ID
	self := require[IssuedTeamInvite](t)(f.InviteFirstAdmin(ctx, browser(owner), blue, ownerEmail))
	if _, ok := teamRoles(t, f.fixture, owner)[blue]; ok {
		t.Fatal("self invitation joined before acceptance")
	}
	_, err = f.RedeemTeamInvite(ctx, inviteToken(t, self), "Owner", firstPass)
	checkErr(t, err, ErrInviteSignIn)
	joined := require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(owner), inviteToken(t, self)))
	if joined.TeamID != blue || joined.Role != store.TeamAdmin {
		t.Fatalf("self acceptance = %+v", joined)
	}
	if a := f.audits.last(t, "team_invite_accepted"); a.TeamID == nil || *a.TeamID != blue || a.ActorUserID == nil || *a.ActorUserID != owner {
		t.Fatalf("acceptance audit = %+v", a)
	}
}

func TestTeamsConcurrentFirstAdminAcceptanceAndReplacement(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	red := require[TeamSummary](t)(f.CreateTeam(ctx, browser(owner), "Red")).ID
	invite := require[IssuedTeamInvite](t)(f.InviteFirstAdmin(ctx, browser(owner), red, "ada@example.test"))
	token := inviteToken(t, invite)
	_, errs := raceTwo(func(i int) (bool, error) {
		if i == 0 {
			_, err := f.RedeemTeamInvite(ctx, token, "Ada", firstPass)
			return true, err
		}
		_, err := f.InviteFirstAdmin(ctx, browser(owner), red, "bea@example.test")
		return true, err
	})
	switch {
	case errs[0] == nil:
		checkErr(t, errs[1], ErrTeamActive)
	case errs[1] == nil:
		checkErr(t, errs[0], ErrInvite)
	default:
		t.Fatalf("both failed: %v, %v", errs[0], errs[1])
	}
	invites := 0
	checkErr(t, f.database.ReadAccess(ctx, func(r store.Access) error {
		gs, err := r.ListTeamInvites(ctx, red, 0, 10)
		for _, g := range gs {
			if g.ConsumedAt == nil && g.RevokedAt == nil {
				invites++
			}
		}
		return err
	}), nil)
	if errs[0] == nil && invites != 0 || errs[1] == nil && invites != 1 {
		t.Fatalf("open invitations after the race = %d", invites)
	}
}

func TestTeamInvitationIdentityBindingAndSingleUse(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	def := defaultTeamID(t, f.fixture)
	red, ada := newTeamWithAdmin(t, f.fixture, owner, "Red", "ada@example.test")
	bob := person(t, f.fixture, owner, "bob@example.test", "Bob")
	carol := person(t, f.fixture, owner, "carol@example.test", "Carol")
	if roles := teamRoles(t, f.fixture, bob.Account.ID); len(roles) != 1 || roles[def] != store.TeamMember {
		t.Fatalf("instance invitation roles = %v", roles)
	}
	admin := browser(ada.Account.ID)

	// Issuance looks the same with or without an account.
	known := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "Bob@Example.test", store.TeamMember))
	unknown := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "nobody@example.test", store.TeamMember))
	if known.Role != unknown.Role || known.TeamID != unknown.TeamID || !known.ExpiresAt.Equal(unknown.ExpiresAt) {
		t.Fatal("issuance differs by account existence")
	}
	if a := f.audits.last(t, "team_invite_issued"); a.TeamID == nil || *a.TeamID != red || a.GrantID == nil || *a.GrantID != unknown.ID {
		t.Fatalf("issuance audit = %+v", a)
	}
	_, err := f.InviteMember(ctx, admin, red, "bob@example.test", store.TeamAdmin)
	checkErr(t, err, ErrInviteExists)
	_, err = f.InviteMember(ctx, admin, red, "x@example.test", "owner")
	checkErr(t, err, ErrRole)
	token := inviteToken(t, known)

	// A known account must sign in; a link alone creates nothing.
	_, err = f.RedeemTeamInvite(ctx, token, "Impostor", firstPass)
	checkErr(t, err, ErrInviteSignIn)
	_, err = f.AcceptTeamInvite(ctx, browser(carol.Account.ID), token)
	checkErr(t, err, ErrInvite)
	_, err = f.AcceptTeamInvite(ctx, Actor{bob.Account.ID, store.SessionAgent}, token)
	checkErr(t, err, ErrForbidden)
	_, err = f.AcceptTeamInvite(ctx, browser(bob.Account.ID), "not-a-token")
	checkErr(t, err, ErrInvite)
	results, errs := raceTwo(func(int) (TeamMembership, error) {
		return f.AcceptTeamInvite(ctx, browser(bob.Account.ID), token)
	})
	if got := results[winner(t, errs, ErrInvite)]; got.TeamID != red || got.Role != store.TeamMember {
		t.Fatalf("acceptance = %+v", got)
	}
	if roles := teamRoles(t, f.fixture, bob.Account.ID); len(roles) != 2 || roles[def] != store.TeamMember || roles[red] != store.TeamMember {
		t.Fatalf("dual membership = %v", roles)
	}
	_, err = f.AcceptTeamInvite(ctx, browser(bob.Account.ID), token)
	checkErr(t, err, ErrInvite)
	_, err = f.InviteMember(ctx, admin, red, "bob@example.test", store.TeamAdmin)
	checkErr(t, err, ErrAlreadyMember)
	if _, err := signIn(ctx, f.fixture, "bob@example.test", firstPass); err != nil {
		t.Fatalf("acceptance changed the credential: %v", err)
	}

	// An address that registers after issuance must sign in and accept.
	dana := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "dana@example.test", store.TeamAdmin))
	danaAccount := person(t, f.fixture, owner, "dana@example.test", "Dana").Account.ID
	_, err = f.RedeemTeamInvite(ctx, inviteToken(t, dana), "Dana", firstPass)
	checkErr(t, err, ErrInviteSignIn)
	_ = require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(danaAccount), inviteToken(t, dana)))
	if teamRoles(t, f.fixture, danaAccount)[red] != store.TeamAdmin {
		t.Fatal("late registration did not join with the invited role")
	}

	// Replacement kills the old link and pins the account known now.
	erin := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "erin@example.test", store.TeamMember))
	erinAccount := person(t, f.fixture, owner, "erin@example.test", "Erin").Account.ID
	replaced := require[IssuedTeamInvite](t)(f.ReplaceTeamInvite(ctx, admin, red, erin.ID))
	_, err = f.AcceptTeamInvite(ctx, browser(erinAccount), inviteToken(t, erin))
	checkErr(t, err, ErrInvite)
	_, err = f.RedeemTeamInvite(ctx, inviteToken(t, replaced), "Erin", firstPass)
	checkErr(t, err, ErrInviteSignIn)
	_, err = f.ReplaceTeamInvite(ctx, browser(bob.Account.ID), red, replaced.ID)
	checkErr(t, err, ErrTeamForbidden)
	checkErr(t, f.RevokeTeamInvite(ctx, admin, red, replaced.ID), nil)
	_, err = f.AcceptTeamInvite(ctx, browser(erinAccount), inviteToken(t, replaced))
	checkErr(t, err, ErrInvite)
	checkErr(t, f.RevokeTeamInvite(ctx, admin, red, replaced.ID), ErrInvite)
	checkErr(t, f.RevokeTeamInvite(ctx, admin, def, unknown.ID), ErrTeamForbidden)

	// A disabled account cannot accept.
	fay := person(t, f.fixture, owner, "fay@example.test", "Fay").Account.ID
	fayInvite := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "fay@example.test", store.TeamMember))
	checkErr(t, f.Disable(ctx, owner, fay), nil)
	_, err = f.AcceptTeamInvite(ctx, browser(fay), inviteToken(t, fayInvite))
	checkErr(t, err, ErrSession)

	// Concurrent new-account redemptions create one login.
	newbie := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "gus@example.test", store.TeamMember))
	created, errs := raceTwo(func(int) (SignInResult, error) {
		return f.RedeemTeamInvite(ctx, inviteToken(t, newbie), "Gus", firstPass)
	})
	gus := created[winner(t, errs, ErrInvite)].Account
	if teamRoles(t, f.fixture, gus.ID)[red] != store.TeamMember || len(teamRoles(t, f.fixture, gus.ID)) != 1 {
		t.Fatal("redemption did not create exactly the Red membership")
	}

	// Expiry ends an invitation; history keeps it.
	late := require[IssuedTeamInvite](t)(f.InviteMember(ctx, admin, red, "hal@example.test", store.TeamMember))
	f.nowAt = late.ExpiresAt
	_, err = f.RedeemTeamInvite(ctx, inviteToken(t, late), "Hal", firstPass)
	checkErr(t, err, ErrInvite)
	history := require[[]TeamInvitation](t)(f.ListTeamInvites(ctx, admin, red, 0, 1))
	if len(history) != 1 || history[0].Status != "expired" {
		t.Fatalf("history = %+v", history)
	}
}

func TestTeamInvitationNeedsIssuerAuthorityAtAcceptance(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	red, ada := newTeamWithAdmin(t, f.fixture, owner, "Red", "ada@example.test")
	bob := person(t, f.fixture, owner, "bob@example.test", "Bob").Account.ID
	bobInvite := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(ada.Account.ID), red, "bob@example.test", store.TeamAdmin))
	_ = require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(bob), inviteToken(t, bobInvite)))
	// Ada's outstanding invitations stop when she stops administering Red.
	pending := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(ada.Account.ID), red, "cy@example.test", store.TeamMember))
	_ = require[MembershipChange](t)(f.SetMemberRole(ctx, browser(bob), red, ada.Account.ID, store.TeamMember))
	_, err := f.RedeemTeamInvite(ctx, inviteToken(t, pending), "Cy", firstPass)
	checkErr(t, err, ErrInvite)
	// A legacy instance invitation stays valid only while its issuer is an
	// instance admin.
	second := person(t, f.fixture, owner, "eve@example.test", "Eve").Account.ID
	checkErr(t, f.SetRole(ctx, owner, second, store.RoleAdmin), nil)
	legacy := require[IssuedGrant](t)(f.Invite(ctx, second, "dee@example.test"))
	checkErr(t, f.SetRole(ctx, owner, second, store.RoleMember), nil)
	_, err = f.RedeemInvite(ctx, linkToken(t, legacy.Link, store.GrantInvite), "Dee", firstPass)
	checkErr(t, err, ErrInvite)
}

func agentCredential(t *testing.T, f *fixture, team, user int64) store.TokenDigest {
	t.Helper()
	_, digest := newSecret()
	checkErr(t, f.database.WriteAccess(t.Context(), func(r store.Access) error {
		m, err := r.ActiveMembership(t.Context(), team, user)
		if err != nil {
			return err
		}
		_, err = r.InsertSession(t.Context(), digest, store.AuthSession{UserID: user, Audience: store.SessionAgent, CreatedAt: f.nowAt,
			ExpiresAt: f.nowAt.Add(sessionLifetime), TeamID: &team, MembershipGeneration: &m.Generation})
		return err
	}), nil)
	return digest
}

func agentActive(t *testing.T, f *fixture, digest store.TokenDigest, team int64) bool {
	t.Helper()
	var ok bool
	checkErr(t, f.database.ReadAccess(t.Context(), func(r store.Access) error {
		_, err := r.ActiveTeamAgentSession(t.Context(), digest, team, f.nowAt)
		ok = err == nil
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}), nil)
	return ok
}

func TestTeamMembershipRolesRemovalAndLastAdmin(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	def := defaultTeamID(t, f.fixture)
	red, ada := newTeamWithAdmin(t, f.fixture, owner, "Red", "ada@example.test")
	alice := ada.Account.ID
	bob := person(t, f.fixture, owner, "bob@example.test", "Bob")
	invite := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(alice), red, "bob@example.test", store.TeamMember))
	_ = require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(bob.Account.ID), inviteToken(t, invite)))
	b := bob.Account.ID

	// Members manage nothing; team admins manage only memberships.
	_, err := f.ListMembers(ctx, browser(b), red)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.InviteMember(ctx, browser(b), red, "x@example.test", store.TeamMember)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.SetMemberRole(ctx, browser(b), red, b, store.TeamAdmin)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.SetMemberRole(ctx, Actor{alice, store.SessionAgent}, red, b, store.TeamAdmin)
	checkErr(t, err, ErrForbidden)
	_, err = f.ResetMember(ctx, alice, b)
	checkErr(t, err, ErrForbidden)
	checkErr(t, f.Disable(ctx, alice, b), ErrForbidden)
	checkErr(t, f.SetRole(ctx, alice, b, store.RoleAdmin), ErrForbidden)
	_, err = f.ListMembers(ctx, browser(alice), def)
	checkErr(t, err, ErrTeamForbidden)

	members := require[[]Member](t)(f.ListMembers(ctx, browser(alice), red))
	if len(members) != 2 || members[0].UserID != alice || members[0].Role != store.TeamAdmin || members[1].UserID != b {
		t.Fatalf("members = %+v", members)
	}
	_, err = f.SetMemberRole(ctx, browser(alice), red, alice, store.TeamMember)
	checkErr(t, err, ErrLastTeamAdmin)
	_, err = f.RemoveMember(ctx, browser(alice), red, alice)
	checkErr(t, err, ErrLastTeamAdmin)
	checkErr(t, f.Disable(ctx, owner, alice), ErrLastTeamAdmin)
	_, err = f.SetMemberRole(ctx, browser(alice), red, 9999, store.TeamAdmin)
	checkErr(t, err, ErrMemberUnavailable)

	// A role change bumps the generation: Bob's Red agent credential stops.
	agent := agentCredential(t, f.fixture, red, b)
	if !agentActive(t, f.fixture, agent, red) {
		t.Fatal("bound agent credential inactive")
	}
	change := require[MembershipChange](t)(f.SetMemberRole(ctx, browser(alice), red, b, store.TeamAdmin))
	if change.Role != store.TeamAdmin || change.Status != store.MembershipActive || change.Generation < 2 || agentActive(t, f.fixture, agent, red) {
		t.Fatalf("promotion = %+v", change)
	}
	if a := f.audits.last(t, "team_role_promoted"); a.TeamID == nil || *a.TeamID != red || a.TargetUserID == nil || *a.TargetUserID != b {
		t.Fatalf("promotion audit = %+v", a)
	}

	// Two admins demoting themselves at once keep one.
	_, errs := raceTwo(func(i int) (MembershipChange, error) {
		id := []int64{alice, b}[i]
		return f.SetMemberRole(ctx, browser(id), red, id, store.TeamMember)
	})
	won := winner(t, errs, ErrLastTeamAdmin)
	admin := []int64{b, alice}[won]
	if count := activeAdmins(t, f.fixture, red); count != 1 {
		t.Fatalf("active Red admins = %d", count)
	}
	other := []int64{alice, b}[won]
	_ = require[MembershipChange](t)(f.SetMemberRole(ctx, browser(admin), red, other, store.TeamAdmin))

	// Removal racing a global disable keeps one admin too.
	_, errs = raceTwo(func(i int) (bool, error) {
		if i == 0 {
			_, err := f.RemoveMember(ctx, browser(alice), red, alice)
			return true, err
		}
		return true, f.Disable(ctx, owner, b)
	})
	_ = winner(t, errs, ErrLastTeamAdmin)
	if count := activeAdmins(t, f.fixture, red); count != 1 {
		t.Fatalf("active Red admins after removal and disable = %d", count)
	}
}

func activeAdmins(t *testing.T, f *fixture, team int64) int {
	t.Helper()
	var n int
	checkErr(t, f.database.ReadAccess(t.Context(), func(r store.Access) error {
		var err error
		n, err = r.CountActiveTeamAdmins(t.Context(), team)
		return err
	}), nil)
	return n
}

func TestTeamRemovalKeepsAccountOtherTeamsAndSessions(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	def := defaultTeamID(t, f.fixture)
	red, ada := newTeamWithAdmin(t, f.fixture, owner, "Red", "ada@example.test")
	alice := ada.Account.ID
	bob := person(t, f.fixture, owner, "bob@example.test", "Bob")
	b := bob.Account.ID
	invite := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(alice), red, "bob@example.test", store.TeamAdmin))
	_ = require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(b), inviteToken(t, invite)))
	pending := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(b), red, "cy@example.test", store.TeamMember))
	redAgent, defaultAgent := agentCredential(t, f.fixture, red, b), agentCredential(t, f.fixture, def, b)

	f.audits.failOn = "team_member_removed"
	_, err := f.RemoveMember(ctx, browser(alice), red, b)
	checkErr(t, err, errAuditWrite)
	if teamRoles(t, f.fixture, b)[red] != store.TeamAdmin || !agentActive(t, f.fixture, redAgent, red) {
		t.Fatal("failed removal committed")
	}
	f.audits.failOn = ""
	removed := require[MembershipChange](t)(f.RemoveMember(ctx, browser(alice), red, b))
	if removed.Status != store.MembershipRemoved || removed.Role != store.TeamAdmin {
		t.Fatalf("removal = %+v", removed)
	}
	if roles := teamRoles(t, f.fixture, b); len(roles) != 1 || roles[def] != store.TeamMember {
		t.Fatalf("roles after removal = %v", roles)
	}
	if agentActive(t, f.fixture, redAgent, red) || !agentActive(t, f.fixture, defaultAgent, def) {
		t.Fatal("removal revoked the wrong team credentials")
	}
	if identity, err := f.Authenticate(ctx, bob.Token.Reveal(), store.SessionBrowser, false); err != nil || identity.Account.ID != b {
		t.Fatalf("removal ended the browser session: %v", err)
	}
	_, err = f.ResolveMembership(ctx, browser(b), red)
	checkErr(t, err, ErrTeamForbidden)
	_, err = f.RedeemTeamInvite(ctx, inviteToken(t, pending), "Cy", firstPass)
	checkErr(t, err, ErrInvite)
	_, err = f.RemoveMember(ctx, browser(alice), red, b)
	checkErr(t, err, ErrMemberUnavailable)
	// A removed member can be invited back explicitly.
	again := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(alice), red, "bob@example.test", store.TeamMember))
	back := require[TeamMembership](t)(f.AcceptTeamInvite(ctx, browser(b), inviteToken(t, again)))
	if back.Role != store.TeamMember || back.Status != store.MembershipActive {
		t.Fatalf("rejoin = %+v", back)
	}
	// Disabling the sole admin of Red is refused; with another admin it
	// succeeds and ends the disabled admin's outstanding invitations.
	_ = require[MembershipChange](t)(f.SetMemberRole(ctx, browser(alice), red, b, store.TeamAdmin))
	open := require[IssuedTeamInvite](t)(f.InviteMember(ctx, browser(alice), red, "dot@example.test", store.TeamMember))
	checkErr(t, f.Disable(ctx, owner, alice), nil)
	_, err = f.RedeemTeamInvite(ctx, inviteToken(t, open), "Dot", firstPass)
	checkErr(t, err, ErrInvite)
	checkErr(t, f.Disable(ctx, owner, b), ErrLastTeamAdmin)
	// The disabled admin's row holds no authority; Bob can still remove it.
	_ = require[MembershipChange](t)(f.RemoveMember(ctx, browser(b), red, alice))
	if got := require[[]Member](t)(f.ListMembers(ctx, browser(b), red)); len(got) != 1 || got[0].UserID != b {
		t.Fatalf("members after removing the disabled admin = %+v", got)
	}
}

func TestTeamsRecoveryStaysWithInstanceAuthority(t *testing.T) {
	f := newTeamsFixture(t)
	ctx := t.Context()
	owner := claim(t, f.fixture).Account.ID
	red, ada := newTeamWithAdmin(t, f.fixture, owner, "Red", "ada@example.test")
	_, err := f.RecoverAdmin(ctx, "ada@example.test")
	checkErr(t, err, ErrAccountUnavailable)
	link := require[Link](t)(f.RecoverAdmin(ctx, ownerEmail))
	checkErr(t, f.RedeemReset(ctx, linkToken(t, link, store.GrantPasswordReset), secondPass), nil)
	// An instance admin's member reset of a team admin replaces only the
	// password; the team role stays.
	reset := require[IssuedGrant](t)(f.ResetMember(ctx, owner, ada.Account.ID))
	checkErr(t, f.RedeemReset(ctx, linkToken(t, reset.Link, store.GrantPasswordReset), thirdPass), nil)
	if roles := teamRoles(t, f.fixture, ada.Account.ID); len(roles) != 1 || roles[red] != store.TeamAdmin {
		t.Fatalf("roles after reset = %v", roles)
	}
}
