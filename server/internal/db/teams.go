package db

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// ReconcileTeams is the one-time Teams v1 reconciliation (docs/storage.md
// "Teams"). Under the installation lock it maps the accounts and unscoped
// invitations written by legacy paths since migration 0081 onto the default
// team (claims, new members, promotions, demotions; disabled accounts keep
// their row and lose authority through their account status), then stamps
// the completion marker in the same commit. Once stamped it changes
// nothing, so a membership removed later is never recreated. It reports
// whether this call reconciled.
//
// Until cutover only the Teams v1 rollout selection runs it
// (serve.RunTeams; boundary_test.go).
func (s *Store) ReconcileTeams(ctx context.Context, now time.Time) (bool, error) {
	return write(ctx, s, func(tx store.Tx) (bool, error) {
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
		// Later slices (#890) add their resource phases here, before the marker.
		return true, r.MarkTeamsReconciled(ctx, now)
	})
}
