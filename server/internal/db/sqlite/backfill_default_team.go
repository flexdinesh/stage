package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

// runDefaultTeam is migration 0081 (backfill.DefaultTeam).
func runDefaultTeam(ctx context.Context, tx *sql.Tx) error {
	return backfill.SeedDefaultTeam(ctx, defaultTeamPort{&runner{tx}}, time.Now())
}

// defaultTeamPort is the default team mapping over this adapter's SQL. The
// migration and Access.ReconcileTeams share it; its SQL reads only the
// schema of migration 0080.
type defaultTeamPort struct{ r *runner }

func (p defaultTeamPort) DefaultTeamID(ctx context.Context) (int64, bool, error) {
	id, err := rowTo[int64](p.r.QueryRow(ctx, `SELECT default_team_id FROM installation_teams WHERE id = 1`))
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	return id, err == nil, err
}

func (p defaultTeamPort) CreateDefaultTeam(ctx context.Context, name string, at time.Time) (int64, error) {
	id, err := rowTo[int64](p.r.QueryRow(ctx, `INSERT INTO teams(name, created_at) VALUES ($1, $2) RETURNING id`, name, at))
	if err != nil {
		return 0, err
	}
	_, err = p.r.Exec(ctx, `INSERT INTO installation_teams(id, default_team_id) VALUES (1, $1)`, id)
	return id, err
}

func (p defaultTeamPort) Accounts(ctx context.Context) ([]backfill.Account, error) {
	rows, err := p.r.Query(ctx, `SELECT id, role FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (backfill.Account, error) {
		var a backfill.Account
		return a, row.Scan(&a.ID, &a.Role)
	})
}

func (p defaultTeamPort) PutDefaultMembership(ctx context.Context, teamID, userID int64, role string, at time.Time) error {
	_, err := p.r.Exec(ctx, `INSERT INTO team_memberships(team_id, user_id, role, status, generation, created_at, updated_at)
		VALUES ($1, $2, $3, 'active', 1, $4, $4)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = excluded.role, status = 'active',
		generation = team_memberships.generation + 1, updated_at = excluded.updated_at
		WHERE team_memberships.role <> excluded.role OR team_memberships.status <> 'active'`,
		teamID, userID, role, at)
	return err
}

func (p defaultTeamPort) BindUnscopedInvites(ctx context.Context, teamID int64, at time.Time) error {
	if _, err := p.r.Exec(ctx, `UPDATE auth_grants SET revoked_at = $1
		WHERE purpose = 'invite' AND team_id IS NULL AND consumed_at IS NULL AND revoked_at IS NULL
		AND EXISTS (SELECT 1 FROM auth_grants s WHERE s.purpose = 'invite' AND s.team_id = $2
			AND s.email_key = auth_grants.email_key AND s.consumed_at IS NULL AND s.revoked_at IS NULL)`, at, teamID); err != nil {
		return err
	}
	_, err := p.r.Exec(ctx, `UPDATE auth_grants SET team_id = $1, team_role = 'member'
		WHERE purpose = 'invite' AND team_id IS NULL`, teamID)
	return err
}
