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
	if err == nil && current.OwnerUserID != owner {
		// The shared instructions and skills were the former owner's (ADR 0052).
		if _, err = r.Exec(ctx, `DELETE FROM machine_instructions WHERE machine_id = $1`, machineID); err == nil {
			_, err = r.Exec(ctx, `DELETE FROM machine_skills WHERE machine_id = $1`, machineID)
		}
	}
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

// ownedRegistrationSQL: registration r of machine m is owned by $2 (a
// legacy registration: m was created by $2).
const ownedRegistrationSQL = `((r.origin = 'registered' AND r.owner_user_id = $2) OR (r.origin = 'legacy' AND m.created_by_user_id = $2))`

func (r teamScopes) RegistrationByIdentity(ctx context.Context, teamID int64, key string) (store.IdentityHolder, error) {
	var h store.IdentityHolder
	err := r.QueryRow(ctx, `SELECT r.machine_id, r.owner_user_id, r.origin, m.removed_at IS NOT NULL, m.label, m.created_by_user_id
		FROM machine_registrations r JOIN machines m ON m.id = r.machine_id
		WHERE r.team_id = $1 AND r.identity_key = $2 AND r.identity_key <> ''`, teamID, key).
		Scan(&h.MachineID, &h.OwnerUserID, &h.Origin, &h.Removed, &h.Label, &h.CreatedBy)
	return h, notFound(err)
}

func (r teamScopes) SetIdentityKey(ctx context.Context, machineID int64, key string) error {
	res, err := r.Exec(ctx, `UPDATE machine_registrations SET identity_key = $2 WHERE machine_id = $1`, machineID, key)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return nil
}

func (r teamScopes) joinScope(ctx context.Context, table, col string, id int64) (store.JoinScope, error) {
	var s store.JoinScope
	err := r.QueryRow(ctx, `SELECT team_id, issuer_user_id FROM `+table+` WHERE `+col+` = $1`, id).Scan(&s.TeamID, &s.IssuerUserID)
	return s, notFound(err)
}

func (r teamScopes) setJoinScope(ctx context.Context, table, col string, id int64, s store.JoinScope) error {
	_, err := r.Exec(ctx, `INSERT INTO `+table+`(`+col+`, team_id, issuer_user_id) VALUES ($1, $2, $3)
		ON CONFLICT(`+col+`) DO UPDATE SET team_id = excluded.team_id, issuer_user_id = excluded.issuer_user_id`, id, s.TeamID, s.IssuerUserID)
	return err
}

func (r teamScopes) PairingScope(ctx context.Context, codeID int64) (store.JoinScope, error) {
	return r.joinScope(ctx, "pairing_code_scopes", "code_id", codeID)
}

func (r teamScopes) SetPairingScope(ctx context.Context, codeID int64, s store.JoinScope) error {
	return r.setJoinScope(ctx, "pairing_code_scopes", "code_id", codeID, s)
}

func (r teamScopes) EnrollmentKeyScope(ctx context.Context, keyID int64) (store.JoinScope, error) {
	return r.joinScope(ctx, "enrollment_key_scopes", "key_id", keyID)
}

func (r teamScopes) SetEnrollmentKeyScope(ctx context.Context, keyID int64, s store.JoinScope) error {
	return r.setJoinScope(ctx, "enrollment_key_scopes", "key_id", keyID, s)
}

func (r teamScopes) TeamEnrollmentKeys(ctx context.Context, s store.JoinScope, id int64) ([]store.EnrollmentKeyRow, error) {
	rows, err := r.Query(ctx, `SELECT k.id,k.label,k.created_by_user_id,k.created_at,k.expires_at,k.max_uses,k.uses,k.update_policy,k.last_used_at
		FROM enrollment_keys k JOIN enrollment_key_scopes s ON s.key_id = k.id
		WHERE s.team_id = $1 AND s.issuer_user_id = $2 AND ($3::bigint = 0 OR k.id = $3::bigint) ORDER BY k.id DESC`, s.TeamID, s.IssuerUserID, id)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(r rowScanner) (store.EnrollmentKeyRow, error) {
		var k store.EnrollmentKeyRow
		err := r.Scan(&k.ID, &k.Label, &k.CreatedBy, &k.CreatedAt, &k.ExpiresAt, &k.MaxUses, &k.Uses, &k.UpdatePolicy, &k.LastUsedAt)
		return k, err
	})
}

func (r teamScopes) TeamRemovedMachines(ctx context.Context, teamID, owner, id int64) ([]store.RemovedMachine, error) {
	rows, err := r.Query(ctx, `SELECT m.id,m.label,m.os,m.last_seen_at,m.removed_at
		FROM machines m JOIN machine_registrations r ON r.machine_id = m.id
		WHERE m.removed_at IS NOT NULL AND m.id <> 1 AND r.team_id = $1 AND `+ownedRegistrationSQL+` AND ($3::bigint = 0 OR m.id = $3::bigint)
		ORDER BY m.removed_at DESC, m.id DESC`, teamID, owner, id)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(r rowScanner) (store.RemovedMachine, error) {
		var m store.RemovedMachine
		err := r.Scan(&m.ID, &m.Label, &m.OS, &m.LastSeenAt, &m.RemovedAt)
		return m, err
	})
}
