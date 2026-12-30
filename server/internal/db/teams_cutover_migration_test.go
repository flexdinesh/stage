package db

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
)

const (
	cutoverAt = "2026-12-10T00:00:00.000000Z"
	// cutoverEvidence is acceptance evidence as a pre-Teams binary stored
	// it; the cutover must keep its exact bytes.
	cutoverEvidence = `{"summary":  "Läuft ✓",  "z": 1, "a" : [1.0, 2e0]}`
)

// seedV0088Legacy: the writes an intermediate build (0081 to 0087) makes
// before the Teams cutover, with the default scopes its legacy creators
// write. Accounts: 7 an admin 0081 mapped, demoted since; 8 new since 0081;
// 9 new and disabled; 10 a member 0081 mapped, promoted since; an open
// unscoped invitation 101. Machines: worker 2 with a legacy registration
// whose legacy grant was revoked (legacy_access_at set, no grant); removed
// machine 3 whose fingerprint a legacy re-pair moved to machine 4. Work:
// project 4, tree 3 with task 6 and task 7 (joined since: no link copy),
// need 7 on 6, a handoff 6 to 7 and one from a deleted task, a schedule
// without authorizer, an attempt without initiator, acceptance and journal
// evidence and an orphan journal event of a deleted task, a notification
// with a receipt and a device.
func seedV0088Legacy(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users(id, display_name, email, email_key, role, status) VALUES
		 (7, 'Ada', 'ada@example.test', 'ada@example.test', 'admin', 'active'),
		 (8, 'Bob', 'bob@example.test', 'bob@example.test', 'member', 'active'),
		 (9, 'Cy', 'cy@example.test', 'cy@example.test', 'member', 'disabled'),
		 (10, 'Dee', 'dee@example.test', 'dee@example.test', 'member', 'active')`,
		`INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES
		 (1, 7, 'admin', 'active', '` + cutoverAt + `', '` + cutoverAt + `'),
		 (1, 10, 'member', 'active', '` + cutoverAt + `', '` + cutoverAt + `')`,
		`UPDATE users SET role = 'member' WHERE id = 7`,
		`UPDATE users SET role = 'admin' WHERE id = 10`,
		`INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at)
		 VALUES (101, CAST(printf('%032d', 101) AS BLOB), 'invite', 1, 'New@example.test', 'new@example.test', '` + cutoverAt + `', '2099-01-01T00:00:00.000000Z')`,
		`INSERT INTO machines(id, label, fingerprint) VALUES (2, 'worker', 'fp-2'), (4, 're-paired', 'fp-3')`,
		`INSERT INTO machines(id, label, fingerprint, removed_at) VALUES (3, 'old host', '', '` + cutoverAt + `')`,
		`INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, identity_key, origin, legacy_access_at, created_at) VALUES
		 (2, 1, 1, 'fp-2', 'legacy', '` + cutoverAt + `', '` + cutoverAt + `'),
		 (3, 1, 1, 'fp-3', 'legacy', '` + cutoverAt + `', '` + cutoverAt + `'),
		 (4, 1, 1, '', 'legacy', '` + cutoverAt + `', '` + cutoverAt + `')`,
		`INSERT INTO machine_grants(team_id, machine_id, origin, created_at) VALUES (1, 3, 'legacy', '` + cutoverAt + `'), (1, 4, 'legacy', '` + cutoverAt + `')`,
		`INSERT INTO projects(id, title) VALUES (4, 'Four')`,
		`INSERT INTO project_scopes(project_id, team_id) VALUES (4, 1)`,
		`INSERT INTO task_trees(id, title) VALUES (3, 'Tree')`,
		`INSERT INTO tree_scopes(tree_id, team_id, visibility) VALUES (3, 1, 'team')`,
		`INSERT INTO tasks(id, project_id, title, prompt, tree_id) VALUES (6, 4, 'A', 'p', 3), (7, 4, 'B', 'p', 3)`,
		`INSERT INTO task_scopes(task_id, project_id, tree_id, team_id, visibility) VALUES (6, 4, 3, 1, 'team'), (7, 4, NULL, 1, 'team')`,
		`INSERT INTO task_needs(task_id, need_id) VALUES (7, 6)`,
		`INSERT INTO task_handoffs(id, task_id, attempt, source_task_id, source_title, status, text) VALUES
		 (1, 7, 1, 6, 'A', 'sent', 'handoff'), (2, 6, 1, 98, 'Deleted', 'sent', 'from a deleted task')`,
		`INSERT INTO schedules(id, project_id, title, prompt, cron, tz, next_run_at, created_by_user_id) VALUES (1, 4, 'Nightly', 'p', '0 0 * * *', 'UTC', '2099-01-01T00:00:00.000000Z', 7)`,
		`INSERT INTO schedule_scopes(schedule_id, project_id, team_id, visibility) VALUES (1, 4, 1, 'team')`,
		`INSERT INTO execution_attempts(task_id, attempt, phase) VALUES (6, 1, 'prepared')`,
		`INSERT INTO task_acceptances(id, task_id, provenance, evidence) VALUES (1, 6, 'user', '` + cutoverEvidence + `')`,
		`INSERT INTO journal_entries(id, kind, task_id, text, created_by_user_id, request_id) VALUES (8, 'note', 6, 'old evidence  ✓', 7, 'old-note')`,
		`INSERT INTO journal_entries(id, kind, task_id, event_type, text) VALUES (9, 'event', 99, 'task_duplicated', 'Duplicated from task #6')`,
		`INSERT INTO notifications(id, event, task_id, title, project_title, url) VALUES (1, 'done', 6, 'Done', 'Four', '/tasks/6')`,
		`INSERT INTO notification_recipients(notification_id, user_id, read_at) VALUES (1, 7, '` + cutoverAt + `'), (1, 8, NULL)`,
		`INSERT INTO push_subscriptions(id, endpoint, p256dh, auth) VALUES (1, 'https://push', 'k', 'a')`,
	} {
		mustExec(t, pool, q)
	}
}

// checkV0088Cutover: accounts map onto the default team (demotion and
// promotion applied, the new and the disabled account members, the
// disabled one holding nothing through its status), the invitation is
// bound, the join's link, the need, the handoff, the notification and the
// device are scoped; the schedule keeps automation unknown with no
// authorizer and the attempt no initiator (never inferred); the revoked
// legacy grant is not recreated; the moved fingerprint follows its machine;
// orphans of deleted tasks do not stop it; IDs and evidence are unchanged;
// the marker is set.
func checkV0088Cutover(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT user_id, role, status, generation FROM team_memberships WHERE team_id = 1 ORDER BY user_id`,
		"1|admin|active|1", "7|member|active|2", "8|member|active|1", "9|member|active|1", "10|admin|active|2")
	wantRows(t, pool, `SELECT id, role, status FROM users ORDER BY id`,
		"1|admin|active", "7|member|active", "8|member|active", "9|member|disabled", "10|admin|active")
	wantRows(t, pool, `SELECT id, purpose, team_id, team_role, consumed_at, revoked_at FROM auth_grants`, "101|invite|1|member|NULL|NULL")
	wantRows(t, pool, `SELECT task_id, project_id, tree_id, team_id, visibility, owner_user_id, automation_state, authorizer_user_id FROM task_scopes ORDER BY 1`,
		"6|4|3|1|team|NULL|unknown|NULL", "7|4|3|1|team|NULL|unknown|NULL")
	wantRows(t, pool, `SELECT task_id, need_id, team_id, visibility FROM task_need_scopes`, "7|6|1|team")
	wantRows(t, pool, `SELECT handoff_id, task_id, source_task_id, team_id FROM handoff_scopes`, "1|7|6|1")
	wantRows(t, pool, `SELECT schedule_id, team_id, visibility, automation_state, authorizer_user_id, approved_revision FROM schedule_scopes`, "1|1|team|unknown|NULL|NULL")
	wantRows(t, pool, `SELECT task_id, attempt, phase, team_id, initiator_user_id, initiator_kind, authorizer_user_id FROM execution_attempts`, "6|1|prepared|NULL|NULL|NULL|NULL")
	wantRows(t, pool, `SELECT machine_id, team_id, owner_user_id, identity_key, origin, CASE WHEN legacy_access_at IS NULL THEN 'none' ELSE 'issued' END FROM machine_registrations ORDER BY 1`,
		"1|1|1||legacy|issued", "2|1|1|fp-2|legacy|issued", "3|1|1||legacy|issued", "4|1|1|fp-3|legacy|issued")
	wantRows(t, pool, `SELECT machine_id, grantee_user_id, origin FROM machine_grants ORDER BY 1`, "1|NULL|legacy", "3|NULL|legacy", "4|NULL|legacy")
	wantRows(t, pool, `SELECT notification_id, team_id, visibility, owner_user_id FROM notification_scopes`, "1|1|team|NULL")
	wantRows(t, pool, `SELECT notification_id, user_id, CASE WHEN read_at IS NULL THEN 'unread' ELSE 'read' END FROM notification_recipients ORDER BY 2`, "1|7|read", "1|8|unread")
	wantRows(t, pool, `SELECT subscription_id, team_id FROM push_subscription_teams`, "1|1")
	wantRows(t, pool, `SELECT id, project_id, tree_id, created_by_user_id FROM tasks ORDER BY id`, "6|4|3|1", "7|4|3|1")
	wantRows(t, pool, `SELECT id, kind, task_id, text FROM journal_entries WHERE id IN (8, 9) ORDER BY id`,
		"8|note|6|old evidence  ✓", "9|event|99|Duplicated from task #6")
	wantRows(t, pool, `SELECT evidence, publication_id FROM task_acceptances`, cutoverEvidence+"|NULL")
	wantRows(t, pool, `SELECT mode FROM installation_access`, "personal")
	wantRows(t, pool, `SELECT default_team_id, CASE WHEN reconciled_at IS NULL THEN 'unset' ELSE 'set' END FROM installation_teams`, "1|set")
}

