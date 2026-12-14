package db

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/sqlite"
)

const scopeAt = "2026-12-01T00:00:00.000000Z"

// seedV0084Work: the default team (user 1 admin, user 7 member) and team 2
// (user 8 admin); machine 2 and connection 5 for team 2; projects 4 and 6,
// tree 3 with tasks 6 and 7 (7 needs 6), project 5 with task 8, unscoped.
func seedV0084Work(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users(id, display_name) VALUES (7, 'Ada'), (8, 'Bob')`,
		`INSERT INTO teams(id, name, created_at) VALUES (2, 'Red', '` + scopeAt + `')`,
		`INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES
		 (1, 7, 'member', 'active', '` + scopeAt + `', '` + scopeAt + `'),
		 (2, 8, 'admin', 'active', '` + scopeAt + `', '` + scopeAt + `')`,
		`INSERT INTO machines(id, label, fingerprint) VALUES (2, 'worker', 'fp-2'), (3, 'spare', '')`,
		`INSERT INTO harness_connections(id, machine_id, harness) VALUES (4, 1, 't3'), (5, 2, 't3')`,
		`INSERT INTO projects(id, title) VALUES (4, 'Four'), (5, 'Five'), (6, 'Six')`,
		`INSERT INTO task_trees(id, title) VALUES (3, 'Tree')`,
		`INSERT INTO tasks(id, project_id, title, prompt, tree_id) VALUES (6, 4, 'A', 'p', 3), (7, 4, 'B', 'p', 3)`,
		`INSERT INTO tasks(id, project_id, title, prompt) VALUES (8, 5, 'C', 'p')`,
		`INSERT INTO task_needs(task_id, need_id) VALUES (7, 6)`,
	} {
		mustExec(t, pool, q)
	}
}

// checkV0084TeamScopes: the expansion adds empty scope tables and unknown
// run and claim columns; scope rows stay inside one team, private work has
// a member owner, grants and identities are unique per team, and legacy
// moves carry their scope rows.
func checkV0084TeamScopes(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	for _, table := range teamScopeTables {
		wantRows(t, pool, `SELECT count(*) FROM `+table, "0")
	}
	wantRows(t, pool, `SELECT id, project_id, tree_id FROM tasks ORDER BY id`, "6|4|3", "7|4|3", "8|5|NULL")
	for _, q := range []string{
		`INSERT INTO project_scopes(project_id, team_id) VALUES (4, 1), (5, 2), (6, 1)`,
		`INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, origin, legacy_access_at, created_at) VALUES (1, 1, 1, 'legacy', '` + scopeAt + `', '` + scopeAt + `')`,
		`INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, identity_key, origin, created_at) VALUES (2, 2, 8, 'fp-2', 'registered', '` + scopeAt + `')`,
		`INSERT INTO connection_scopes(connection_id, machine_id, team_id) VALUES (4, 1, 1), (5, 2, 2)`,
		`INSERT INTO tree_scopes(tree_id, team_id, visibility, owner_user_id) VALUES (3, 1, 'private', 7)`,
		`INSERT INTO task_scopes(task_id, project_id, tree_id, team_id, visibility, owner_user_id) VALUES (6, 4, 3, 1, 'private', 7), (7, 4, 3, 1, 'private', 7)`,
		`INSERT INTO task_need_scopes(task_id, need_id, team_id, visibility, owner_user_id) VALUES (7, 6, 1, 'private', 7)`,
		`INSERT INTO machine_grants(team_id, machine_id, origin, created_at) VALUES (1, 1, 'legacy', '` + scopeAt + `')`,
		`INSERT INTO machine_grants(team_id, machine_id, grantee_user_id, origin, granted_by_user_id, created_at) VALUES (1, 1, 7, 'explicit', 1, '` + scopeAt + `')`,
		`INSERT INTO connection_grants(team_id, connection_id, grantee_user_id, origin, granted_by_user_id, created_at) VALUES (2, 5, 8, 'explicit', 8, '` + scopeAt + `')`,
		`INSERT INTO team_snippets(team_id, name, body, origin, created_at, updated_at) VALUES (1, 's', 'b', 'team', '` + scopeAt + `', '` + scopeAt + `'), (2, 's', 'b', 'team', '` + scopeAt + `', '` + scopeAt + `')`,
	} {
		mustExec(t, pool, q)
	}
	refusals := []struct{ label, kind, q string }{
		{"project of an unknown team", "FOREIGN KEY", `UPDATE project_scopes SET team_id = 99 WHERE project_id = 5`},
		{"connection outside its registration's team", "FOREIGN KEY", `UPDATE connection_scopes SET team_id = 1 WHERE connection_id = 5`},
		{"task outside its project's team", "FOREIGN KEY", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility) VALUES (8, 5, 1, 'team')`},
		{"task link copy of another project", "FOREIGN KEY", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility) VALUES (8, 4, 1, 'team')`},
		{"private without owner", "CHECK", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility) VALUES (8, 5, 2, 'private')`},
		{"team with owner", "CHECK", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility, owner_user_id) VALUES (8, 5, 2, 'team', 8)`},
		{"owner outside the team", "FOREIGN KEY", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility, owner_user_id) VALUES (8, 5, 2, 'private', 7)`},
		{"authorized without approval", "CHECK", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility, authorizer_user_id, automation_state) VALUES (8, 5, 2, 'team', 8, 'authorized')`},
		{"unknown automation state", "CHECK", `INSERT INTO task_scopes(task_id, project_id, team_id, visibility, automation_state) VALUES (8, 5, 2, 'team', 'paused')`},
		{"member of a private tree with another owner", "FOREIGN KEY", `UPDATE task_scopes SET owner_user_id = 1 WHERE task_id = 7`},
		{"team member of a private tree", "FOREIGN KEY", `UPDATE task_scopes SET visibility = 'team', owner_user_id = NULL WHERE task_id = 6`},
		{"need across owners", "FOREIGN KEY", `UPDATE task_need_scopes SET owner_user_id = 1`},
		{"legacy member grant", "CHECK", `INSERT INTO machine_grants(team_id, machine_id, grantee_user_id, origin, created_at) VALUES (1, 1, 1, 'legacy', '` + scopeAt + `')`},
		{"grant to a non-member", "FOREIGN KEY", `INSERT INTO machine_grants(team_id, machine_id, grantee_user_id, origin, created_at) VALUES (1, 1, 8, 'explicit', '` + scopeAt + `')`},
		{"grant on another team's machine", "FOREIGN KEY", `INSERT INTO machine_grants(team_id, machine_id, origin, created_at) VALUES (1, 2, 'explicit', '` + scopeAt + `')`},
		{"second team-wide grant", "UNIQUE", `INSERT INTO machine_grants(team_id, machine_id, origin, created_at) VALUES (1, 1, 'explicit', '` + scopeAt + `')`},
		{"second member grant", "UNIQUE", `INSERT INTO machine_grants(team_id, machine_id, grantee_user_id, origin, created_at) VALUES (1, 1, 7, 'explicit', '` + scopeAt + `')`},
		{"second member connection grant", "UNIQUE", `INSERT INTO connection_grants(team_id, connection_id, grantee_user_id, origin, created_at) VALUES (2, 5, 8, 'explicit', '` + scopeAt + `')`},
		{"identity twice in a team", "UNIQUE", `INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, identity_key, origin, created_at) VALUES (3, 2, 8, 'fp-2', 'registered', '` + scopeAt + `')`},
		{"registered with legacy access", "CHECK", `INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, origin, legacy_access_at, created_at) VALUES (3, 1, 1, 'registered', '` + scopeAt + `', '` + scopeAt + `')`},
		{"owner outside the registration's team", "FOREIGN KEY", `INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, origin, created_at) VALUES (3, 1, 8, 'registered', '` + scopeAt + `')`},
		{"snippet name twice in a team", "UNIQUE", `INSERT INTO team_snippets(team_id, name, body, origin, created_at, updated_at) VALUES (1, 's', 'c', 'team', '` + scopeAt + `', '` + scopeAt + `')`},
		{"team snippet with a legacy link", "CHECK", `INSERT INTO team_snippets(team_id, name, body, origin, legacy_snippet_id, created_at, updated_at) VALUES (1, 't', 'c', 'team', 1, '` + scopeAt + `', '` + scopeAt + `')`},
		{"snippet of another team's project", "FOREIGN KEY", `INSERT INTO team_snippets(team_id, name, body, project_id, origin, created_at, updated_at) VALUES (1, 't', 'c', 5, 'team', '` + scopeAt + `', '` + scopeAt + `')`},
		{"preference of a non-member", "FOREIGN KEY", `INSERT INTO team_notification_preferences(team_id, user_id, notify_events, origin) VALUES (2, 7, '[]', 'team')`},
		{"preference events not an array", "CHECK", `INSERT INTO team_notification_preferences(team_id, user_id, notify_events, origin) VALUES (1, 7, '{}', 'team')`},
		{"default connection of another team", "FOREIGN KEY", `INSERT INTO team_default_connections(team_id, connection_id, origin) VALUES (1, 5, 'team')`},
		{"publication links not an array", "CHECK", `INSERT INTO task_publications(task_id, revision, version, source, links, created_at) VALUES (6, 1, 1, 'report', '{}', '` + scopeAt + `')`},
		{"publication of an unknown source", "CHECK", `INSERT INTO task_publications(task_id, revision, version, source, created_at) VALUES (6, 1, 1, 'agent', '` + scopeAt + `')`},
		{"cross-team project move", "FOREIGN KEY", `UPDATE tasks SET project_id = 5 WHERE id = 7`},
	}
	for _, r := range refusals {
		wantRefused(t, pool, r.label, r.kind, r.q)
	}
	// The same identity in another team is a separate registration.
	mustExec(t, pool, `INSERT INTO machine_registrations(machine_id, team_id, owner_user_id, identity_key, origin, created_at) VALUES (3, 1, 7, 'fp-2', 'registered', '`+scopeAt+`')`)
	mustExec(t, pool, `INSERT INTO task_publications(task_id, revision, version, source, created_at) VALUES (6, 1, 1, 'report', '`+scopeAt+`')`)
	wantRefused(t, pool, "second publication of one revision", "UNIQUE",
		`INSERT INTO task_publications(task_id, revision, version, source, created_at) VALUES (6, 1, 2, 'observation', '`+scopeAt+`')`)

	// A tree and its members change visibility together in one transaction;
	// the tree alone fails at commit.
	tx, err := pool.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE tree_scopes SET visibility = 'team', owner_user_id = NULL WHERE tree_id = 3`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		t.Fatalf("tree alone: commit err %v, want a deferred FOREIGN KEY failure", err)
	}
	wantRows(t, pool, `SELECT visibility, owner_user_id FROM tree_scopes`, "private|7")
	tx, err = pool.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE tree_scopes SET visibility = 'team', owner_user_id = NULL WHERE tree_id = 3`,
		`UPDATE task_scopes SET visibility = 'team', owner_user_id = NULL WHERE tree_id = 3`,
		`UPDATE task_need_scopes SET visibility = 'team', owner_user_id = NULL`,
	} {
		if _, err := tx.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	wantRows(t, pool, `SELECT task_id, visibility, owner_user_id FROM task_scopes ORDER BY task_id`, "6|team|NULL", "7|team|NULL")

	// Legacy writes carry the scope rows: a move within the team, a tree
	// deletion (members leave it) and a task deletion.
	mustExec(t, pool, `UPDATE tasks SET project_id = 6 WHERE id = 6`)
	mustExec(t, pool, `DELETE FROM task_trees WHERE id = 3`)
	wantRows(t, pool, `SELECT task_id, project_id, tree_id FROM task_scopes ORDER BY task_id`, "6|6|NULL", "7|4|NULL")
	mustExec(t, pool, `DELETE FROM tasks WHERE id = 7`)
	wantRows(t, pool, `SELECT task_id FROM task_scopes`, "6")
	wantRows(t, pool, `SELECT count(*) FROM task_need_scopes`, "0")
}

// teamScopeTables are migration 0084's tables.
var teamScopeTables = []string{
	"project_scopes", "machine_registrations", "connection_scopes", "machine_grants", "connection_grants",
	"pairing_code_scopes", "enrollment_key_scopes", "tree_scopes", "schedule_scopes", "task_scopes", "task_need_scopes", "handoff_scopes",
	"binding_scopes", "external_project_scopes", "dismissal_scopes", "staged_attachment_scopes",
	"notification_scopes", "push_subscription_teams", "team_snippets", "team_default_connections",
	"team_notification_preferences", "task_publications",
}

// seedV0085Legacy: a populated installation written by legacy paths after
// the expansion. Machines: local 1, worker 2 (fingerprint, token) and
// removed 3 (fingerprint, token); codes: one unredeemed re-pairing removed
// machine 3 (issued by member 7), one redeemed; an enrollment key issued by 7. Catalog: projects 4 and 5,
// a binding, an external project grouped into 4 with history in 5, a merge
// dismissal. Work: tree 3 with tasks 6 and 7 (7 needs 6, a handoff from 6,
// launched by schedule 1), task 8 in project 5; journal and acceptance
// evidence. A staged file, notifications (task, schedule, deleted task), a device, snippets, a default
// connection and notification filters.
func seedV0085Legacy(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users(id, display_name) VALUES (7, 'Ada')`,
		`INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES (1, 7, 'member', 'active', '` + scopeAt + `', '` + scopeAt + `')`,
		`INSERT INTO machines(id, label, fingerprint) VALUES (2, 'worker', 'fp-2')`,
		`INSERT INTO machines(id, label, fingerprint, removed_at) VALUES (3, 'gone', 'fp-3', '` + scopeAt + `')`,
		`INSERT INTO machine_tokens(machine_id, secret_hash) VALUES (2, CAST(printf('%032d', 2) AS BLOB)), (3, CAST(printf('%032d', 3) AS BLOB))`,
		`INSERT INTO pairing_codes(id, secret_hash, created_by_user_id, expires_at, target_machine_id) VALUES (1, CAST(printf('%032d', 1) AS BLOB), 7, '2099-01-01T00:00:00.000000Z', 3)`,
		`INSERT INTO pairing_codes(id, secret_hash, created_by_user_id, expires_at, redeemed_at, machine_id) VALUES (2, CAST(printf('%032d', 2) AS BLOB), 1, '2099-01-01T00:00:00.000000Z', '` + scopeAt + `', 2)`,
		`INSERT INTO enrollment_keys(id, secret_hash, created_by_user_id) VALUES (1, CAST(printf('%032d', 4) AS BLOB), 7)`,
		`INSERT INTO harness_connections(id, machine_id, harness) VALUES (4, 1, 't3'), (5, 2, 't3'), (6, 3, 't3')`,
		`INSERT INTO projects(id, title) VALUES (4, 'Four'), (5, 'Five')`,
		`INSERT INTO project_bindings(id, project_id, connection_id, external_project_id, workspace) VALUES (1, 4, 4, 'ext-4', '/w4')`,
		`INSERT INTO external_projects(connection_id, external_id, title, workspace, available, group_project_id, historical_project_id) VALUES (5, 'ext-5', 'Ext', '/w5', 1, 4, 5)`,
		`INSERT INTO project_merge_dismissals(project_id, other_id) VALUES (4, 5)`,
		`INSERT INTO schedules(id, project_id, title, prompt, cron, tz, next_run_at) VALUES (1, 4, 'Nightly', 'p', '0 0 * * *', 'UTC', '2099-01-01T00:00:00.000000Z')`,
		`INSERT INTO task_trees(id, title) VALUES (3, 'Tree')`,
		`INSERT INTO tasks(id, project_id, title, prompt, tree_id) VALUES (6, 4, 'A', 'p', 3)`,
		`INSERT INTO tasks(id, project_id, title, prompt, tree_id, schedule_id) VALUES (7, 4, 'B', 'p', 3, 1)`,
		`INSERT INTO tasks(id, project_id, title, prompt) VALUES (8, 5, 'C', 'p')`,
		`INSERT INTO task_needs(task_id, need_id) VALUES (7, 6)`,
		`INSERT INTO task_handoffs(id, task_id, attempt, source_task_id, source_title, status, text) VALUES (1, 7, 1, 6, 'A', 'sent', 'handoff')`,
		`INSERT INTO journal_entries(id, kind, task_id, text, created_by_user_id, request_id) VALUES (8, 'note', 6, 'old evidence  ✓', 7, 'old-note')`,
		`INSERT INTO task_acceptances(id, task_id, provenance, evidence) VALUES (1, 6, 'user', '{"summary": "ok  ✓"}')`,
		`INSERT INTO task_attachments(id, name, mime_type, size_bytes, data) VALUES (1, 'staged.png', 'image/png', 1, X'00')`,
		`INSERT INTO notifications(id, event, task_id, title, project_title, url) VALUES (1, 'done', 6, 'Done', 'Four', '/tasks/6')`,
		`INSERT INTO notifications(id, event, schedule_id, title, project_title, url) VALUES (2, 'schedule_started', 1, 'Started', 'Four', '/schedules/1')`,
		`INSERT INTO notifications(id, event, title, project_title, url) VALUES (3, 'failed', 'Deleted task', 'Four', '/tasks/99')`,
		`INSERT INTO push_subscriptions(id, endpoint, p256dh, auth) VALUES (1, 'https://push', 'k', 'a')`,
		`INSERT INTO snippets(id, name, body, project_id) VALUES (1, 's1', 'b1', 4), (2, 's2', 'b2', NULL)`,
		`UPDATE preferences SET default_connection_id = 5 WHERE id = 1`,
		`UPDATE notification_preferences SET notify_events = '["done"]' WHERE user_id = 1`,
	} {
		mustExec(t, pool, q)
	}
}

