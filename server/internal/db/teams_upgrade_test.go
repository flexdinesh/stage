package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// teamsUpgradeDB is one engine's database at 0079, the last pre-Teams
// schema: raw SQL through pool, stepwise migrations through migrate, and
// the engine opened once the schema reaches head.
type teamsUpgradeDB struct {
	pool    *sql.DB
	migrate func(version int64) error
	head    int64
	engine  func() store.Engine
}

func TestTeamsUpgradeSQLite(t *testing.T) {
	checkTeamsUpgrade(t, func(t *testing.T) teamsUpgradeDB {
		pool := openUnmigrated(t)
		migrateTo(t, pool, 79)
		return teamsUpgradeDB{
			pool:    pool.DB,
			migrate: func(v int64) error { return sqlite.MigrateTo(context.Background(), pool, v) },
			head:    sqlite.MaxVersion(),
			engine:  func() store.Engine { return pool },
		}
	})
}

// checkTeamsUpgrade upgrades pre-Teams installations (personal, setup
// pending, claimed shared) from 0079 to head one migration at a time, with
// the writes a pre-Teams or intermediate binary issues between steps, the
// Teams cutover (0088) last: for the claimed installation an interrupted
// attempt first, then a restart and a restart after revocations. Shared by
// both engines.
func checkTeamsUpgrade(t *testing.T, open func(t *testing.T) teamsUpgradeDB) {
	t.Run("personal", func(t *testing.T) { checkTeamsUpgradePersonal(t, open(t)) })
	t.Run("setup pending", func(t *testing.T) { checkTeamsUpgradePending(t, open(t)) })
	t.Run("claimed shared", func(t *testing.T) { checkTeamsUpgradeClaimed(t, open(t)) })
}

// teamsUpgradeNow is the fire time; schedules seeded due fire at 11:55,
// within grace.
var teamsUpgradeNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

const (
	teamsUpgradeAt  = "2026-11-27T00:00:00.000000Z"
	teamsUpgradeDue = "2026-12-14T11:55:00.000000Z"
	teamsUpgradeEnd = "2099-01-01T00:00:00.000000Z"
	// teamsUpgradeEvidence is acceptance evidence as a pre-Teams binary
	// stored it: non-ASCII text, odd key order and spacing. It must keep its
	// exact bytes.
	teamsUpgradeEvidence = `{"summary":  "Läuft ✓ 完了 ünïcode",  "z": 1, "a" : [1.0, 2e0]}`
)

// teamsUpgradeDigest is a deterministic 32-byte token digest.
func teamsUpgradeDigest(n byte) store.TokenDigest {
	var d store.TokenDigest
	copy(d[:], bytes.Repeat([]byte{n}, len(d)))
	return d
}

// teamsUpgradeWorker is a paired worker as a pre-Teams binary stored it.
type teamsUpgradeWorker struct {
	machine, token, code int64
	secret               string
}

func (w teamsUpgradeWorker) bearer() string {
	return fmt.Sprintf("%s%d_%s", MachineTokenPrefix, w.token, w.secret)
}

// pair inserts the machine, its redeemed pairing code and its token, with
// only the 0079 columns.
func (w teamsUpgradeWorker) pair(t *testing.T, pool *sql.DB, label string) {
	t.Helper()
	sum := sha256.Sum256([]byte(w.secret))
	teamsExec(t, pool, `INSERT INTO machines(id, label, created_by_user_id, last_seen_at, version) VALUES ($1, $2, 1, $3, 'legacy')`, w.machine, label, teamsUpgradeAt)
	teamsExec(t, pool, `INSERT INTO pairing_codes(id, secret_hash, label, created_by_user_id, expires_at, redeemed_at, machine_id) VALUES ($1, $2, $3, 1, $4, $5, $6)`,
		w.code, sum[:], label, teamsUpgradeEnd, teamsUpgradeAt, w.machine)
	teamsExec(t, pool, `INSERT INTO machine_tokens(id, machine_id, secret_hash) VALUES ($1, $2, $3)`, w.token, w.machine, sum[:])
}