// seedV0088Reconciled: an installation a Teams v1 preview server already
// reconciled (marker set), then changed: admin 7's membership removed, a
// task joined to a tree without its link copy.
func seedV0088Reconciled(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users(id, display_name, email, email_key, role) VALUES (7, 'Ada', 'ada@example.test', 'ada@example.test', 'admin')`,
		`INSERT INTO team_memberships(team_id, user_id, role, status, generation, created_at, updated_at) VALUES (1, 7, 'admin', 'removed', 2, '` + cutoverAt + `', '` + cutoverAt + `')`,
		`UPDATE installation_teams SET reconciled_at = '` + cutoverAt + `' WHERE id = 1`,
		`INSERT INTO projects(id, title) VALUES (4, 'Four')`,
		`INSERT INTO project_scopes(project_id, team_id) VALUES (4, 1)`,
		`INSERT INTO task_trees(id, title) VALUES (3, 'Tree')`,
		`INSERT INTO tree_scopes(tree_id, team_id, visibility) VALUES (3, 1, 'team')`,
		`INSERT INTO tasks(id, project_id, title, prompt, tree_id) VALUES (7, 4, 'B', 'p', 3)`,
		`INSERT INTO task_scopes(task_id, project_id, tree_id, team_id, visibility) VALUES (7, 4, NULL, 1, 'team')`,
	} {
		mustExec(t, pool, q)
	}
}

// checkV0088AlreadyReconciled: with the marker set the cutover changes
// nothing: the removed membership stays removed and the marker keeps its
// time.
func checkV0088AlreadyReconciled(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT user_id, role, status, generation FROM team_memberships ORDER BY user_id`, "1|admin|active|1", "7|admin|removed|2")
	wantRows(t, pool, `SELECT task_id, tree_id FROM task_scopes`, "7|NULL")
	wantRows(t, pool, `SELECT reconciled_at FROM installation_teams`, cutoverAt)
}

// A fresh install at head holds the default team 1 with user 1 its admin
// and the marker 0088 stamped, so no reconciliation is pending.
func TestFreshInstallTeamsCutover(t *testing.T) {
	pool := openUnmigrated(t)
	migrateTo(t, pool, sqlite.MaxVersion())
	wantRows(t, pool, `SELECT id, name FROM teams`, "1|Default")
	wantRows(t, pool, `SELECT default_team_id, CASE WHEN reconciled_at IS NULL THEN 'unset' ELSE 'set' END FROM installation_teams`, "1|set")
	wantRows(t, pool, `SELECT team_id, user_id, role, status, generation FROM team_memberships`, "1|1|admin|active|1")
	wantRows(t, pool, `SELECT id, role, status FROM users`, "1|admin|active")
}