// teamScopeSnapshot reads every scope row, for idempotence.
func teamScopeSnapshot(t *testing.T, pool *sqlite.DB) []string {
	t.Helper()
	var out []string
	for _, table := range teamScopeTables {
		out = append(out, table)
		out = append(out, rowsText(t, pool, `SELECT * FROM `+table+` ORDER BY 1, 2`)...)
	}
	return out
}

// checkV0085Populated: every legacy row maps to the default team as team
// work without renumbering; legacy machines go to user 1 with one legacy
// team-wide grant each (workers and removed machines too) and keep their
// tokens; only the unredeemed code is bound; evidence is untouched; the
// staged file stays unbound (quarantined); a rerun changes nothing.
func checkV0085Populated(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT group_concat(id) FROM (SELECT id FROM tasks ORDER BY id)`, "6,7,8")
	wantRows(t, pool, `SELECT project_id, team_id FROM project_scopes ORDER BY 1`, "4|1", "5|1")
	wantRows(t, pool, `SELECT machine_id, team_id, owner_user_id, identity_key, origin, legacy_access_at IS NOT NULL FROM machine_registrations ORDER BY 1`,
		"1|1|1||legacy|1", "2|1|1|fp-2|legacy|1", "3|1|1|fp-3|legacy|1")
	wantRows(t, pool, `SELECT machine_id, team_id, grantee_user_id, origin, granted_by_user_id FROM machine_grants ORDER BY 1`,
		"1|1|NULL|legacy|NULL", "2|1|NULL|legacy|NULL", "3|1|NULL|legacy|NULL")
	wantRows(t, pool, `SELECT machine_id, CAST(secret_hash AS TEXT) = printf('%032d', machine_id) FROM machine_tokens ORDER BY 1`, "2|1", "3|1")
	wantRows(t, pool, `SELECT id, removed_at IS NOT NULL, fingerprint FROM machines ORDER BY id`, "1|0|", "2|0|fp-2", "3|1|fp-3")
	wantRows(t, pool, `SELECT connection_id, machine_id, team_id FROM connection_scopes ORDER BY 1`, "4|1|1", "5|2|1", "6|3|1")
	wantRows(t, pool, `SELECT code_id, team_id, issuer_user_id FROM pairing_code_scopes`, "1|1|7")
	wantRows(t, pool, `SELECT key_id, team_id, issuer_user_id FROM enrollment_key_scopes`, "1|1|7")
	wantRows(t, pool, `SELECT tree_id, team_id, visibility, owner_user_id FROM tree_scopes`, "3|1|team|NULL")
	wantRows(t, pool, `SELECT schedule_id, project_id, team_id, visibility, automation_state, authorizer_user_id FROM schedule_scopes`, "1|4|1|team|unknown|NULL")
	wantRows(t, pool, `SELECT task_id, project_id, tree_id, schedule_id, team_id, visibility, owner_user_id, automation_state FROM task_scopes ORDER BY 1`,
		"6|4|3|NULL|1|team|NULL|unknown", "7|4|3|1|1|team|NULL|unknown", "8|5|NULL|NULL|1|team|NULL|unknown")
	wantRows(t, pool, `SELECT task_id, need_id, team_id, visibility FROM task_need_scopes`, "7|6|1|team")
	wantRows(t, pool, `SELECT handoff_id, task_id, source_task_id, team_id FROM handoff_scopes`, "1|7|6|1")
	wantRows(t, pool, `SELECT binding_id, project_id, connection_id, team_id FROM binding_scopes`, "1|4|4|1")
	wantRows(t, pool, `SELECT connection_id, external_id, team_id, group_project_id, historical_project_id FROM external_project_scopes`, "5|ext-5|1|4|5")
	wantRows(t, pool, `SELECT project_id, other_id, team_id FROM dismissal_scopes`, "4|5|1")
	wantRows(t, pool, `SELECT notification_id, team_id, visibility FROM notification_scopes ORDER BY 1`, "1|1|team", "2|1|team", "3|1|team")
	wantRows(t, pool, `SELECT subscription_id, team_id FROM push_subscription_teams`, "1|1")
	wantRows(t, pool, `SELECT team_id, name, body, project_id, origin, legacy_snippet_id FROM team_snippets ORDER BY name`,
		"1|s1|b1|4|legacy|1", "1|s2|b2|NULL|legacy|2")
	wantRows(t, pool, `SELECT team_id, connection_id, origin FROM team_default_connections`, "1|5|legacy")
	wantRows(t, pool, `SELECT team_id, user_id, notify_events, origin FROM team_notification_preferences WHERE user_id = 1`, `1|1|["done"]|legacy`)
	wantRows(t, pool, `SELECT count(*) FROM staged_attachment_scopes`, "0")
	wantRows(t, pool, `SELECT count(*) FROM task_publications`, "0")
	wantRows(t, pool, `SELECT id, text, created_by_user_id FROM journal_entries WHERE id = 8`, "8|old evidence  ✓|7")
	wantRows(t, pool, `SELECT evidence, publication_id FROM task_acceptances`, `{"summary": "ok  ✓"}|NULL`)
	wantRows(t, pool, `SELECT mode FROM installation_access`, "personal")

	before := teamScopeSnapshot(t, pool)
	s := NewStore(pool)
	for range 2 {
		got, err := s.ReconcileTeamScopes(t.Context(), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if total(got.Changed) != 0 || got.QuarantinedTotal() != 1 || got.Quarantined[backfill.CheckStagedFiles] != 1 {
			t.Fatalf("rerun: %+v, want no change and one staged file quarantined", got)
		}
	}
	if after := teamScopeSnapshot(t, pool); !slices.Equal(before, after) {
		t.Fatalf("rerun changed scope rows:\n before %q\n after  %q", before, after)
	}
}

// total sums a report's counts.
func total[K comparable](m map[K]int64) int64 {
	var n int64
	for _, v := range m {
		n += v
	}
	return n
}

// seedV0086Attempt: the v0084 scenario plus a legacy prepared attempt of
// task 6.
func seedV0086Attempt(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	seedV0084Work(t, pool)
	mustExec(t, pool, `INSERT INTO execution_attempts(task_id, attempt, phase) VALUES (6, 1, 'prepared')`)
}

// checkV0086AttemptTeam: an existing attempt keeps no team (legacy
// unknown); a claim records an existing team with its initiator.
func checkV0086AttemptTeam(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT task_id, attempt, phase, team_id, initiator_user_id FROM execution_attempts`, "6|1|prepared|NULL|NULL")
	mustExec(t, pool, `UPDATE execution_attempts SET team_id = 2, initiator_user_id = 8, initiator_kind = 'user' WHERE task_id = 6`)
	wantRows(t, pool, `SELECT team_id, initiator_user_id, initiator_kind FROM execution_attempts`, "2|8|user")
	wantRefused(t, pool, "unknown attempt team", "FOREIGN KEY", `UPDATE execution_attempts SET team_id = 99 WHERE task_id = 6`)
}

