//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

// runTeamsCutover is migration 0088 (backfill.TeamsCutover).
func runTeamsCutover(ctx context.Context, tx *sql.Tx) error {
	m := sqlTxMapping{tx}
	return backfill.Cutover(ctx, cutoverPort{defaultTeamPort{m}, teamScopesPort{m}, m}, time.Now())
}

// cutoverPort is backfill.CutoverPort over this adapter's SQL, in goose's
// transaction.
type cutoverPort struct {
	defaultTeamPort
	teamScopesPort
	m sqlTxMapping
}

func (p cutoverPort) DefaultTeamID(ctx context.Context) (int64, bool, error) {
	return p.defaultTeamPort.DefaultTeamID(ctx)
}

// LockInstallation takes the installation row lock InstallationForUpdate
// takes, so the cutover waits for (and blocks) every account write.
func (p cutoverPort) LockInstallation(ctx context.Context) error {
	_, err := p.m.queryInt(ctx, `SELECT id FROM installation_access WHERE id = 1 FOR NO KEY UPDATE`)
	return err
}

func (p cutoverPort) Reconciled(ctx context.Context) (bool, error) {
	var done bool
	err := p.m.tx.QueryRowContext(ctx, `SELECT reconciled_at IS NOT NULL FROM installation_teams WHERE id = 1`).Scan(&done)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return done, err
}

func (p cutoverPort) MarkReconciled(ctx context.Context, at time.Time) error {
	n, err := p.m.execCount(ctx, `UPDATE installation_teams SET reconciled_at = $1 WHERE id = 1 AND reconciled_at IS NULL`, at)
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("teams cutover: no unreconciled installation to mark")
	}
	return nil
}
