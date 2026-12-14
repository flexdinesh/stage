package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

// runTeamsCutover is migration 0088 (backfill.TeamsCutover).
func runTeamsCutover(ctx context.Context, tx *sql.Tx) error {
	return backfill.Cutover(ctx, cutoverPort{defaultTeamPort{&runner{tx}}, teamScopesPort{&runner{tx}}}, time.Now())
}

// cutoverPort is backfill.CutoverPort over this adapter's SQL.
type cutoverPort struct {
	defaultTeamPort
	teamScopesPort
}

func (p cutoverPort) DefaultTeamID(ctx context.Context) (int64, bool, error) {
	return p.defaultTeamPort.DefaultTeamID(ctx)
}

// LockInstallation checks the installation row exists. The data-dir lock
// and SQLite's single writer already serialize migrations.
func (p cutoverPort) LockInstallation(ctx context.Context) error {
	_, err := rowTo[int64](p.defaultTeamPort.r.QueryRow(ctx, `SELECT id FROM installation_access WHERE id = 1`))
	return err
}

func (p cutoverPort) Reconciled(ctx context.Context) (bool, error) {
	done, err := rowTo[bool](p.defaultTeamPort.r.QueryRow(ctx, `SELECT reconciled_at IS NOT NULL FROM installation_teams WHERE id = 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return done, err
}

func (p cutoverPort) MarkReconciled(ctx context.Context, at time.Time) error {
	res, err := p.defaultTeamPort.r.Exec(ctx, `UPDATE installation_teams SET reconciled_at = $1 WHERE id = 1 AND reconciled_at IS NULL`, at)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return errors.New("teams cutover: no unreconciled installation to mark")
	}
	return nil
}
