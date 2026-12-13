package storetest

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("TeamsDefaultTeam", caseTeamsDefaultTeam)
	register("TeamsReconcile", caseTeamsReconcile)
	register("TeamsReconcileRace", caseTeamsReconcileRace)
	register("TeamInvites", caseTeamInvites)
	register("TeamAgentSessions", caseTeamAgentSessions)
	register("TeamInviteLookups", caseTeamInviteLookups)
	register("TeamRemovedMemberships", caseTeamRemovedMemberships)
}

var teamsNow = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

// claimTeams claims a shared installation for user 1 (owner@example.test).
func claimTeams(t *testing.T, s *db.Store) {
	t.Helper()
	ctx := t.Context()
	setup := store.TokenDigest{0xfe}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if _, err := db.ConfigureAccessTx(ctx, r, ptr(true)); err != nil {
			return err
		}
		if _, err := r.InsertGrant(ctx, setup, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)}); err != nil {
			return err
		}
		_, err := db.ClaimInstallationTx(ctx, r, setup, store.AccountInput{DisplayName: "Owner", Email: "owner@example.test"}, "verifier", teamsNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func defaultTeam(t *testing.T, s *db.Store) store.Team {
	t.Helper()
	var team store.Team
	if err := s.ReadAccess(t.Context(), func(r store.Access) error {
		var err error
		team, err = r.DefaultTeam(t.Context())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return team
}

func insertMember(t *testing.T, s *db.Store, email string) int64 {
	t.Helper()
	var id int64
	if err := s.WriteAccess(t.Context(), func(r store.Access) error {
		var err error
		id, err = r.InsertMember(t.Context(), store.AccountInput{DisplayName: email, Email: email})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func putMembership(t *testing.T, s *db.Store, team, user int64, role store.TeamRole, status store.MembershipStatus) store.TeamMembership {
	t.Helper()
	var m store.TeamMembership
	if err := s.WriteAccess(t.Context(), func(r store.Access) error {
		var err error
		m, err = r.PutMembership(t.Context(), store.TeamMembership{TeamID: team, UserID: user, Role: role, Status: status}, teamsNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

// activeRole is the account's effective role in the team, "" without one.
func activeRole(t *testing.T, s *db.Store, team, user int64) store.TeamRole {
	t.Helper()
	var role store.TeamRole
	if err := s.ReadAccess(t.Context(), func(r store.Access) error {
		m, err := r.ActiveMembership(t.Context(), team, user)
		if errors.Is(err, db.ErrNotFound) {
			return nil
		}
		role = m.Role
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return role
}

// Every installation has one default team from migration: personal user 1
// is its implicit admin; a pending installation grants nothing until the
// claim; concurrent startup and restarts keep the same team.
func caseTeamsDefaultTeam(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	yes := true
	team := defaultTeam(t, s)
	if team.ID <= 0 || team.Name != "Default" {
		t.Fatalf("default team = %+v", team)
	}
	if role := activeRole(t, s, team.ID, db.DefaultUser); role != store.TeamAdmin {
		t.Fatalf("personal user 1 team role = %q", role)
	}
	for _, err := range race(4, func(int) error {
		_, err := s.ConfigureAccess(ctx, &yes)
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if role := activeRole(t, s, team.ID, db.DefaultUser); role != "" {
		t.Fatalf("pending user 1 holds team role %q before the claim", role)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		m, err := r.Membership(ctx, team.ID, db.DefaultUser)
		if err != nil || m.Role != store.TeamAdmin || m.Status != store.MembershipActive {
			t.Fatalf("pending stored membership = %+v, %v", m, err)
		}
		a, err := r.Account(ctx, db.DefaultUser)
		if err != nil || a.Email != nil {
			t.Fatalf("pending user 1 gained a login: %+v, %v", a, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	setup := store.TokenDigest{0xfe}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.InsertGrant(ctx, setup, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimInstallation(ctx, setup, store.AccountInput{DisplayName: "Owner", Email: "owner@example.test"}, "verifier", teamsNow); err != nil {
		t.Fatal(err)
	}
	restarted := db.NewStore(e)
	if again := defaultTeam(t, restarted); again != team {
		t.Fatalf("default team after restart = %+v, want %+v", again, team)
	}
	if role := activeRole(t, restarted, team.ID, db.DefaultUser); role != store.TeamAdmin {
		t.Fatalf("claimed user 1 team role = %q", role)
	}
	if err := restarted.WriteAccess(ctx, func(r store.Access) error {
		ms, err := r.AccountMemberships(ctx, db.DefaultUser)
		if err != nil || len(ms) != 1 || ms[0].TeamID != team.ID {
			t.Fatalf("user 1 memberships = %+v, %v", ms, err)
		}
		other, err := r.InsertTeam(ctx, " Red ", teamsNow)
		if err != nil || other.ID <= team.ID || other.Name != "Red" {
			t.Fatalf("new team = %+v, %v", other, err)
		}
		got, err := r.Team(ctx, other.ID)
		if err != nil || got != other {
			t.Fatalf("team lookup = %+v, %v", got, err)
		}
		if _, err := r.Team(ctx, other.ID+1); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("unknown team = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if again := defaultTeam(t, restarted); again != team {
		t.Fatalf("a new team replaced the default: %+v", again)
	}
}

// The one-time reconciliation maps legacy account changes made after the
// migration onto the default team, commits its marker with them, and never
// runs again: a membership removed later stays removed across restarts.
// A failed transaction leaves neither memberships nor the marker.
func caseTeamsReconcile(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	ada := insertMember(t, s, "ada@example.test")
	bob := insertMember(t, s, "bob@example.test")
	cy := insertMember(t, s, "cy@example.test")
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if err := r.SetAccountRole(ctx, ada, store.RoleAdmin); err != nil {
			return err
		}
		return r.DisableAccount(ctx, bob)
	}); err != nil {
		t.Fatal(err)
	}
	// Legacy paths stay authoritative: they write no memberships.
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		if _, err := r.Membership(ctx, team, ada); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("legacy insert wrote a membership: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	errBoom := errors.New("boom")
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if _, err := r.MapDefaultTeam(ctx, teamsNow); err != nil {
			return err
		}
		if err := r.MarkTeamsReconciled(ctx, teamsNow); err != nil {
			return err
		}
		return errBoom
	}); !errors.Is(err, errBoom) {
		t.Fatalf("failing reconciliation = %v", err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		at, err := r.TeamsReconciledAt(ctx)
		if err != nil || at != nil {
			t.Fatalf("rolled back marker = %v, %v", at, err)
		}
		if _, err := r.Membership(ctx, team, ada); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("rolled back membership = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if done, err := s.ReconcileTeams(ctx, teamsNow); err != nil || !done {
		t.Fatalf("reconcile = %v, %v", done, err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		ms, err := r.TeamMemberships(ctx, team)
		if err != nil {
			return err
		}
		got := map[int64]store.TeamMembership{}
		for _, m := range ms {
			got[m.UserID] = m
		}
		for user, role := range map[int64]store.TeamRole{db.DefaultUser: store.TeamAdmin, ada: store.TeamAdmin, bob: store.TeamMember, cy: store.TeamMember} {
			if m := got[user]; m.Role != role || m.Status != store.MembershipActive {
				t.Fatalf("user %d membership = %+v, want active %s", user, m, role)
			}
		}
		if len(ms) != 4 {
			t.Fatalf("memberships = %+v", ms)
		}
		if n, err := r.CountActiveTeamAdmins(ctx, team); err != nil || n != 2 {
			t.Fatalf("active team admins = %d, %v", n, err)
		}
		if _, err := r.ActiveMembership(ctx, team, bob); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("disabled account has effective membership: %v", err)
		}
		at, err := r.TeamsReconciledAt(ctx)
		if err != nil || at == nil || !at.Equal(teamsNow) {
			t.Fatalf("marker = %v, %v", at, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Membership edits after reconciliation: a removal and a role change
	// bump the generation; an unchanged put does not; other memberships
	// stay as they were.
	red := insertTeam(t, s, "Red")
	putMembership(t, s, red, ada, store.TeamMember, store.MembershipActive)
	before := putMembership(t, s, team, cy, store.TeamMember, store.MembershipActive)
	removed := putMembership(t, s, team, ada, store.TeamAdmin, store.MembershipRemoved)
	promoted := putMembership(t, s, team, cy, store.TeamAdmin, store.MembershipActive)
	if before.Generation != 1 || removed.Generation != 2 || promoted.Generation != 2 {
		t.Fatalf("generations: unchanged %d, removed %d, promoted %d", before.Generation, removed.Generation, promoted.Generation)
	}
	if role := activeRole(t, s, red, ada); role != store.TeamMember {
		t.Fatalf("removal from the default team changed Red: %q", role)
	}
	for _, st := range []*db.Store{s, db.NewStore(e)} {
		if done, err := st.ReconcileTeams(ctx, teamsNow.Add(time.Hour)); err != nil || done {
			t.Fatalf("repeated reconcile = %v, %v", done, err)
		}
	}
	if role := activeRole(t, s, team, ada); role != "" {
		t.Fatalf("repeated reconcile recreated a removed membership: %q", role)
	}
	if role := activeRole(t, s, team, cy); role != store.TeamAdmin {
		t.Fatalf("repeated reconcile reverted a role change: %q", role)
	}
}

func insertTeam(t *testing.T, s *db.Store, name string) int64 {
	t.Helper()
	var id int64
	if err := s.WriteAccess(t.Context(), func(r store.Access) error {
		team, err := r.InsertTeam(t.Context(), name, teamsNow)
		id = team.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// Concurrent startups reconcile exactly once.
func caseTeamsReconcileRace(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	claimTeams(t, s)
	insertMember(t, s, "ada@example.test")
	var done atomic.Int32
	for _, err := range race(6, func(int) error {
		ok, err := s.ReconcileTeams(ctx, teamsNow)
		if ok {
			done.Add(1)
		}
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := done.Load(); n != 1 {
		t.Fatalf("%d reconciliations committed, want 1", n)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		team, err := r.DefaultTeam(ctx)
		if err != nil {
			return err
		}
		ms, err := r.TeamMemberships(ctx, team.ID)
		if err != nil || len(ms) != 2 {
			t.Fatalf("memberships = %+v, %v", ms, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Team invitations are bound to one team and role: the same address can
// be invited to several teams, never twice to one; redemption needs the
// matching team and role, once, before expiry. The legacy grant paths bind
// to the default team and never see another team's invitation.
func caseTeamInvites(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	red, blue := insertTeam(t, s, "Red"), insertTeam(t, s, "Blue")
	known := insertMember(t, s, "known@example.test")
	owner := db.DefaultUser
	in := func(team int64, role store.TeamRole, email string) store.TeamInvite {
		return store.TeamInvite{TeamID: team, Role: role, IssuerUserID: owner, Email: email, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)}
	}
	redInvite, blueInvite, expired := store.TokenDigest{10}, store.TokenDigest{11}, store.TokenDigest{12}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		for _, bad := range []store.TeamInvite{in(0, store.TeamMember, "x@example.test"), in(red, "owner", "x@example.test"), in(red, "", "x@example.test")} {
			if _, err := r.InsertTeamInvite(ctx, store.TokenDigest{99}, bad); !errors.Is(err, store.ErrUnscopedInvite) {
				t.Fatalf("unscoped invitation %+v = %v", bad, err)
			}
		}
		if _, err := r.InsertTeamInvite(ctx, redInvite, in(red, store.TeamAdmin, " Same@Example.test ")); err != nil {
			return err
		}
		if _, err := r.InsertTeamInvite(ctx, blueInvite, in(blue, store.TeamMember, "same@example.test")); err != nil {
			return err
		}
		k := in(red, store.TeamMember, "known@example.test")
		k.InviteeUserID = &known
		if _, err := r.InsertTeamInvite(ctx, store.TokenDigest{13}, k); err != nil {
			return err
		}
		old := in(blue, store.TeamMember, "late@example.test")
		old.CreatedAt, old.ExpiresAt = teamsNow.Add(-2*time.Hour), teamsNow.Add(-time.Hour)
		_, err := r.InsertTeamInvite(ctx, expired, old)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.InsertTeamInvite(ctx, store.TokenDigest{14}, in(red, store.TeamMember, "SAME@example.test"))
		return err
	}); !e.Errors().IsUniqueViolation(err) {
		t.Fatalf("second open invitation of one team = %v", err)
	}
	var legacyID int64
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		g, err := r.OpenTeamInvite(ctx, red, "same@EXAMPLE.test")
		if err != nil || g.TeamID == nil || *g.TeamID != red || g.TeamRole == nil || *g.TeamRole != store.TeamAdmin ||
			g.Email == nil || *g.Email != "Same@Example.test" || g.InviteeUserID != nil {
			t.Fatalf("open Red invitation = %+v, %v", g, err)
		}
		g, err = r.OpenTeamInvite(ctx, red, "known@example.test")
		if err != nil || g.InviteeUserID == nil || *g.InviteeUserID != known || g.TargetUserID != nil {
			t.Fatalf("known account invitation = %+v, %v", g, err)
		}
		if _, err := r.OpenTeamInvite(ctx, team, "same@example.test"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("Red invitation visible in the default team: %v", err)
		}
		// Legacy paths: bound to the default team, blind to other teams.
		legacyID, err = r.InsertGrant(ctx, store.TokenDigest{15}, store.AuthGrant{Purpose: store.GrantInvite, IssuerUserID: &owner,
			Email: ptr("same@example.test"), CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)})
		if err != nil {
			return err
		}
		lg, err := r.GrantByID(ctx, legacyID)
		if err != nil || lg.TeamID == nil || *lg.TeamID != team || lg.TeamRole == nil || *lg.TeamRole != store.TeamMember {
			t.Fatalf("legacy invitation scope = %+v, %v", lg, err)
		}
		if g, err := r.OpenGrant(ctx, store.GrantInvite, "same@example.test", 0); err != nil || g.ID != legacyID {
			t.Fatalf("legacy open invitation = %+v, %v", g, err)
		}
		if _, err := r.Grant(ctx, redInvite, store.GrantInvite); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("legacy lookup saw a Red invitation: %v", err)
		}
		if _, err := r.OpenGrant(ctx, store.GrantInvite, "late@example.test", 0); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("legacy open lookup saw a Blue invitation: %v", err)
		}
		invites, err := r.ListInvites(ctx, 0, 10)
		if err != nil || len(invites) != 1 || invites[0].ID != legacyID {
			t.Fatalf("legacy invitation list = %+v, %v", invites, err)
		}
		if _, err := r.ConsumeGrant(ctx, redInvite, store.GrantInvite, teamsNow); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("legacy redemption of a Red invitation = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	consume := func(d store.TokenDigest, team int64, role store.TeamRole) error {
		return s.WriteAccess(ctx, func(r store.Access) error {
			_, err := r.ConsumeTeamInvite(ctx, d, team, role, teamsNow)
			return err
		})
	}
	for label, err := range map[string]error{
		"wrong team":     consume(redInvite, blue, store.TeamAdmin),
		"wrong role":     consume(redInvite, red, store.TeamMember),
		"expired":        consume(expired, blue, store.TeamMember),
		"legacy as team": consume(store.TokenDigest{15}, red, store.TeamMember),
	} {
		if !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s redemption = %v", label, err)
		}
	}
	if err := consume(redInvite, red, store.TeamAdmin); err != nil {
		t.Fatalf("matching redemption = %v", err)
	}
	if err := consume(redInvite, red, store.TeamAdmin); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("replayed redemption = %v", err)
	}
	if err := consume(blueInvite, blue, store.TeamMember); err != nil {
		t.Fatalf("same address in another team = %v", err)
	}
	if err := s.InvalidateRestoredAccess(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		if _, err := r.OpenTeamInvite(ctx, red, "known@example.test"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("restored team invitation survived: %v", err)
		}
		if got, err := r.Team(ctx, red); err != nil || got.Name != "Red" {
			t.Fatalf("restore lost a team: %+v, %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Agent credentials bound to a team match only that team at the current
// membership generation of an effective membership. Legacy (unbound) agent
// credentials never carry team access. Revocation is targeted. Restart keeps
// credentials; restore discards them and keeps memberships.
func caseTeamAgentSessions(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	red, blue := insertTeam(t, s, "Red"), insertTeam(t, s, "Blue")
	bob := insertMember(t, s, "bob@example.test")
	m := putMembership(t, s, red, bob, store.TeamMember, store.MembershipActive)
	putMembership(t, s, blue, bob, store.TeamMember, store.MembershipActive)
	legacy, scoped, blueAgent, browser := store.TokenDigest{20}, store.TokenDigest{21}, store.TokenDigest{22}, store.TokenDigest{23}
	agent := func(team *int64, gen *int64) store.AuthSession {
		return store.AuthSession{UserID: bob, Audience: store.SessionAgent, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour),
			TeamID: team, MembershipGeneration: gen}
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if _, err := r.InsertSession(ctx, legacy, agent(nil, nil)); err != nil {
			return err
		}
		if _, err := r.InsertSession(ctx, scoped, agent(&red, &m.Generation)); err != nil {
			return err
		}
		if _, err := r.InsertSession(ctx, blueAgent, agent(&blue, ptr(int64(1)))); err != nil {
			return err
		}
		_, err := r.InsertSession(ctx, browser, store.AuthSession{UserID: bob, Audience: store.SessionBrowser, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.InsertSession(ctx, store.TokenDigest{24}, store.AuthSession{UserID: bob, Audience: store.SessionBrowser,
			CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour), TeamID: &red, MembershipGeneration: &m.Generation})
		return err
	}); err == nil {
		t.Fatal("stored a team-bound browser session")
	}
	match := func(d store.TokenDigest, team int64) error {
		return s.ReadAccess(ctx, func(r store.Access) error {
			got, err := r.ActiveTeamAgentSession(ctx, d, team, teamsNow)
			if err == nil && (got.TeamID == nil || *got.TeamID != team) {
				t.Fatalf("matched session %+v for team %d", got, team)
			}
			return err
		})
	}
	if err := match(scoped, red); err != nil {
		t.Fatalf("bound agent credential = %v", err)
	}
	for label, err := range map[string]error{
		"legacy agent in Red":   match(legacy, red),
		"Red agent in Blue":     match(scoped, blue),
		"browser as team agent": match(browser, red),
	} {
		if !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s = %v", label, err)
		}
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		got, err := r.ActiveSession(ctx, legacy, store.SessionAgent, teamsNow)
		if err != nil || got.TeamID != nil || got.MembershipGeneration != nil {
			t.Fatalf("legacy agent credential = %+v, %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A role change moves the generation past the credential.
	putMembership(t, s, red, bob, store.TeamAdmin, store.MembershipActive)
	if err := match(scoped, red); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("stale generation = %v", err)
	}
	if err := match(blueAgent, blue); err != nil {
		t.Fatalf("Red role change touched Blue: %v", err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		return r.RevokeTeamSessions(ctx, blue, bob, teamsNow)
	}); err != nil {
		t.Fatal(err)
	}
	if err := match(blueAgent, blue); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("revoked team credential = %v", err)
	}
	fresh := store.TokenDigest{25}
	gen := putMembership(t, s, red, bob, store.TeamAdmin, store.MembershipActive).Generation
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.InsertSession(ctx, fresh, agent(&red, &gen))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		if _, err := r.ActiveSession(ctx, legacy, store.SessionAgent, teamsNow); err != nil {
			t.Fatalf("targeted revocation touched another credential: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s = db.NewStore(e)
	if err := match(fresh, red); err != nil {
		t.Fatalf("restart dropped a credential: %v", err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error { return r.DisableAccount(ctx, bob) }); err != nil {
		t.Fatal(err)
	}
	if err := match(fresh, red); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("disabled account credential = %v", err)
	}
	if err := s.InvalidateRestoredAccess(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		got, err := r.Membership(ctx, red, bob)
		if err != nil || got.Role != store.TeamAdmin || got.Generation != gen {
			t.Fatalf("restore changed a membership: %+v, %v", got, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Teams v1 invitation management reads any team's scoped invitations by
// secret or ID, never unscoped or legacy-only grants; lists one team's
// history; revokes open invitations by team, issuer or both; lists teams;
// and audits the team an action concerns.
func caseTeamInviteLookups(t *testing.T, open Factory) {
	s := db.NewStore(open(t))
	ctx := t.Context()
	claimTeams(t, s)
	red, blue := insertTeam(t, s, "Red"), insertTeam(t, s, "Blue")
	ada := insertMember(t, s, "ada@example.test")
	owner := db.DefaultUser
	in := func(team, issuer int64, email string) store.TeamInvite {
		return store.TeamInvite{TeamID: team, Role: store.TeamMember, IssuerUserID: issuer, Email: email, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)}
	}
	ids := map[string]int64{}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		for i, c := range []struct {
			name         string
			team, issuer int64
		}{{"red-owner", red, owner}, {"red-ada", red, ada}, {"blue-ada", blue, ada}, {"blue-owner", blue, owner}} {
			id, err := r.InsertTeamInvite(ctx, store.TokenDigest{byte(40 + i)}, in(c.team, c.issuer, c.name+"@example.test"))
			if err != nil {
				return err
			}
			ids[c.name] = id
		}
		legacy, err := r.InsertGrant(ctx, store.TokenDigest{50}, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)})
		ids["setup"] = legacy
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		g, err := r.TeamInvite(ctx, store.TokenDigest{42})
		if err != nil || g.ID != ids["blue-ada"] || g.TeamID == nil || *g.TeamID != blue {
			t.Fatalf("Blue invitation by secret = %+v, %v", g, err)
		}
		if g, err := r.TeamInviteByID(ctx, ids["red-ada"]); err != nil || g.IssuerUserID == nil || *g.IssuerUserID != ada {
			t.Fatalf("Red invitation by ID = %+v, %v", g, err)
		}
		if _, err := r.TeamInvite(ctx, store.TokenDigest{50}); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("setup grant read as a team invitation: %v", err)
		}
		if _, err := r.TeamInviteByID(ctx, ids["setup"]); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("setup grant read by ID as a team invitation: %v", err)
		}
		page, err := r.ListTeamInvites(ctx, red, 0, 1)
		if err != nil || len(page) != 1 || page[0].ID != ids["red-ada"] {
			t.Fatalf("first Red page = %+v, %v", page, err)
		}
		page, err = r.ListTeamInvites(ctx, red, page[0].ID, 10)
		if err != nil || len(page) != 1 || page[0].ID != ids["red-owner"] {
			t.Fatalf("second Red page = %+v, %v", page, err)
		}
		teams, err := r.ListTeams(ctx, 0, 10)
		if err != nil || len(teams) != 3 || teams[0].ID != blue || teams[1].ID != red || teams[2].Name != "Default" {
			t.Fatalf("teams = %+v, %v", teams, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	openIDs := func() []int64 {
		var out []int64
		if err := s.ReadAccess(ctx, func(r store.Access) error {
			for _, team := range []int64{red, blue} {
				gs, err := r.ListTeamInvites(ctx, team, 0, 10)
				if err != nil {
					return err
				}
				for _, g := range gs {
					if g.RevokedAt == nil {
						out = append(out, g.ID)
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		slices.Sort(out)
		return out
	}
	revoke := func(team, issuer int64) error {
		return s.WriteAccess(ctx, func(r store.Access) error { return r.RevokeTeamInvites(ctx, team, issuer, teamsNow) })
	}
	if err := revoke(0, 0); !errors.Is(err, store.ErrUnscopedInvite) {
		t.Fatalf("unscoped revocation = %v", err)
	}
	if err := revoke(red, ada); err != nil {
		t.Fatal(err)
	}
	want := []int64{ids["red-owner"], ids["blue-ada"], ids["blue-owner"]}
	slices.Sort(want)
	if got := openIDs(); !slices.Equal(got, want) {
		t.Fatalf("open after revoking Ada's Red invitations = %v, want %v", got, want)
	}
	if err := revoke(0, ada); err != nil {
		t.Fatal(err)
	}
	want = []int64{ids["red-owner"], ids["blue-owner"]}
	slices.Sort(want)
	if got := openIDs(); !slices.Equal(got, want) {
		t.Fatalf("open after revoking Ada's invitations = %v, want %v", got, want)
	}
	if err := revoke(blue, 0); err != nil {
		t.Fatal(err)
	}
	if got := openIDs(); !slices.Equal(got, []int64{ids["red-owner"]}) {
		t.Fatalf("open after revoking Blue's invitations = %v", got)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		return r.InsertAccessAudit(ctx, store.AccessAudit{Action: "team_created", ActorUserID: &owner, TeamID: &red, CreatedAt: teamsNow})
	}); err != nil {
		t.Fatalf("team audit = %v", err)
	}
	missing := int64(999)
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		return r.InsertAccessAudit(ctx, store.AccessAudit{Action: "team_created", TeamID: &missing, CreatedAt: teamsNow})
	}); err == nil {
		t.Fatal("audited an unknown team")
	}
}

// Request scoping (#892) never infers a sole team for an account that has
// left or been removed from any team: HasRemovedMembership sees removed rows
// of that account only, and a re-added membership clears it.
func caseTeamRemovedMemberships(t *testing.T, open Factory) {
	s := db.NewStore(open(t))
	ctx := t.Context()
	claimTeams(t, s)
	red, blue := insertTeam(t, s, "Red"), insertTeam(t, s, "Blue")
	bob, carol := insertMember(t, s, "bob@example.test"), insertMember(t, s, "carol@example.test")
	removed := func(user int64) bool {
		t.Helper()
		var got bool
		if err := s.ReadAccess(ctx, func(r store.Access) error {
			var err error
			got, err = r.HasRemovedMembership(ctx, user)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	putMembership(t, s, red, bob, store.TeamMember, store.MembershipActive)
	putMembership(t, s, blue, bob, store.TeamMember, store.MembershipActive)
	putMembership(t, s, red, carol, store.TeamMember, store.MembershipActive)
	if removed(bob) || removed(carol) || removed(404) {
		t.Fatal("active memberships reported as removed")
	}
	putMembership(t, s, blue, bob, store.TeamMember, store.MembershipRemoved)
	if !removed(bob) {
		t.Fatal("removed Blue membership not reported")
	}
	if removed(carol) {
		t.Fatal("another account's removal leaked")
	}
	putMembership(t, s, blue, bob, store.TeamMember, store.MembershipActive)
	if removed(bob) {
		t.Fatal("re-added membership still reported as removed")
	}
}
