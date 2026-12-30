//go:build postgres

package postgres

import (
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

// The team scope mapping's SQL (docs/storage.md "Team scopes"), shared by
// migrations 0085 and 0088 (the Teams cutover). Statements name :team (the
// default team) and :at (the pass time); bindScopeSQL numbers them. It reads
// only the schema of migration 0084. Placeholders carry their type casts.

// ownerMatch: two owner columns are equal, NULL matching NULL.
const ownerMatch = `(%[1]s.owner_user_id = %[2]s.owner_user_id OR (%[1]s.owner_user_id IS NULL AND %[2]s.owner_user_id IS NULL))`

func owners(a, b string) string {
	return strings.NewReplacer("%[1]s", a, "%[2]s", b).Replace(ownerMatch)
}

var scopePhaseSQL = map[backfill.ScopePhase][]string{
	backfill.PhaseProjects: {
		`INSERT INTO project_scopes(project_id, team_id) SELECT p.id, :team FROM projects p
		 WHERE NOT EXISTS (SELECT 1 FROM project_scopes s WHERE s.project_id = p.id)`,
	},
	backfill.PhaseRegistrations: {
		`INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, identity_key, origin, created_at)
		 SELECT m.id, :team, 1,
		  CASE WHEN m.fingerprint <> '' AND NOT EXISTS (SELECT 1 FROM machine_registrations r
		   WHERE r.team_id = :team AND r.identity_key = m.fingerprint) THEN m.fingerprint ELSE '' END,
		  'legacy', :at
		 FROM machines m WHERE NOT EXISTS (SELECT 1 FROM machine_registrations r WHERE r.machine_id = m.id)`,
	},
	backfill.PhaseLegacyGrants: {
		`INSERT INTO machine_grants(team_id, machine_id, origin, created_at)
		 SELECT r.team_id, r.machine_id, 'legacy', :at FROM machine_registrations r
		 WHERE r.origin = 'legacy' AND r.legacy_access_at IS NULL
		 AND NOT EXISTS (SELECT 1 FROM machine_grants g WHERE g.machine_id = r.machine_id AND g.grantee_user_id IS NULL)`,
		`UPDATE machine_registrations SET legacy_access_at = :at WHERE origin = 'legacy' AND legacy_access_at IS NULL`,
	},
	backfill.PhaseIdentities: {
		`UPDATE machine_registrations SET identity_key = (SELECT m.fingerprint FROM machines m WHERE m.id = machine_registrations.machine_id)
		 WHERE origin = 'legacy' AND EXISTS (SELECT 1 FROM machines m WHERE m.id = machine_registrations.machine_id
		  AND m.fingerprint <> machine_registrations.identity_key
		  AND (m.fingerprint = '' OR NOT EXISTS (SELECT 1 FROM machine_registrations o
		   WHERE o.team_id = machine_registrations.team_id AND o.identity_key = m.fingerprint)))`,
	},
	backfill.PhaseConnections: {
		`INSERT INTO connection_scopes(connection_id, machine_id, team_id)
		 SELECT c.id, c.machine_id, r.team_id FROM harness_connections c
		 JOIN machine_registrations r ON r.machine_id = c.machine_id
		 WHERE NOT EXISTS (SELECT 1 FROM connection_scopes s WHERE s.connection_id = c.id)`,
	},
	backfill.PhasePairingCodes: {
		`INSERT INTO pairing_code_scopes(code_id, team_id, issuer_user_id)
		 SELECT c.id, COALESCE(r.team_id, :team), c.created_by_user_id FROM pairing_codes c
		 LEFT JOIN machine_registrations r ON r.machine_id = c.target_machine_id
		 WHERE c.redeemed_at IS NULL AND NOT EXISTS (SELECT 1 FROM pairing_code_scopes s WHERE s.code_id = c.id)`,
	},
	backfill.PhaseEnrollmentKeys: {
		`INSERT INTO enrollment_key_scopes(key_id, team_id, issuer_user_id)
		 SELECT k.id, :team, k.created_by_user_id FROM enrollment_keys k
		 WHERE NOT EXISTS (SELECT 1 FROM enrollment_key_scopes s WHERE s.key_id = k.id)`,
	},
	backfill.PhaseTrees: {
		`INSERT INTO tree_scopes(tree_id, team_id, visibility) SELECT t.id, :team, 'team' FROM task_trees t
		 WHERE NOT EXISTS (SELECT 1 FROM tree_scopes s WHERE s.tree_id = t.id)`,
	},
	backfill.PhaseSchedules: {
		`INSERT INTO schedule_scopes(schedule_id, project_id, team_id, visibility)
		 SELECT s.id, s.project_id, ps.team_id, 'team' FROM schedules s
		 JOIN project_scopes ps ON ps.project_id = s.project_id
		 WHERE NOT EXISTS (SELECT 1 FROM schedule_scopes x WHERE x.schedule_id = s.id)`,
	},
	backfill.PhaseTasks: {
		`INSERT INTO task_scopes(task_id, project_id, tree_id, schedule_id, team_id, visibility, owner_user_id) ` +
			taskScopeSelect + ` WHERE NOT EXISTS (SELECT 1 FROM task_scopes x WHERE x.task_id = t.id)`,
	},
	backfill.PhaseTaskLinks: {
		`UPDATE task_scopes SET tree_id = (SELECT t.tree_id FROM tasks t WHERE t.id = task_scopes.task_id)
		 WHERE tree_id IS NULL AND EXISTS (SELECT 1 FROM tasks t JOIN tree_scopes ts ON ts.tree_id = t.tree_id
		  WHERE t.id = task_scopes.task_id AND ts.team_id = task_scopes.team_id
		  AND ts.visibility = task_scopes.visibility AND ` + owners("ts", "task_scopes") + `)`,
		`UPDATE task_scopes SET schedule_id = (SELECT t.schedule_id FROM tasks t WHERE t.id = task_scopes.task_id)
		 WHERE schedule_id IS NULL AND EXISTS (SELECT 1 FROM tasks t JOIN schedule_scopes ss ON ss.schedule_id = t.schedule_id
		  WHERE t.id = task_scopes.task_id AND ss.team_id = task_scopes.team_id)`,
	},
	backfill.PhaseNeeds: {
		`INSERT INTO task_need_scopes(task_id, need_id, team_id, visibility, owner_user_id)
		 SELECT n.task_id, n.need_id, a.team_id, a.visibility, a.owner_user_id FROM task_needs n
		 JOIN task_scopes a ON a.task_id = n.task_id JOIN task_scopes b ON b.task_id = n.need_id
		 WHERE b.team_id = a.team_id AND b.visibility = a.visibility AND ` + owners("a", "b") + `
		 AND NOT EXISTS (SELECT 1 FROM task_need_scopes s WHERE s.task_id = n.task_id AND s.need_id = n.need_id)`,
	},
	backfill.PhaseHandoffs: {
		`INSERT INTO handoff_scopes(handoff_id, task_id, source_task_id, team_id)
		 SELECT h.id, h.task_id, h.source_task_id, a.team_id FROM task_handoffs h
		 JOIN task_scopes a ON a.task_id = h.task_id
		 JOIN task_scopes b ON b.task_id = h.source_task_id AND b.team_id = a.team_id
		 WHERE NOT EXISTS (SELECT 1 FROM handoff_scopes s WHERE s.handoff_id = h.id)`,
	},
	backfill.PhaseBindings: {
		`INSERT INTO binding_scopes(binding_id, project_id, connection_id, team_id)
		 SELECT b.id, b.project_id, b.connection_id, ps.team_id FROM project_bindings b
		 JOIN project_scopes ps ON ps.project_id = b.project_id
		 JOIN connection_scopes cs ON cs.connection_id = b.connection_id AND cs.team_id = ps.team_id
		 WHERE NOT EXISTS (SELECT 1 FROM binding_scopes s WHERE s.binding_id = b.id)`,
	},
	backfill.PhaseExternalProjects: {
		`INSERT INTO external_project_scopes(connection_id, external_id, workspace, team_id, group_project_id, historical_project_id)
		 SELECT e.connection_id, e.external_id, e.workspace, cs.team_id, e.group_project_id, e.historical_project_id
		 FROM external_projects e JOIN connection_scopes cs ON cs.connection_id = e.connection_id
		 WHERE (e.group_project_id IS NULL OR EXISTS (SELECT 1 FROM project_scopes p
		   WHERE p.project_id = e.group_project_id AND p.team_id = cs.team_id))
		 AND (e.historical_project_id IS NULL OR EXISTS (SELECT 1 FROM project_scopes p
		   WHERE p.project_id = e.historical_project_id AND p.team_id = cs.team_id))
		 AND NOT EXISTS (SELECT 1 FROM external_project_scopes s WHERE s.connection_id = e.connection_id
		   AND s.external_id = e.external_id AND s.workspace = e.workspace)`,
		externalLinkSQL("group_project_id"),
		externalLinkSQL("historical_project_id"),
	},
	backfill.PhaseDismissals: {
		`INSERT INTO dismissal_scopes(project_id, other_id, team_id)
		 SELECT d.project_id, d.other_id, a.team_id FROM project_merge_dismissals d
		 JOIN project_scopes a ON a.project_id = d.project_id
		 JOIN project_scopes b ON b.project_id = d.other_id AND b.team_id = a.team_id
		 WHERE NOT EXISTS (SELECT 1 FROM dismissal_scopes s WHERE s.project_id = d.project_id AND s.other_id = d.other_id)`,
	},
	backfill.PhaseNotifications: {
		`INSERT INTO notification_scopes(notification_id, team_id, visibility, owner_user_id)
		 SELECT n.id, COALESCE(ts.team_id, tr.team_id, ss.team_id, :team),
		  COALESCE(ts.visibility, tr.visibility, ss.visibility, 'team'),
		  CASE WHEN ts.task_id IS NOT NULL THEN ts.owner_user_id
		   WHEN tr.tree_id IS NOT NULL THEN tr.owner_user_id ELSE ss.owner_user_id END
		 FROM notifications n
		 LEFT JOIN task_scopes ts ON ts.task_id = n.task_id
		 LEFT JOIN tree_scopes tr ON tr.tree_id = n.tree_id
		 LEFT JOIN schedule_scopes ss ON ss.schedule_id = n.schedule_id
		 WHERE (n.task_id IS NULL OR ts.task_id IS NOT NULL)
		 AND (n.tree_id IS NULL OR tr.tree_id IS NOT NULL)
		 AND (n.schedule_id IS NULL OR ss.schedule_id IS NOT NULL)
		 AND NOT EXISTS (SELECT 1 FROM notification_scopes s WHERE s.notification_id = n.id)`,
	},
	backfill.PhasePushSubscriptions: {
		`INSERT INTO push_subscription_teams(subscription_id, team_id) SELECT p.id, :team FROM push_subscriptions p
		 WHERE NOT EXISTS (SELECT 1 FROM push_subscription_teams t WHERE t.subscription_id = p.id)`,
	},
	backfill.PhaseTeamSnippets: {
		`DELETE FROM team_snippets WHERE origin = 'legacy' AND legacy_snippet_id IS NULL`,
		`UPDATE team_snippets SET
		  name = (SELECT s.name FROM snippets s WHERE s.id = team_snippets.legacy_snippet_id),
		  body = (SELECT s.body FROM snippets s WHERE s.id = team_snippets.legacy_snippet_id),
		  project_id = (SELECT s.project_id FROM snippets s WHERE s.id = team_snippets.legacy_snippet_id),
		  updated_at = (SELECT s.updated_at FROM snippets s WHERE s.id = team_snippets.legacy_snippet_id)
		 WHERE origin = 'legacy' AND EXISTS (SELECT 1 FROM snippets s WHERE s.id = team_snippets.legacy_snippet_id
		  AND (s.name <> team_snippets.name OR s.body <> team_snippets.body
		   OR s.project_id <> team_snippets.project_id OR (s.project_id IS NULL) <> (team_snippets.project_id IS NULL))
		  AND (s.project_id IS NULL OR EXISTS (SELECT 1 FROM project_scopes p
		   WHERE p.project_id = s.project_id AND p.team_id = team_snippets.team_id))
		  AND NOT EXISTS (SELECT 1 FROM team_snippets o WHERE o.team_id = team_snippets.team_id
		   AND o.name = s.name AND o.id <> team_snippets.id))`,
		`INSERT INTO team_snippets(team_id, name, body, project_id, origin, legacy_snippet_id, created_at, updated_at)
		 SELECT COALESCE(p.team_id, :team), s.name, s.body, s.project_id, 'legacy', s.id, s.created_at, s.updated_at
		 FROM snippets s LEFT JOIN project_scopes p ON p.project_id = s.project_id
		 WHERE (s.project_id IS NULL OR p.project_id IS NOT NULL)
		 AND NOT EXISTS (SELECT 1 FROM team_snippets t WHERE t.legacy_snippet_id = s.id)
		 AND NOT EXISTS (SELECT 1 FROM team_snippets t WHERE t.team_id = COALESCE(p.team_id, :team) AND t.name = s.name)`,
	},
	backfill.PhaseTeamDefaultConnection: {
		`DELETE FROM team_default_connections WHERE origin = 'legacy' AND team_id = :team
		 AND NOT EXISTS (SELECT 1 FROM preferences p JOIN connection_scopes c
		  ON c.connection_id = p.default_connection_id AND c.team_id = :team WHERE p.id = 1)`,
		`UPDATE team_default_connections SET connection_id = (SELECT p.default_connection_id FROM preferences p WHERE p.id = 1)
		 WHERE origin = 'legacy' AND team_id = :team AND EXISTS (SELECT 1 FROM preferences p JOIN connection_scopes c
		  ON c.connection_id = p.default_connection_id AND c.team_id = :team
		  WHERE p.id = 1 AND p.default_connection_id <> team_default_connections.connection_id)`,
		`INSERT INTO team_default_connections(team_id, connection_id, origin)
		 SELECT :team, p.default_connection_id, 'legacy' FROM preferences p
		 JOIN connection_scopes c ON c.connection_id = p.default_connection_id AND c.team_id = :team
		 WHERE p.id = 1 AND NOT EXISTS (SELECT 1 FROM team_default_connections t WHERE t.team_id = :team)`,
	},
	backfill.PhaseTeamNotificationPreferences: {
		`DELETE FROM team_notification_preferences WHERE origin = 'legacy' AND team_id = :team
		 AND NOT EXISTS (SELECT 1 FROM notification_preferences n WHERE n.user_id = team_notification_preferences.user_id)`,
		`UPDATE team_notification_preferences SET notify_events =
		  (SELECT n.notify_events FROM notification_preferences n WHERE n.user_id = team_notification_preferences.user_id)
		 WHERE origin = 'legacy' AND team_id = :team AND EXISTS (SELECT 1 FROM notification_preferences n
		  WHERE n.user_id = team_notification_preferences.user_id AND n.notify_events <> team_notification_preferences.notify_events)`,
		`INSERT INTO team_notification_preferences(team_id, user_id, notify_events, origin)
		 SELECT :team, n.user_id, n.notify_events, 'legacy' FROM notification_preferences n
		 JOIN team_memberships m ON m.team_id = :team AND m.user_id = n.user_id
		 WHERE NOT EXISTS (SELECT 1 FROM team_notification_preferences t WHERE t.team_id = :team AND t.user_id = n.user_id)`,
	},
}

// taskScopeSelect derives a task's scope: its project's team; a tree of that
// team gives the tree link and the tree's visibility and owner, any other
// task is Team; a schedule of that team gives the schedule link.
const taskScopeSelect = `SELECT t.id, t.project_id,
 CASE WHEN ts.team_id = ps.team_id THEN t.tree_id END,
 CASE WHEN ss.team_id = ps.team_id THEN t.schedule_id END,
 ps.team_id,
 CASE WHEN ts.team_id = ps.team_id THEN ts.visibility ELSE 'team' END,
 CASE WHEN ts.team_id = ps.team_id THEN ts.owner_user_id END
 FROM tasks t JOIN project_scopes ps ON ps.project_id = t.project_id
 LEFT JOIN tree_scopes ts ON ts.tree_id = t.tree_id
 LEFT JOIN schedule_scopes ss ON ss.schedule_id = t.schedule_id`

// externalLinkSQL fills an external project scope's NULL link copy col when
// the legacy row's project is in the scope's team.
func externalLinkSQL(col string) string {
	match := `e.connection_id = external_project_scopes.connection_id AND e.external_id = external_project_scopes.external_id
		AND e.workspace = external_project_scopes.workspace`
	return `UPDATE external_project_scopes SET ` + col + ` = (SELECT e.` + col + ` FROM external_projects e WHERE ` + match + `)
	 WHERE ` + col + ` IS NULL AND EXISTS (SELECT 1 FROM external_projects e JOIN project_scopes p ON p.project_id = e.` + col + `
	  WHERE ` + match + ` AND p.team_id = external_project_scopes.team_id)`
}

var scopeCheckSQL = map[backfill.ScopeCheck]string{
	backfill.CheckProjects:      `SELECT count(*) FROM projects p WHERE NOT EXISTS (SELECT 1 FROM project_scopes s WHERE s.project_id = p.id)`,
	backfill.CheckMachines:      `SELECT count(*) FROM machines m WHERE NOT EXISTS (SELECT 1 FROM machine_registrations r WHERE r.machine_id = m.id)`,
	backfill.CheckConnections:   `SELECT count(*) FROM harness_connections c WHERE NOT EXISTS (SELECT 1 FROM connection_scopes s WHERE s.connection_id = c.id)`,
	backfill.CheckTrees:         `SELECT count(*) FROM task_trees t WHERE NOT EXISTS (SELECT 1 FROM tree_scopes s WHERE s.tree_id = t.id)`,
	backfill.CheckSchedules:     `SELECT count(*) FROM schedules x WHERE NOT EXISTS (SELECT 1 FROM schedule_scopes s WHERE s.schedule_id = x.id)`,
	backfill.CheckTasks:         `SELECT count(*) FROM tasks t WHERE NOT EXISTS (SELECT 1 FROM task_scopes s WHERE s.task_id = t.id)`,
	backfill.CheckTaskTreeLinks: `SELECT count(*) FROM tasks t JOIN task_scopes s ON s.task_id = t.id WHERE t.tree_id IS NOT NULL AND s.tree_id IS NULL`,
	backfill.CheckTaskSchedules: `SELECT count(*) FROM tasks t JOIN task_scopes s ON s.task_id = t.id WHERE t.schedule_id IS NOT NULL AND s.schedule_id IS NULL`,
	backfill.CheckNeeds: `SELECT count(*) FROM task_needs n WHERE NOT EXISTS (SELECT 1 FROM task_need_scopes s
		WHERE s.task_id = n.task_id AND s.need_id = n.need_id)`,
	// A handoff whose source task is deleted keeps its target's captured
	// history (docs/storage.md "Scoped evidence"): not unscoped.
	backfill.CheckHandoffs: `SELECT count(*) FROM task_handoffs h WHERE h.source_task_id IS NOT NULL
		AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = h.source_task_id)
		AND NOT EXISTS (SELECT 1 FROM handoff_scopes s WHERE s.handoff_id = h.id)`,
	backfill.CheckBindings: `SELECT count(*) FROM project_bindings b WHERE NOT EXISTS (SELECT 1 FROM binding_scopes s WHERE s.binding_id = b.id)`,
	backfill.CheckExternal: `SELECT count(*) FROM external_projects e WHERE NOT EXISTS (SELECT 1 FROM external_project_scopes s
		WHERE s.connection_id = e.connection_id AND s.external_id = e.external_id AND s.workspace = e.workspace)
		OR EXISTS (SELECT 1 FROM external_project_scopes s WHERE s.connection_id = e.connection_id
		AND s.external_id = e.external_id AND s.workspace = e.workspace
		AND ((e.group_project_id IS NOT NULL AND s.group_project_id IS NULL)
		 OR (e.historical_project_id IS NOT NULL AND s.historical_project_id IS NULL)))`,
	backfill.CheckDismissals: `SELECT count(*) FROM project_merge_dismissals d WHERE NOT EXISTS (SELECT 1 FROM dismissal_scopes s
		WHERE s.project_id = d.project_id AND s.other_id = d.other_id)`,
	// A journal entry follows its task, or its tree when the task is null
	// or deleted (journal references are provenance, not foreign keys); an
	// entry whose owners are all deleted is unreachable, not unscoped.
	backfill.CheckJournal: `SELECT count(*) FROM journal_entries j WHERE
		(j.task_id IS NOT NULL AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = j.task_id)
		 AND NOT EXISTS (SELECT 1 FROM task_scopes s WHERE s.task_id = j.task_id))
		OR ((j.task_id IS NULL OR NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = j.task_id))
		 AND EXISTS (SELECT 1 FROM task_trees tr WHERE tr.id = j.tree_id)
		 AND NOT EXISTS (SELECT 1 FROM tree_scopes s WHERE s.tree_id = j.tree_id))`,
	backfill.CheckNotifications: `SELECT count(*) FROM notifications n WHERE NOT EXISTS (SELECT 1 FROM notification_scopes s WHERE s.notification_id = n.id)`,
	backfill.CheckStagedFiles: `SELECT count(*) FROM task_attachments a WHERE a.task_id IS NULL AND a.schedule_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM staged_attachment_scopes s WHERE s.attachment_id = a.id)`,
	backfill.CheckSnippets: `SELECT count(*) FROM snippets s WHERE NOT EXISTS (SELECT 1 FROM team_snippets t
		WHERE t.legacy_snippet_id = s.id AND t.name = s.name AND t.body = s.body)`,
	backfill.CheckPairingCodes: `SELECT count(*) FROM pairing_codes c WHERE c.redeemed_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM pairing_code_scopes s WHERE s.code_id = c.id)`,
	backfill.CheckEnrollmentKeys: `SELECT count(*) FROM enrollment_keys k
		WHERE NOT EXISTS (SELECT 1 FROM enrollment_key_scopes s WHERE s.key_id = k.id)`,
	backfill.CheckRegistrationID: `SELECT count(*) FROM machine_registrations r JOIN machines m ON m.id = r.machine_id
		WHERE r.origin = 'legacy' AND r.identity_key <> m.fingerprint`,
}

// bindScopeSQL numbers :team and :at in q, in order of first use, and
// returns the arguments.
func bindScopeSQL(q string, team int64, at time.Time) (string, []any) {
	var args []any
	for _, p := range []struct {
		name, cast string
		v          any
	}{{":team", "bigint", team}, {":at", "timestamptz", pgTime(at)}} {
		if strings.Contains(q, p.name) {
			args = append(args, p.v)
			q = strings.ReplaceAll(q, p.name, "$"+strconv.Itoa(len(args))+"::"+p.cast)
		}
	}
	return q, args
}
