//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// runTeamScopes is migration 0085 (backfill.TeamScopes).
func runTeamScopes(ctx context.Context, tx *sql.Tx) error {
	_, err := backfill.MapTeamScopes(ctx, teamScopesPort{sqlTxMapping{tx}}, time.Now())
	return err
}

// teamScopesPort is backfill.TeamScopesPort over this adapter's SQL, on
// goose's database/sql transaction or a pgx runner (mappingDB).
type teamScopesPort struct{ db mappingDB }

func (p teamScopesPort) DefaultTeamID(ctx context.Context) (int64, bool, error) {
	return defaultTeamPort{p.db}.DefaultTeamID(ctx)
}

func (p teamScopesPort) ApplyScopePhase(ctx context.Context, phase backfill.ScopePhase, team int64, at time.Time) (int64, error) {
	stmts, ok := scopePhaseSQL[phase]
	if !ok {
		return 0, fmt.Errorf("team scopes: no SQL for phase %q", phase)
	}
	var n int64
	for _, s := range stmts {
		q, args := bindScopeSQL(s, team, at)
		c, err := p.db.execCount(ctx, q, args...)
		if err != nil {
			return n, fmt.Errorf("team scopes %s: %w", phase, err)
		}
		n += c
	}
	return n, nil
}

func (p teamScopesPort) CountQuarantined(ctx context.Context, check backfill.ScopeCheck) (int64, error) {
	q, ok := scopeCheckSQL[check]
	if !ok {
		return 0, fmt.Errorf("team scopes: no SQL for check %q", check)
	}
	return p.db.queryInt(ctx, q)
}

// Legacy creators scope the root they insert in the same transaction
// (default team, Team visibility, no owner; a machine as a legacy
// registration of user 1 with its one team-wide grant), so no row written
// by a legacy path before cutover is ever unscoped.
const (
	defaultTeamSQL = `(SELECT default_team_id FROM installation_teams WHERE id = 1)`

	scopeNewProjectSQL = `INSERT INTO project_scopes(project_id, team_id)
		SELECT p.id, COALESCE((SELECT c.team_id FROM connection_scopes c WHERE c.connection_id = p.imported_connection_id), ` + defaultTeamSQL + `)
		FROM projects p WHERE p.id = $1 AND ` + defaultTeamSQL + ` IS NOT NULL`
	scopeNewMachineSQL = `INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, identity_key, origin, legacy_access_at, created_at)
		SELECT m.id, i.default_team_id, 1,
		 CASE WHEN m.fingerprint <> '' AND NOT EXISTS (SELECT 1 FROM machine_registrations r
		  WHERE r.team_id = i.default_team_id AND r.identity_key = m.fingerprint) THEN m.fingerprint ELSE '' END,
		 'legacy', ` + nowSQL + `, ` + nowSQL + `
		FROM machines m JOIN installation_teams i ON i.id = 1 WHERE m.id = $1`
	scopeNewMachineGrantSQL = `INSERT INTO machine_grants(team_id, machine_id, origin, created_at)
		SELECT r.team_id, r.machine_id, 'legacy', r.legacy_access_at FROM machine_registrations r
		WHERE r.machine_id = $1 AND r.origin = 'legacy'
		AND NOT EXISTS (SELECT 1 FROM machine_grants g WHERE g.machine_id = r.machine_id AND g.grantee_user_id IS NULL)`
	scopeNewPairingCodeSQL = `INSERT INTO pairing_code_scopes(code_id, team_id, issuer_user_id)
		SELECT c.id, COALESCE(r.team_id, ` + defaultTeamSQL + `), c.created_by_user_id FROM pairing_codes c
		LEFT JOIN machine_registrations r ON r.machine_id = c.target_machine_id
		WHERE c.id = $1 AND COALESCE(r.team_id, ` + defaultTeamSQL + `) IS NOT NULL`
	scopeNewEnrollmentKeySQL = `INSERT INTO enrollment_key_scopes(key_id, team_id, issuer_user_id)
		SELECT k.id, i.default_team_id, k.created_by_user_id FROM enrollment_keys k
		JOIN installation_teams i ON i.id = 1 WHERE k.id = $1`
	scopeNewConnectionSQL = `INSERT INTO connection_scopes(connection_id, machine_id, team_id)
		SELECT c.id, c.machine_id, r.team_id FROM harness_connections c
		JOIN machine_registrations r ON r.machine_id = c.machine_id WHERE c.id = $1`
	scopeNewTreeSQL = `INSERT INTO tree_scopes(tree_id, team_id, visibility)
		SELECT t.id, i.default_team_id, 'team' FROM task_trees t JOIN installation_teams i ON i.id = 1 WHERE t.id = $1`
	scopeNewScheduleSQL = `INSERT INTO schedule_scopes(schedule_id, project_id, team_id, visibility)
		SELECT s.id, s.project_id, ps.team_id, 'team' FROM schedules s
		JOIN project_scopes ps ON ps.project_id = s.project_id WHERE s.id = $1`
	scopeNewTaskSQL = `INSERT INTO task_scopes(task_id, project_id, tree_id, schedule_id, team_id, visibility, owner_user_id) ` +
		taskScopeSelect + ` WHERE t.id = $1`
)

