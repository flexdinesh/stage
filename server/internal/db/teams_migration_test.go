package db

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
)

// seedTeamsClaimed: a claimed shared installation before Teams. User 1 and
// user 7 are admins, 8 a member, 9 a disabled member, 10 a disabled admin.
// Grants: a consumed setup grant (1); invitations open (2), consumed (3),
// revoked (4) and open but expired (5); an open reset (6). Sessions: a
// browser (1) and an agent (2) credential.
func seedTeamsClaimed(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	for _, q := range []string{
		`UPDATE users SET display_name = 'Owner', email = 'Owner@example.test', email_key = 'owner@example.test' WHERE id = 1`,
		`UPDATE installation_access SET installation_id = 'existing', mode = 'claimed', claimed_at = '2026-11-27T00:00:00.000000Z'`,
		`INSERT INTO identities(id, user_id, provider, subject) VALUES (30, 1, 'local', 'user:1')`,
		`INSERT INTO local_credentials(identity_id, password_verifier) VALUES (30, 'owner verifier')`,
		`INSERT INTO users(id, display_name, email, email_key, role, status) VALUES
		 (7, 'Ada', 'ada@example.test', 'ada@example.test', 'admin', 'active'),
		 (8, 'Bob', 'bob@example.test', 'bob@example.test', 'member', 'active'),
		 (9, 'Dee', 'dee@example.test', 'dee@example.test', 'member', 'disabled'),
		 (10, 'Eve', 'eve@example.test', 'eve@example.test', 'admin', 'disabled')`,
		`INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, target_user_id, created_at, expires_at, consumed_at, revoked_at) VALUES
		 (1, CAST(printf('%032d', 1) AS BLOB), 'setup', NULL, NULL, NULL, NULL, '2026-11-26T00:00:00.000000Z', '2026-11-28T00:00:00.000000Z', '2026-11-27T00:00:00.000000Z', NULL),
		 (2, CAST(printf('%032d', 2) AS BLOB), 'invite', 1, 'New@example.test', 'new@example.test', NULL, '2026-11-27T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z', NULL, NULL),
		 (3, CAST(printf('%032d', 3) AS BLOB), 'invite', 1, 'bob@example.test', 'bob@example.test', NULL, '2026-11-27T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z', '2026-11-28T00:00:00.000000Z', NULL),
		 (4, CAST(printf('%032d', 4) AS BLOB), 'invite', 7, 'gone@example.test', 'gone@example.test', NULL, '2026-11-27T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z', NULL, '2026-11-28T00:00:00.000000Z'),
		 (5, CAST(printf('%032d', 5) AS BLOB), 'invite', 7, 'late@example.test', 'late@example.test', NULL, '2026-11-01T00:00:00.000000Z', '2026-11-02T00:00:00.000000Z', NULL, NULL),
		 (6, CAST(printf('%032d', 6) AS BLOB), 'password_reset', 1, NULL, NULL, 8, '2026-11-27T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z', NULL, NULL)`,
		`INSERT INTO auth_sessions(id, token_digest, user_id, audience, created_at, expires_at) VALUES
		 (1, randomblob(32), 8, 'browser', '2026-11-27T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z'),
		 (2, randomblob(32), 8, 'agent', '2026-11-27T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z')`,
		`INSERT INTO access_audit(action, actor_user_id, target_user_id, grant_id, created_at) VALUES ('invite_redeemed', 8, 8, 3, '2026-11-28T00:00:00.000000Z')`,
	} {
		mustExec(t, pool, q)
	}
}

const teamsGrantRows = `SELECT id, purpose, CAST(token_digest AS TEXT) = printf('%032d', id), email_key, target_user_id, created_at, expires_at, consumed_at, revoked_at
	FROM auth_grants ORDER BY id`