func teamsExec(t *testing.T, pool *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := pool.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// teamsRows renders each row of q as its columns joined by "|", NULL as
// "NULL". Queries must not select secrets or digests.
func teamsRows(t *testing.T, pool *sql.DB, q string, args ...any) []string {
	t.Helper()
	rows, err := pool.QueryContext(t.Context(), q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		parts := make([]string, len(cols))
		for i, v := range vals {
			parts[i] = "NULL"
			if v.Valid {
				parts[i] = v.String
			}
		}
		out = append(out, strings.Join(parts, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantTeamsRows(t *testing.T, pool *sql.DB, label, q string, want []string, args ...any) {
	t.Helper()
	if got := teamsRows(t, pool, q, args...); !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", label, got, want)
	}
}

// teamsUpgradeWork seeds pre-Teams work: project 100, tree 100 with tasks
// 100 (done, accepted with teamsUpgradeEvidence) and 101 (needs 100), task
// 102 by creator, schedule 100 run by Stage and schedule 101 run by agent
// (both due, schedule 100 by creator), notifications with receipts.
func teamsUpgradeWork(t *testing.T, pool *sql.DB, creator int64, readers ...int64) {
	t.Helper()
	teamsExec(t, pool, `INSERT INTO projects(id, title, created_by_user_id) VALUES (100, 'Alpha ✓', 1)`)
	teamsExec(t, pool, `INSERT INTO task_trees(id, title, created_by_user_id) VALUES (100, 'Tree', 1)`)
	teamsExec(t, pool, `INSERT INTO tasks(id, project_id, title, prompt, state, tree_id, created_by_user_id, finished_at) VALUES (100, 100, 'First', 'p', 'done', 100, 1, $1)`, teamsUpgradeAt)
	teamsExec(t, pool, `INSERT INTO tasks(id, project_id, title, prompt, tree_id, created_by_user_id) VALUES (101, 100, 'Second', 'p', 100, 1)`)
	teamsExec(t, pool, `INSERT INTO tasks(id, project_id, title, prompt, created_by_user_id) VALUES (102, 100, 'Third', 'p', $1)`, creator)
	teamsExec(t, pool, `INSERT INTO task_needs(task_id, need_id) VALUES (101, 100)`)
	teamsExec(t, pool, `INSERT INTO task_acceptances(id, task_id, provenance, evidence, note) VALUES (100, 100, 'user', $1, 'kept')`, teamsUpgradeEvidence)
	teamsExec(t, pool, `UPDATE tasks SET acceptance_id = 100, acceptance_revision = 1 WHERE id = 100`)
	teamsExec(t, pool, `INSERT INTO schedules(id, project_id, title, prompt, cron, tz, next_run_at, created_by_user_id, run_by) VALUES
		(100, 100, 'Stage run', 'p', '*/5 * * * *', 'UTC', $1, $2, 'stage'),
		(101, 100, 'Agent run', 'p', '*/5 * * * *', 'UTC', $1, 1, 'agent')`, teamsUpgradeDue, creator)
	teamsExec(t, pool, `INSERT INTO notifications(id, event, task_id, title, project_title, url) VALUES (100, 'done', 100, 'Done', 'Alpha ✓', '/tasks/100')`)
	teamsExec(t, pool, `INSERT INTO notifications(id, event, schedule_id, title, project_title, url) VALUES (101, 'schedule_started', 100, 'Started', 'Alpha ✓', '/schedules/100')`)
	teamsExec(t, pool, `INSERT INTO notification_recipients(notification_id, user_id, read_at) VALUES (100, 1, $1), (101, 1, NULL)`, teamsUpgradeAt)
	for _, r := range readers {
		teamsExec(t, pool, `INSERT INTO notification_recipients(notification_id, user_id, read_at) VALUES (100, $1, NULL)`, r)
	}
}

// teamsUpgradeDurable reads the pre-Teams durable rows that must come
// through the upgrade unchanged: IDs, links, creators, evidence and
// receipts.
func teamsUpgradeDurable(t *testing.T, pool *sql.DB) []string {
	t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT id, role, status, email_key FROM users ORDER BY id`,
		`SELECT id, title, created_by_user_id FROM projects ORDER BY id`,
		`SELECT id, title FROM task_trees ORDER BY id`,
		`SELECT id, project_id, tree_id, schedule_id, state, created_by_user_id, acceptance_id FROM tasks ORDER BY id`,
		`SELECT task_id, need_id FROM task_needs ORDER BY 1, 2`,
		`SELECT id, project_id, created_by_user_id, run_by, cron FROM schedules ORDER BY id`,
		`SELECT id, task_id, provenance, note FROM task_acceptances ORDER BY id`,
		`SELECT id, event, task_id, schedule_id FROM notifications ORDER BY id`,
		`SELECT notification_id, user_id, read_at FROM notification_recipients ORDER BY 1, 2`,
		`SELECT id, label, created_by_user_id, version FROM machines ORDER BY id`,
		`SELECT id, user_id, provider, subject FROM identities ORDER BY id`,
		`SELECT count(*) FROM access_audit`,
	} {
		out = append(out, q)
		out = append(out, teamsRows(t, pool, q)...)
	}
	return out
}

// teamsUpgradeState is every row the Teams cutover may write: the mapping
// and its marker, memberships, invitation scopes, every team scope table
// and the legacy snippets their mirrors follow.
func teamsUpgradeState(t *testing.T, pool *sql.DB) []string {
	t.Helper()
	out := teamsRows(t, pool, `SELECT id, default_team_id, reconciled_at FROM installation_teams`)
	out = append(out, teamsRows(t, pool, `SELECT id, name, body FROM snippets ORDER BY id`)...)
	out = append(out, teamsRows(t, pool, `SELECT team_id, user_id, role, status, generation, updated_at FROM team_memberships ORDER BY 1, 2`)...)
	out = append(out, teamsRows(t, pool, `SELECT id, purpose, team_id, team_role, invitee_user_id, consumed_at, revoked_at FROM auth_grants ORDER BY id`)...)
	for _, table := range teamScopeTables {
		out = append(out, table)
		out = append(out, teamsRows(t, pool, `SELECT * FROM `+table+` ORDER BY 1, 2`)...)
	}
	return out
}

// toHead runs the migrations after 0079 one at a time, calling between
// after each version that has one.
func toHead(t *testing.T, d teamsUpgradeDB, between map[int64]func()) {
	t.Helper()
	upgradeTo(t, d, d.head, between)
}

// upgradeTo runs the migrations after 0079 up to last one at a time,
// calling between after each version that has one.
func upgradeTo(t *testing.T, d teamsUpgradeDB, last int64, between map[int64]func()) {
	t.Helper()
	if d.head < backfill.TeamsCutover.Version {
		t.Fatalf("head %d is below the Teams migrations", d.head)
	}
	for v := int64(80); v <= last; v++ {
		if err := d.migrate(v); err != nil {
			t.Fatalf("migrate to %d: %v", v, err)
		}
		if fn := between[v]; fn != nil {
			fn()
		}
	}
}

func teamsDefaultTeam(t *testing.T, s *Store) int64 {
	t.Helper()
	var id int64
	if err := s.ReadAccess(t.Context(), func(r store.Access) error {
		team, err := r.DefaultTeam(t.Context())
		id = team.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// teamsEffectiveRole is the account's effective team role, "" without one.
func teamsEffectiveRole(t *testing.T, s *Store, team, user int64) store.TeamRole {
	t.Helper()
	var role store.TeamRole
	if err := s.ReadAccess(t.Context(), func(r store.Access) error {
		m, err := r.ActiveMembership(t.Context(), team, user)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		role = m.Role
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return role
}

// teamsSchemaVersion is the highest applied migration.
func teamsSchemaVersion(t *testing.T, pool *sql.DB) int64 {
	t.Helper()
	var v int64
	if err := pool.QueryRowContext(t.Context(), `SELECT MAX(version_id) FROM goose_db_version WHERE is_applied`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// checkTeamsRestart is a restart after the cutover: migrating again at
// head and opening the engine and a new Store change no reconciled row
// (nothing reconciles at startup; 0088 never reruns).
func checkTeamsRestart(t *testing.T, d teamsUpgradeDB) *Store {
	t.Helper()
	before := teamsUpgradeState(t, d.pool)
	if err := d.migrate(d.head); err != nil {
		t.Fatalf("restart migrate: %v", err)
	}
	s := NewStore(d.engine())
	if _, err := s.ConfigureAccess(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if v := teamsSchemaVersion(t, d.pool); v != d.head {
		t.Fatalf("schema after restart = %d, want %d", v, d.head)
	}
	if after := teamsUpgradeState(t, d.pool); !slices.Equal(before, after) {
		t.Fatalf("restart changed reconciled rows:\n before %q\n after  %q", before, after)
	}
	return s
}

// checkTeamsWork: every pre-Teams task, tree and schedule is Team work of
// the default team with automation unknown and no inferred authorizer;
// notifications are scoped to it.
func checkTeamsWork(t *testing.T, pool *sql.DB, team int64) {
	t.Helper()
	tm := fmt.Sprint(team)
	wantTeamsRows(t, pool, "project scopes", `SELECT project_id, team_id FROM project_scopes ORDER BY 1`, []string{"100|" + tm})
	wantTeamsRows(t, pool, "tree scopes", `SELECT tree_id, team_id, visibility, owner_user_id FROM tree_scopes ORDER BY 1`, []string{"100|" + tm + "|team|NULL"})
	wantTeamsRows(t, pool, "task scopes", `SELECT task_id, team_id, visibility, owner_user_id, tree_id, automation_state, authorizer_user_id FROM task_scopes WHERE task_id BETWEEN 100 AND 102 ORDER BY 1`, []string{
		"100|" + tm + "|team|NULL|100|unknown|NULL", "101|" + tm + "|team|NULL|100|unknown|NULL", "102|" + tm + "|team|NULL|NULL|unknown|NULL",
	})
	wantTeamsRows(t, pool, "need scopes", `SELECT task_id, need_id, team_id, visibility FROM task_need_scopes WHERE task_id = 101`, []string{"101|100|" + tm + "|team"})
	wantTeamsRows(t, pool, "notification scopes", `SELECT notification_id, team_id, visibility FROM notification_scopes WHERE notification_id BETWEEN 100 AND 101 ORDER BY 1`,
		[]string{"100|" + tm + "|team", "101|" + tm + "|team"})
}

// checkTeamsEvidence: acceptance evidence keeps its exact bytes and no
// publication is invented for it.
func checkTeamsEvidence(t *testing.T, pool *sql.DB) {
	t.Helper()
	var evidence []byte
	var publication sql.NullInt64
	if err := pool.QueryRowContext(t.Context(), `SELECT evidence, publication_id FROM task_acceptances WHERE id = 100`).Scan(&evidence, &publication); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(evidence, []byte(teamsUpgradeEvidence)) {
		t.Errorf("acceptance 100 evidence bytes changed (%d bytes, want %d)", len(evidence), len(teamsUpgradeEvidence))
	}
	if publication.Valid {
		t.Errorf("acceptance 100 gained publication %d", publication.Int64)
	}
}

// fireTwice fires schedule id twice at the same time and returns the first
// result; the second must be a no-op (one run per fire time).
func fireTwice(t *testing.T, s *Store, id int64) FireResult {
	t.Helper()
	deny := func(int64, int64, bool) ConnectionUse {
		return func(context.Context, ResourceTx) (Usable, error) { return Usable{}, nil }
	}
	first, err := s.FireScheduleAuthorized(t.Context(), id, teamsUpgradeNow, time.Hour, time.Time{}, deny)
	if err != nil {
		t.Fatalf("fire schedule %d: %v", id, err)
	}
	again, err := s.FireScheduleAuthorized(t.Context(), id, teamsUpgradeNow, time.Hour, time.Time{}, deny)
	if err != nil || again.Outcome != "" || again.TaskID != nil {
		t.Fatalf("second fire of schedule %d at the same time = %+v, %v; want nothing", id, again, err)
	}
	return first
}

// checkAgentScheduleFiresOnce: the pre-Teams agent-run schedule spawns one
// ready task in the default team, once.
func checkAgentScheduleFiresOnce(t *testing.T, d teamsUpgradeDB, s *Store, team int64) {
	t.Helper()
	res := fireTwice(t, s, 101)
	if res.Outcome != RunReady || res.TaskID == nil {
		t.Fatalf("pre-Teams agent schedule fire = %+v, want one ready task", res)
	}
	wantTeamsRows(t, d.pool, "agent schedule runs", `SELECT outcome, task_id FROM schedule_runs WHERE schedule_id = 101`, []string{fmt.Sprintf("ready|%d", *res.TaskID)})
	wantTeamsRows(t, d.pool, "agent schedule spawns", `SELECT count(*) FROM tasks WHERE schedule_id = 101`, []string{"1"})
	wantTeamsRows(t, d.pool, "agent spawn scope", `SELECT team_id, visibility, schedule_id FROM task_scopes WHERE task_id = $1`,
		[]string{fmt.Sprintf("%d|team|101", team)}, *res.TaskID)
}

// Personal: user 1 alone, with work. The upgrade keeps personal mode, makes
// user 1 the implicit team's admin, scopes the work to it and changes no
// ID, evidence byte or receipt; a pre-Teams schedule fires once.
func checkTeamsUpgradePersonal(t *testing.T, d teamsUpgradeDB) {
	ctx := t.Context()
	teamsUpgradeWork(t, d.pool, 1)
	before := teamsUpgradeDurable(t, d.pool)
	toHead(t, d, nil)
	s := NewStore(d.engine())
	a, err := s.ConfigureAccess(ctx, nil)
	if err != nil || a.Mode != store.AccessPersonal {
		t.Fatalf("upgraded personal installation = %+v, %v", a, err)
	}
	team := teamsDefaultTeam(t, s)
	if role := teamsEffectiveRole(t, s, team, DefaultUser); role != store.TeamAdmin {
		t.Fatalf("personal user 1 team role = %q, want admin", role)
	}
	wantTeamsRows(t, d.pool, "personal memberships", `SELECT team_id, user_id, role, status FROM team_memberships ORDER BY 2`, []string{fmt.Sprintf("%d|1|admin|active", team)})
	if after := teamsUpgradeDurable(t, d.pool); !slices.Equal(before, after) {
		t.Errorf("upgrade changed durable rows:\n before %q\n after  %q", before, after)
	}
	checkTeamsWork(t, d.pool, team)
	checkTeamsEvidence(t, d.pool)
	wantTeamsRows(t, d.pool, "personal marker", `SELECT CASE WHEN reconciled_at IS NULL THEN 'unset' ELSE 'set' END FROM installation_teams`, []string{"set"})
	s = checkTeamsRestart(t, d)
	checkAgentScheduleFiresOnce(t, d, s, team)
	// Personal mode authorizes nothing: the Stage schedule fires as before
	// and stops on its missing destination, recorded once.
	if res := fireTwice(t, s, 100); res.Outcome != RunSkipped || res.TaskID != nil {
		t.Fatalf("personal Stage schedule without destination = %+v, want skipped", res)
	}
}

// Setup pending: the upgrade keeps setup pending with its open, unscoped
// setup grant; user 1 holds no authority until the claim, and the claim
// makes user 1 instance admin and default team admin.
func checkTeamsUpgradePending(t *testing.T, d teamsUpgradeDB) {
	ctx := t.Context()
	setup := teamsUpgradeDigest(0x51)
	teamsExec(t, d.pool, `UPDATE installation_access SET installation_id = 'install-pending', mode = 'setup_pending'`)
	teamsExec(t, d.pool, `INSERT INTO auth_grants(id, token_digest, purpose, created_at, expires_at) VALUES (101, $1, 'setup', $2, $3)`, setup[:], teamsUpgradeAt, teamsUpgradeEnd)
	toHead(t, d, nil)
	s := NewStore(d.engine())
	a, err := s.ConfigureAccess(ctx, nil)
	if err != nil || a.Mode != store.AccessPending || a.ID != "install-pending" || a.ClaimedAt != nil {
		t.Fatalf("upgraded pending installation = %+v, %v", a, err)
	}
	team := teamsDefaultTeam(t, s)
	if role := teamsEffectiveRole(t, s, team, DefaultUser); role != "" {
		t.Fatalf("pending user 1 holds team role %q before the claim", role)
	}
	wantTeamsRows(t, d.pool, "pending memberships", `SELECT team_id, user_id, role, status FROM team_memberships`, []string{fmt.Sprintf("%d|1|admin|active", team)})
	wantTeamsRows(t, d.pool, "pending setup grant", `SELECT id, purpose, team_id, consumed_at, revoked_at FROM auth_grants`, []string{"101|setup|NULL|NULL|NULL"})
	wantTeamsRows(t, d.pool, "pending user 1", `SELECT id, email, role FROM users`, []string{"1|NULL|admin"})
	s = checkTeamsRestart(t, d)

	owner, err := s.ClaimInstallation(ctx, setup, store.AccountInput{DisplayName: "Owner", Email: "owner@example.test"}, "owner verifier", teamsUpgradeNow)
	if err != nil || owner.ID != DefaultUser || owner.Role != store.RoleAdmin {
		t.Fatalf("claim after the upgrade = %+v, %v", owner, err)
	}
	claimed, err := s.ConfigureAccess(ctx, nil)
	if err != nil || claimed.Mode != store.AccessClaimed || claimed.ID != "install-pending" {
		t.Fatalf("claimed installation = %+v, %v", claimed, err)
	}
	if role := teamsEffectiveRole(t, s, team, DefaultUser); role != store.TeamAdmin {
		t.Fatalf("claimed user 1 team role = %q, want admin", role)
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		n, err := r.CountActiveTeamAdmins(ctx, team)
		if err != nil || n != 1 {
			t.Fatalf("default team admins after the claim = %d, %v; want 1", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimInstallation(ctx, setup, store.AccountInput{DisplayName: "Again", Email: "again@example.test"}, "v", teamsUpgradeNow); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatalf("second claim = %v, want setup unavailable", err)
	}
}

// Claimed shared installation at 0079: user 1 and 7 admins with user 1's
// local credential, 8 a member, 9 a disabled member, 10 a disabled admin.
// Grants: consumed setup 101; invitations open 102, consumed 103, revoked
// 104, open but expired 105; open reset 106. Sessions: browser 101 and agent
// 102 of user 8. Worker 2 paired with a token. Work by user 7. Global
// snippets 201 alpha, 202 beta and 203 gamma.
func seedTeamsUpgradeClaimed(t *testing.T, pool *sql.DB) {
	t.Helper()
	teamsExec(t, pool, `UPDATE users SET display_name = 'Owner', email = 'Owner@example.test', email_key = 'owner@example.test' WHERE id = 1`)
	teamsExec(t, pool, `UPDATE installation_access SET installation_id = 'install-claimed', mode = 'claimed', claimed_at = $1`, teamsUpgradeAt)
	teamsExec(t, pool, `INSERT INTO identities(id, user_id, provider, subject) VALUES (30, 1, 'local', 'user:1')`)
	teamsExec(t, pool, `INSERT INTO local_credentials(identity_id, password_verifier) VALUES (30, 'owner verifier')`)
	teamsExec(t, pool, `INSERT INTO users(id, display_name, email, email_key, role, status) VALUES
		(7, 'Ada', 'ada@example.test', 'ada@example.test', 'admin', 'active'),
		(8, 'Bob', 'bob@example.test', 'bob@example.test', 'member', 'active'),
		(9, 'Dee', 'dee@example.test', 'dee@example.test', 'member', 'disabled'),
		(10, 'Eve', 'eve@example.test', 'eve@example.test', 'admin', 'disabled')`)
	grant := func(id int64, purpose string, issuer, target any, email, consumed, revoked any, created, expires string) {
		d := teamsUpgradeDigest(byte(id))
		var key any
		if e, ok := email.(string); ok {
			key = strings.ToLower(e)
		}
		teamsExec(t, pool, `INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, target_user_id, created_at, expires_at, consumed_at, revoked_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, d[:], purpose, issuer, email, key, target, created, expires, consumed, revoked)
	}
	grant(101, "setup", nil, nil, nil, "2026-11-26T12:00:00.000000Z", nil, "2026-11-26T00:00:00.000000Z", "2026-11-28T00:00:00.000000Z")
	grant(102, "invite", 1, nil, "New@example.test", nil, nil, teamsUpgradeAt, teamsUpgradeEnd)
	grant(103, "invite", 1, nil, "bob@example.test", "2026-11-28T00:00:00.000000Z", nil, teamsUpgradeAt, teamsUpgradeEnd)
	grant(104, "invite", 7, nil, "gone@example.test", nil, "2026-11-28T00:00:00.000000Z", teamsUpgradeAt, teamsUpgradeEnd)
	grant(105, "invite", 7, nil, "late@example.test", nil, nil, "2026-11-01T00:00:00.000000Z", "2026-11-02T00:00:00.000000Z")
	grant(106, "password_reset", 1, 8, nil, nil, nil, teamsUpgradeAt, teamsUpgradeEnd)
	for id, audience := range map[int64]string{101: "browser", 102: "agent"} {
		d := teamsUpgradeDigest(byte(0x80 + id))
		teamsExec(t, pool, `INSERT INTO auth_sessions(id, token_digest, user_id, audience, created_at, expires_at) VALUES ($1, $2, 8, $3, $4, $5)`,
			id, d[:], audience, teamsUpgradeAt, teamsUpgradeEnd)
	}
	teamsExec(t, pool, `INSERT INTO access_audit(action, actor_user_id, target_user_id, grant_id, created_at) VALUES ('invite_redeemed', 8, 8, 103, '2026-11-28T00:00:00.000000Z')`)
	teamsExec(t, pool, `INSERT INTO snippets(id, name, body) VALUES (201, 'alpha', 'a'), (202, 'beta', 'b'), (203, 'gamma', 'c')`)
	teamsUpgradeWork(t, pool, 7, 8)
}

func teamsInvite(t *testing.T, pool *sql.DB, id int64, email string) {
	t.Helper()
	d := teamsUpgradeDigest(byte(id))
	teamsExec(t, pool, `INSERT INTO auth_grants(id, token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at) VALUES ($1, $2, 'invite', 1, $3, $4, $5, $6)`,
		id, d[:], email, strings.ToLower(email), "2026-12-01T00:00:00.000000Z", teamsUpgradeEnd)
}

// Claimed shared: the stepwise upgrade with pre-Teams and intermediate
// writes between the migrations; a Teams cutover stopped by rows it cannot
// scope (rolled back: schema 0087, nothing changed), the fix and the
// cutover; a restart; revocations that survive another restart.
func checkTeamsUpgradeClaimed(t *testing.T, d teamsUpgradeDB) {
	ctx := t.Context()
	seedTeamsUpgradeClaimed(t, d.pool)
	paired := teamsUpgradeWorker{machine: 2, token: 101, code: 101, secret: "pretamsworkersecret"}
	paired.pair(t, d.pool, "Worker")
	beforeAt79 := teamsUpgradeDurable(t, d.pool)
	builder := teamsUpgradeWorker{machine: 3, token: 102, code: 102, secret: "builderworkersecret"}
	late := teamsUpgradeWorker{machine: 4, token: 103, code: 103, secret: "lateworkersecret"}
	between := map[int64]func(){
		// Expanded, not yet backfilled: a new member and a rotated
		// invitation (102 revoked, 107 replaces it).
		80: func() {
			teamsExec(t, d.pool, `INSERT INTO users(id, display_name, email, email_key) VALUES (11, 'Fay', 'fay@example.test', 'fay@example.test')`)
			teamsExec(t, d.pool, `UPDATE auth_grants SET revoked_at = '2026-12-01T00:00:00.000000Z' WHERE id = 102`)
			teamsInvite(t, d.pool, 107, "New@example.test")
		},
		// Backfilled: a new member, admin 7 demoted, the expired invitation
		// rotated (105 revoked, 109 unscoped), and an unscoped duplicate
		// (108) of open default team invitation 107.
		81: func() {
			teamsExec(t, d.pool, `INSERT INTO users(id, display_name, email, email_key) VALUES (12, 'Gus', 'gus@example.test', 'gus@example.test')`)
			teamsExec(t, d.pool, `UPDATE users SET role = 'member' WHERE id = 7`)
			teamsExec(t, d.pool, `UPDATE auth_grants SET revoked_at = '2026-12-02T00:00:00.000000Z' WHERE id = 105`)
			teamsInvite(t, d.pool, 108, "new@example.test")
			teamsInvite(t, d.pool, 109, "late@example.test")
		},
		// Scopes expanded, not yet mapped: worker 3 paired with a connection
		// that becomes the default.
		84: func() {
			builder.pair(t, d.pool, "Builder")
			teamsExec(t, d.pool, `INSERT INTO harness_connections(id, machine_id, harness) VALUES (101, 3, 't3')`)
			teamsExec(t, d.pool, `UPDATE preferences SET default_connection_id = 101 WHERE id = 1`)
		},
		// Scopes mapped: worker 4 paired, the default connection moved to
		// it, a schedule added and a member added.
		85: func() {
			late.pair(t, d.pool, "Late")
			teamsExec(t, d.pool, `INSERT INTO harness_connections(id, machine_id, harness) VALUES (102, 4, 't3')`)
			teamsExec(t, d.pool, `UPDATE preferences SET default_connection_id = 102 WHERE id = 1`)
			teamsExec(t, d.pool, `INSERT INTO schedules(id, project_id, title, prompt, cron, tz, next_run_at, created_by_user_id) VALUES (102, 100, 'Weekly', 'p', '0 0 * * 0', 'UTC', $1, 8)`, teamsUpgradeEnd)
			teamsExec(t, d.pool, `INSERT INTO users(id, display_name, email, email_key) VALUES (13, 'Hal', 'hal@example.test', 'hal@example.test')`)
		},
		// Attempts carry a team: a legacy launch of task 102 records none
		// (no initiator either), a notification for it reaches user 8 and
		// a device registers.
		86: func() {
			teamsExec(t, d.pool, `INSERT INTO execution_attempts(task_id, attempt, phase) VALUES (102, 1, 'prepared')`)
			teamsExec(t, d.pool, `INSERT INTO notifications(id, event, task_id, title, project_title, url) VALUES (102, 'failed', 102, 'Failed', 'Alpha ✓', '/tasks/102')`)
			teamsExec(t, d.pool, `INSERT INTO notification_recipients(notification_id, user_id, read_at) VALUES (102, 8, NULL)`)
			teamsExec(t, d.pool, `INSERT INTO push_subscriptions(id, endpoint, p256dh, auth) VALUES (100, 'https://push.example.test', 'k', 'a')`)
		},
		// Run stop: member 13 promoted, an unscoped invitation, task 103
		// created into tree 100 by a legacy creator (no link copy) with a
		// need on 101, and the global snippets renamed in a cycle through a
		// temporary name (201 beta, 202 gamma, 203 alpha): every mirror's
		// new name is held by another mirror, so the mapping cannot follow.
		87: func() {
			teamsExec(t, d.pool, `UPDATE users SET role = 'admin' WHERE id = 13`)
			teamsInvite(t, d.pool, 110, "Ivy@example.test")
			teamsExec(t, d.pool, `INSERT INTO tasks(id, project_id, title, prompt, tree_id, created_by_user_id) VALUES (103, 100, 'Fourth', 'p', 100, 7)`)
			teamsExec(t, d.pool, `INSERT INTO task_scopes(task_id, project_id, team_id, visibility) SELECT 103, 100, default_team_id, 'team' FROM installation_teams`)
			teamsExec(t, d.pool, `INSERT INTO task_needs(task_id, need_id) VALUES (103, 101)`)
			for _, q := range []string{
				`UPDATE snippets SET name = 'tmp' WHERE id = 201`,
				`UPDATE snippets SET name = 'alpha' WHERE id = 203`,
				`UPDATE snippets SET name = 'gamma' WHERE id = 202`,
				`UPDATE snippets SET name = 'beta' WHERE id = 201`,
			} {
				teamsExec(t, d.pool, q)
			}
		},
	}
	upgradeTo(t, d, backfill.TeamsCutover.Version-1, between)

	// The cutover stops on the unscopable mirrors and names them by
	// category and count: it rolls back whole, the schema stays at 0087.
	unreconciled := teamsUpgradeState(t, d.pool)
	err := d.migrate(backfill.TeamsCutover.Version)
	var cut *TeamsCutoverError
	if !errors.As(err, &cut) || !slices.Equal(cut.Unscoped, []backfill.Unscoped{{Check: backfill.CheckSnippets, Rows: 3}}) {
		t.Fatalf("cutover over unscopable rows = %v, want a TeamsCutoverError naming snippets 3", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "snippets 3") || !strings.Contains(msg, "docs/storage.md#teams-cutover") || strings.Contains(msg, "partial migration") {
		t.Errorf("cutover diagnostic = %q", msg)
	}
	if v := teamsSchemaVersion(t, d.pool); v != backfill.TeamsCutover.Version-1 {
		t.Fatalf("schema after the stopped cutover = %d, want %d", v, backfill.TeamsCutover.Version-1)
	}
	if after := teamsUpgradeState(t, d.pool); !slices.Equal(unreconciled, after) {
		t.Fatalf("the stopped cutover left rows behind:\n before %q\n after  %q", unreconciled, after)
	}

	// The operator renames one snippet; the cutover then succeeds.
	teamsExec(t, d.pool, `UPDATE snippets SET name = 'beta 2' WHERE id = 201`)
	toHead(t, d, nil)
	if after := teamsUpgradeState(t, d.pool); slices.Equal(unreconciled, after) {
		t.Fatal("the cutover changed nothing: the legacy writes between steps were not exercised")
	}
	s := NewStore(d.engine())
	a, err := s.ConfigureAccess(ctx, nil)
	if err != nil || a.Mode != store.AccessClaimed || a.ID != "install-claimed" {
		t.Fatalf("upgraded claimed installation = %+v, %v", a, err)
	}
	team := teamsDefaultTeam(t, s)
	tm := fmt.Sprint(team)

	// Memberships: instance admins are team admins, the admin demoted after
	// the backfill is a member, members added between steps are members
	// (13, promoted since, an admin), disabled accounts keep their row and
	// hold nothing.
	wantTeamsRows(t, d.pool, "default team memberships", `SELECT user_id, role, status, generation FROM team_memberships WHERE team_id = $1 ORDER BY user_id`, []string{
		"1|admin|active|1", "7|member|active|2", "8|member|active|1", "9|member|active|1",
		"10|admin|active|1", "11|member|active|1", "12|member|active|1", "13|admin|active|1",
	}, team)
	wantTeamsRows(t, d.pool, "other memberships", `SELECT count(*) FROM team_memberships WHERE team_id <> $1`, []string{"0"}, team)
	for user, want := range map[int64]store.TeamRole{1: store.TeamAdmin, 7: store.TeamMember, 8: store.TeamMember, 9: "", 10: "", 11: store.TeamMember, 12: store.TeamMember, 13: store.TeamAdmin} {
		if got := teamsEffectiveRole(t, s, team, user); got != want {
			t.Errorf("user %d effective team role = %q, want %q", user, got, want)
		}
	}
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		for user, want := range map[int64]store.AccountRole{1: store.RoleAdmin, 7: store.RoleMember, 10: store.RoleAdmin, 13: store.RoleAdmin} {
			acct, err := r.Account(ctx, user)
			if err != nil || acct.Role != want {
				t.Errorf("user %d instance role = %q, %v; want %q", user, acct.Role, err, want)
			}
		}
		for _, user := range []int64{9, 10} {
			if acct, err := r.Account(ctx, user); err != nil || acct.Status != store.AccountDisabled {
				t.Errorf("user %d status = %q, %v; want disabled", user, acct.Status, err)
			}
		}
		if n, err := r.CountActiveTeamAdmins(ctx, team); err != nil || n != 2 {
			t.Errorf("effective default team admins = %d, %v; want 2", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Invitations: all bound to the default team as members with their
	// lifecycle kept; the unscoped duplicate of an open team invitation is
	// revoked; setup and reset grants stay unscoped.
	wantTeamsRows(t, d.pool, "grants", `SELECT id, purpose, team_id, team_role,
		CASE WHEN consumed_at IS NULL THEN 'open' ELSE 'consumed' END, CASE WHEN revoked_at IS NULL THEN 'live' ELSE 'revoked' END
		FROM auth_grants ORDER BY id`, []string{
		"101|setup|NULL|NULL|consumed|live",
		"102|invite|" + tm + "|member|open|revoked",
		"103|invite|" + tm + "|member|consumed|live",
		"104|invite|" + tm + "|member|open|revoked",
		"105|invite|" + tm + "|member|open|revoked",
		"106|password_reset|NULL|NULL|open|live",
		"107|invite|" + tm + "|member|open|live",
		"108|invite|" + tm + "|member|open|revoked",
		"109|invite|" + tm + "|member|open|live",
		"110|invite|" + tm + "|member|open|live",
	})

	// Sessions keep working, unbound.
	if err := s.ReadAccess(ctx, func(r store.Access) error {
		for id, audience := range map[int64]store.SessionAudience{101: store.SessionBrowser, 102: store.SessionAgent} {
			got, err := r.ActiveSession(ctx, teamsUpgradeDigest(byte(0x80+id)), audience, teamsUpgradeNow)
			if err != nil || got.ID != id || got.UserID != 8 || got.TeamID != nil || got.MembershipGeneration != nil {
				t.Errorf("pre-Teams %s session %d = id %d user %d team %v, %v", audience, id, got.ID, got.UserID, got.TeamID, err)
			}
		}
		if _, err := r.ActiveTeamAgentSession(ctx, teamsUpgradeDigest(0x80+102), team, teamsUpgradeNow); !errors.Is(err, ErrNotFound) {
			t.Errorf("unbound pre-Teams agent credential matched a team: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Machines: each a legacy registration of user 1 with one legacy
	// team-wide grant; connections in its team; the default connection
	// mirror follows the last legacy preference; tokens authenticate.
	wantTeamsRows(t, d.pool, "registrations", `SELECT machine_id, team_id, owner_user_id, origin, CASE WHEN legacy_access_at IS NULL THEN 'none' ELSE 'issued' END
		FROM machine_registrations ORDER BY 1`, []string{
		"1|" + tm + "|1|legacy|issued", "2|" + tm + "|1|legacy|issued", "3|" + tm + "|1|legacy|issued", "4|" + tm + "|1|legacy|issued",
	})
	wantTeamsRows(t, d.pool, "machine grants", `SELECT machine_id, team_id, grantee_user_id, origin FROM machine_grants ORDER BY 1`, []string{
		"1|" + tm + "|NULL|legacy", "2|" + tm + "|NULL|legacy", "3|" + tm + "|NULL|legacy", "4|" + tm + "|NULL|legacy",
	})
	wantTeamsRows(t, d.pool, "connection scopes", `SELECT connection_id, machine_id, team_id FROM connection_scopes ORDER BY 1`, []string{"101|3|" + tm, "102|4|" + tm})
	wantTeamsRows(t, d.pool, "default connection mirror", `SELECT team_id, connection_id, origin FROM team_default_connections`, []string{tm + "|102|legacy"})
	for _, w := range []teamsUpgradeWorker{paired, builder, late} {
		if got, err := s.AuthenticateMachine(ctx, w.bearer()); err != nil || got != w.machine {
			t.Errorf("token %d of machine %d authenticates as %d, %v", w.token, w.machine, got, err)
		}
	}

	// Work and evidence: IDs, links, creators, receipts and evidence bytes
	// unchanged; everything Team work of the default team.
	// The one pre-Teams row a step changed on purpose: admin 7 demoted.
	demoted := slices.Index(beforeAt79, "7|admin|active|ada@example.test")
	if demoted < 0 {
		t.Fatal("seed lost admin 7")
	}
	beforeAt79[demoted] = "7|member|active|ada@example.test"
	if after := teamsUpgradeDurable(t, d.pool); !teamsDurableSuperset(beforeAt79, after) {
		t.Errorf("upgrade changed pre-Teams rows:\n before %q\n after  %q", beforeAt79, after)
	}
	checkTeamsWork(t, d.pool, team)
	wantTeamsRows(t, d.pool, "added schedule scope", `SELECT schedule_id, team_id, visibility, automation_state, authorizer_user_id FROM schedule_scopes ORDER BY 1`, []string{
		"100|" + tm + "|team|unknown|NULL", "101|" + tm + "|team|unknown|NULL", "102|" + tm + "|team|unknown|NULL",
	})
	checkTeamsEvidence(t, d.pool)

	// Intermediate writes: the joined task's link and its need are scoped;
	// the legacy attempt keeps no team and no initiator (never inferred);
	// the notification and the device reach the default team; mirrors
	// follow the renamed snippets.
	wantTeamsRows(t, d.pool, "joined task scope", `SELECT task_id, team_id, visibility, tree_id FROM task_scopes WHERE task_id = 103`, []string{"103|" + tm + "|team|100"})
	wantTeamsRows(t, d.pool, "joined need scope", `SELECT task_id, need_id, team_id FROM task_need_scopes WHERE task_id = 103`, []string{"103|101|" + tm})
	wantTeamsRows(t, d.pool, "legacy attempt", `SELECT task_id, team_id, initiator_user_id, initiator_kind FROM execution_attempts WHERE task_id = 102`, []string{"102|NULL|NULL|NULL"})
	wantTeamsRows(t, d.pool, "notification 102 scope", `SELECT notification_id, team_id, visibility FROM notification_scopes WHERE notification_id = 102`, []string{"102|" + tm + "|team"})
	wantTeamsRows(t, d.pool, "device", `SELECT subscription_id, team_id FROM push_subscription_teams`, []string{"100|" + tm})
	wantTeamsRows(t, d.pool, "snippet mirrors", `SELECT legacy_snippet_id, team_id, name, origin FROM team_snippets ORDER BY 1`, []string{
		"201|" + tm + "|beta 2|legacy", "202|" + tm + "|gamma|legacy", "203|" + tm + "|alpha|legacy",
	})
	wantTeamsRows(t, d.pool, "claimed marker", `SELECT CASE WHEN reconciled_at IS NULL THEN 'unset' ELSE 'set' END FROM installation_teams`, []string{"set"})

	// Receipts and read state come through, read under the team.
	for user, want := range map[int64]int{1: 1, 8: 2} {
		if n, err := s.UnreadNotificationCount(WithWorkViewer(ctx, WorkViewer{TeamID: team, AccountID: user})); err != nil || n != want {
			t.Errorf("user %d unread in the default team = %d, %v; want %d", user, n, err, want)
		}
	}
	s = checkTeamsRestart(t, d)

	// Schedules: the agent schedule fires once. The Stage schedule from
	// before Teams has no authorizer (never inferred from its creator): it
	// records one paused run, waits for resume and is no longer due.
	checkAgentScheduleFiresOnce(t, d, s, team)
	res := fireTwice(t, s, 100)
	if res.Outcome != RunSkipped || res.TaskID != nil {
		t.Fatalf("pre-Teams Stage schedule fire = %+v, want skipped", res)
	}
	wantTeamsRows(t, d.pool, "paused schedule", `SELECT s.next_run_at, r.outcome, r.task_id, r.detail FROM schedules s JOIN schedule_runs r ON r.schedule_id = s.id WHERE s.id = 100`,
		[]string{"NULL|skipped|NULL|" + pausedDetail(AutomationAuthorizationRequired)})
	wantTeamsRows(t, d.pool, "paused schedule spawns", `SELECT count(*) FROM tasks WHERE schedule_id = 100`, []string{"0"})
	if due, err := s.DueSchedules(ctx, teamsUpgradeNow.Add(24*time.Hour), 0, RunByStage); err != nil || slices.Contains(due, 100) {
		t.Fatalf("due Stage schedules = %v, %v; want the paused schedule absent", due, err)
	}

	// A legacy mirror writes through to its global snippet, and a deleted
	// mirror takes it along.
	ownerCtx := WithWorkViewer(ctx, WorkViewer{TeamID: team, AccountID: DefaultUser})
	var mirror int64
	wantTeamsRows(t, d.pool, "mirror of 201", `SELECT count(*) FROM team_snippets WHERE legacy_snippet_id = 201`, []string{"1"})
	if err := d.pool.QueryRowContext(ctx, `SELECT id FROM team_snippets WHERE legacy_snippet_id = 201`).Scan(&mirror); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSnippet(ownerCtx, mirror, SnippetPatch{Body: store.Optional[string]{Set: true, V: "b2"}}); err != nil {
		t.Fatal(err)
	}
	wantTeamsRows(t, d.pool, "written through", `SELECT name, body FROM snippets WHERE id = 201`, []string{"beta 2|b2"})
	if err := s.DeleteSnippet(ownerCtx, mirror); err != nil {
		t.Fatal(err)
	}
	wantTeamsRows(t, d.pool, "deleted through", `SELECT count(*) FROM snippets WHERE id = 201`, []string{"0"})

	// Revocations after the cutover survive a restart: member 8 removed,
	// worker 2's legacy grant revoked, the mirror gone.
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		_, err := r.PutMembership(ctx, store.TeamMembership{TeamID: team, UserID: 8, Role: store.TeamMember, Status: store.MembershipRemoved}, teamsUpgradeNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.engine().Write(ctx, func(tx store.Tx) error {
		grants, err := tx.Scopes().MachineGrants(ctx, paired.machine)
		if err != nil || len(grants) != 1 {
			t.Fatalf("worker 2 grants = %+v, %v", grants, err)
		}
		_, err = tx.Scopes().DeleteMachineGrant(ctx, paired.machine, grants[0].ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s = checkTeamsRestart(t, d)
	if role := teamsEffectiveRole(t, s, team, 8); role != "" {
		t.Errorf("removed member 8 after a restart holds %q", role)
	}
	wantTeamsRows(t, d.pool, "revoked legacy grant", `SELECT count(*) FROM machine_grants WHERE machine_id = 2`, []string{"0"})
	wantTeamsRows(t, d.pool, "removed membership", `SELECT status FROM team_memberships WHERE user_id = 8`, []string{"removed"})
	wantTeamsRows(t, d.pool, "deleted mirror", `SELECT count(*) FROM team_snippets WHERE legacy_snippet_id = 201 OR name = 'beta 2'`, []string{"0"})
}

// teamsDurableSuperset: every pre-upgrade durable row is still present in
// its section (sections may gain rows the steps added).
func teamsDurableSuperset(before, after []string) bool {
	for _, row := range before {
		if !slices.Contains(after, row) {
			return false
		}
	}
	return true
}
