//go:build postgres

package postgres

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Resource access reads and writes (docs/storage.md "Team scopes", #893).
// The SQL is the same on both engines.

func (r teamScopes) TeamRegistrations(ctx context.Context, teamID int64) ([]store.Registration, error) {
	rows, err := r.Query(ctx, `SELECT r.machine_id, r.team_id, r.owner_user_id, r.identity_key, r.origin, r.legacy_access_at, r.created_at
		FROM machine_registrations r JOIN machines m ON m.id = r.machine_id
		WHERE r.team_id = $1 AND m.removed_at IS NULL ORDER BY r.machine_id`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.Registration, error) {
		var g store.Registration
		return g, row.Scan(&g.MachineID, &g.TeamID, &g.OwnerUserID, &g.IdentityKey, &g.Origin, &g.LegacyAccessAt, &g.CreatedAt)
	})
}

func (r teamScopes) TeamConnections(ctx context.Context, teamID int64) ([]store.ConnectionScope, error) {
	rows, err := r.Query(ctx, `SELECT s.connection_id, s.machine_id, s.team_id, c.active
		FROM connection_scopes s JOIN harness_connections c ON c.id = s.connection_id
		WHERE s.team_id = $1 AND c.forgotten_at IS NULL ORDER BY s.connection_id`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.ConnectionScope, error) {
		var c store.ConnectionScope
		return c, row.Scan(&c.ConnectionID, &c.MachineID, &c.TeamID, &c.Active)
	})
}

func (r teamScopes) teamGrants(ctx context.Context, table, col string, teamID int64) ([]store.ResourceGrant, error) {
	rows, err := r.Query(ctx, `SELECT id, team_id, `+col+`, grantee_user_id, origin, granted_by_user_id, created_at
		FROM `+table+` WHERE team_id = $1 ORDER BY id`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanResourceGrant)
}

func (r teamScopes) TeamMachineGrants(ctx context.Context, teamID int64) ([]store.ResourceGrant, error) {
	return r.teamGrants(ctx, "machine_grants", "machine_id", teamID)
}

func (r teamScopes) TeamConnectionGrants(ctx context.Context, teamID int64) ([]store.ResourceGrant, error) {
	return r.teamGrants(ctx, "connection_grants", "connection_id", teamID)
}

func (r teamScopes) DeleteMemberGrants(ctx context.Context, teamID, userID int64) (int64, error) {
	var n int64
	for _, table := range []string{"machine_grants", "connection_grants"} {
		res, err := r.Exec(ctx, `DELETE FROM `+table+` WHERE team_id = $1 AND grantee_user_id = $2`, teamID, userID)
		if err != nil {
			return n, err
		}
		n += res.RowsAffected()
	}
	return n, nil
}

func (r teamScopes) SetRegistration(ctx context.Context, machineID, teamID, owner int64) error {
	current, err := r.Registration(ctx, machineID)
	if err != nil {
		return err
	}
	if _, err := r.Exec(ctx, `DELETE FROM machine_grants WHERE machine_id = $1 AND origin = 'legacy'`, machineID); err != nil {
		return err
	}
	if current.TeamID != teamID {
		var used bool
		if err := r.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM connection_scopes WHERE machine_id = $1)
			OR EXISTS (SELECT 1 FROM machine_grants WHERE machine_id = $1)`, machineID).Scan(&used); err != nil {
			return err
		}
		if used {
			return store.ErrRegistrationInUse
		}
	}
	_, err = r.Exec(ctx, `UPDATE machine_registrations SET team_id = $2, owner_user_id = $3, origin = 'registered', legacy_access_at = NULL,
		identity_key = CASE WHEN team_id = $2 OR identity_key = '' OR NOT EXISTS (SELECT 1 FROM machine_registrations o
		 WHERE o.team_id = $2 AND o.identity_key = machine_registrations.identity_key) THEN identity_key ELSE '' END
		WHERE machine_id = $1`, machineID, teamID, owner)
	return err
}

func (r teamScopes) ActiveRuns(ctx context.Context, machineID int64) ([]store.ActiveRun, error) {
	rows, err := r.Query(ctx, `SELECT t.id, t.launch_attempt, t.connection_id, a.initiator_user_id
		FROM tasks t JOIN harness_connections c ON c.id = t.connection_id
		LEFT JOIN execution_attempts a ON a.task_id = t.id AND a.attempt = t.launch_attempt
		WHERE c.machine_id = $1 AND t.state IN ('launching', 'running', 'needs_input') ORDER BY t.id`, machineID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.ActiveRun, error) {
		var a store.ActiveRun
		return a, row.Scan(&a.TaskID, &a.Attempt, &a.ConnectionID, &a.InitiatorUserID)
	})
}