var teamsGrantsBefore = []string{
	"1|setup|1|NULL|NULL|2026-11-26T00:00:00.000000Z|2026-11-28T00:00:00.000000Z|2026-11-27T00:00:00.000000Z|NULL",
	"2|invite|1|new@example.test|NULL|2026-11-27T00:00:00.000000Z|2099-01-01T00:00:00.000000Z|NULL|NULL",
	"3|invite|1|bob@example.test|NULL|2026-11-27T00:00:00.000000Z|2099-01-01T00:00:00.000000Z|2026-11-28T00:00:00.000000Z|NULL",
	"4|invite|1|gone@example.test|NULL|2026-11-27T00:00:00.000000Z|2099-01-01T00:00:00.000000Z|NULL|2026-11-28T00:00:00.000000Z",
	"5|invite|1|late@example.test|NULL|2026-11-01T00:00:00.000000Z|2026-11-02T00:00:00.000000Z|NULL|NULL",
	"6|password_reset|1|NULL|8|2026-11-27T00:00:00.000000Z|2099-01-01T00:00:00.000000Z|NULL|NULL",
}

// checkV0080Teams: the expansion adds empty Teams tables and unscoped
// columns; existing grants and sessions are unchanged; scope is checked.
func checkV0080Teams(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT (SELECT count(*) FROM teams), (SELECT count(*) FROM installation_teams), (SELECT count(*) FROM team_memberships)`, "0|0|0")
	wantRows(t, pool, teamsGrantRows, teamsGrantsBefore...)
	wantRows(t, pool, `SELECT count(*) FROM auth_grants WHERE team_id IS NOT NULL OR team_role IS NOT NULL OR invitee_user_id IS NOT NULL`, "0")
	wantRows(t, pool, `SELECT id, team_id, membership_generation FROM auth_sessions ORDER BY id`, "1|NULL|NULL", "2|NULL|NULL")
	mustExec(t, pool, `INSERT INTO teams(id, name, created_at) VALUES (1, 'Red', '2026-12-01T00:00:00.000000Z')`)
	refusals := map[string]string{
		"scoped setup":         `UPDATE auth_grants SET team_id = 1, team_role = 'member' WHERE id = 1`,
		"scoped reset":         `UPDATE auth_grants SET team_id = 1, team_role = 'member' WHERE id = 6`,
		"team without role":    `UPDATE auth_grants SET team_id = 1 WHERE id = 2`,
		"role without team":    `UPDATE auth_grants SET team_role = 'member' WHERE id = 2`,
		"unknown role":         `UPDATE auth_grants SET team_id = 1, team_role = 'owner' WHERE id = 2`,
		"invitee without team": `UPDATE auth_grants SET invitee_user_id = 8 WHERE id = 2`,
		"invite targets user":  `UPDATE auth_grants SET team_id = 1, team_role = 'member', target_user_id = 8 WHERE id = 2`,
		"unknown team":         `UPDATE auth_grants SET team_id = 99, team_role = 'member' WHERE id = 2`,
		"duplicate unscoped open invite": `INSERT INTO auth_grants(token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at)
			VALUES (randomblob(32), 'invite', 1, 'new@example.test', 'new@example.test', '2026-12-01T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z')`,
		"scoped browser session":    `UPDATE auth_sessions SET team_id = 1, membership_generation = 1 WHERE id = 1`,
		"team without generation":   `UPDATE auth_sessions SET team_id = 1 WHERE id = 2`,
		"generation without team":   `UPDATE auth_sessions SET membership_generation = 1 WHERE id = 2`,
		"zero generation":           `UPDATE auth_sessions SET team_id = 1, membership_generation = 0 WHERE id = 2`,
		"unknown membership role":   `INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES (1, 8, 'owner', 'active', '2026-12-01T00:00:00.000000Z', '2026-12-01T00:00:00.000000Z')`,
		"unknown membership status": `INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES (1, 8, 'member', 'disabled', '2026-12-01T00:00:00.000000Z', '2026-12-01T00:00:00.000000Z')`,
		"second mapping":            `INSERT INTO installation_teams(id, default_team_id) VALUES (2, 1)`,
	}
	for label, q := range refusals {
		wantRefused(t, pool, label, teamsRefusalKinds[label], q)
	}
	// A scoped invitation, a bound agent credential and an open invitation of
	// the same address in a team are accepted beside the unscoped one.
	mustExec(t, pool, `UPDATE auth_grants SET team_id = 1, team_role = 'admin', invitee_user_id = 8 WHERE id = 3`)
	mustExec(t, pool, `UPDATE auth_sessions SET team_id = 1, membership_generation = 1 WHERE id = 2`)
	mustExec(t, pool, `INSERT INTO auth_grants(token_digest, purpose, issuer_user_id, email, email_key, team_id, team_role, created_at, expires_at)
		VALUES (randomblob(32), 'invite', 1, 'new@example.test', 'new@example.test', 1, 'member', '2026-12-01T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z')`)
	if _, err := pool.Exec(`INSERT INTO auth_grants(token_digest, purpose, issuer_user_id, email, email_key, team_id, team_role, created_at, expires_at)
		VALUES (randomblob(32), 'invite', 1, 'NEW@example.test', 'new@example.test', 1, 'admin', '2026-12-01T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z')`); err == nil {
		t.Error("accepted a second open invitation of one team for one address")
	}
	mustExec(t, pool, `INSERT INTO installation_teams(id, default_team_id) VALUES (1, 1)`)
}

// seedV0081AfterExpansion: the claimed installation, then legacy account
// changes after the expansion and before the backfill: a new member, a
// demoted admin and an unscoped invitation.
func seedV0081AfterExpansion(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	seedTeamsClaimed(t, pool)
	mustExec(t, pool, `INSERT INTO users(id, display_name, email, email_key) VALUES (11, 'Fay', 'fay@example.test', 'fay@example.test')`)
	mustExec(t, pool, `UPDATE users SET role = 'member' WHERE id = 7`)
	mustExec(t, pool, `INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at)
		VALUES (7, CAST(printf('%032d', 7) AS BLOB), 'invite', 1, 'kai@example.test', 'kai@example.test', '2026-12-01T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z')`)
}

// checkV0081Populated: one default team; every account a member at its
// instance role (disabled accounts keep a row); invitations bound to the
// default team as members, their lifecycle unchanged; setup and reset
// grants, sessions, users, credentials and audit untouched.
func checkV0081Populated(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT id, name FROM teams`, "1|Default")
	wantRows(t, pool, `SELECT id, default_team_id, reconciled_at FROM installation_teams`, "1|1|NULL")
	wantRows(t, pool, `SELECT team_id, user_id, role, status, generation, created_at = updated_at FROM team_memberships ORDER BY user_id`,
		"1|1|admin|active|1|1", "1|7|member|active|1|1", "1|8|member|active|1|1",
		"1|9|member|active|1|1", "1|10|admin|active|1|1", "1|11|member|active|1|1")
	wantRows(t, pool, teamsGrantRows, append(teamsGrantsBefore,
		"7|invite|1|kai@example.test|NULL|2026-12-01T00:00:00.000000Z|2099-01-01T00:00:00.000000Z|NULL|NULL")...)
	wantRows(t, pool, `SELECT id, team_id, team_role, invitee_user_id FROM auth_grants ORDER BY id`,
		"1|NULL|NULL|NULL", "2|1|member|NULL", "3|1|member|NULL", "4|1|member|NULL",
		"5|1|member|NULL", "6|NULL|NULL|NULL", "7|1|member|NULL")
	wantRows(t, pool, `SELECT id, user_id, audience, revoked_at, team_id, membership_generation FROM auth_sessions ORDER BY id`,
		"1|8|browser|NULL|NULL|NULL", "2|8|agent|NULL|NULL|NULL")
	wantRows(t, pool, `SELECT id, role, status, email_key FROM users ORDER BY id`,
		"1|admin|active|owner@example.test", "7|member|active|ada@example.test", "8|member|active|bob@example.test",
		"9|member|disabled|dee@example.test", "10|admin|disabled|eve@example.test", "11|member|active|fay@example.test")
	wantRows(t, pool, `SELECT (SELECT count(*) FROM identities), (SELECT count(*) FROM local_credentials), (SELECT count(*) FROM access_audit)`, "1|1|1")
	wantRows(t, pool, `SELECT mode, installation_id FROM installation_access`, "claimed|existing")
}

