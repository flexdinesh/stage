//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/jackc/pgx/v5"
)

// runDefaultTeam is migration 0081 (backfill.DefaultTeam).
func runDefaultTeam(ctx context.Context, tx *sql.Tx) error {
	return backfill.SeedDefaultTeam(ctx, defaultTeamPort{sqlTxMapping{tx}}, time.Now())
}

// The default team mapping's SQL, shared by the migration (database/sql,
// goose's transaction) and Access.ReconcileTeams (pgx). It reads only the
// schema of migration 0080.
const (
	defaultTeamIDSQL        = `SELECT default_team_id FROM installation_teams WHERE id = 1`
	insertDefaultTeamSQL    = `INSERT INTO teams(name, created_at) VALUES ($1, $2) RETURNING id`
	mapDefaultTeamSQL       = `INSERT INTO installation_teams(id, default_team_id) VALUES (1, $1)`
	mappingAccountsSQL      = `SELECT id, role FROM users ORDER BY id`
	putDefaultMembershipSQL = `INSERT INTO team_memberships(team_id, user_id, role, status, generation, created_at, updated_at)
		VALUES ($1, $2, $3, 'active', 1, $4, $4)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = excluded.role, status = 'active',
		generation = team_memberships.generation + 1, updated_at = excluded.updated_at
		WHERE team_memberships.role <> excluded.role OR team_memberships.status <> 'active'`
	revokeDuplicateInvitesSQL = `UPDATE auth_grants SET revoked_at = $1
		WHERE purpose = 'invite' AND team_id IS NULL AND consumed_at IS NULL AND revoked_at IS NULL
		AND EXISTS (SELECT 1 FROM auth_grants s WHERE s.purpose = 'invite' AND s.team_id = $2
			AND s.email_key = auth_grants.email_key AND s.consumed_at IS NULL AND s.revoked_at IS NULL)`
	bindUnscopedInvitesSQL = `UPDATE auth_grants SET team_id = $1, team_role = 'member'
		WHERE purpose = 'invite' AND team_id IS NULL`
)

// mappingDB is the one query shape the mapping needs on either driver.
type mappingDB interface {
	exec(ctx context.Context, q string, args ...any) error
	execCount(ctx context.Context, q string, args ...any) (int64, error)
	queryInt(ctx context.Context, q string, args ...any) (int64, error)
	accounts(ctx context.Context) ([]backfill.Account, error)
}

// defaultTeamPort is backfill.DefaultTeamPort over this adapter's SQL.
type defaultTeamPort struct{ db mappingDB }

func (p defaultTeamPort) DefaultTeamID(ctx context.Context) (int64, bool, error) {
	id, err := p.db.queryInt(ctx, defaultTeamIDSQL)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

func (p defaultTeamPort) CreateDefaultTeam(ctx context.Context, name string, at time.Time) (int64, error) {
	id, err := p.db.queryInt(ctx, insertDefaultTeamSQL, name, pgTime(at))
	if err != nil {
		return 0, err
	}
	return id, p.db.exec(ctx, mapDefaultTeamSQL, id)
}

func (p defaultTeamPort) Accounts(ctx context.Context) ([]backfill.Account, error) {
	return p.db.accounts(ctx)
}

func (p defaultTeamPort) PutDefaultMembership(ctx context.Context, teamID, userID int64, role string, at time.Time) error {
	return p.db.exec(ctx, putDefaultMembershipSQL, teamID, userID, role, pgTime(at))
}

func (p defaultTeamPort) BindUnscopedInvites(ctx context.Context, teamID int64, at time.Time) error {
	if err := p.db.exec(ctx, revokeDuplicateInvitesSQL, pgTime(at), teamID); err != nil {
		return err
	}
	return p.db.exec(ctx, bindUnscopedInvitesSQL, teamID)
}

// sqlTxMapping runs the mapping in goose's database/sql transaction.
type sqlTxMapping struct{ tx *sql.Tx }

func (m sqlTxMapping) exec(ctx context.Context, q string, args ...any) error {
	_, err := m.tx.ExecContext(ctx, q, args...)
	return err
}

func (m sqlTxMapping) execCount(ctx context.Context, q string, args ...any) (int64, error) {
	res, err := m.tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (m sqlTxMapping) queryInt(ctx context.Context, q string, args ...any) (int64, error) {
	var v int64
	err := m.tx.QueryRowContext(ctx, q, args...).Scan(&v)
	return v, err
}

func (m sqlTxMapping) accounts(ctx context.Context) ([]backfill.Account, error) {
	rows, err := m.tx.QueryContext(ctx, mappingAccountsSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []backfill.Account{}
	for rows.Next() {
		var a backfill.Account
		if err := rows.Scan(&a.ID, &a.Role); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// runnerMapping runs the mapping in an Access transaction.
type runnerMapping struct{ r *runner }

func (m runnerMapping) exec(ctx context.Context, q string, args ...any) error {
	_, err := m.r.Exec(ctx, q, args...)
	return err
}

func (m runnerMapping) execCount(ctx context.Context, q string, args ...any) (int64, error) {
	res, err := m.r.Exec(ctx, q, args...)
	return res.RowsAffected(), err
}

func (m runnerMapping) queryInt(ctx context.Context, q string, args ...any) (int64, error) {
	return rowTo[int64](m.r.QueryRow(ctx, q, args...))
}

func (m runnerMapping) accounts(ctx context.Context) ([]backfill.Account, error) {
	rows, err := m.r.Query(ctx, mappingAccountsSQL)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (backfill.Account, error) {
		var a backfill.Account
		return a, row.Scan(&a.ID, &a.Role)
	})
}
