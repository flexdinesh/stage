package db

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// ReconcileTeams is the one-time Teams v1 reconciliation (docs/storage.md
// "Teams"). Under the installation lock it maps the accounts and unscoped
// invitations written by legacy paths since migration 0081 onto the default
// team (claims, new members, promotions, demotions; disabled accounts keep
// their row and lose authority through their account status), then stamps
// the completion marker in the same commit. Before the marker it runs the
// team scope mapping (ReconcileTeamScopes). Once stamped it changes
// nothing, so a membership removed later is never recreated. It reports
// whether this call reconciled: never with an error, since a failed
// reconciliation rolls back whole.
//
// Until cutover only the Teams v1 rollout selection runs it
// (serve.RunTeams; boundary_test.go).
func (s *Store) ReconcileTeams(ctx context.Context, now time.Time) (bool, error) {
	done, err := write(ctx, s, func(tx store.Tx) (bool, error) {
		r := tx.Access()
		if _, err := r.InstallationForUpdate(ctx); err != nil {
			return false, err
		}
		done, err := r.TeamsReconciledAt(ctx)
		if err != nil || done != nil {
			return false, err
		}
		if _, err := r.MapDefaultTeam(ctx, now); err != nil {
			return false, err
		}
		if _, err := tx.Scopes().ReconcileScopes(ctx, now); err != nil {
			return false, err
		}
		return true, r.MarkTeamsReconciled(ctx, now)
	})
	if err != nil {
		return false, err
	}
	return done, nil
}

// ReconcileTeamScopes reruns the team scope mapping (docs/storage.md "Team
// scopes") under the installation lock: it scopes rows legacy paths wrote
// since migration 0085 (legacy inserts, joins, needs, bindings, catalog
// evidence, notifications, devices), rebuilds legacy mirrors (snippets,
// default connection, notification filters) and counts rows it cannot
// resolve, which stay quarantined. It never widens a scope or reissues a
// revoked legacy grant, and is safe to repeat. ReconcileTeams runs it once
// before its marker; the cutover (#911) runs it again before serving.
func (s *Store) ReconcileTeamScopes(ctx context.Context, now time.Time) (backfill.ScopeReport, error) {
	return write(ctx, s, func(tx store.Tx) (backfill.ScopeReport, error) {
		if _, err := tx.Access().InstallationForUpdate(ctx); err != nil {
			return backfill.ScopeReport{}, err
		}
		return tx.Scopes().ReconcileScopes(ctx, now)
	})
}