// checkV0081Personal: a personal installation gets the implicit team with
// user 1 as its admin and no login.
func checkV0081Personal(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT id, name FROM teams`, "1|Default")
	wantRows(t, pool, `SELECT id, default_team_id FROM installation_teams`, "1|1")
	wantRows(t, pool, `SELECT team_id, user_id, role, status, generation FROM team_memberships`, "1|1|admin|active|1")
	wantRows(t, pool, `SELECT id, email, role FROM users`, "1|NULL|admin")
	wantRows(t, pool, `SELECT mode, installation_id FROM installation_access`, "personal|NULL")
}

// seedV0081Pending: setup is pending with an open setup grant.
func seedV0081Pending(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	mustExec(t, pool, `UPDATE installation_access SET installation_id = 'pending', mode = 'setup_pending'`)
	mustExec(t, pool, `INSERT INTO auth_grants(id, token_digest, purpose, created_at, expires_at)
		VALUES (1, CAST(printf('%032d', 1) AS BLOB), 'setup', '2026-12-01T00:00:00.000000Z', '2099-01-01T00:00:00.000000Z')`)
}

// checkV0081Pending: user 1 holds the default team row but stays without a
// login, and the setup grant stays open and unscoped.
func checkV0081Pending(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT team_id, user_id, role, status FROM team_memberships`, "1|1|admin|active")
	wantRows(t, pool, `SELECT id, email FROM users`, "1|NULL")
	wantRows(t, pool, `SELECT id, purpose, team_id, consumed_at, revoked_at FROM auth_grants`, "1|setup|NULL|NULL|NULL")
	wantRows(t, pool, `SELECT mode FROM installation_access`, "setup_pending")
	wantRows(t, pool, `SELECT count(*) FROM identities`, "0")
}