// seedV0087Attempts: the v0086 scenario plus a run attempt of task 7 with
// a recorded stop choice, and an unattended attempt of task 8 authorized by
// user 7 (the automated-run row #899 writes).
func seedV0087Attempts(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	seedV0086Attempt(t, pool)
	mustExec(t, pool, `INSERT INTO execution_attempts(task_id, attempt, phase, team_id, initiator_user_id, initiator_kind, stop_disposition, stop_requested_by_user_id, stop_requested_at)
		VALUES (7, 1, 'confirmed', 1, 7, 'user', 'stop', 1, '`+scopeAt+`')`)
	mustExec(t, pool, `INSERT INTO execution_attempts(task_id, attempt, phase, team_id, initiator_kind, authorizer_user_id) VALUES (8, 1, 'prepared', 1, 'automation', 7)`)
}

// checkV0087RunStop: existing attempts keep no run handle and no stop
// state (an earlier stop choice included) and keep their attribution; a
// handle names one attempt; the stop state is a closed set.
func checkV0087RunStop(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT task_id, run_handle, stop_disposition, stop_state, stop_error_code, stop_updated_at FROM execution_attempts ORDER BY task_id`,
		"6|NULL|NULL|NULL|NULL|NULL", "7|NULL|stop|NULL|NULL|NULL", "8|NULL|NULL|NULL|NULL|NULL")
	wantRows(t, pool, `SELECT initiator_user_id, initiator_kind, authorizer_user_id FROM execution_attempts WHERE task_id = 8`, "NULL|automation|7")
	mustExec(t, pool, `UPDATE execution_attempts SET run_handle = 'run_a' WHERE task_id = 6`)
	wantRefused(t, pool, "shared run handle", "UNIQUE", `UPDATE execution_attempts SET run_handle = 'run_a' WHERE task_id = 7`)
	mustExec(t, pool, `UPDATE execution_attempts SET run_handle = 'run_b', stop_state = 'failed', stop_error_code = 'harness_error', stop_updated_at = '`+scopeAt+`' WHERE task_id = 7`)
	wantRows(t, pool, `SELECT task_id, run_handle, stop_state, stop_error_code, CASE WHEN stop_updated_at IS NULL THEN 'unset' ELSE 'set' END FROM execution_attempts WHERE run_handle IS NOT NULL ORDER BY task_id`,
		"6|run_a|NULL|NULL|unset", "7|run_b|failed|harness_error|set")
	wantRefused(t, pool, "unknown stop state", "CHECK", `UPDATE execution_attempts SET stop_state = 'lost' WHERE task_id = 7`)
}