// scopeNew runs a legacy creator's scope statements for id.
func scopeNew(ctx context.Context, r *runner, id int64, stmts ...string) error {
	for _, q := range stmts {
		if _, err := r.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// visibleSQL is the work viewer predicate (ADR 0033, #896): ref's scope row
// in table (keyed by col) is in the viewer's team and Team work, or private
// to the viewer. Unscoped work never matches.
func visibleSQL(w *where, v *store.WorkViewer, table, col, ref string) string {
	cond := "EXISTS (SELECT 1 FROM " + table + " vs WHERE vs." + col + " = " + ref + " AND vs.team_id = " + w.arg(v.TeamID)
	if !v.System {
		cond += " AND (vs.visibility = 'team' OR vs.owner_user_id = " + w.arg(v.AccountID) + ")"
	}
	return cond + ")"
}

// scopeColumns read ref's stored scope from table (keyed by col) into
// store.WorkScopeFields (scanScope).
func scopeColumns(table, col, ref string) string {
	sel := func(c string) string { return "(SELECT " + c + " FROM " + table + " WHERE " + col + " = " + ref + ")" }
	return sel("team_id") + ", " + sel("visibility") + ", " + sel("owner_user_id")
}

func scanScope(f *store.WorkScopeFields) []any { return []any{&f.TeamID, &f.Visibility, &f.OwnerID} }

func (t *tx) Scopes() store.TeamScopes { return teamScopes{t.r} }

type teamScopes struct{ *runner }

func (r teamScopes) ProjectTeam(ctx context.Context, projectID int64) (int64, error) {
	v, err := rowTo[int64](r.QueryRow(ctx, `SELECT team_id FROM project_scopes WHERE project_id = $1`, projectID))
	return v, notFound(err)
}

func (r teamScopes) Registration(ctx context.Context, machineID int64) (store.Registration, error) {
	var g store.Registration
	err := r.QueryRow(ctx, `SELECT machine_id, team_id, owner_user_id, identity_key, origin, legacy_access_at, created_at
		FROM machine_registrations WHERE machine_id = $1`, machineID).
		Scan(&g.MachineID, &g.TeamID, &g.OwnerUserID, &g.IdentityKey, &g.Origin, &g.LegacyAccessAt, &g.CreatedAt)
	return g, notFound(err)
}

func (r teamScopes) ConnectionTeam(ctx context.Context, connectionID int64) (int64, error) {
	v, err := rowTo[int64](r.QueryRow(ctx, `SELECT team_id FROM connection_scopes WHERE connection_id = $1`, connectionID))
	return v, notFound(err)
}

func scanResourceGrant(row rowScanner) (store.ResourceGrant, error) {
	var g store.ResourceGrant
	err := row.Scan(&g.ID, &g.TeamID, &g.ResourceID, &g.GranteeUserID, &g.Origin, &g.GrantedBy, &g.CreatedAt)
	return g, notFound(err)
}

func (r teamScopes) grants(ctx context.Context, table, col string, id int64) ([]store.ResourceGrant, error) {
	rows, err := r.Query(ctx, `SELECT id, team_id, `+col+`, grantee_user_id, origin, granted_by_user_id, created_at
		FROM `+table+` WHERE `+col+` = $1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanResourceGrant)
}

func (r teamScopes) MachineGrants(ctx context.Context, machineID int64) ([]store.ResourceGrant, error) {
	return r.grants(ctx, "machine_grants", "machine_id", machineID)
}

func (r teamScopes) ConnectionGrants(ctx context.Context, connectionID int64) ([]store.ResourceGrant, error) {
	return r.grants(ctx, "connection_grants", "connection_id", connectionID)
}

func (r teamScopes) putGrant(ctx context.Context, table, col string, g store.ResourceGrant, at time.Time) (store.ResourceGrant, error) {
	cols := `id, team_id, ` + col + `, grantee_user_id, origin, granted_by_user_id, created_at`
	existing, err := scanResourceGrant(r.QueryRow(ctx, `SELECT `+cols+` FROM `+table+`
		WHERE team_id = $1 AND `+col+` = $2 AND (grantee_user_id = $3::bigint OR (grantee_user_id IS NULL AND $3::bigint IS NULL))`,
		g.TeamID, g.ResourceID, g.GranteeUserID))
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.ResourceGrant{}, err
	}
	return scanResourceGrant(r.QueryRow(ctx, `INSERT INTO `+table+`(team_id, `+col+`, grantee_user_id, origin, granted_by_user_id, created_at)
		VALUES ($1, $2, $3, 'explicit', $4, $5) RETURNING `+cols, g.TeamID, g.ResourceID, g.GranteeUserID, g.GrantedBy, at))
}

func (r teamScopes) PutMachineGrant(ctx context.Context, g store.ResourceGrant, at time.Time) (store.ResourceGrant, error) {
	return r.putGrant(ctx, "machine_grants", "machine_id", g, at)
}

func (r teamScopes) PutConnectionGrant(ctx context.Context, g store.ResourceGrant, at time.Time) (store.ResourceGrant, error) {
	return r.putGrant(ctx, "connection_grants", "connection_id", g, at)
}

func (r teamScopes) deleteGrant(ctx context.Context, table, col string, id, grantID int64) (bool, error) {
	res, err := r.Exec(ctx, `DELETE FROM `+table+` WHERE id = $1 AND `+col+` = $2`, grantID, id)
	return err == nil && res.RowsAffected() == 1, err
}

func (r teamScopes) DeleteMachineGrant(ctx context.Context, machineID, grantID int64) (bool, error) {
	return r.deleteGrant(ctx, "machine_grants", "machine_id", machineID, grantID)
}

func (r teamScopes) DeleteConnectionGrant(ctx context.Context, connectionID, grantID int64) (bool, error) {
	return r.deleteGrant(ctx, "connection_grants", "connection_id", connectionID, grantID)
}

func scanAutomation(a *store.Automation) []any {
	return []any{&a.AuthorizerUserID, &a.State, &a.InstructionRevision, &a.ApprovedRevision}
}

func (r teamScopes) WorkScope(ctx context.Context, kind store.WorkKind, id int64) (store.WorkScope, error) {
	w := store.WorkScope{Kind: kind, ID: id}
	const automation = `, authorizer_user_id, automation_state, instruction_revision, approved_revision`
	var err error
	switch kind {
	case store.WorkTree:
		err = r.QueryRow(ctx, `SELECT team_id, visibility, owner_user_id FROM tree_scopes WHERE tree_id = $1`, id).
			Scan(&w.TeamID, &w.Visibility, &w.OwnerUserID)
	case store.WorkSchedule:
		var a store.Automation
		dest := append([]any{&w.TeamID, &w.Visibility, &w.OwnerUserID, &w.ProjectID}, scanAutomation(&a)...)
		err = r.QueryRow(ctx, `SELECT team_id, visibility, owner_user_id, project_id`+automation+`
			FROM schedule_scopes WHERE schedule_id = $1`, id).Scan(dest...)
		w.Automation = &a
	case store.WorkTask:
		var a store.Automation
		dest := append([]any{&w.TeamID, &w.Visibility, &w.OwnerUserID, &w.ProjectID, &w.TreeID, &w.ScheduleID}, scanAutomation(&a)...)
		err = r.QueryRow(ctx, `SELECT team_id, visibility, owner_user_id, project_id, tree_id, schedule_id`+automation+`
			FROM task_scopes WHERE task_id = $1`, id).Scan(dest...)
		w.Automation = &a
	default:
		return w, fmt.Errorf("work scope: unknown kind %q", kind)
	}
	return w, notFound(err)
}

func (r teamScopes) SetWorkScope(ctx context.Context, kind store.WorkKind, id int64, v store.Visibility, owner *int64) error {
	var table, col string
	switch kind {
	case store.WorkTree:
		table, col = "tree_scopes", "tree_id"
	case store.WorkTask:
		table, col = "task_scopes", "task_id"
	case store.WorkSchedule:
		table, col = "schedule_scopes", "schedule_id"
	default:
		return fmt.Errorf("work scope: unknown kind %q", kind)
	}
	res, err := r.Exec(ctx, `UPDATE `+table+` SET visibility = $2, owner_user_id = $3 WHERE `+col+` = $1`, id, string(v), owner)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	if kind != store.WorkTree {
		return nil
	}
	if _, err := r.Exec(ctx, `UPDATE task_scopes SET visibility = $2, owner_user_id = $3 WHERE tree_id = $1`, id, string(v), owner); err != nil {
		return err
	}
	_, err = r.Exec(ctx, `UPDATE task_need_scopes SET visibility = $2, owner_user_id = $3
		WHERE task_id IN (SELECT task_id FROM task_scopes WHERE tree_id = $1)
		OR need_id IN (SELECT task_id FROM task_scopes WHERE tree_id = $1)`, id, string(v), owner)
	return err
}

func (r teamScopes) PlaceProject(ctx context.Context, projectID, teamID int64) error {
	res, err := r.Exec(ctx, `UPDATE project_scopes SET team_id = $2 WHERE project_id = $1`, projectID, teamID)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return nil
}

func (r teamScopes) PlaceTree(ctx context.Context, treeID, teamID int64) error {
	res, err := r.Exec(ctx, `UPDATE tree_scopes SET team_id = $2 WHERE tree_id = $1`, treeID, teamID)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return nil
}

func (r teamScopes) LinkTask(ctx context.Context, taskID int64) error {
	res, err := r.Exec(ctx, `UPDATE task_scopes SET tree_id = (SELECT t.tree_id FROM tasks t WHERE t.id = task_scopes.task_id)
		WHERE task_id = $1`, taskID)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return nil
}

func (r teamScopes) ScopeNeed(ctx context.Context, taskID, needID int64) error {
	_, err := r.Exec(ctx, `INSERT INTO task_need_scopes(task_id, need_id, team_id, visibility, owner_user_id)
		SELECT s.task_id, $2, s.team_id, s.visibility, s.owner_user_id FROM task_scopes s WHERE s.task_id = $1
		ON CONFLICT (task_id, need_id) DO NOTHING`, taskID, needID)
	return err
}

func (r teamScopes) TeamSnippets(ctx context.Context, teamID int64) ([]store.TeamSnippet, error) {
	rows, err := r.Query(ctx, `SELECT id, team_id, name, body, project_id, origin, legacy_snippet_id
		FROM team_snippets WHERE team_id = $1 ORDER BY name`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.TeamSnippet, error) {
		var s store.TeamSnippet
		return s, row.Scan(&s.ID, &s.TeamID, &s.Name, &s.Body, &s.ProjectID, &s.Origin, &s.LegacySnippetID)
	})
}

func (r teamScopes) TeamDefaultConnection(ctx context.Context, teamID int64) (int64, bool, error) {
	id, err := rowTo[int64](r.QueryRow(ctx, `SELECT connection_id FROM team_default_connections WHERE team_id = $1`, teamID))
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

func (r teamScopes) ReconcileScopes(ctx context.Context, at time.Time) (backfill.ScopeReport, error) {
	return backfill.MapTeamScopes(ctx, teamScopesPort{runnerMapping{r.runner}}, at)
}
