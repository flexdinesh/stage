//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
)

// wantTeamRows runs q and compares each row, its columns as text joined by
// "|" with NULL as "NULL".
func wantTeamRows(t *testing.T, pool *sql.DB, q string, want ...string) {
	t.Helper()
	rows, err := pool.QueryContext(context.Background(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(cols))
		for i, v := range vals {
			parts[i] = "NULL"
			if v.Valid {
				parts[i] = v.String
			}
		}
		got = append(got, strings.Join(parts, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s:\n got  %q\n want %q", q, got, want)
	}
}

// digestSQL is a deterministic 32-byte digest for grant or session n.
func digestSQL(n string) string { return `convert_to(lpad('` + n + `', 32, '0'), 'UTF8')` }

// seedTeamsClaimed mirrors the SQLite scenario: a claimed shared
// installation before Teams with admins 1 and 7, member 8, disabled member
// 9 and disabled admin 10; a consumed setup grant (1), invitations open (2),
// consumed (3), revoked (4) and expired (5), an open reset (6); a browser
// (1) and an agent (2) credential.
func seedTeamsClaimed(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`UPDATE users SET display_name = 'Owner', email = 'Owner@example.test', email_key = 'owner@example.test' WHERE id = 1`,
		`UPDATE installation_access SET installation_id = 'existing', mode = 'claimed', claimed_at = '2026-11-27T00:00:00Z'`,
		`INSERT INTO identities(id, user_id, provider, subject) VALUES (30, 1, 'local', 'user:1')`,
		`INSERT INTO local_credentials(identity_id, password_verifier) VALUES (30, 'owner verifier')`,
		`INSERT INTO users(id, display_name, email, email_key, role, status) VALUES
		 (7, 'Ada', 'ada@example.test', 'ada@example.test', 'admin', 'active'),
		 (8, 'Bob', 'bob@example.test', 'bob@example.test', 'member', 'active'),
		 (9, 'Dee', 'dee@example.test', 'dee@example.test', 'member', 'disabled'),
		 (10, 'Eve', 'eve@example.test', 'eve@example.test', 'admin', 'disabled')`,
		`INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, target_user_id, created_at, expires_at, consumed_at, revoked_at) VALUES
		 (1, `+digestSQL("1")+`, 'setup', NULL, NULL, NULL, NULL, '2026-11-26T00:00:00Z', '2026-11-28T00:00:00Z', '2026-11-27T00:00:00Z', NULL),
		 (2, `+digestSQL("2")+`, 'invite', 1, 'New@example.test', 'new@example.test', NULL, '2026-11-27T00:00:00Z', '2099-01-01T00:00:00Z', NULL, NULL),
		 (3, `+digestSQL("3")+`, 'invite', 1, 'bob@example.test', 'bob@example.test', NULL, '2026-11-27T00:00:00Z', '2099-01-01T00:00:00Z', '2026-11-28T00:00:00Z', NULL),
		 (4, `+digestSQL("4")+`, 'invite', 7, 'gone@example.test', 'gone@example.test', NULL, '2026-11-27T00:00:00Z', '2099-01-01T00:00:00Z', NULL, '2026-11-28T00:00:00Z'),
		 (5, `+digestSQL("5")+`, 'invite', 7, 'late@example.test', 'late@example.test', NULL, '2026-11-01T00:00:00Z', '2026-11-02T00:00:00Z', NULL, NULL),
		 (6, `+digestSQL("6")+`, 'password_reset', 1, NULL, NULL, 8, '2026-11-27T00:00:00Z', '2099-01-01T00:00:00Z', NULL, NULL)`,
		`INSERT INTO auth_sessions(id, token_digest, user_id, audience, created_at, expires_at) VALUES
		 (1, `+digestSQL("101")+`, 8, 'browser', '2026-11-27T00:00:00Z', '2099-01-01T00:00:00Z'),
		 (2, `+digestSQL("102")+`, 8, 'agent', '2026-11-27T00:00:00Z', '2099-01-01T00:00:00Z')`,
		`INSERT INTO access_audit(action, actor_user_id, target_user_id, grant_id, created_at) VALUES ('invite_redeemed', 8, 8, 3, '2026-11-28T00:00:00Z')`,
	)(t, pool)
}

const teamsGrantRows = `SELECT id, purpose, token_digest = convert_to(lpad(id::text, 32, '0'), 'UTF8'), email_key, target_user_id,
	to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), to_char(expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'),
	to_char(consumed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), to_char(revoked_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')
	FROM auth_grants ORDER BY id`

var teamsGrantsBefore = []string{
	"1|setup|true|NULL|NULL|2026-11-26|2026-11-28|2026-11-27|NULL",
	"2|invite|true|new@example.test|NULL|2026-11-27|2099-01-01|NULL|NULL",
	"3|invite|true|bob@example.test|NULL|2026-11-27|2099-01-01|2026-11-28|NULL",
	"4|invite|true|gone@example.test|NULL|2026-11-27|2099-01-01|NULL|2026-11-28",
	"5|invite|true|late@example.test|NULL|2026-11-01|2026-11-02|NULL|NULL",
	"6|password_reset|true|NULL|8|2026-11-27|2099-01-01|NULL|NULL",
}

// checkV0080Teams: empty Teams tables, unscoped grants and sessions, scope
// checked.
func checkV0080Teams(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantTeamRows(t, pool, `SELECT (SELECT count(*) FROM teams), (SELECT count(*) FROM installation_teams), (SELECT count(*) FROM team_memberships)`, "0|0|0")
	wantTeamRows(t, pool, teamsGrantRows, teamsGrantsBefore...)
	wantTeamRows(t, pool, `SELECT count(*) FROM auth_grants WHERE team_id IS NOT NULL OR team_role IS NOT NULL OR invitee_user_id IS NOT NULL`, "0")
	wantTeamRows(t, pool, `SELECT id, team_id, membership_generation FROM auth_sessions ORDER BY id`, "1|NULL|NULL", "2|NULL|NULL")
	seedV0032(`INSERT INTO teams(id, name, created_at) VALUES (1, 'Red', now())`)(t, pool)
	refusals := map[string]string{
		"scoped setup":         `UPDATE auth_grants SET team_id = 1, team_role = 'member' WHERE id = 1`,
		"scoped reset":         `UPDATE auth_grants SET team_id = 1, team_role = 'member' WHERE id = 6`,
		"team without role":    `UPDATE auth_grants SET team_id = 1 WHERE id = 2`,
		"role without team":    `UPDATE auth_grants SET team_role = 'member' WHERE id = 2`,
		"unknown role":         `UPDATE auth_grants SET team_id = 1, team_role = 'owner' WHERE id = 2`,
		"invitee without team": `UPDATE auth_grants SET invitee_user_id = 8 WHERE id = 2`,
		"invite targets user":  `UPDATE auth_grants SET team_id = 1, team_role = 'member', target_user_id = 8 WHERE id = 2`,
		"unknown team":         `UPDATE auth_grants SET team_id = 99, team_role = 'member' WHERE id = 2`,
		"duplicate unscoped open invite": `INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at)
			VALUES (90, ` + digestSQL("90") + `, 'invite', 1, 'new@example.test', 'new@example.test', now(), '2099-01-01T00:00:00Z')`,
		"scoped browser session":    `UPDATE auth_sessions SET team_id = 1, membership_generation = 1 WHERE id = 1`,
		"team without generation":   `UPDATE auth_sessions SET team_id = 1 WHERE id = 2`,
		"generation without team":   `UPDATE auth_sessions SET membership_generation = 1 WHERE id = 2`,
		"zero generation":           `UPDATE auth_sessions SET team_id = 1, membership_generation = 0 WHERE id = 2`,
		"unknown membership role":   `INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES (1, 8, 'owner', 'active', now(), now())`,
		"unknown membership status": `INSERT INTO team_memberships(team_id, user_id, role, status, created_at, updated_at) VALUES (1, 8, 'member', 'disabled', now(), now())`,
		"second mapping":            `INSERT INTO installation_teams(id, default_team_id) VALUES (2, 1)`,
	}
	for label, q := range refusals {
		wantRefused(t, pool, label, teamsRefusalKinds[label], q)
	}
	seedV0032(
		`UPDATE auth_grants SET team_id = 1, team_role = 'admin', invitee_user_id = 8 WHERE id = 3`,
		`UPDATE auth_sessions SET team_id = 1, membership_generation = 1 WHERE id = 2`,
		`INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, team_id, team_role, created_at, expires_at)
		VALUES (91, `+digestSQL("91")+`, 'invite', 1, 'new@example.test', 'new@example.test', 1, 'member', now(), '2099-01-01T00:00:00Z')`,
	)(t, pool)
	if _, err := pool.Exec(`INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, team_id, team_role, created_at, expires_at)
		VALUES (92, ` + digestSQL("92") + `, 'invite', 1, 'NEW@example.test', 'new@example.test', 1, 'admin', now(), '2099-01-01T00:00:00Z')`); err == nil {
		t.Error("accepted a second open invitation of one team for one address")
	}
	seedV0032(`INSERT INTO installation_teams(id, default_team_id) VALUES (1, 1)`)(t, pool)
}

// seedV0081AfterExpansion: the claimed installation plus legacy account
// changes after the expansion: a new member, a demoted admin and an
// unscoped invitation.
func seedV0081AfterExpansion(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedTeamsClaimed(t, pool)
	seedV0032(
		`INSERT INTO users(id, display_name, email, email_key) VALUES (11, 'Fay', 'fay@example.test', 'fay@example.test')`,
		`UPDATE users SET role = 'member' WHERE id = 7`,
		`INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at)
		VALUES (7, `+digestSQL("7")+`, 'invite', 1, 'kai@example.test', 'kai@example.test', '2026-12-01T00:00:00Z', '2099-01-01T00:00:00Z')`,
	)(t, pool)
}

func checkV0081Populated(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantTeamRows(t, pool, `SELECT id, name FROM teams`, "1|Default")
	wantTeamRows(t, pool, `SELECT id, default_team_id, reconciled_at FROM installation_teams`, "1|1|NULL")
	wantTeamRows(t, pool, `SELECT team_id, user_id, role, status, generation, created_at = updated_at FROM team_memberships ORDER BY user_id`,
		"1|1|admin|active|1|true", "1|7|member|active|1|true", "1|8|member|active|1|true",
		"1|9|member|active|1|true", "1|10|admin|active|1|true", "1|11|member|active|1|true")
	wantTeamRows(t, pool, teamsGrantRows, append(teamsGrantsBefore, "7|invite|true|kai@example.test|NULL|2026-12-01|2099-01-01|NULL|NULL")...)
	wantTeamRows(t, pool, `SELECT id, team_id, team_role, invitee_user_id FROM auth_grants ORDER BY id`,
		"1|NULL|NULL|NULL", "2|1|member|NULL", "3|1|member|NULL", "4|1|member|NULL",
		"5|1|member|NULL", "6|NULL|NULL|NULL", "7|1|member|NULL")
	wantTeamRows(t, pool, `SELECT id, user_id, audience, revoked_at, team_id, membership_generation FROM auth_sessions ORDER BY id`,
		"1|8|browser|NULL|NULL|NULL", "2|8|agent|NULL|NULL|NULL")
	wantTeamRows(t, pool, `SELECT id, role, status, email_key FROM users ORDER BY id`,
		"1|admin|active|owner@example.test", "7|member|active|ada@example.test", "8|member|active|bob@example.test",
		"9|member|disabled|dee@example.test", "10|admin|disabled|eve@example.test", "11|member|active|fay@example.test")
	wantTeamRows(t, pool, `SELECT (SELECT count(*) FROM identities), (SELECT count(*) FROM local_credentials), (SELECT count(*) FROM access_audit)`, "1|1|1")
	wantTeamRows(t, pool, `SELECT mode, installation_id FROM installation_access`, "claimed|existing")
	// New teams take IDs past the seeded one.
	wantTeamRows(t, pool, `INSERT INTO teams(name, created_at) VALUES ('Blue', now()) RETURNING id`, "2")
}

func checkV0081Personal(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantTeamRows(t, pool, `SELECT id, name FROM teams`, "1|Default")
	wantTeamRows(t, pool, `SELECT id, default_team_id FROM installation_teams`, "1|1")
	wantTeamRows(t, pool, `SELECT team_id, user_id, role, status, generation FROM team_memberships`, "1|1|admin|active|1")
	wantTeamRows(t, pool, `SELECT id, email, role FROM users`, "1|NULL|admin")
	wantTeamRows(t, pool, `SELECT mode, installation_id FROM installation_access`, "personal|NULL")
}

func seedV0081Pending(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`UPDATE installation_access SET installation_id = 'pending', mode = 'setup_pending'`,
		`INSERT INTO auth_grants(id, token_digest, purpose, created_at, expires_at) VALUES (1, `+digestSQL("1")+`, 'setup', now(), '2099-01-01T00:00:00Z')`,
	)(t, pool)
}

