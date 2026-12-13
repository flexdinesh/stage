//go:build postgres

package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

const teamColumns = "t.id, t.name, t.created_at"

func scanTeam(row rowScanner) (store.Team, error) {
	var t store.Team
	err := row.Scan(&t.ID, &t.Name, &t.CreatedAt)
	return t, notFound(err)
}

func (r access) DefaultTeam(ctx context.Context) (store.Team, error) {
	return scanTeam(r.QueryRow(ctx, `SELECT `+teamColumns+` FROM installation_teams i
		JOIN teams t ON t.id = i.default_team_id WHERE i.id = 1`))
}

func (r access) Team(ctx context.Context, id int64) (store.Team, error) {
	return scanTeam(r.QueryRow(ctx, `SELECT `+teamColumns+` FROM teams t WHERE t.id = $1`, id))
}

func (r access) InsertTeam(ctx context.Context, name string, at time.Time) (store.Team, error) {
	return scanTeam(r.QueryRow(ctx, `INSERT INTO teams(name, created_at) VALUES ($1, $2)
		RETURNING id, name, created_at`, strings.TrimSpace(name), at))
}

func (r access) ListTeams(ctx context.Context, beforeID int64, limit int) ([]store.Team, error) {
	rows, err := r.Query(ctx, `SELECT `+teamColumns+` FROM teams t WHERE ($1 = 0 OR t.id < $1)
		ORDER BY t.id DESC LIMIT $2`, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanTeam)
}

const membershipColumns = "m.team_id, m.user_id, m.role, m.status, m.generation, m.created_at, m.updated_at"

// effectiveMembership limits m (joined with its user u) to an active
// membership of an active account that can sign in: one with a login
// address, or user 1 in personal mode. A pending installation's user 1
// therefore holds no effective membership before its claim.
const effectiveMembership = `m.status = 'active' AND u.status = 'active' AND (u.email IS NOT NULL OR
	EXISTS (SELECT 1 FROM installation_access WHERE id = 1 AND mode = 'personal'))`

func scanMembership(row rowScanner) (store.TeamMembership, error) {
	var m store.TeamMembership
	err := row.Scan(&m.TeamID, &m.UserID, &m.Role, &m.Status, &m.Generation, &m.CreatedAt, &m.UpdatedAt)
	return m, notFound(err)
}

func (r access) Membership(ctx context.Context, teamID, userID int64) (store.TeamMembership, error) {
	return scanMembership(r.QueryRow(ctx, `SELECT `+membershipColumns+` FROM team_memberships m
		WHERE m.team_id = $1 AND m.user_id = $2`, teamID, userID))
}

func (r access) ActiveMembership(ctx context.Context, teamID, userID int64) (store.TeamMembership, error) {
	return scanMembership(r.QueryRow(ctx, `SELECT `+membershipColumns+` FROM team_memberships m
		JOIN users u ON u.id = m.user_id WHERE m.team_id = $1 AND m.user_id = $2 AND `+effectiveMembership, teamID, userID))
}

func (r access) AccountMemberships(ctx context.Context, userID int64) ([]store.TeamMembership, error) {
	rows, err := r.Query(ctx, `SELECT `+membershipColumns+` FROM team_memberships m
		JOIN users u ON u.id = m.user_id WHERE m.user_id = $1 AND `+effectiveMembership+` ORDER BY m.team_id`, userID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanMembership)
}

func (r access) HasRemovedMembership(ctx context.Context, userID int64) (bool, error) {
	n, err := rowTo[int64](r.QueryRow(ctx, `SELECT count(*) FROM team_memberships m
		WHERE m.user_id = $1 AND m.status = 'removed'`, userID))
	return n > 0, err
}

func (r access) TeamMemberships(ctx context.Context, teamID int64) ([]store.TeamMembership, error) {
	rows, err := r.Query(ctx, `SELECT `+membershipColumns+` FROM team_memberships m
		WHERE m.team_id = $1 ORDER BY m.user_id`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanMembership)
}

func (r access) PutMembership(ctx context.Context, m store.TeamMembership, at time.Time) (store.TeamMembership, error) {
	if _, err := r.Exec(ctx, `INSERT INTO team_memberships(team_id, user_id, role, status, generation, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 1, $5, $5)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = excluded.role, status = excluded.status,
		generation = team_memberships.generation + 1, updated_at = excluded.updated_at
		WHERE team_memberships.role <> excluded.role OR team_memberships.status <> excluded.status`,
		m.TeamID, m.UserID, m.Role, m.Status, at); err != nil {
		return store.TeamMembership{}, err
	}
	return r.Membership(ctx, m.TeamID, m.UserID)
}

func (r access) CountActiveTeamAdmins(ctx context.Context, teamID int64) (int, error) {
	return rowTo[int](r.QueryRow(ctx, `SELECT count(*) FROM team_memberships m JOIN users u ON u.id = m.user_id
		WHERE m.team_id = $1 AND m.role = 'admin' AND `+effectiveMembership, teamID))
}