// teamsRefusalKinds names the constraint each 0080 refusal must hit, so a
// refusal never passes for an unrelated reason.
var teamsRefusalKinds = map[string]string{
	"scoped setup": "CHECK", "scoped reset": "CHECK", "team without role": "CHECK", "role without team": "CHECK",
	"unknown role": "CHECK", "invitee without team": "CHECK", "invite targets user": "CHECK", "unknown team": "FOREIGN KEY",
	"duplicate unscoped open invite": "UNIQUE", "scoped browser session": "CHECK", "team without generation": "CHECK",
	"generation without team": "CHECK", "zero generation": "CHECK", "unknown membership role": "CHECK",
	"unknown membership status": "CHECK", "second mapping": "CHECK",
}

// wantRefused runs q and requires it to fail on a constraint of kind.
func wantRefused(t *testing.T, pool *sqlite.DB, label, kind, q string) {
	t.Helper()
	_, err := pool.Exec(q)
	if err == nil || !strings.Contains(err.Error(), kind+" constraint failed") {
		t.Errorf("%s: err %v, want a %s constraint failure", label, err, kind)
	}
}

// checkV0083AuditTeam: existing audit rows stay unscoped; a team action
// references an existing team only.
func checkV0083AuditTeam(t *testing.T, pool *sqlite.DB) {
	t.Helper()
	wantRows(t, pool, `SELECT action, team_id FROM access_audit`, "invite_redeemed|NULL")
	mustExec(t, pool, `INSERT INTO access_audit(action, actor_user_id, team_id, created_at) VALUES ('team_created', 1, 1, '2026-12-14T00:00:00.000000Z')`)
	wantRows(t, pool, `SELECT action, team_id FROM access_audit WHERE team_id IS NOT NULL`, "team_created|1")
	wantRefused(t, pool, "unknown audit team", "FOREIGN KEY",
		`INSERT INTO access_audit(action, team_id, created_at) VALUES ('team_created', 99, '2026-12-14T00:00:00.000000Z')`)
}
