package storetest

import (
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("SharedAccess", caseSharedAccess)
	register("AccountManagement", caseAccountManagement)
}

func caseSharedAccess(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	yes, no := true, false
	personal, err := s.ConfigureAccess(ctx, &no)
	if err != nil || personal.Mode != store.AccessPersonal || personal.ID == "" {
		t.Fatalf("personal state = %+v, %v", personal, err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		a, err := r.Account(ctx, db.DefaultUser)
		if err != nil || a.Role != store.RoleAdmin || a.Status != store.AccountActive || a.Email != nil {
			t.Fatalf("implicit admin = %+v, %v", a, err)
		}
		_, err = r.LocalVerifier(ctx, db.DefaultUser)
		return err
	}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("personal verifier lookup = %v", err)
	}

	for _, err := range race(4, func(int) error {
		_, err := s.ConfigureAccess(ctx, &yes)
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	s = db.NewStore(e)
	pending, err := s.ConfigureAccess(ctx, nil)
	if err != nil || pending.Mode != store.AccessPending || pending.ID != personal.ID {
		t.Fatalf("sticky pending = %+v, %v", pending, err)
	}
	if _, err := s.ConfigureAccess(ctx, &no); !errors.Is(err, db.ErrSharedAccessRequired) {
		t.Fatalf("pending to personal = %v", err)
	}
	setup := store.TokenDigest{1}
	owner := store.AccountInput{DisplayName: " Owner ", Email: "  Name+Ops@Example.test "}
	verifier := "test verifier"
	if _, err := s.ClaimInstallation(ctx, setup, owner, verifier, now); !errors.Is(err, db.ErrSetupUnavailable) {
		t.Fatalf("claim without grant = %v", err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.InsertGrant(ctx, setup, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: now, ExpiresAt: now.Add(time.Minute)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.ConsumeGrant(ctx, setup, store.GrantPasswordReset, now)
		return err
	}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("consume wrong purpose = %v", err)
	}
	if _, err := s.ClaimInstallation(ctx, setup, owner, verifier, now.Add(time.Minute)); !errors.Is(err, db.ErrSetupUnavailable) {
		t.Fatalf("claim expired grant = %v", err)
	}
	if err := s.InvalidateRestoredAccess(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimInstallation(ctx, setup, owner, verifier, now); !errors.Is(err, db.ErrSetupUnavailable) {
		t.Fatalf("copied pending grant survived restore = %v", err)
	}
	setup = store.TokenDigest{5}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.InsertGrant(ctx, setup, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: now, ExpiresAt: now.Add(time.Minute)})
		return err
	}); err != nil {
		t.Fatalf("reissue after restoring pending installation: %v", err)
	}
	winners := 0
	for _, err := range race(8, func(int) error {
		_, err := s.ClaimInstallation(ctx, setup, owner, verifier, now)
		return err
	}) {
		switch {
		case err == nil:
			winners++
		case !errors.Is(err, db.ErrSetupUnavailable):
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("%d simultaneous claims succeeded", winners)
	}
	claimed, err := s.ConfigureAccess(ctx, nil)
	if err != nil || claimed.Mode != store.AccessClaimed || claimed.ID != personal.ID || claimed.ClaimedAt == nil || !claimed.ClaimedAt.Equal(now) {
		t.Fatalf("sticky claimed = %+v, %v", claimed, err)
	}
	if _, err := s.ConfigureAccess(ctx, &no); !errors.Is(err, db.ErrSharedAccessRequired) {
		t.Fatalf("claimed to personal = %v", err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		a, err := r.AccountByEmail(ctx, "\tNAME+ops@EXAMPLE.test ")
		if err != nil || a.ID != db.DefaultUser || a.DisplayName != "Owner" || a.Email == nil ||
			*a.Email != "Name+Ops@Example.test" || a.EmailVerifiedAt != nil || a.Role != store.RoleAdmin {
			t.Fatalf("claimed admin = %+v, %v", a, err)
		}
		v, err := r.LocalVerifier(ctx, a.ID)
		if err != nil || v != verifier {
			t.Fatal("claimed verifier missing or changed")
		}
		g, err := r.Grant(ctx, setup, store.GrantSetup)
		if err != nil || g.ConsumedAt == nil || g.RevokedAt != nil || g.IssuerUserID != nil {
			t.Fatalf("consumed setup = %+v, %v", g, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, err := range race(2, func(i int) error {
		return s.WriteAccess(ctx, func(r store.Access) error {
			email := []string{" Straße@Example.test ", "STRASSE@example.test"}[i]
			_, err := r.InsertMember(ctx, store.AccountInput{DisplayName: "Member", Email: email})
			return err
		})
	}) {
		if err == nil {
			winners++
		} else if !e.Errors().IsUniqueViolation(err) {
			t.Fatal(err)
		}
	}
	if winners != 2 {
		t.Fatalf("expected exactly one account for the canonical email, got %d", winners-1)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		for _, email := range []string{"Name.Ops@Example.test", "Name@Example.test"} {
			if _, err := r.InsertMember(ctx, store.AccountInput{DisplayName: "Member", Email: email}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("dot/plus-distinct addresses: %v", err)
	}

	session := store.TokenDigest{2}
	invite := store.TokenDigest{3}
	revoked := store.TokenDigest{4}
	ownerID := db.DefaultUser
	target := " Invite@Example.test "
	idle := now.Add(time.Minute)
	absolute := now.Add(time.Hour)
	var sessionID int64
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		var err error
		sessionID, err = r.InsertSession(ctx, session, store.AuthSession{UserID: ownerID, Audience: store.SessionBrowser,
			CreatedAt: now, ExpiresAt: absolute, IdleExpiresAt: &idle})
		if err != nil {
			return err
		}
		g := store.AuthGrant{Purpose: store.GrantInvite, IssuerUserID: &ownerID, Email: &target, CreatedAt: now, ExpiresAt: absolute}
		id, err := r.InsertGrant(ctx, revoked, g)
		if err != nil {
			return err
		}
		if err := r.RevokeGrant(ctx, id, now); err != nil {
			return err
		}
		_, err = r.InsertGrant(ctx, invite, g)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if _, err := r.ConsumeGrant(ctx, revoked, store.GrantInvite, now); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("revoked invite consumption = %v", err)
		}
		if _, err := r.ActiveSession(ctx, session, store.SessionCLI, now); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("cross-audience session lookup = %v", err)
		}
		if _, err := r.ActiveSession(ctx, session, store.SessionBrowser, idle); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("idle-expired session lookup = %v", err)
		}
		if err := r.ExtendSessionIdle(ctx, sessionID, now, absolute.Add(time.Hour)); err != nil {
			return err
		}
		current, err := r.ActiveSession(ctx, session, store.SessionBrowser, idle)
		if err != nil || current.IdleExpiresAt == nil || !current.IdleExpiresAt.Equal(absolute) {
			t.Fatalf("extended session = %+v, %v", current, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.InvalidateRestoredAccess(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		if _, err := r.ActiveSession(ctx, session, store.SessionBrowser, now); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("restored session accepted = %v", err)
		}
		if _, err := r.Grant(ctx, invite, store.GrantInvite); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("restored grant accepted = %v", err)
		}
		a, err := r.Installation(ctx)
		if err != nil || a.ID != personal.ID || a.Mode != store.AccessClaimed {
			t.Fatalf("restored installation = %+v, %v", a, err)
		}
		v, err := r.LocalVerifier(ctx, ownerID)
		if err != nil || v != verifier {
			t.Fatal("restore removed or changed verifier")
		}
		team, err := r.DefaultTeam(ctx)
		if err != nil {
			t.Fatalf("restore removed the default team: %v", err)
		}
		if m, err := r.ActiveMembership(ctx, team.ID, ownerID); err != nil || m.Role != store.TeamAdmin {
			t.Fatalf("restore changed the owner's default team membership: %+v, %v", m, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func caseAccountManagement(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	ownerID := db.DefaultUser
	owner := store.AccountInput{DisplayName: "Owner", Email: "Owner@Example.test"}
	member := store.AccountInput{DisplayName: "Member", Email: "Member@Example.test"}
	setup := store.TokenDigest{1}
	invited := "Invite@Example.test"
	var memberID, oldInviteID, newInviteID int64
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if _, err := db.ConfigureAccessTx(ctx, r, ptr(true)); err != nil {
			return err
		}
		setupID, err := r.InsertGrant(ctx, setup, store.AuthGrant{
			Purpose: store.GrantSetup, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
		})
		if err != nil {
			return err
		}
		a, err := db.ClaimInstallationTx(ctx, r, setup, owner, "initial verifier", now)
		if err != nil {
			return err
		}
		if err := r.InsertAccessAudit(ctx, store.AccessAudit{
			Action: "setup_claimed", ActorUserID: &a.ID, TargetUserID: &a.ID, GrantID: &setupID, CreatedAt: now,
		}); err != nil {
			return err
		}
		memberID, err = r.InsertMember(ctx, member)
		if err != nil {
			return err
		}
		if err := r.InsertLocalCredential(ctx, memberID, "initial member verifier"); err != nil {
			return err
		}
		invite := store.AuthGrant{
			Purpose: store.GrantInvite, IssuerUserID: &ownerID, Email: &invited,
			CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(-time.Minute),
		}
		oldInviteID, err = r.InsertGrant(ctx, store.TokenDigest{2}, invite)
		if err != nil {
			return err
		}
		got, err := r.OpenGrant(ctx, store.GrantInvite, " invite@EXAMPLE.test ", 0)
		if err != nil || got.ID != oldInviteID || !got.ExpiresAt.Before(now) {
			t.Fatalf("expired but open invite: %+v %v", got, err)
		}
		if err := r.RevokeGrant(ctx, oldInviteID, now); err != nil {
			return err
		}
		invite.CreatedAt, invite.ExpiresAt = now, now.Add(time.Hour)
		newInviteID, err = r.InsertGrant(ctx, store.TokenDigest{3}, invite)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		if err := r.SetAccountRole(ctx, memberID, store.RoleAdmin); err != nil {
			return err
		}
		if count, err := r.CountActiveAdmins(ctx); err != nil || count != 2 {
			t.Fatalf("promoted admins: %d, %v", count, err)
		}
		if err := r.UpdateDisplayName(ctx, memberID, " Renamed member "); err != nil {
			return err
		}
		if err := r.UpdateLocalVerifier(ctx, memberID, "replacement verifier"); err != nil {
			return err
		}
		if err := r.DisableAccount(ctx, memberID); err != nil {
			return err
		}
		count, err := r.CountActiveAdmins(ctx)
		if err != nil || count != 1 {
			t.Fatalf("remaining active admins: %d, %v", count, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	reset := store.AuthGrant{
		Purpose: store.GrantPasswordReset, TargetUserID: &ownerID, CreatedAt: now, ExpiresAt: now.Add(time.Minute),
	}
	winners := 0
	for _, err := range race(2, func(i int) error {
		return s.WriteAccess(ctx, func(r store.Access) error {
			_, err := r.InsertGrant(ctx, store.TokenDigest{4 + byte(i)}, reset)
			return err
		})
	}) {
		if err == nil {
			winners++
		} else if !e.Errors().IsUniqueViolation(err) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("reset insertion winners %d, want 1", winners)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		accounts, err := r.ListAccounts(ctx, 0, 1)
		if err != nil || len(accounts) != 1 || accounts[0].ID != memberID ||
			accounts[0].DisplayName != "Renamed member" || accounts[0].Role != store.RoleAdmin || accounts[0].Status != store.AccountDisabled {
			t.Fatalf("first account page: %+v %v", accounts, err)
		}
		accounts, err = r.ListAccounts(ctx, memberID, 1)
		if err != nil || len(accounts) != 1 || accounts[0].ID != ownerID {
			t.Fatalf("next account page: %+v %v", accounts, err)
		}
		if v, err := r.LocalVerifier(ctx, memberID); err != nil || v != "replacement verifier" {
			t.Fatal("updated verifier missing")
		}
		invites, err := r.ListInvites(ctx, 0, 1)
		if err != nil || len(invites) != 1 || invites[0].ID != newInviteID || invites[0].RevokedAt != nil {
			t.Fatalf("first invite page: %+v %v", invites, err)
		}
		invites, err = r.ListInvites(ctx, newInviteID, 1)
		if err != nil || len(invites) != 1 || invites[0].ID != oldInviteID || invites[0].RevokedAt == nil {
			t.Fatalf("next invite page: %+v %v", invites, err)
		}
		grant, err := r.GrantByID(ctx, oldInviteID)
		if err != nil || grant.ID != oldInviteID || grant.RevokedAt == nil {
			t.Fatalf("revoked invitation history: %+v %v", grant, err)
		}
		team, err := r.DefaultTeam(ctx)
		if err != nil {
			return err
		}
		grant, err = r.GrantByID(ctx, newInviteID)
		if err != nil || grant.TeamID == nil || *grant.TeamID != team.ID || grant.TeamRole == nil || *grant.TeamRole != store.TeamMember {
			t.Fatalf("legacy invitation not bound to the default team as a member: %+v %v", grant, err)
		}
		grant, err = r.OpenGrant(ctx, store.GrantPasswordReset, "", ownerID)
		if err != nil || grant.TargetUserID == nil || *grant.TargetUserID != ownerID {
			t.Fatalf("open password reset: %+v %v", grant, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