func (r access) InsertTeamInvite(ctx context.Context, digest store.TokenDigest, in store.TeamInvite) (int64, error) {
	if in.TeamID <= 0 || !in.Role.Valid() {
		return 0, store.ErrUnscopedInvite
	}
	email := strings.TrimSpace(in.Email)
	return rowTo[int64](r.QueryRow(ctx, `INSERT INTO auth_grants(token_digest, purpose, issuer_user_id, email, email_key,
		team_id, team_role, invitee_user_id, created_at, expires_at)
		VALUES ($1, 'invite', $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		digest[:], in.IssuerUserID, email, store.EmailKey(email), in.TeamID, in.Role, in.InviteeUserID, in.CreatedAt, in.ExpiresAt))
}

func (r access) OpenTeamInvite(ctx context.Context, teamID int64, email string) (store.AuthGrant, error) {
	return scanGrant(r.QueryRow(ctx, `SELECT `+grantColumns+` FROM auth_grants
		WHERE purpose = 'invite' AND team_id = $1 AND email_key = $2 AND consumed_at IS NULL AND revoked_at IS NULL`,
		teamID, store.EmailKey(email)))
}

func (r access) ConsumeTeamInvite(ctx context.Context, digest store.TokenDigest, teamID int64, role store.TeamRole, now time.Time) (store.AuthGrant, error) {
	return scanGrant(r.QueryRow(ctx, `UPDATE auth_grants SET consumed_at = $1
		WHERE token_digest = $2 AND purpose = 'invite' AND team_id = $3 AND team_role = $4
		AND created_at <= $1 AND expires_at > $1 AND consumed_at IS NULL AND revoked_at IS NULL
		RETURNING `+grantColumns, now, digest[:], teamID, role))
}

func (r access) TeamInvite(ctx context.Context, digest store.TokenDigest) (store.AuthGrant, error) {
	return scanGrant(r.QueryRow(ctx, `SELECT `+grantColumns+` FROM auth_grants
		WHERE token_digest = $1 AND purpose = 'invite' AND team_id IS NOT NULL`, digest[:]))
}

func (r access) TeamInviteByID(ctx context.Context, id int64) (store.AuthGrant, error) {
	return scanGrant(r.QueryRow(ctx, `SELECT `+grantColumns+` FROM auth_grants
		WHERE id = $1 AND purpose = 'invite' AND team_id IS NOT NULL`, id))
}

func (r access) ListTeamInvites(ctx context.Context, teamID, beforeID int64, limit int) ([]store.AuthGrant, error) {
	rows, err := r.Query(ctx, `SELECT `+grantColumns+` FROM auth_grants
		WHERE purpose = 'invite' AND team_id = $1 AND ($2 = 0 OR id < $2)
		ORDER BY id DESC LIMIT $3`, teamID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanGrant)
}

func (r access) RevokeTeamInvites(ctx context.Context, teamID, issuerID int64, at time.Time) error {
	if teamID <= 0 && issuerID <= 0 {
		return store.ErrUnscopedInvite
	}
	_, err := r.Exec(ctx, `UPDATE auth_grants SET revoked_at = $1
		WHERE purpose = 'invite' AND team_id IS NOT NULL AND ($2 = 0 OR team_id = $2) AND ($3 = 0 OR issuer_user_id = $3)
		AND consumed_at IS NULL AND revoked_at IS NULL`, at, teamID, issuerID)
	return err
}

func (r access) ActiveTeamAgentSession(ctx context.Context, digest store.TokenDigest, teamID int64, now time.Time) (store.AuthSession, error) {
	return scanSession(r.QueryRow(ctx, `SELECT `+sessionColumns+` FROM auth_sessions s
		JOIN users u ON u.id = s.user_id
		JOIN team_memberships m ON m.team_id = s.team_id AND m.user_id = s.user_id
		WHERE s.token_digest = $1 AND s.audience = 'agent' AND s.team_id = $2
		AND s.membership_generation = m.generation AND s.revoked_at IS NULL
		AND s.expires_at > $3 AND (s.idle_expires_at IS NULL OR s.idle_expires_at > $3) AND `+effectiveMembership,
		digest[:], teamID, now))
}

func (r access) RevokeTeamSessions(ctx context.Context, teamID, userID int64, at time.Time) error {
	if _, err := r.Exec(ctx, `UPDATE auth_sessions SET revoked_at = $1
		WHERE team_id = $2 AND user_id = $3 AND revoked_at IS NULL`, at, teamID, userID); err != nil {
		return err
	}
	_, err := r.Exec(ctx, `DELETE FROM push_subscriptions WHERE auth_session_id IN
		(SELECT id FROM auth_sessions WHERE team_id = $1 AND user_id = $2)`, teamID, userID)
	return err
}

func (r access) MapDefaultTeam(ctx context.Context, at time.Time) (int64, error) {
	return backfill.MapDefaultTeam(ctx, defaultTeamPort{runnerMapping{r.runner}}, at)
}

func (r access) TeamsReconciledAt(ctx context.Context) (*time.Time, error) {
	var at *time.Time
	err := r.QueryRow(ctx, `SELECT reconciled_at FROM installation_teams WHERE id = 1`).Scan(&at)
	if errors.Is(notFound(err), store.ErrNotFound) {
		return nil, nil
	}
	return at, err
}

func (r access) MarkTeamsReconciled(ctx context.Context, at time.Time) error {
	res, err := r.Exec(ctx, `UPDATE installation_teams SET reconciled_at = $1 WHERE id = 1 AND reconciled_at IS NULL`, at)
	if err == nil && res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return err
}

// defaultTeamID is the installation's default team, nil before migration
// 0081 seeds it.
func (r access) defaultTeamID(ctx context.Context) (*int64, error) {
	var id *int64
	err := r.QueryRow(ctx, `SELECT default_team_id FROM installation_teams WHERE id = 1`).Scan(&id)
	if errors.Is(notFound(err), store.ErrNotFound) {
		return nil, nil
	}
	return id, err
}