func checkV0081Pending(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantTeamRows(t, pool, `SELECT team_id, user_id, role, status FROM team_memberships`, "1|1|admin|active")
	wantTeamRows(t, pool, `SELECT id, email FROM users`, "1|NULL")
	wantTeamRows(t, pool, `SELECT id, purpose, team_id, consumed_at, revoked_at FROM auth_grants`, "1|setup|NULL|NULL|NULL")
	wantTeamRows(t, pool, `SELECT mode FROM installation_access`, "setup_pending")
	wantTeamRows(t, pool, `SELECT count(*) FROM identities`, "0")
}

// teamsRefusalKinds names the constraint each 0080 refusal must hit, so a
// refusal never passes for an unrelated reason.
var teamsRefusalKinds = map[string]string{
	"scoped setup": "check", "scoped reset": "check", "team without role": "check", "role without team": "check",
	"unknown role": "check", "invitee without team": "check", "invite targets user": "check", "unknown team": "foreign key",
	"duplicate unscoped open invite": "unique", "scoped browser session": "check", "team without generation": "check",
	"generation without team": "check", "zero generation": "check", "unknown membership role": "check",
	"unknown membership status": "check", "second mapping": "check",
}

// wantRefused runs q and requires it to fail on a constraint of kind.
func wantRefused(t *testing.T, pool *sql.DB, label, kind, q string) {
	t.Helper()
	_, err := pool.Exec(q)
	if err == nil || !strings.Contains(err.Error(), "violates "+kind+" constraint") {
		t.Errorf("%s: err %v, want a %s constraint violation", label, err, kind)
	}
}

// checkV0083AuditTeam: existing audit rows stay unscoped; a team action
// references an existing team only.
func checkV0083AuditTeam(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantTeamRows(t, pool, `SELECT action, team_id FROM access_audit`, "invite_redeemed|NULL")
	seedV0032(`INSERT INTO access_audit(action, actor_user_id, team_id, created_at) VALUES ('team_created', 1, 1, now())`)(t, pool)
	wantTeamRows(t, pool, `SELECT action, team_id FROM access_audit WHERE team_id IS NOT NULL`, "team_created|1")
	wantRefused(t, pool, "unknown audit team", "foreign key", `INSERT INTO access_audit(action, team_id, created_at) VALUES ('team_created', 99, now())`)
}
