//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/dbtest/migrationfixture"
)

// migrationStep is one upgrade scenario for a Postgres migration: seed runs
// on a database at the previous version (nil: nothing to seed; the baseline
// starts empty), check right after the migration.
type migrationStep struct {
	name        string
	seed, check func(t *testing.T, pool *sql.DB)
}

// stepwiseMigrations holds every Postgres migration's upgrade scenarios,
// from the baseline (0028) on. A new migration adds its entry next to the
// SQLite one (docs/storage.md "Adding a migration").
var stepwiseMigrations = map[int64][]migrationStep{
	28: {{name: "baseline", check: checkBaseline}},
	29: {{name: "search indexes", seed: seedV0029Search, check: checkV0029Search}},
	30: {{name: "claude settings table", seed: seedV0030ClaudeSettings, check: checkV0030ClaudeSettings}},
	31: {{name: "codex settings", seed: seedV0031CodexSettings, check: checkV0031CodexSettings}},
	32: {
		{name: "unused seeded connection removed", seed: seedV0032(`INSERT INTO threads (t3_thread_id, t3_project_id, status, created_at, updated_at) VALUES ('th', 'p', 'idle', now(), now())`), check: checkV0032Connection(false)},
		{name: "paired connection kept", seed: seedV0032(`UPDATE t3_connection SET token = 'tok' WHERE machine_id = 1`), check: checkV0032Connection(true)},
		{name: "stamped connection kept", seed: seedV0032(`UPDATE harness_connections SET identity = 'env-1' WHERE id = 1`), check: checkV0032Connection(true)},
		{name: "default connection kept", seed: seedV0032(`UPDATE preferences SET default_connection_id = 1`), check: checkV0032Connection(true)},
		{name: "referenced connection kept", seed: seedV0032(`INSERT INTO projects (id, title) VALUES (1, 'P')`, `INSERT INTO tasks (id, project_id, title, prompt, connection_id) VALUES (1, 1, 'T', 'p', 1)`), check: checkV0032Connection(true)},
		{name: "bound connection kept", seed: seedV0032(`INSERT INTO projects (id, title) VALUES (1, 'P')`, `INSERT INTO project_bindings (project_id, connection_id, external_project_id, workspace) VALUES (1, 1, 'x', '/w')`), check: checkV0032Connection(true)},
	},
	33: {{name: "workspaces become launch options", seed: seedV0032(launchOptionsSeed...), check: checkV0033LaunchOptions}},
	34: {{name: "workspace columns and launch bases dropped", seed: seedV0032(launchBasesSeed...), check: checkV0034DropWorkspaces}},
	35: {
		{name: "legacy states and preference entries removed", seed: seedV0035DropSettled, check: checkV0035DropSettled},
		{name: "empty preference filter retained", seed: seedV0032(`UPDATE preferences SET notify_events='["settled"]'`), check: checkV0035EmptyPreferences},
	},
	36: {
		{name: "settings, secrets and status copied", seed: seedV0036HarnessSetup, check: checkV0036HarnessSetup},
		{name: "unconfigured defaults retained", check: checkV0036HarnessSetupDefaults},
	},
	37: {{name: "existing connection and task evidence retained", seed: seedV0037ConnectionFacts, check: checkV0037ConnectionFacts}},
	39: {{name: "observation producer history", check: checkV0039ObservationProducers}},
	38: {{name: "identity history and workspace bindings", seed: seedV0038ProjectIdentity, check: checkV0038ProjectIdentity}},
	40: {{name: "legacy identity and evidence retained", seed: seedV0040SharedAccess, check: checkV0040SharedAccess}},
	41: {{name: "shared accounts kept and audit starts empty", seed: seedV0041AccessAudit, check: checkV0041AccessAudit}},
	43: {
		{name: "personal reads and devices retained", seed: seedV0043NotificationRecipients, check: checkV0043NotificationRecipients},
		{name: "shared legacy devices removed", seed: seedV0043SharedPush, check: checkV0043SharedPush},
	},
	44: {{name: "work attribution leaves old evidence untouched", seed: seedV0044Attribution, check: checkV0044Attribution}},
	45: {{name: "existing connection has unknown workspace freshness", seed: seedV0037ConnectionFacts, check: checkV0045WorkspaceRefresh}},
	46: {{name: "existing workspace has no historical project", seed: seedV0046HistoricalWorkspaceProject, check: checkV0046HistoricalWorkspaceProject}},
	47: {{name: "backfill proven workspace pins and preserve attempts", seed: seedV0047WorkspacePins, check: checkV0047WorkspacePins}},
	48: {{name: "proven group memberships and historical work retained", seed: seedProjectGroups, check: checkProjectGroups}},
	49: {{name: "project events keep history and accept workspace_added", seed: seedV0049ProjectEvents, check: checkV0049ProjectEvents}},
	50: {{name: "existing workspace is not blocked until refreshed", seed: seedV0046HistoricalWorkspaceProject, check: checkV0050BlockedReason}},
	51: {{name: "existing task starts at revision 0, unanswered", seed: seedV0040SharedAccess, check: checkV0051StateRevision}},
	52: {{name: "one active steerer per tree and per task", seed: seedV0040SharedAccess, check: checkV0052TreeSteering}},
	53: {{name: "one steering brief per task attempt", seed: seedV0040SharedAccess, check: checkV0053SteeringLaunchContext}},
	54: {{name: "one held notification per task; tree hold defaults to 300", seed: seedV0040SharedAccess, check: checkV0054NotificationHolds}},
	55: {{name: "existing binding has no finish or completion", seed: seedV0055Steerer, check: checkV0055SteeringFinish}},
	56: {{name: "notification subjects keep history and extend saved filters", seed: seedV0056NotificationSubjects, check: checkV0056NotificationSubjects}},
	57: {{name: "current task sessions backfilled", seed: seedV0057TaskSessions, check: checkV0057TaskSessions}},
	58: {{name: "existing machines notify; policy checked", seed: seedV0032(`INSERT INTO machines(id,label,version) VALUES(2,'worker','1.2.3')`), check: checkV0058UpdatePolicy}},
	59: {{name: "one open agent claim per task and per tree", seed: seedV0040SharedAccess, check: checkV0059AgentClaims}},
	60: {{name: "handoff column dropped; startable tasks that had it off journaled", seed: seedV0060Handoff, check: checkV0060HandoffAlwaysOn}},
	61: {{name: "steering tables, hold, note and playbook dropped; other snippets kept", seed: seedV0061Steering, check: checkV0061DropTreeSteering}},
	62: {{name: "task and schedule connection optional; rows kept", seed: seedV0062Connections, check: checkV0062OptionalConnection}},
	63: {{name: "one-shot starts noted and dropped; spawned launches kept", seed: seedV0032(v0063StartAtSeed...), check: checkV0063DropStartAt}},
	64: {{name: "adopted tasks become ordinary tasks with recorded work", seed: seedV0063Adopted, check: checkV0064DropAdopted}},
	65: {{name: "run by backfilled from start mode, tree claims and manual overrides", seed: seedV0065RunBy, check: checkV0065RunBy}},
	66: {{name: "start mode and tree agent claims dropped; run by kept", seed: seedV0066DropStartMode, check: checkV0066DropStartMode}},
	67: {{name: "existing claims are takeovers; self-reports recorded with their execution", seed: seedV0067Claims, check: checkV0067SelfReports}},
	68: {{name: "schedules run by stage; runs kept and accept ready", seed: seedV0068ScheduleRunBy, check: checkV0068ScheduleRunBy}},
	69: {{name: "one pending agent question per task; checks and cascade", seed: seedV0040SharedAccess, check: checkV0069AgentQuestions}},
	70: {{name: "existing claims stay shared; new claims default shared", seed: seedV0070ExclusiveClaims, check: checkV0070ExclusiveClaims}},
	71: {{name: "trees take optional review; tasks inherit; values checked", seed: seedV0071Review, check: checkV0071ReviewPolicy}},
	72: {{name: "claims keep no reporter; sessions attach once per session", seed: seedV0070ExclusiveClaims, check: checkV0072ClaimReporters}},
	73: {{name: "existing tasks are not held by a discarded run", seed: seedV0040SharedAccess, check: checkV0073RunDiscarded}},
	74: {{name: "accepted tasks in an active state end at done", seed: seedV0074CompletionTerminal, check: checkV0074CompletionTerminal}},
	75: {{name: "done and archived trees read closed; their unaccepted members close with them", seed: seedV0075TwoOutcomes, check: checkV0075TwoOutcomes}},
	76: {{name: "machines read no fingerprint and unknown OS; fingerprints unique; codes target removed machines", seed: seedV0032(`INSERT INTO machines(id,label,version) VALUES(2,'worker','1.2.3')`), check: checkV0076MachineIdentity}},
	77: {{name: "machines read no reported CLI; the rest of the row kept", seed: seedV0032(`INSERT INTO machines(id,label,version) VALUES(2,'worker','1.2.3')`), check: checkV0077MachineCLI}},
	78: {{name: "the installation keeps the stock app icon; styles checked", seed: seedV0032(`INSERT INTO machines(id,label,version) VALUES(2,'worker','1.2.3')`), check: checkV0078AppIcon}},
	79: {{name: "the installation reads no app name suffix; its icon kept", seed: seedV0032(`UPDATE preferences SET icon_style='badge',icon_color='lemon',icon_initials='CB' WHERE id=1`), check: checkV0079AppNameSuffix}},
	80: {{name: "teams tables empty; grants and sessions unscoped; scope checked", seed: seedTeamsClaimed, check: checkV0080Teams}},
	81: {
		{name: "claimed: accounts and invitations map to the default team, legacy changes after the expansion included", seed: seedV0081AfterExpansion, check: checkV0081Populated},
		{name: "personal: user 1 admin of the implicit team", check: checkV0081Personal},
		{name: "pending: user 1 keeps no login; setup stays open and unscoped", seed: seedV0081Pending, check: checkV0081Pending},
	},
	82: {{name: "no enrollment keys; machines kept; keys store hashes, limits and policies", seed: seedV0032(`INSERT INTO machines(id,label,version) VALUES(2,'worker','1.2.3')`), check: checkV0082EnrollmentKeys}},
	83: {{name: "audit rows keep no team; team audit references a team", seed: seedV0081AfterExpansion, check: checkV0083AuditTeam}},
	84: {{name: "scope tables empty; scopes stay in one team, private work owned, grants and identities unique per team", seed: seedV0084Work, check: checkV0084TeamScopes}},
	85: {{name: "legacy rows map to the default team as team work; legacy machines to user 1 with one legacy grant; rerun unchanged", seed: seedV0085Legacy, check: checkV0085Populated}},
	86: {{name: "existing attempts keep no team; a claim records an existing team", seed: seedV0086Attempt, check: checkV0086AttemptTeam}},
	87: {{name: "existing attempts keep no handle or stop state; handles unique, states checked", seed: seedV0087Attempts, check: checkV0087RunStop}},
	88: {
		{name: "legacy writes since 0081 map to the default team; nothing inferred, nothing revoked recreated; marker set", seed: seedV0088Legacy, check: checkV0088Cutover},
		{name: "an installation already reconciled is left unchanged", seed: seedV0088Reconciled, check: checkV0088AlreadyReconciled},
	},
	89: {{name: "machine colors default to violet and constrain both presets", seed: seedV0032(`INSERT INTO machines(id,label) VALUES(2,'worker')`), check: checkV0089MachineColors}},
	90: {{name: "connected machines get first choice per team in ID order", seed: seedV0032(migrationfixture.MachineColorSeed()...), check: checkV0090MachineColors}},
	91: {{name: "machines read an unknown form factor, and only known ones are stored", seed: seedV0032(`INSERT INTO machines(id,label) VALUES(2,'worker')`), check: checkV0091MachineFormFactor}},
	92: {{name: "twelve color presets; saved colors stay, unknown ones refused", seed: seedV0032(`INSERT INTO machines(id,label,auto_color,color_override) VALUES(2,'worker','copper','denim')`), check: checkV0092MachineColorPresets}},
	93: {{name: "a saved form factor choice becomes the icon; unknown icons refused", seed: seedV0032(`INSERT INTO machines(id,label,form_factor,form_factor_override) VALUES(2,'worker','laptop','server')`), check: checkV0093MachineIcon}},
	94: {{name: "goals start empty; owner, tick and project constraints; items go with their goal", seed: seedV0032(), check: checkV0094Goals}},
	95: {{name: "no task starts blocked; one checked block per task, gone with it", seed: seedV0032(
		`INSERT INTO projects(id,title) VALUES(4,'P')`,
		`INSERT INTO tasks(id,project_id,title,prompt) VALUES(6,4,'T','p')`,
	), check: checkV0095LaunchBlocks}},
	96: {{name: "work details start empty; lists and writer checked; gone with the task", seed: seedV0032(), check: checkV0096WorkDetails}},
	97: {{name: "the queue starts empty; states and live unique keys checked", seed: seedV0032(), check: checkV0097Jobs}},
	98: {{name: "tasks stay pinned; machines have no run limit and refuse one under 1", seed: seedV0032(), check: checkV0098AutoMachine}},
	99: {{name: "projects start on automatic with no discovered artwork", seed: seedV0032(), check: func(t *testing.T, pool *sql.DB) {
		for _, table := range []string{"projects", "external_projects"} {
			wantTeamRows(t, pool, `SELECT count(*) FROM `+table+` WHERE icon_key || icon_initials || icon_color || icon_image <> ''`, "0")
		}
	}}},
	100: {{name: "only the live run's waiting stop gets a job, on its machine", seed: seedV0032(
		`INSERT INTO machines(id,label) VALUES(2,'worker')`,
		`INSERT INTO projects(id,title) VALUES(4,'P')`,
		`INSERT INTO harness_connections(id,machine_id,harness) VALUES(4,2,'t3')`,
		`INSERT INTO tasks(id,project_id,title,prompt,state,launch_attempt,connection_id) VALUES
	 (6,4,'waits','p','running',2,4),(7,4,'replaced','p','running',2,4),(8,4,'ended','p','failed',1,4),(9,4,'answered','p','running',1,4)`,
		`INSERT INTO execution_attempts(task_id,attempt,phase,stop_requested_at,stop_disposition,stop_state) VALUES
	 (6,2,'confirmed','2026-12-01T00:00:00.000000Z','stop','pending'),(7,1,'confirmed','2026-12-01T00:00:00.000000Z','stop','pending'),(8,1,'confirmed','2026-12-01T00:00:00.000000Z','stop','pending'),(9,1,'confirmed','2026-12-01T00:00:00.000000Z','stop','acknowledged')`,
	), check: func(t *testing.T, pool *sql.DB) {
		wantPGRows(t, pool, `SELECT concat_ws('|', kind, unique_key, state, machine_id, args->>'task', args->>'attempt') FROM jobs`, "machine.stop|6/2|available|2|6|2")
	}}},
	101: {{name: "load starts empty", seed: seedV0032(), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT count(*) FROM machine_load`, "0")
	}}},
	102: {{name: "no task or tree is paused", seed: seedV0032(
		`INSERT INTO projects(id,title) VALUES(4,'P')`,
		`INSERT INTO task_trees(id,title) VALUES(5,'Tree')`,
		`INSERT INTO tasks(id,project_id,title,prompt) VALUES(6,4,'T','p')`,
	), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT count(*) FROM tasks WHERE pause_when IS NULL AND paused_at IS NULL AND NOT pause_with_tree`, "1")
		wantTeamRows(t, pool, `SELECT count(*) FROM task_trees WHERE paused_at IS NULL AND paused_by IS NULL`, "1")
	}}},
	103: {{name: "notes start empty; owner and project constraints; a note outlives its task", seed: seedV0032(`INSERT INTO projects(id,title) VALUES(4,'P')`, `INSERT INTO tasks(id,project_id,title,prompt) VALUES(6,4,'T','p')`), check: checkV0103Notes}},
	104: {{name: "goals become notes with their ids; done ones archived, items checklist lines", seed: seedV0032(v0104Goals...), check: checkV0104GoalNotes}},
	105: {{name: "goals are gone", seed: seedV0032(), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT count(*) FROM information_schema.tables WHERE table_name IN ('goals', 'goal_items')`, "0")
	}}},
	106: {{name: "entries and saved filters kept; existing machines and keys keep their policy", seed: seedV0032(
		`INSERT INTO machines(id,label) VALUES(2,'worker')`,
		`INSERT INTO notifications(event,title,url) VALUES('done','Old run','/tasks/5')`,
		`UPDATE notification_preferences SET notify_events='["failed"]' WHERE user_id=1`,
		`INSERT INTO enrollment_keys(secret_hash,created_by_user_id,update_policy) VALUES(decode(repeat('ab',32),'hex'),1,''),(decode(repeat('cd',32),'hex'),1,'off')`,
	), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT event, url FROM notifications`, "done|/tasks/5")
		wantPGRows(t, pool, `SELECT notify_events::text FROM notification_preferences WHERE user_id=1`, `["failed", "update_blocked"]`)
		wantTeamRows(t, pool, `SELECT update_policy, update_alert FROM machines WHERE id=2`, "notify|")
		wantTeamRows(t, pool, `SELECT update_policy FROM enrollment_keys ORDER BY id`, "notify", "off")
		if _, err := pool.Exec(`INSERT INTO notifications(event,title,url) VALUES('update_blocked','box','/machines/2/settings')`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(`INSERT INTO notifications(event,title,url) VALUES('settled','t','/')`); err == nil {
			t.Fatal("notification event check accepted settled")
		}
	}}},
	107: {{name: "no implicit receipts; one open per attempt, purged with it", seed: seedV0032(
		`INSERT INTO projects(id,title) VALUES(4,'P')`,
		`INSERT INTO tasks(id,project_id,title,prompt) VALUES(6,4,'T','p')`,
		`INSERT INTO execution_attempts(task_id,attempt,phase) VALUES(6,1,'confirmed')`,
	), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT count(*) FROM secret_uses`, "0")
		const insert = `INSERT INTO secret_uses(task_id,attempt,binding,request_id,ref,revision,decision,deferred,expires_at,state)
 VALUES(6,1,'binding',$1,$2,'revision','decision',false,'2026-01-01T00:00:00.000000Z','pending_input')`
		if _, err := pool.Exec(insert, "one", "first"); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(insert, "two", "second"); err == nil {
			t.Fatal("accepted overlapping requests")
		}
		if _, err := pool.Exec(`DELETE FROM execution_attempts WHERE task_id=6`); err != nil {
			t.Fatal(err)
		}
		wantTeamRows(t, pool, `SELECT count(*) FROM secret_uses`, "0")
	}}},
	108: {{name: "existing machines ask; one open command per attempt, purged with it", seed: seedV0032(
		`INSERT INTO projects(id,title) VALUES(4,'P')`,
		`INSERT INTO tasks(id,project_id,title,prompt) VALUES(6,4,'T','p')`,
		`INSERT INTO execution_attempts(task_id,attempt,phase) VALUES(6,1,'confirmed')`,
	), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT elevated FROM machines WHERE id=1`, "ask")
		const insert = `INSERT INTO elevated_commands(id,task_id,attempt,request_id,machine_id,argv,root,dir,reason,user_name,state,created_at,expires_at)
 VALUES($1,6,1,$1,1,'["id"]',true,'/','','user','pending','2026-01-01T00:00:00.000000Z','2026-01-02T00:00:00.000000Z')`
		if _, err := pool.Exec(insert, "one"); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(insert, "two"); err == nil {
			t.Fatal("accepted overlapping commands")
		}
		if _, err := pool.Exec(`DELETE FROM execution_attempts WHERE task_id=6`); err != nil {
			t.Fatal(err)
		}
		wantTeamRows(t, pool, `SELECT count(*) FROM elevated_commands`, "0")
	}}},
	109: {{name: "entries and saved filters kept; one entry per task and request", seed: seedV0032(
		`INSERT INTO projects(id,title) VALUES(4,'P')`,
		`INSERT INTO tasks(id,project_id,title,prompt) VALUES(6,4,'T','p')`,
		`INSERT INTO notifications(event,title,url) VALUES('done','Old run','/tasks/5')`,
		`UPDATE notification_preferences SET notify_events='["failed"]' WHERE user_id=1`,
		`UPDATE team_notification_preferences SET notify_events='["update_blocked"]' WHERE user_id=1`,
	), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT event, url FROM notifications WHERE text IS NULL AND request_id IS NULL`, "done|/tasks/5")
		wantPGRows(t, pool, `SELECT notify_events::text FROM notification_preferences WHERE user_id=1`, `["failed", "agent_message"]`)
		wantPGRows(t, pool, `SELECT notify_events::text FROM team_notification_preferences WHERE user_id=1`, `["update_blocked"]`)
		const insert = `INSERT INTO notifications(event,task_id,title,url,text,request_id) VALUES('agent_message',6,'T','/tasks/6','Hi','n-1')`
		if _, err := pool.Exec(insert); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(insert); err == nil {
			t.Fatal("accepted a repeated request")
		}
		if _, err := pool.Exec(`INSERT INTO notifications(event,title,url) VALUES('settled','t','/')`); err == nil {
			t.Fatal("notification event check accepted settled")
		}
	}}},
	110: {{name: "no machine uses shared instructions yet", seed: seedV0032(), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT (SELECT count(*) FROM instructions) + (SELECT count(*) FROM machine_instructions)`, "0")
	}}},
	111: {{name: "no machine uses shared skills yet", seed: seedV0032(), check: func(t *testing.T, pool *sql.DB) {
		wantTeamRows(t, pool, `SELECT (SELECT count(*) FROM skills) + (SELECT count(*) FROM machine_skills)`, "0")
	}}},
}

// v0104Goals has a done goal with items, a private one, and a deleted goal 7.
var v0104Goals = []string{
	`INSERT INTO projects(id,title) VALUES(4,'P')`,
	`INSERT INTO project_scopes(project_id,team_id) VALUES(4,1)`,
	`INSERT INTO goals(id,team_id,visibility,owner_user_id,project_id,title,note,done_at,done_by,created_at,updated_at) VALUES
	 (3,1,'team',NULL,4,'Ship','why','2026-12-02T00:00:00.000000Z','agent','2026-12-01T00:00:00.000000Z','2026-12-02T00:00:00.000000Z'),
	 (5,1,'private',1,NULL,'Mine','',NULL,NULL,'2026-12-01T00:00:00.000000Z','2026-12-01T00:00:00.000000Z')`,
	`INSERT INTO goal_items(goal_id,title,done_at,done_by) VALUES (3,'a','2026-12-02T00:00:00.000000Z','user'),(3,'b',NULL,NULL)`,
	`SELECT setval(pg_get_serial_sequence('goals','id'), 7)`,
}

// checkV0103Notes: the table starts empty; a note's owner matches its
// visibility, its project is in its team, and it outlives its task.
func checkV0103Notes(t *testing.T, pool *sql.DB) {
	must := func(q string) {
		t.Helper()
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	wantTeamRows(t, pool, `SELECT count(*) FROM notes`, "0")
	must(`INSERT INTO notes(id, team_id, visibility, task_id, title) VALUES (1, 1, 'team', 6, 'n')`)
	for name, q := range map[string]string{
		"private without an owner": `INSERT INTO notes(team_id, visibility, title) VALUES (1, 'private', 'n')`,
		"team with an owner":       `INSERT INTO notes(team_id, visibility, owner_user_id, title) VALUES (1, 'team', 1, 'n')`,
		"unscoped project":         `INSERT INTO notes(team_id, visibility, project_id, title) VALUES (1, 'team', 999, 'n')`,
		"empty title":              `INSERT INTO notes(team_id, visibility, title) VALUES (1, 'team', '')`,
		"unknown writer":           `UPDATE notes SET updated_by = 'nobody'`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	must(`DELETE FROM tasks WHERE id = 6`)
	wantTeamRows(t, pool, `SELECT count(*) FROM notes WHERE task_id IS NULL`, "1")
}

// checkV0104GoalNotes: a goal is the note with its id, its items checklist
// lines and a done one archived; new notes take ids after the last goal's.
func checkV0104GoalNotes(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT count(*) FROM notes`, "2")
	wantTeamRows(t, pool, `SELECT count(*) FROM notes WHERE id = 3 AND visibility = 'team' AND project_id = 4 AND title = 'Ship' AND revision = 1
	 AND body = 'why' || chr(10) || chr(10) || '- [x] a' || chr(10) || '- [ ] b' AND archived_at = '2026-12-02T00:00:00.000000Z' AND updated_by = 'agent' AND created_at = '2026-12-01T00:00:00.000000Z'`, "1")
	wantTeamRows(t, pool, `SELECT count(*) FROM notes WHERE id = 5 AND visibility = 'private' AND owner_user_id = 1 AND body = '' AND archived_at IS NULL AND updated_by = 'user'`, "1")
	if _, err := pool.Exec(`INSERT INTO notes(team_id, visibility, title) VALUES (1, 'team', 'next')`); err != nil {
		t.Fatal(err)
	}
	wantTeamRows(t, pool, `SELECT id FROM notes WHERE title = 'next'`, "8")
}

// checkV0098AutoMachine: work that exists stays where it was planned and
// machines take any number of runs until someone sets a limit.
func checkV0098AutoMachine(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT count(*) FROM tasks WHERE auto_machine`, "0")
	wantTeamRows(t, pool, `SELECT count(*) FROM machines WHERE run_limit IS NOT NULL`, "0")
	if _, err := pool.Exec(`UPDATE machines SET run_limit = 5 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(`UPDATE machines SET run_limit = 0`); err == nil {
		t.Error("a limit of 0 accepted")
	}
}

// checkV0097Jobs: the queue starts empty, so notifications already stored are
// not pushed again; states match their lease and end time, and one live job
// holds a unique key.
func checkV0097Jobs(t *testing.T, pool *sql.DB) {
	must := func(q string) {
		t.Helper()
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	wantTeamRows(t, pool, `SELECT count(*) FROM jobs`, "0")
	const at = `'2026-12-28T00:00:00.000000Z'`
	const insert = `INSERT INTO jobs(kind, args, unique_key, state, run_at, created_at, lease_until, finished_at) VALUES `
	must(insert + `('k', '{}', 'u', 'available', ` + at + `, ` + at + `, NULL, NULL)`)
	must(insert + `('k', '{}', 'u', 'done', ` + at + `, ` + at + `, NULL, ` + at + `)`)
	for name, row := range map[string]string{
		"second live key":   `('k', '{}', 'u', 'running', ` + at + `, ` + at + `, ` + at + `, NULL)`,
		"unknown state":     `('k', '{}', NULL, 'paused', ` + at + `, ` + at + `, NULL, NULL)`,
		"running, no lease": `('k', '{}', NULL, 'running', ` + at + `, ` + at + `, NULL, NULL)`,
		"done, no end":      `('k', '{}', NULL, 'done', ` + at + `, ` + at + `, NULL, NULL)`,
		"args are not JSON": `('k', 'x', NULL, 'available', ` + at + `, ` + at + `, NULL, NULL)`,
	} {
		if _, err := pool.Exec(insert + row); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// checkV0096WorkDetails: the table starts empty, lists are arrays, a writer is
// named, and a task's details go with it.
func checkV0096WorkDetails(t *testing.T, pool *sql.DB) {
	must := func(q string) {
		t.Helper()
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	wantTeamRows(t, pool, `SELECT count(*) FROM task_work_details`, "0")
	must(`INSERT INTO projects(id, title) VALUES (950, 'p')`)
	must(`INSERT INTO tasks(id, project_id, title, prompt) VALUES (950, 950, 't', 'p')`)
	must(`INSERT INTO task_work_details(task_id, branch, updated_at, updated_by) VALUES (950, 'b', '2026-12-28T00:00:00.000000Z', 'agent')`)
	for name, q := range map[string]string{
		"links not an array": `UPDATE task_work_details SET links = '{}'`,
		"unknown writer":     `UPDATE task_work_details SET updated_by = 'system'`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	must(`DELETE FROM tasks WHERE id = 950`)
	wantTeamRows(t, pool, `SELECT count(*) FROM task_work_details`, "0")
}

// checkV0095LaunchBlocks: nothing is blocked before a launch fails; one block
// per task, with a code and a failure count, that goes with its task.
func checkV0095LaunchBlocks(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantTeamRows(t, pool, `SELECT count(*) FROM task_launch_blocks`, "0")
	if _, err := pool.Exec(`INSERT INTO task_launch_blocks(task_id,code,reason,since,failures) VALUES(6,'internal','',CURRENT_TIMESTAMP,1)`); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]string{
		"second block":   `INSERT INTO task_launch_blocks(task_id,code,reason,since,failures) VALUES(6,'internal','',CURRENT_TIMESTAMP,1)`,
		"unknown task":   `INSERT INTO task_launch_blocks(task_id,code,reason,since,failures) VALUES(999,'internal','',CURRENT_TIMESTAMP,1)`,
		"empty code":     `UPDATE task_launch_blocks SET code=''`,
		"no failure yet": `UPDATE task_launch_blocks SET failures=0`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := pool.Exec(`DELETE FROM tasks WHERE id=6`); err != nil {
		t.Fatal(err)
	}
	wantTeamRows(t, pool, `SELECT count(*) FROM task_launch_blocks`, "0")
}

// checkV0094Goals: the tables start empty; a goal's owner matches its
// visibility, a tick names who ticked, and items go with their goal.
func checkV0094Goals(t *testing.T, pool *sql.DB) {
	mustGoals := func(q string) {
		t.Helper()
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	wantTeamRows(t, pool, `SELECT count(*) FROM goals`, "0")
	mustGoals(`INSERT INTO goals(id, team_id, visibility, title) VALUES (1, 1, 'team', 'g')`)
	mustGoals(`INSERT INTO goal_items(goal_id, title, done_at, done_by) VALUES (1, 'i', '2026-12-27T00:00:00.000000Z', 'agent')`)
	for name, q := range map[string]string{
		"private without an owner": `INSERT INTO goals(team_id, visibility, title) VALUES (1, 'private', 'g')`,
		"team with an owner":       `INSERT INTO goals(team_id, visibility, owner_user_id, title) VALUES (1, 'team', 1, 'g')`,
		"unscoped project":         `INSERT INTO goals(team_id, visibility, project_id, title) VALUES (1, 'team', 999, 'g')`,
		"tick by nobody":           `UPDATE goals SET done_at = '2026-12-27T00:00:00.000000Z'`,
		"item tick by nobody":      `UPDATE goal_items SET done_by = NULL`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	mustGoals(`DELETE FROM goals`)
	wantTeamRows(t, pool, `SELECT count(*) FROM goal_items`, "0")
}

// checkV0092MachineColorPresets: saved colors stay; both columns take the
// presets added since 0089 and still refuse others.
func checkV0092MachineColorPresets(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT id,auto_color,color_override FROM machines ORDER BY id`, "1|violet|", "2|copper|denim")
	for _, column := range []string{"auto_color", "color_override"} {
		for _, color := range []string{"coral", "amber", "lime", "fern", "mint", "lagoon", "sky", "orchid", "berry"} {
			if _, err := pool.Exec(`UPDATE machines SET ` + column + `='` + color + `'`); err != nil {
				t.Errorf("%s=%s: %v", column, color, err)
			}
		}
		if _, err := pool.Exec(`UPDATE machines SET ` + column + `='red'`); err == nil {
			t.Errorf("%s accepted an unknown preset", column)
		}
	}
}

// checkV0093MachineIcon: a form factor the owner chose stays as the icon, the
// distribution starts unknown, and only known icons are stored.
func checkV0093MachineIcon(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT id,distro,icon_override,form_factor FROM machines ORDER BY id`, "1|||", "2||server|laptop")
	for _, icon := range []string{"macos", "arch", "debian", "ubuntu", "windows", "laptop", "desktop", "server", ""} {
		if _, err := pool.Exec(`UPDATE machines SET icon_override='` + icon + `'`); err != nil {
			t.Errorf("icon_override=%s: %v", icon, err)
		}
	}
	if _, err := pool.Exec(`UPDATE machines SET icon_override='fedora'`); err == nil {
		t.Error("icon_override accepted an unknown icon")
	}
}

// checkV0091MachineFormFactor: existing machines read an unknown form factor
// and no override; both accept only known values.
func checkV0091MachineFormFactor(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT id,form_factor,form_factor_override FROM machines ORDER BY id`, "1||", "2||")
	for _, column := range []string{"form_factor", "form_factor_override"} {
		if _, err := pool.Exec(`UPDATE machines SET ` + column + `='tower'`); err == nil {
			t.Errorf("%s accepted an unknown form factor", column)
		}
		if _, err := pool.Exec(`UPDATE machines SET ` + column + `='laptop'`); err != nil {
			t.Errorf("%s: %v", column, err)
		}
	}
}

func checkV0089MachineColors(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT id,auto_color,color_override FROM machines ORDER BY id`, "1|violet|", "2|violet|")
	for _, column := range []string{"auto_color", "color_override"} {
		if _, err := pool.Exec(`UPDATE machines SET ` + column + `='auto'`); err == nil {
			t.Errorf("%s accepted auto as a preset", column)
		}
	}
}

func checkV0090MachineColors(t *testing.T, pool *sql.DB) {
	wantTeamRows(t, pool, `SELECT id,auto_color,color_override FROM machines ORDER BY id`,
		"1|berry|", "2|violet|", "3|denim|", "4|violet|", "6|violet|", "9|copper|")
}

// checkV0082EnrollmentKeys: no keys exist; machines are untouched; a key
// stores its hash and defaults; limits and policies are checked.
func checkV0082EnrollmentKeys(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT count(*)::text FROM enrollment_keys`, "0")
	wantPGRows(t, pool, `SELECT label || '|' || version FROM machines WHERE id=2`, "worker|1.2.3")
	hash := strings.Repeat("ab", 32)
	seedV0032(`INSERT INTO enrollment_keys(secret_hash,created_by_user_id) VALUES('\x`+hash+`'::bytea,1)`)(t, pool)
	wantPGRows(t, pool, `SELECT label || '|' || (expires_at IS NULL)::text || '|' || (max_uses IS NULL)::text || '|' || uses::text || '|' || update_policy || '|' || (last_used_at IS NULL)::text FROM enrollment_keys`, "|true|true|0||true")
	for name, q := range map[string]string{
		"short hash":  `INSERT INTO enrollment_keys(secret_hash,created_by_user_id) VALUES('\x00'::bytea,1)`,
		"zero uses":   `INSERT INTO enrollment_keys(secret_hash,created_by_user_id,max_uses) VALUES('\x` + hash + `'::bytea,1,0)`,
		"bad policy":  `INSERT INTO enrollment_keys(secret_hash,created_by_user_id,update_policy) VALUES('\x` + hash + `'::bytea,1,'weekly')`,
		"no creator":  `INSERT INTO enrollment_keys(secret_hash,created_by_user_id) VALUES('\x` + hash + `'::bytea,999)`,
		"minus usage": `UPDATE enrollment_keys SET uses=-1`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// checkV0079AppNameSuffix: no suffix (even with a customized icon); the
// icon kept; a suffix can be stored.
func checkV0079AppNameSuffix(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || icon_style || '|' || icon_color || '|' || icon_initials || '|' || app_name_suffix FROM preferences`, "1|badge|lemon|CB|")
	seedV0032(`UPDATE preferences SET app_name_suffix='work' WHERE id=1`)(t, pool)
	wantPGRows(t, pool, `SELECT app_name_suffix FROM preferences`, "work")
}

// checkV0078AppIcon: the installation reads the stock icon (Ink, derived
// initials); only known styles store.
func checkV0078AppIcon(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || icon_style || '|' || icon_color || '|' || icon_initials FROM preferences`, "1|default|ink|")
	if _, err := pool.Exec(`UPDATE preferences SET icon_style='round' WHERE id=1`); err == nil {
		t.Fatal("accepted an unknown icon style")
	}
	seedV0032(`UPDATE preferences SET icon_style='tile_badge',icon_color='teal',icon_initials='CB' WHERE id=1`)(t, pool)
	wantPGRows(t, pool, `SELECT icon_style || '|' || icon_color || '|' || icon_initials FROM preferences`, "tile_badge|teal|CB")
}

// checkV0077MachineCLI: existing machines read no reported CLI and keep
// their label and version; a CLI name can be stored.
func checkV0077MachineCLI(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || cli FROM machines ORDER BY id`, "1|", "2|")
	wantPGRows(t, pool, `SELECT label || '|' || version FROM machines WHERE id=2`, "worker|1.2.3")
	seedV0032(`UPDATE machines SET cli='stage-dev' WHERE id=2`)(t, pool)
	wantPGRows(t, pool, `SELECT cli FROM machines WHERE id=2`, "stage-dev")
}

// seedV0075TwoOutcomes: tree 10 marked done (member 20 accepted, 21 in
// backlog), tree 11 archived (member 22 failed), tree 12 open (member 23).
func seedV0075TwoOutcomes(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO task_trees(id, title, status, closed_at) VALUES (10, 'Marked', 'done', '2026-12-01T00:00:00Z'), (11, 'Archived', 'archived', '2026-12-02T00:00:00Z'), (12, 'Open', 'open', NULL)`,
		`INSERT INTO tasks(id, project_id, title, prompt, connection_id, state, tree_id) VALUES (20, 4, 'Accepted', 'p', 4, 'done', 10), (21, 4, 'Backlog', 'p', 4, 'backlog', 10), (22, 4, 'Failed', 'p', 4, 'failed', 11), (23, 4, 'Open', 'p', 4, 'backlog', 12)`,
		`INSERT INTO task_acceptances(id,task_id,provenance,evidence) VALUES(201,20,'user','{}')`,
		`UPDATE tasks SET acceptance_id=201, acceptance_revision=1 WHERE id=20`,
	)(t, pool)
}

// checkV0075TwoOutcomes: done and archived trees read closed by system
// (archived keeps a flag), their members not accepted are closed with the
// tree, and old statuses are refused.
func checkV0075TwoOutcomes(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id::text||'|'||status||'|'||COALESCE(to_char(finished_at AT TIME ZONE 'UTC','YYYY-MM-DD'),'NULL')||'|'||(archived_at IS NOT NULL)::text||'|'||COALESCE(finished_by,'NULL') FROM task_trees WHERE id >= 10 ORDER BY id`,
		"10|closed|2026-12-01|false|system", "11|closed|2026-12-02|true|system", "12|open|NULL|false|NULL")
	wantPGRows(t, pool, `SELECT id::text||'|'||COALESCE(to_char(closed_at AT TIME ZONE 'UTC','YYYY-MM-DD'),'NULL')||'|'||COALESCE(closed_by,'NULL')||'|'||closed_with_tree::text FROM tasks WHERE id >= 20 ORDER BY id`,
		"20|NULL|NULL|false", "21|2026-12-01|system|true", "22|2026-12-02|system|true", "23|NULL|NULL|false")
	if _, err := pool.Exec(`UPDATE task_trees SET status='done' WHERE id=12`); err == nil {
		t.Fatal("status done accepted")
	}
	if _, err := pool.Exec(`UPDATE tasks SET closed_by='robot' WHERE id=23`); err == nil {
		t.Fatal("unknown closed_by accepted")
	}
}

// checkV0073RunDiscarded: existing tasks read no discarded run; the column
// takes a time.
// seedV0074CompletionTerminal: task 6 accepted and running again (task
// #626), 7 accepted and needing input, 8 accepted and done, 9 running and
// not accepted.
func seedV0074CompletionTerminal(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO tasks(id, project_id, title, prompt, connection_id, state) VALUES (7, 4, 'Asked', 'p', 4, 'needs_input'), (8, 4, 'Done', 'p', 4, 'done'), (9, 4, 'Open', 'p', 4, 'running')`,
		`UPDATE tasks SET state='running', state_revision=3 WHERE id=6`,
		`INSERT INTO task_acceptances(id,task_id,provenance,evidence) VALUES(61,6,'user','{}'),(71,7,'user','{}'),(81,8,'user','{}')`,
		`UPDATE tasks SET acceptance_id=id*10+1, acceptance_revision=1 WHERE id IN (6,7,8)`,
	)(t, pool)
}

// checkV0074CompletionTerminal: accepted active tasks end at done with one
// system event each; the rest keep their state.
func checkV0074CompletionTerminal(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id::text||'|'||state||'|'||state_revision::text||'|'||(finished_at IS NOT NULL)::text||'|'||COALESCE(acceptance_id::text,'') FROM tasks ORDER BY id`,
		"6|done|4|true|61", "7|done|1|true|71", "8|done|0|false|81", "9|running|0|false|")
	wantPGRows(t, pool, `SELECT task_id::text||'|'||from_state||'|'||to_state||'|'||detail||'|'||(attribution::jsonb #>> '{actor,kind}') FROM task_events ORDER BY task_id`,
		"6|running|done|completed; follow-up execution no longer moves state|system",
		"7|needs_input|done|completed; follow-up execution no longer moves state|system")
}

func checkV0073RunDiscarded(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id::text||'|'||(run_discarded_at IS NULL)::text FROM tasks ORDER BY id`, "6|true")
	seedV0032(`UPDATE tasks SET run_discarded_at=now() WHERE id=6`)(t, pool)
	wantPGRows(t, pool, `SELECT (run_discarded_at IS NOT NULL)::text FROM tasks WHERE id=6`, "true")
}

// checkV0072ClaimReporters: existing claims read no reporter; a claim lists
// each attached session once, any number of session-less reporters, and its
// sessions go with it.
func checkV0072ClaimReporters(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT reporter_label||'|'||reporter_harness||'|'||reporter_url FROM agent_claims ORDER BY id`, "||", "||")
	seedV0032(
		`INSERT INTO session_identities(id,connection_id,external_id) VALUES(72,4,'sub-72')`,
		`INSERT INTO agent_claim_sessions(claim_id,session_id,actor) VALUES(2,72,'agent')`,
		`INSERT INTO agent_claim_sessions(claim_id,label,harness,url,actor) VALUES(2,'Desktop','Claude Desktop','https://claude.ai/chat/1','agent'),(2,'Other','','','user')`,
	)(t, pool)
	if _, err := pool.Exec(`INSERT INTO agent_claim_sessions(claim_id,session_id,actor) VALUES(2,72,'agent')`); err == nil {
		t.Fatal("a session attached twice to one claim")
	}
	if _, err := pool.Exec(`INSERT INTO agent_claim_sessions(claim_id,actor) VALUES(2,'robot')`); err == nil {
		t.Fatal("unknown actor accepted")
	}
	seedV0032(`DELETE FROM agent_claims WHERE id=2`)(t, pool)
	wantPGRows(t, pool, `SELECT count(*)::text FROM agent_claim_sessions`, "0")
}

// seedV0070ExclusiveClaims (0070): an open and a reported claim.
func seedV0070ExclusiveClaims(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO agent_claims(task_id,launch_attempt,actor,ended_at,end_reason) VALUES(6,0,'agent',now(),'reported')`,
		`INSERT INTO agent_claims(task_id,launch_attempt,actor) VALUES(6,0,'agent')`,
	)(t, pool)
}

// checkV0070ExclusiveClaims: claims opened before 0070 were shared.
func checkV0070ExclusiveClaims(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT exclusive::text FROM agent_claims ORDER BY id`, "false", "false")
	seedV0032(`UPDATE agent_claims SET exclusive=true WHERE end_reason IS NULL`)(t, pool)
	wantPGRows(t, pool, `SELECT exclusive::text FROM agent_claims WHERE end_reason IS NULL`, "true")
}

// seedV0068ScheduleRunBy (0068): a schedule with a started and a skipped
// run.
func seedV0068ScheduleRunBy(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO schedules(id,project_id,title,prompt,cron,tz,connection_id) VALUES(3,4,'Nightly','p','0 2 * * *','UTC',4)`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id,schedule_id) VALUES(31,4,'Spawned','p',4,3)`,
		`INSERT INTO schedule_runs(id,schedule_id,fire_at,outcome,task_id,detail) VALUES(7,3,'2026-11-01T02:00:00Z','started',31,''),(8,3,'2026-11-02T02:00:00Z','skipped',NULL,'#31 still running')`,
	)(t, pool)
}

// checkV0068ScheduleRunBy: existing schedules are run by Stage; runs are
// kept and accept ready (ADR 0024).
func checkV0068ScheduleRunBy(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || run_by FROM schedules`, "3|stage")
	wantPGRows(t, pool, `SELECT id || '|' || outcome FROM schedule_runs ORDER BY id`, "7|started", "8|skipped")
	seedV0032(`INSERT INTO schedule_runs(id,schedule_id,fire_at,outcome,task_id) VALUES(9,3,'2026-11-03T02:00:00Z','ready',31)`)(t, pool)
	if _, err := pool.Exec(`INSERT INTO schedule_runs(schedule_id,fire_at,outcome) VALUES(3,'2026-11-04T02:00:00Z','launched')`); err == nil {
		t.Fatal("accepted outcome launched")
	}
	if _, err := pool.Exec(`UPDATE schedules SET run_by='manual' WHERE id=3`); err == nil {
		t.Fatal("accepted run_by manual")
	}
}

// seedV0065RunBy (0065): trees in each start mode, with an open and an
// ended agent claim, and with members overridden to manual (unfinished,
// archived, in a closed tree); standalone tasks with and without an
// override.
func seedV0065RunBy(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO task_trees(id,title,start_mode,status) VALUES (11,'Auto','auto','open'),(12,'Manual','manual','open'),(13,'Claimed','auto','open'),(14,'Released claim','auto','open'),(15,'Override','auto','open'),(16,'Archived override','auto','open'),(17,'Closed override','auto','done')`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id,tree_id,start_mode,archived_at) VALUES (21,4,'Manual member','p',4,15,'manual',NULL),(22,4,'Archived manual member','p',4,16,'manual','2026-11-01T00:00:00Z'),(23,4,'Closed manual member','p',4,17,'manual',NULL),(24,4,'Manual standalone','p',4,NULL,'manual',NULL),(25,4,'Standalone','p',4,NULL,NULL,NULL),(26,4,'Auto member','p',4,11,'auto',NULL)`,
		`INSERT INTO tree_agent_claims(tree_id,actor) VALUES (13,'agent')`,
		`INSERT INTO tree_agent_claims(tree_id,actor,ended_at,end_reason) VALUES (14,'agent','2026-11-01T00:00:00Z','released')`,
	)(t, pool)
}

// checkV0065RunBy: nothing that would not have launched before launches
// now (ADR 0023).
func checkV0065RunBy(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || run_by FROM task_trees ORDER BY id`,
		"11|stage", "12|agent", "13|agent", "14|stage", "15|agent", "16|stage", "17|stage")
	wantPGRows(t, pool, `SELECT id || '|' || run_by FROM tasks ORDER BY id`,
		"6|stage", "21|agent", "22|agent", "23|agent", "24|agent", "25|stage", "26|stage")
	if _, err := pool.Exec(`UPDATE task_trees SET run_by='manual' WHERE id=11`); err == nil {
		t.Fatal("accepted run_by manual")
	}
}

func seedV0066DropStartMode(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0065RunBy(t, pool)
	seedV0032(`UPDATE task_trees SET run_by='agent' WHERE id=12`, `UPDATE tasks SET run_by='agent' WHERE id=24`)(t, pool)
}

func checkV0066DropStartMode(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema=current_schema() AND table_name IN ('tasks','task_trees') AND column_name='start_mode'`, "0")
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.tables WHERE table_schema=current_schema() AND table_name='tree_agent_claims'`, "0")
	wantPGRows(t, pool, `SELECT id || '|' || run_by FROM task_trees WHERE id IN (11,12) ORDER BY id`, "11|stage", "12|agent")
	wantPGRows(t, pool, `SELECT id || '|' || run_by FROM tasks WHERE id IN (24,25) ORDER BY id`, "24|agent", "25|stage")
	seedV0032(`INSERT INTO task_trees(id,title) VALUES(30,'New')`)(t, pool)
	wantPGRows(t, pool, `SELECT run_by FROM task_trees WHERE id=30`, "stage")
}

func seedV0067Claims(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(`INSERT INTO agent_claims(task_id,launch_attempt,actor,took_over,ended_at,end_reason) VALUES(6,1,'agent',true,now(),'reported')`)(t, pool)
}

func checkV0067SelfReports(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT took_over || '|' || self_report || '|' || COALESCE(execution_id,'null') FROM agent_claims`, "true|false|null")
	seedV0032(`INSERT INTO agent_claims(task_id,launch_attempt,actor,self_report,execution_id,ended_at,end_reason) VALUES(6,1,'agent',true,'turn-2',now(),'reported')`)(t, pool)
	wantPGRows(t, pool, `SELECT self_report || '|' || execution_id FROM agent_claims WHERE self_report`, "true|turn-2")
}

// seedV0060Handoff (0060): tasks with needs that had handoff off in each
// state, one archived, one without needs and one with handoff on.
func seedV0060Handoff(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO tasks(id, project_id, title, prompt, state, handoff, archived_at, connection_id) VALUES
 (1, 4, 'Off backlog', 'p', 'backlog', false, NULL, 4),
 (2, 4, 'Off failed', 'p', 'failed', false, NULL, 4),
 (3, 4, 'Off done', 'p', 'done', false, NULL, 4),
 (4, 4, 'Off archived', 'p', 'backlog', false, '2026-11-01T00:00:00.000000Z', 4),
 (5, 4, 'Off without needs', 'p', 'backlog', false, NULL, 4),
 (7, 4, 'On backlog', 'p', 'backlog', true, NULL, 4)`,
		`INSERT INTO task_needs(task_id, need_id) VALUES (1, 6), (2, 6), (3, 6), (4, 6), (7, 6)`,
	)(t, pool)
}

// checkV0060HandoffAlwaysOn: the column is gone and only the startable,
// unarchived tasks with needs that had handoff off got a journal event.
func checkV0060HandoffAlwaysOn(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'tasks' AND column_name = 'handoff'`, "0")
	const text = "Handoff is now always on: this task was saved with handoff off, and its next launch or claim brief carries each need's accepted result."
	wantPGRows(t, pool, `SELECT task_id || ' ' || kind || ' ' || event_type || ' ' || text FROM journal_entries WHERE event_type = 'task_event' ORDER BY task_id`,
		"1 event task_event "+text, "2 event task_event "+text)
	seedV0032(`INSERT INTO tasks (id, project_id, title, prompt, connection_id) VALUES (20, 4, 'New', 'p', 4)`)(t, pool)
}

func seedV0061Steering(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0055Steerer(t, pool)
	seedV0032(
		`UPDATE task_trees SET steering_hold_seconds=600 WHERE id=9`,
		`INSERT INTO steering_events(tree_id,steerer_id,kind,task_id) VALUES(9,1,'steering_started',6)`,
		`INSERT INTO steering_launch_context(task_id,attempt,brief) VALUES(6,1,'brief')`,
		`INSERT INTO notifications(id,event,task_id,title,url,note) VALUES(1,'needs_input',6,'T','/tasks/6','Steerer did not answer')`,
		`INSERT INTO notification_holds(task_id,state_revision,steerer_id,held_at,hold_until,state,notification_id) VALUES(6,1,1,now(),now(),'released',1)`,
		`INSERT INTO snippets(name,body) VALUES('steering-playbook','edited'),('keep-me','body')`,
	)(t, pool)
}

func checkV0061DropTreeSteering(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('tree_steerers','steering_events','steering_launch_context','notification_holds')`, "0")
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema=current_schema() AND ((table_name='task_trees' AND column_name='steering_hold_seconds') OR (table_name='notifications' AND column_name='note'))`, "0")
	wantPGRows(t, pool, `SELECT id || '|' || event || '|' || task_id || '|' || title FROM notifications`, "1|needs_input|6|T")
	wantPGRows(t, pool, `SELECT id || '|' || title FROM task_trees WHERE id=9`, "9|Steered")
	wantPGRows(t, pool, `SELECT name FROM snippets ORDER BY name`, "keep-me")
}

func seedV0062Connections(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`UPDATE tasks SET workspace_pin='{"externalId":"x","root":"/w"}', state_revision=2 WHERE id=6`,
		`INSERT INTO schedules(id,project_id,title,prompt,cron,tz,connection_id,workspace_pin) VALUES(3,4,'Nightly','p','0 2 * * *','UTC',4,'{"externalId":"x","root":"/w"}')`,
	)(t, pool)
}

func seedV0071Review(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(`INSERT INTO task_trees(id,title) VALUES(9,'Tree')`, `UPDATE tasks SET tree_id=9 WHERE id=6`)(t, pool)
}

func checkV0071ReviewPolicy(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || review FROM task_trees`, "9|optional")
	wantPGRows(t, pool, `SELECT id || '|' || COALESCE(review,'null') || '|' || tree_id FROM tasks`, "6|null|9")
	for _, q := range []string{`UPDATE task_trees SET review='sometimes' WHERE id=9`, `UPDATE tasks SET review='sometimes' WHERE id=6`} {
		if _, err := pool.Exec(q); err == nil {
			t.Fatalf("accepted an unknown review: %s", q)
		}
	}
	seedV0032(`UPDATE task_trees SET review='required' WHERE id=9`, `UPDATE tasks SET review='optional' WHERE id=6`)(t, pool)
	wantPGRows(t, pool, `SELECT t.review || '|' || tr.review FROM tasks t JOIN task_trees tr ON tr.id=t.tree_id`, "optional|required")
}

func checkV0062OptionalConnection(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT table_name || '|' || is_nullable || '|' || COALESCE(column_default,'none') FROM information_schema.columns
WHERE table_name IN ('tasks','schedules') AND column_name='connection_id' ORDER BY table_name`, "schedules|YES|none", "tasks|YES|none")
	wantPGRows(t, pool, `SELECT id || '|' || connection_id || '|' || (workspace_pin->>'root') || '|' || state_revision FROM tasks`, "6|4|/w|2")
	wantPGRows(t, pool, `SELECT id || '|' || connection_id FROM schedules`, "3|4")
	seedV0032(
		`INSERT INTO tasks(id,project_id,title,prompt) VALUES(7,4,'Backlog for any agent','')`,
		`INSERT INTO schedules(id,project_id,title,prompt,cron,tz,paused) VALUES(4,4,'Draft','','0 2 * * *','UTC',true)`,
	)(t, pool)
	wantPGRows(t, pool, `SELECT id || '|' || COALESCE(connection_id::text,'null') FROM tasks ORDER BY id`, "6|4", "7|null")
	wantPGRows(t, pool, `SELECT id || '|' || COALESCE(connection_id::text,'null') FROM schedules ORDER BY id`, "3|4", "4|null")
	if _, err := pool.Exec(`INSERT INTO tasks(id,project_id,title,prompt,connection_id) VALUES(8,4,'x','',999)`); err == nil {
		t.Fatal("accepted an unknown connection")
	}
}

func seedV0063Adopted(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	seedV0032(
		`INSERT INTO task_trees(id,title) VALUES(9,'Tree')`,
		`INSERT INTO session_identities(id,connection_id,external_id) VALUES(31,4,'adopted-done'),(32,4,'adopted-waiting')`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id,state,adopted,session_id,launch_attempt,tree_id)
		 VALUES(11,4,'Adopted done','',4,'done',true,31,1,9),(12,4,'Adopted waiting','',4,'backlog',true,32,0,NULL)`,
	)(t, pool)
}

func checkV0064DropAdopted(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || title || '|' || prompt || '|' || state || '|' || COALESCE(session_id::text,'NULL') || '|' || launch_attempt || '|' || COALESCE(tree_id,0) || '|' || recorded_work FROM tasks ORDER BY id`,
		"6|Existing task|prompt|backlog|NULL|0|0|false", "11|Adopted done||done|31|1|9|true", "12|Adopted waiting||backlog|32|0|0|true")
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.columns WHERE table_name='tasks' AND column_name='adopted'`, "0")
}

func checkV0059AgentClaims(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`INSERT INTO task_trees(id,title) VALUES(9,'Driven')`,
		`INSERT INTO agent_claims(task_id,launch_attempt,actor) VALUES(6,0,'agent')`,
		`INSERT INTO tree_agent_claims(tree_id,actor) VALUES(9,'agent')`,
	)(t, pool)
	for _, q := range []string{
		`INSERT INTO agent_claims(task_id,launch_attempt,actor) VALUES(6,0,'user')`,
		`INSERT INTO agent_claims(task_id,launch_attempt,actor) VALUES(6,0,'robot')`,
		`INSERT INTO tree_agent_claims(tree_id,actor) VALUES(9,'agent')`,
		`UPDATE agent_claims SET ended_at=now(), end_reason='expired'`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Fatalf("accepted %s", q)
		}
	}
	seedV0032(
		`UPDATE agent_claims SET ended_at=now(), end_reason='reported'`,
		`INSERT INTO agent_claims(task_id,launch_attempt,actor,took_over) VALUES(6,1,'user',true)`,
	)(t, pool)
	wantPGRows(t, pool, `SELECT launch_attempt || '|' || actor || '|' || took_over || '|' || COALESCE(end_reason,'NULL') FROM agent_claims ORDER BY id`, "0|agent|false|reported", "1|user|true|NULL")
	seedV0032(`DELETE FROM tasks WHERE id=6`)(t, pool)
	wantPGRows(t, pool, `SELECT count(*)::text FROM agent_claims`, "0")
}

// checkV0076MachineIdentity: existing machines have no fingerprint and an
// unknown OS; OS values are checked; a non-empty fingerprint is unique; a
// pairing code may name a target machine.
func checkV0076MachineIdentity(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || fingerprint || '|' || os FROM machines ORDER BY id`, "1||", "2||")
	if _, err := pool.Exec(`UPDATE machines SET os='windows' WHERE id=2`); err == nil {
		t.Fatal("accepted an unknown os")
	}
	seedV0032(
		`UPDATE machines SET os='macos', fingerprint='fp' WHERE id=2`,
		`INSERT INTO machines(id,label) VALUES(3,'other')`,
	)(t, pool)
	if _, err := pool.Exec(`UPDATE machines SET fingerprint='fp' WHERE id=3`); err == nil {
		t.Fatal("accepted a duplicate fingerprint")
	}
	seedV0032(`INSERT INTO pairing_codes(secret_hash,created_by_user_id,expires_at,target_machine_id) VALUES(decode(repeat('00',32),'hex'),1,now(),2)`)(t, pool)
	wantPGRows(t, pool, `SELECT target_machine_id::text FROM pairing_codes`, "2")
}

func checkV0058UpdatePolicy(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || update_policy FROM machines ORDER BY id`, "1|notify", "2|notify")
	if _, err := pool.Exec(`UPDATE machines SET update_policy='always' WHERE id=2`); err == nil {
		t.Fatal("accepted an unknown update policy")
	}
	seedV0032(
		`UPDATE machines SET update_policy='auto' WHERE id=2`,
		`UPDATE machines SET update_policy='off' WHERE id=1`,
	)(t, pool)
	wantPGRows(t, pool, `SELECT id || '|' || update_policy FROM machines ORDER BY id`, "1|off", "2|auto")
	wantPGRows(t, pool, `SELECT label || '|' || version FROM machines WHERE id=2`, "worker|1.2.3")
}

func checkV0054NotificationHolds(t *testing.T, pool *sql.DB) {
	t.Helper()
	exec := func(q string) {
		t.Helper()
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO task_trees(id,title) VALUES(9,'Steered')`)
	wantPGRows(t, pool, `SELECT steering_hold_seconds::text FROM task_trees WHERE id=9`, "300")
	exec(`INSERT INTO tree_steerers(tree_id,task_id,request_id,request_digest) VALUES(9,6,'r1','d')`)
	held := `INSERT INTO notification_holds(task_id,state_revision,steerer_id,held_at,hold_until) SELECT 6,1,id,now(),now() FROM tree_steerers WHERE request_id='r1'`
	exec(held)
	for _, q := range []string{
		held,
		`UPDATE task_trees SET steering_hold_seconds=3601 WHERE id=9`,
		`UPDATE task_trees SET steering_hold_seconds=-1 WHERE id=9`,
		`UPDATE notification_holds SET state='unknown'`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Fatalf("accepted %s", q)
		}
	}
	exec(`UPDATE notification_holds SET state='cancelled',reason='answered'`)
	exec(held)
	exec(`INSERT INTO notifications(event,task_id,title,url,note) VALUES('needs_input',6,'T','/tasks/6','Steerer did not answer')`)
	wantPGRows(t, pool, `SELECT state || '|' || count(*)::text FROM notification_holds GROUP BY state ORDER BY state`, "cancelled|1", "held|1")
	wantPGRows(t, pool, `SELECT note FROM notifications`, "Steerer did not answer")
}

func checkV0053SteeringLaunchContext(t *testing.T, pool *sql.DB) {
	t.Helper()
	if _, err := pool.Exec(`INSERT INTO steering_launch_context(task_id,attempt,brief) VALUES(6,1,'b1'),(6,2,'b2')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(`INSERT INTO steering_launch_context(task_id,attempt,brief) VALUES(6,1,'again')`); err == nil {
		t.Fatal("second brief for one attempt accepted")
	}
	wantPGRows(t, pool, `SELECT task_id::text || '|' || attempt::text || '|' || brief FROM steering_launch_context ORDER BY attempt`, "6|1|b1", "6|2|b2")
	if _, err := pool.Exec(`DELETE FROM tasks WHERE id=6`); err != nil {
		t.Fatal(err)
	}
	wantPGRows(t, pool, `SELECT count(*)::text FROM steering_launch_context`, "0")
}

func seedV0057TaskSessions(t *testing.T, pool *sql.DB) {
	migrationfixture.SeedTaskSessions(t, func(query string) error {
		_, err := pool.Exec(query)
		return err
	})
}

func checkV0057TaskSessions(t *testing.T, pool *sql.DB) {
	migrationfixture.CheckTaskSessions(t, func(query string) (int, error) {
		var n int
		err := pool.QueryRow(query).Scan(&n)
		return n, err
	})
}

func seedV0056NotificationSubjects(t *testing.T, pool *sql.DB) {
	seedV0032(
		`INSERT INTO users(id, display_name, email, email_key) VALUES (2, 'Member', 'member@example.test', 'member@example.test')`,
		`DELETE FROM notification_preferences`,
		`INSERT INTO notification_preferences(user_id, notify_events) VALUES (1, '["failed","done"]'), (2, '["completed"]')`,
		`INSERT INTO notifications(id, event, title, url) VALUES (1, 'done', 'Old run', '/tasks/5')`,
		`UPDATE notifications SET note = 'late' WHERE id = 1`,
		`INSERT INTO notification_recipients(notification_id, user_id) VALUES (1, 1)`,
	)(t, pool)
}

func checkV0056NotificationSubjects(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || event || '|' || url || '|' || COALESCE(tree_id::text,'NULL') || '|' || COALESCE(schedule_id::text,'NULL') FROM notifications`,
		"1|done|/tasks/5|NULL|NULL")
	wantPGRows(t, pool, `SELECT notification_id || '|' || user_id FROM notification_recipients`, "1|1")
	wantPGRows(t, pool, `SELECT note FROM notifications`, "late")
	wantPGRows(t, pool, `SELECT user_id || '|' || notify_events::text FROM notification_preferences ORDER BY user_id`,
		`1|["failed", "done", "completed", "tree_completed", "schedule_skipped"]`, `2|["completed", "tree_completed", "schedule_skipped"]`)
	seedV0032(
		`INSERT INTO task_trees(id, title) VALUES (9, 'Ship')`,
		`INSERT INTO notifications(id, event, title, url, tree_id) VALUES (2, 'tree_completed', 'Ship', '/trees/9', 9)`,
		`DELETE FROM task_trees WHERE id = 9`,
		`INSERT INTO notifications(id, event, title, url) VALUES (3, 'completed', 't', '/'), (4, 'schedule_started', 't', '/'), (5, 'schedule_skipped', 't', '/')`,
	)(t, pool)
	wantPGRows(t, pool, `SELECT COALESCE(tree_id::text,'NULL') FROM notifications WHERE id = 2`, "NULL")
	if _, err := pool.ExecContext(context.Background(), `INSERT INTO notifications(event, title, url) VALUES ('settled', 't', '/')`); err == nil {
		t.Fatal("notification event check accepted settled")
	}
}

func checkV0051StateRevision(t *testing.T, pool *sql.DB) {
	wantPGRows(t, pool, `SELECT id::text || '|' || state_revision::text || '|' || COALESCE(answered_revision::text,'NULL') FROM tasks WHERE id=6`, "6|0|NULL")
}

func checkV0052TreeSteering(t *testing.T, pool *sql.DB) {
	t.Helper()
	exec := func(q string) {
		t.Helper()
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO task_trees(id,title) VALUES(9,'Steered'),(10,'Other')`)
	exec(`INSERT INTO tree_steerers(tree_id,task_id,request_id,request_digest) VALUES(9,6,'r1','d')`)
	for _, q := range []string{
		`INSERT INTO tree_steerers(tree_id,task_id,request_id,request_digest) VALUES(9,NULL,'r2','d')`,
		`INSERT INTO tree_steerers(tree_id,task_id,request_id,request_digest) VALUES(10,6,'r3','d')`,
		`INSERT INTO tree_steerers(tree_id,task_id,request_id,request_digest,ended_at,end_reason) VALUES(10,6,'r4','d',now(),'unknown')`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Fatalf("accepted %s", q)
		}
	}
	exec(`UPDATE tree_steerers SET ended_at=now(), end_reason='replaced' WHERE request_id='r1'`)
	exec(`INSERT INTO tree_steerers(tree_id,task_id,request_id,request_digest) VALUES(9,6,'r2','d')`)
	exec(`INSERT INTO steering_events(tree_id,steerer_id,kind,task_id) VALUES(9,(SELECT id FROM tree_steerers WHERE request_id='r1'),'steering_started',6)`)
	wantPGRows(t, pool, `SELECT kind || '|' || payload::text || '|' || COALESCE(caused_by_task_id::text,'NULL') FROM steering_events`, "steering_started|{}|NULL")
}

func seedV0055Steerer(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	for _, q := range []string{
		`INSERT INTO task_trees(id,title) VALUES(9,'Steered')`,
		`INSERT INTO tree_steerers(id,tree_id,task_id,request_id,request_digest) VALUES(1,9,6,'r1','d')`,
	} {
		if _, err := pool.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func checkV0055SteeringFinish(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT COALESCE(finish_event_id::text,'NULL') || '|' || COALESCE(final_state_revision::text,'NULL') || '|' || COALESCE(completion,'NULL') FROM tree_steerers`, "NULL|NULL|NULL")
	if _, err := pool.Exec(`UPDATE tree_steerers SET completion='maybe' WHERE id=1`); err == nil {
		t.Fatal("accepted an unknown completion")
	}
	if _, err := pool.Exec(`UPDATE tree_steerers SET finish_event_id=3,final_state_revision=4,completion='completed' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
}

func seedV0049ProjectEvents(t *testing.T, pool *sql.DB) {
	seedV0032(`INSERT INTO projects(id,title) VALUES(7,'Events')`,
		`INSERT INTO project_events(project_id,type,text) VALUES(7,'workspace_moved','Moved.'),(7,'project_merged','Merged.')`)(t, pool)
}

func checkV0049ProjectEvents(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT type || '|' || text || '|' || created_by_user_id || '|' || COALESCE(attribution,'NULL')
 FROM project_events ORDER BY id`, "workspace_moved|Moved.|1|NULL", "project_merged|Merged.|1|NULL")
	seedV0032(`INSERT INTO project_events(project_id,type,text,attribution) VALUES(7,'workspace_added','Added.','{"actor":{"kind":"agent"}}')`)(t, pool)
	if _, err := pool.ExecContext(context.Background(), `INSERT INTO project_events(project_id,type,text) VALUES(7,'unknown','x')`); err == nil {
		t.Fatal("project event type check accepted an unknown type")
	}
}

func checkV0050BlockedReason(t *testing.T, pool *sql.DB) {
	wantPGRows(t, pool, `SELECT external_id || '|' || available::text || '|' || blocked_reason
 FROM external_projects WHERE connection_id=42`, "ext|true|")
}

func seedV0046HistoricalWorkspaceProject(t *testing.T, pool *sql.DB) {
	seedV0037ConnectionFacts(t, pool)
	seedV0032(`INSERT INTO external_projects(connection_id,external_id,title,workspace,available) VALUES(42,'ext','Workspace','/w',true)`)(t, pool)
}

func checkV0046HistoricalWorkspaceProject(t *testing.T, pool *sql.DB) {
	wantPGRows(t, pool, `SELECT external_id || '|' || workspace || '|' || COALESCE(historical_project_id::text,'NULL')
 FROM external_projects WHERE connection_id=42`, "ext|/w|NULL")
}

func seedV0047WorkspacePins(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`INSERT INTO harness_connections(id,machine_id,harness,active,retired_at) VALUES
	 (2,1,'t3',true,NULL),(3,1,'claude',true,NULL),(4,1,'t3',false,'2026-11-27T00:00:00Z')`,
		`INSERT INTO projects(id,title) VALUES
	 (1,'Recorded primary'),(2,'Moved root'),(3,'Archived workspace'),
	 (4,'Alternate only'),(5,'Offline primary'),(6,'Retired connection')`,
		`INSERT INTO project_bindings(id,project_id,connection_id,external_project_id,workspace,active,is_primary,status) VALUES
	 (1,1,2,'shared','/primary',true,true,'available'),
	 (2,1,2,'shared','/offline',false,false,'missing'),
	 (3,2,2,'moved','/former',true,true,'changed'),
	 (4,2,2,'alternate','/alternate',true,false,'available'),
	 (5,3,2,'archived','/archived',true,true,'available'),
	 (6,4,2,'secondary','/secondary',true,false,'available'),
	 (7,5,2,'missing','/missing',true,true,'missing'),
	 (8,6,4,'retired','/retired',true,true,'available'),
	 (9,1,3,'remote','/remote',true,true,'available'),
	 (10,1,2,'unknown','/unknown',true,false,'available'),
	 (11,1,2,'pathless','',true,false,'available')`,
		`INSERT INTO external_projects(connection_id,external_id,workspace,title,available,archived) VALUES
	 (2,'shared','/primary','Primary',true,false),
	 (2,'shared','/offline','Offline',false,false),
	 (2,'moved','/new','Moved',true,false),
	 (2,'alternate','/alternate','Alternate',true,false),
	 (3,'moved','/former','Other connection',true,false),
	 (2,'archived','/archived','Archived',true,true),
	 (2,'secondary','/secondary','Secondary',true,false),
	 (2,'missing','/missing','Missing',false,false),
	 (4,'retired','/retired','Retired',true,false),
	 (3,'remote','/remote','Remote',true,false),
	 (2,'pathless','','Pathless',true,false)`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id,binding_id) VALUES
	 (1,1,'Primary','p',2,NULL),(2,1,'Offline explicit','p',2,2),
	 (3,2,'Moved primary','p',2,NULL),(4,3,'Archived primary','p',2,NULL),
	 (5,4,'Alternate only','p',2,NULL),(6,5,'Offline primary','p',2,NULL),
	 (7,6,'Retired connection','p',4,NULL),(8,1,'Foreign explicit','p',2,9),
	 (9,1,'Unproven explicit','p',2,10),(10,1,'Pathless','p',2,11),
	 (11,3,'Archived explicit','p',2,5),(12,2,'Explicit after split','p',2,1)`,
		`INSERT INTO schedules(id,project_id,title,prompt,cron,tz,connection_id,binding_id)
	 SELECT id,project_id,title,prompt,'@daily','UTC',connection_id,binding_id FROM tasks`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id,launch_attempt,binding_id)
	 VALUES (13,1,'Existing attempt','p',2,1,1)`,
		`INSERT INTO task_launch_destinations(task_id,attempt,connection_id,external_project_id,workspace,binding_id,binding_revision)
	 VALUES (13,1,2,'historic','/historic',1,7)`,
	)(t, pool)
}

func checkV0047WorkspacePins(t *testing.T, pool *sql.DB) {
	t.Helper()
	want := []string{
		"1|shared|/primary", "2|shared|/offline", "3|NULL|NULL", "4|NULL|NULL",
		"5|NULL|NULL", "6|NULL|NULL", "7|NULL|NULL", "8|NULL|NULL",
		"9|NULL|NULL", "10|pathless|", "11|NULL|NULL", "12|shared|/primary",
	}
	const pins = `SELECT id || '|' || COALESCE(workspace_pin->>'externalId','NULL')
		|| '|' || COALESCE(workspace_pin->>'root','NULL') FROM `
	wantPGRows(t, pool, pins+`schedules ORDER BY id`, want...)
	wantPGRows(t, pool, pins+`tasks ORDER BY id`, append(want, "13|historic|/historic")...)

	seedV0032(`INSERT INTO task_launch_destinations
		 (task_id,attempt,connection_id,external_project_id,workspace,binding_revision)
		 VALUES (13,2,2,'unbound','/unbound',0)`)(t, pool)
	wantPGRows(t, pool, `SELECT task_id || '|' || attempt || '|' || connection_id || '|' || external_project_id
	 || '|' || workspace || '|' || COALESCE(binding_id::text,'NULL') || '|' || binding_revision
	FROM task_launch_destinations ORDER BY attempt`, "13|1|2|historic|/historic|1|7", "13|2|2|unbound|/unbound|NULL|0")
}

func seedProjectGroups(t *testing.T, pool *sql.DB) {
	migrationfixture.SeedProjectGroups(t, func(query string) error {
		_, err := pool.ExecContext(t.Context(), query)
		return err
	})
}

func checkProjectGroups(t *testing.T, pool *sql.DB) {
	migrationfixture.CheckProjectGroups(t, func(query string) (int, error) {
		var count int
		err := pool.QueryRowContext(t.Context(), query).Scan(&count)
		return count, err
	})
}

func checkV0045WorkspaceRefresh(t *testing.T, pool *sql.DB) {
	wantPGRows(t, pool, `SELECT id || '|' || identity || '|' || COALESCE(workspace_refreshed_at::text,'NULL')
	 || '|' || COALESCE(workspace_refresh_error,'NULL') FROM harness_connections WHERE id=42`, "42|instance|NULL|NULL")
}

func seedV0043NotificationRecipients(t *testing.T, pool *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`UPDATE preferences SET notify_events='["ready"]' WHERE id=1`,
		`INSERT INTO users(id, display_name, email, email_key) VALUES (2, 'Member', 'member@example.test', 'member@example.test')`,
		`INSERT INTO notifications(id, event, title, url, read_at) VALUES
		 (1, 'done', 'Read', '/', '2026-11-27T00:00:00.123456Z'), (2, 'ready', 'Unread', '/', NULL)`,
		`INSERT INTO push_subscriptions(endpoint, p256dh, auth) VALUES ('https://push.example/old', 'k', 'a')`,
	} {
		if _, err := pool.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
}

func checkV0043NotificationRecipients(t *testing.T, pool *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`SELECT count(*) = 2 FROM notification_recipients`,
		`SELECT count(*) = 1 FROM notification_recipients WHERE notification_id=1 AND user_id=1 AND read_at='2026-11-27T00:00:00.123456Z'`,
		`SELECT count(*) = 1 FROM notification_recipients WHERE notification_id=2 AND user_id=1 AND read_at IS NULL`,
		`SELECT count(*) = 1 FROM notification_preferences`,
		`SELECT count(*) = 1 FROM notification_preferences WHERE user_id=1 AND notify_events='["ready"]'`,
		`SELECT count(*) = 1 FROM push_subscriptions WHERE endpoint='https://push.example/old' AND auth_session_id IS NULL AND binding IS NULL`,
	} {
		var ok bool
		if err := pool.QueryRowContext(t.Context(), q).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: %t, %v", q, ok, err)
		}
	}
	if _, err := pool.ExecContext(t.Context(), `DELETE FROM notifications WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := pool.QueryRowContext(t.Context(), `SELECT notification_id FROM notification_recipients`).Scan(&remaining); err != nil || remaining != 2 {
		t.Fatalf("remaining receipt: %d, %v", remaining, err)
	}
}

func seedV0043SharedPush(t *testing.T, pool *sql.DB) {
	seedV0043NotificationRecipients(t, pool)
	if _, err := pool.ExecContext(t.Context(), `UPDATE installation_access SET installation_id='shared', mode='setup_pending' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
}

func checkV0043SharedPush(t *testing.T, pool *sql.DB) {
	var count int
	if err := pool.QueryRowContext(t.Context(), `SELECT count(*) FROM push_subscriptions`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("legacy device count %d, %v", count, err)
	}
}

func seedV0044Attribution(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0040SharedAccess(t, pool)
	for _, q := range []string{
		`INSERT INTO task_events(task_id,to_state,detail) VALUES(6,'backlog','created')`,
		`INSERT INTO task_acceptances(task_id,provenance,evidence,note) VALUES(6,'user','{ "taskId": 6 }','old result')`,
	} {
		if _, err := pool.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
}

func checkV0044Attribution(t *testing.T, pool *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`SELECT count(*) FROM task_events WHERE task_id=6 AND detail='created' AND attribution IS NULL`,
		`SELECT count(*) FROM journal_entries WHERE id=8 AND text='old evidence  ✓' AND created_by_user_id=7 AND attribution IS NULL`,
		`SELECT count(*) FROM task_acceptances WHERE task_id=6 AND evidence='{ "taskId": 6 }' AND note='old result' AND attribution IS NULL`,
	} {
		var got int
		if err := pool.QueryRowContext(t.Context(), q).Scan(&got); err != nil || got != 1 {
			t.Fatalf("%s: %d, %v; want 1", q, got, err)
		}
	}
}

func seedV0041AccessAudit(t *testing.T, pool *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`UPDATE users SET display_name = 'Owner', email = 'Owner@example.test', email_key = 'owner@example.test' WHERE id = 1`,
		`UPDATE installation_access SET installation_id = 'existing', mode = 'claimed', claimed_at = '2026-11-27T00:00:00.000000Z'`,
		`INSERT INTO identities(user_id, provider, subject) VALUES (1, 'local', 'user:1')`,
		`INSERT INTO local_credentials(identity_id, password_verifier) SELECT id, 'existing verifier' FROM identities WHERE provider = 'local'`,
	} {
		if _, err := pool.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
}

func checkV0041AccessAudit(t *testing.T, pool *sql.DB) {
	t.Helper()
	for q, want := range map[string]int{
		`SELECT count(*) FROM installation_access WHERE mode = 'claimed' AND installation_id = 'existing'`: 1,
		`SELECT count(*) FROM local_credentials WHERE password_verifier = 'existing verifier'`:             1,
		`SELECT count(*) FROM access_audit`: 0,
	} {
		var got int
		if err := pool.QueryRowContext(t.Context(), q).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: %d, %v; want %d", q, got, err, want)
		}
	}
}

func seedV0040SharedAccess(t *testing.T, pool *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO users(id, display_name) VALUES (7, 'Existing user')`,
		`INSERT INTO identities(id, user_id, provider, subject) VALUES (9, 7, 'legacy', 'existing-subject')`,
		`INSERT INTO projects(id, title) VALUES (4, 'Existing project')`,
		`INSERT INTO harness_connections(id, machine_id, harness) VALUES (4, 1, 't3')`,
		`INSERT INTO tasks(id, project_id, title, prompt, connection_id) VALUES (6, 4, 'Existing task', 'prompt', 4)`,
		`INSERT INTO journal_entries(id, kind, task_id, text, created_by_user_id, request_id) VALUES (8, 'note', 6, 'old evidence  ✓', 7, 'old-note')`,
	} {
		if _, err := pool.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
}

func checkV0040SharedAccess(t *testing.T, pool *sql.DB) {
	t.Helper()
	for label, q := range map[string]string{
		"implicit admin":     `SELECT count(*) FROM users WHERE id = 1 AND display_name = 'Default user' AND role = 'admin' AND status = 'active' AND email IS NULL`,
		"legacy identity":    `SELECT count(*) FROM identities i JOIN users u ON u.id = i.user_id WHERE i.id = 9 AND u.id = 7 AND i.subject = 'existing-subject' AND u.role = 'member'`,
		"historical creator": `SELECT count(*) FROM tasks WHERE id = 6 AND created_by_user_id = 1`,
		"journal evidence":   `SELECT count(*) FROM journal_entries WHERE id = 8 AND text = 'old evidence  ✓' AND created_by_user_id = 7`,
		"personal state":     `SELECT count(*) FROM installation_access WHERE mode = 'personal' AND claimed_at IS NULL`,
	} {
		var count int
		if err := pool.QueryRowContext(context.Background(), q).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: count %d, err %v", label, count, err)
		}
	}
	q := `DELETE FROM users WHERE id = 7`
	if _, err := pool.ExecContext(context.Background(), q); err == nil {
		t.Fatal("removed referenced historical creator")
	}
}

func seedV0029Search(t *testing.T, pool *sql.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO projects (id, title) VALUES (1, 'P')`,
		`INSERT INTO tasks (id, project_id, title, prompt) VALUES (1, 1, 'Needle title', 'p'), (2, 1, 't', 'Привет prompt')`,
		`INSERT INTO journal_entries (id, kind, task_id, text, request_id) VALUES (901, 'note', 1, 'Mätch note', 'k')`,
	} {
		if _, err := pool.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// checkV0029Search: pg_trgm and the GIN indexes exist, and existing rows
// match case-insensitively, non-ASCII too.
func checkV0029Search(t *testing.T, pool *sql.DB) {
	t.Helper()
	ctx := context.Background()
	var ext, indexes int
	if err := pool.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM pg_extension WHERE extname = 'pg_trgm'),
 (SELECT count(*) FROM pg_indexes WHERE indexname IN ('tasks_title_trgm', 'tasks_prompt_trgm', 'journal_entries_text_trgm') AND indexdef LIKE '%USING gin%gin_trgm_ops%')`).Scan(&ext, &indexes); err != nil {
		t.Fatal(err)
	}
	if ext != 1 || indexes != 3 {
		t.Fatalf("pg_trgm %d, trigram indexes %d", ext, indexes)
	}
	for q, want := range map[string]int64{
		`SELECT id FROM tasks WHERE title ILIKE '%NEEDLE%'`:         1,
		`SELECT id FROM tasks WHERE prompt ILIKE '%ПРИВЕТ%'`:        2,
		`SELECT id FROM journal_entries WHERE text ILIKE '%MÄTCH%'`: 901,
	} {
		var id int64
		if err := pool.QueryRowContext(ctx, q).Scan(&id); err != nil || id != want {
			t.Fatalf("%s: %d %v, want %d", q, id, err, want)
		}
	}
}

// checkBaseline: the baseline creates the schema with SQLite's seeded rows
// and IDs; identity sequences continue after them, and native constraints
// hold.
func checkBaseline(t *testing.T, pool *sql.DB) {
	t.Helper()
	ctx := context.Background()
	var users, machines, conns, prefs, t3, opencode int
	if err := pool.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM users WHERE id = 1 AND display_name = 'Default user'),
 (SELECT count(*) FROM machines WHERE id = 1),
 (SELECT count(*) FROM harness_connections WHERE id = 1 AND machine_id = 1 AND harness = 't3' AND active AND stable_identity),
 (SELECT count(*) FROM preferences WHERE id = 1 AND notify_events = '["needs_input","failed","done","settled","ready"]'::jsonb),
 (SELECT count(*) FROM t3_connection WHERE machine_id = 1),
 (SELECT count(*) FROM opencode_settings WHERE machine_id = 1 AND auth = 'none')`).Scan(&users, &machines, &conns, &prefs, &t3, &opencode); err != nil {
		t.Fatal(err)
	}
	if users != 1 || machines != 1 || conns != 1 || prefs != 1 || t3 != 1 || opencode != 1 {
		t.Fatalf("seeded rows: users %d machines %d connections %d preferences %d t3 %d opencode %d", users, machines, conns, prefs, t3, opencode)
	}
	for _, q := range []string{
		`INSERT INTO users (display_name) VALUES ('second') RETURNING id`,
		`INSERT INTO machines (label) VALUES ('second') RETURNING id`,
		`INSERT INTO harness_connections (machine_id, harness, active, retired_at) VALUES (1, 't3', false, now()) RETURNING id`,
	} {
		var id int64
		if err := pool.QueryRowContext(ctx, q).Scan(&id); err != nil || id != 2 {
			t.Fatalf("%s: id %d %v, want 2", q, id, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO harness_connections (machine_id, harness) VALUES (1, 't3')`,  // a second active t3 on the machine
		`INSERT INTO machine_tokens (machine_id, secret_hash) VALUES (2, '\x00')`, // not 32 bytes
		`INSERT INTO tasks (project_id, title, prompt) VALUES (999, 't', 'p')`,    // unknown project
		`INSERT INTO task_acceptances (task_id, provenance, evidence) VALUES (1, 'user', 'not json')`,
	} {
		if _, err := pool.ExecContext(ctx, q); err == nil {
			t.Fatalf("%s: accepted, want a constraint violation", q)
		}
	}
}

// TestStepwiseMigrations: for every Postgres version v from the baseline, a
// fresh database at the previous version, seeded, migrated to v and checked.
func TestStepwiseMigrations(t *testing.T) {
	versions := Versions()
	for _, v := range slices.Sorted(maps.Keys(stepwiseMigrations)) {
		if !slices.Contains(versions, v) {
			t.Errorf("step-wise entry for unknown migration %d", v)
		}
	}
	if len(versions) == 0 {
		t.Fatal("no Postgres migrations embedded: the baseline is missing")
	}
	ctx := context.Background()
	for i, v := range versions {
		steps := stepwiseMigrations[v]
		if len(steps) == 0 {
			t.Errorf("migration %d has no step-wise entry: add one to stepwiseMigrations (docs/storage.md \"Adding a migration\")", v)
			continue
		}
		var prev int64
		if i > 0 {
			prev = versions[i-1]
		}
		for _, st := range steps {
			t.Run(fmt.Sprintf("%04d/%s", v, st.name), func(t *testing.T) {
				t.Parallel()
				pool := freshDB(t)
				if prev > 0 {
					if err := MigrateTo(ctx, pool, prev); err != nil {
						t.Fatal(err)
					}
				}
				if st.seed != nil {
					st.seed(t, pool)
				}
				if err := MigrateTo(ctx, pool, v); err != nil {
					t.Fatal(err)
				}
				st.check(t, pool)
			})
		}
	}
}

func seedV0030ClaudeSettings(t *testing.T, pool *sql.DB) {
	t.Helper()
	if _, err := pool.ExecContext(context.Background(), `INSERT INTO machines (id, label) VALUES (2, 'worker')`); err != nil {
		t.Fatal(err)
	}
}

// checkV0030ClaudeSettings: the table starts empty (no row reads the
// defaults), defaults fill an inserted row, and the machine key holds.
func checkV0030ClaudeSettings(t *testing.T, pool *sql.DB) {
	t.Helper()
	ctx := context.Background()
	var n int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM claude_settings`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows %d %v, want 0", n, err)
	}
	for _, q := range []string{
		`INSERT INTO claude_settings (machine_id) VALUES (1)`,
		`INSERT INTO claude_settings (machine_id, binary_path, disconnected) VALUES (2, '/bin/claude', true)`,
	} {
		if _, err := pool.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var bin string
	var disconnected, stamped bool
	if err := pool.QueryRowContext(ctx, `SELECT binary_path, disconnected, updated_at IS NOT NULL FROM claude_settings WHERE machine_id = 1`).Scan(&bin, &disconnected, &stamped); err != nil {
		t.Fatal(err)
	}
	if bin != "" || disconnected || !stamped {
		t.Fatalf("defaults %q %v %v", bin, disconnected, stamped)
	}
	for why, q := range map[string]string{
		"unknown machine":   `INSERT INTO claude_settings (machine_id) VALUES (9)`,
		"duplicate machine": `INSERT INTO claude_settings (machine_id) VALUES (1)`,
	} {
		if _, err := pool.ExecContext(ctx, q); err == nil {
			t.Fatalf("%s: %s accepted", why, q)
		}
	}
}

func seedV0031CodexSettings(t *testing.T, pool *sql.DB) {
	t.Helper()
	if _, err := pool.ExecContext(context.Background(), `INSERT INTO machines (id, label) VALUES (2, 'worker') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
}

// checkV0031CodexSettings: one row per existing machine, defaults never
// connected, and a duplicate or unknown machine is refused.
func checkV0031CodexSettings(t *testing.T, pool *sql.DB) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO codex_settings (machine_id) VALUES (1)`,
		`INSERT INTO codex_settings (machine_id, binary_path, connected) VALUES (2, '/opt/codex', true)`,
	} {
		if _, err := pool.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var got string
	if err := pool.QueryRowContext(ctx, `SELECT string_agg(machine_id || ':' || binary_path || ':' || connected, ',' ORDER BY machine_id) FROM codex_settings`).Scan(&got); err != nil || got != "1::false,2:/opt/codex:true" {
		t.Fatalf("codex_settings %q %v", got, err)
	}
	for _, q := range []string{
		`INSERT INTO codex_settings (machine_id) VALUES (1)`,
		`INSERT INTO codex_settings (machine_id) VALUES (99)`,
	} {
		if _, err := pool.ExecContext(ctx, q); err == nil {
			t.Fatalf("%s: accepted", q)
		}
	}
}

// seedV0032 configures, references or mirrors with qs.
func seedV0032(qs ...string) func(*testing.T, *sql.DB) {
	return func(t *testing.T, pool *sql.DB) {
		t.Helper()
		for _, q := range qs {
			if _, err := pool.ExecContext(context.Background(), q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	}
}

// checkV0032Connection: connection 1 survives only when configured or
// referenced, and the threads mirror is dropped either way.
func checkV0032Connection(kept bool) func(*testing.T, *sql.DB) {
	return func(t *testing.T, pool *sql.DB) {
		t.Helper()
		ctx := context.Background()
		var conns, threads int
		if err := pool.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM harness_connections WHERE id = 1),
 (SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'threads')`).Scan(&conns, &threads); err != nil {
			t.Fatal(err)
		}
		want := 0
		if kept {
			want = 1
		}
		if conns != want || threads != 0 {
			t.Fatalf("connection 1 rows %d (want %d), threads tables %d", conns, want, threads)
		}
		if !kept {
			// A new connection takes a new id; 1 is never reissued.
			var id int64
			if err := pool.QueryRowContext(ctx, `INSERT INTO harness_connections (machine_id, harness) VALUES (1, 'opencode') RETURNING id`).Scan(&id); err != nil || id != 2 {
				t.Fatalf("new connection id %d %v, want 2", id, err)
			}
		}
	}
}

// launchOptionsSeed (0033): a connection per harness kind and tasks,
// schedules and unfinished attempts with each kind of saved workspace (the
// SQLite scenario's rows).
var launchOptionsSeed = []string{
	`INSERT INTO harness_connections (id, machine_id, harness) VALUES (2, 1, 't3'), (3, 1, 'claude'), (4, 1, 'opencode'), (5, 1, 'codex')`,
	`INSERT INTO projects (id, title) VALUES (1, 'P')`,
	`INSERT INTO task_trees (id, title) VALUES (1, 'Stack')`,
	`INSERT INTO session_identities (id, connection_id, external_id) VALUES (1, 2, 'thread-a')`,
	`INSERT INTO tasks (id, project_id, title, prompt, connection_id, workspace, execution_config) VALUES
	 (1, 1, 't3 ref', 'p', 2, '{"type":"worktree","baseRef":"origin/main","branch":"feat-x","base":"ref"}', '{"model":"m","options":[{"id":"effort","value":"high"}],"permission":"","mode":""}'),
	 (2, 1, 'claude worktree', 'p', 3, '{"type":"worktree","baseRef":"","branch":null,"base":"ref"}', NULL),
	 (3, 1, 'opencode worktree', 'p', 4, '{"type":"worktree"}', '{"model":"","options":null,"permission":"","mode":""}'),
	 (4, 1, 'codex root', 'p', 5, '{"type":"root"}', '{"model":"","options":[],"permission":"","mode":""}'),
	 (5, 1, 'codex worktree', 'p', 5, '{"type":"worktree"}', '{"model":"","options":[],"permission":"","mode":""}'),
	 (8, 1, 't3 root', 'p', 2, '{"type":"root"}', '{"model":"","options":[],"permission":"","mode":""}')`,
	`INSERT INTO tasks (id, project_id, title, prompt, connection_id, workspace, execution_config, tree_id, session_id, launch_attempt, state) VALUES
	 (6, 1, 't3 predecessor', 'p', 2, '{"type":"worktree","baseRef":"origin/main","branch":null,"base":"predecessor","baseTaskId":1}', '{"model":"","options":[],"permission":"","mode":""}', 1, 1, 2, 'failed'),
	 (7, 1, 'claude predecessor', 'p', 3, '{"type":"worktree","base":"predecessor"}', '{"model":"","options":[],"permission":"","mode":""}', 1, NULL, 0, 'backlog'),
	 (9, 1, 't3 predecessor without ref', 'p', 2, '{"type":"worktree","baseRef":"","branch":"stack-b","base":"predecessor"}', '{"model":"","options":[],"permission":"","mode":""}', 1, NULL, 0, 'backlog')`,
	`INSERT INTO tasks (id, project_id, title, prompt, connection_id, workspace, execution_config, state, archived_at) VALUES
	 (10, 1, 'claude predecessor done', 'p', 3, '{"type":"worktree","base":"predecessor"}', '{"model":"","options":[],"permission":"","mode":""}', 'done', NULL),
	 (11, 1, 'claude predecessor archived', 'p', 3, '{"type":"worktree","base":"predecessor"}', '{"model":"","options":[],"permission":"","mode":""}', 'backlog', '2026-01-01 00:00:00+00')`,
	`INSERT INTO schedules (id, project_id, title, prompt, cron, tz, connection_id, workspace, execution_config) VALUES
	 (1, 1, 't3 nightly', 'p', '@daily', 'UTC', 2, '{"type":"worktree","baseRef":"main","branch":null,"base":"ref"}', '{"model":"","options":[],"permission":"","mode":""}'),
	 (2, 1, 'claude nightly', 'p', '@daily', 'UTC', 3, '{"type":"root"}', '{"model":"","options":[],"permission":"","mode":""}')`,
	`INSERT INTO execution_attempts (task_id, attempt, phase, intent) VALUES
	 (6, 2, 'unconfirmed', '{"requestId":"r6","connectionId":2,"config":{"model":"","options":[],"permission":"","mode":""},"workspace":{"kind":"worktree","base":"feat-a","fromRemote":false}}'),
	 (1, 1, 'confirmed', '{"requestId":"r1","connectionId":2,"config":{"model":"","options":[],"permission":"","mode":""},"workspace":{"kind":"worktree","base":"origin/main","fromRemote":true}}'),
	 (2, 1, 'unconfirmed', '{"requestId":"r2","connectionId":3,"config":{"model":"","options":null,"permission":"","mode":""},"workspace":{"kind":"worktree"}}')`,
}

// wantPGRows fails unless q (one text column) returns exactly want.
func wantPGRows(t *testing.T, pool *sql.DB, q string, want ...string) {
	t.Helper()
	rows, err := pool.QueryContext(context.Background(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		got = append(got, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s:\n got  %q\n want %q", q, got, want)
	}
}

// checkV0033LaunchOptions: as on SQLite, each workspace became its
// harness's launch options, the unfinished attempts' intents carry them,
// and each predecessor-based task has one journal event.
func checkV0033LaunchOptions(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || ' ' || COALESCE(execution_config->'options', 'null')::text FROM tasks ORDER BY id`,
		`1 [{"id": "effort", "value": "high"}, {"id": "worktree", "value": true}, {"id": "baseRef", "value": "origin/main"}, {"id": "branch", "value": "feat-x"}]`,
		`2 [{"id": "worktree", "value": true}]`,
		`3 [{"id": "worktree", "value": true}]`,
		`4 []`,
		`5 []`,
		`6 [{"id": "worktree", "value": true}, {"id": "baseRef", "value": "origin/main"}]`,
		`7 [{"id": "worktree", "value": true}]`,
		`8 []`,
		`9 [{"id": "worktree", "value": true}, {"id": "branch", "value": "stack-b"}]`,
		`10 [{"id": "worktree", "value": true}]`,
		`11 [{"id": "worktree", "value": true}]`)
	wantPGRows(t, pool, `SELECT execution_config->>'model' FROM tasks WHERE id = 1`, "m")
	wantPGRows(t, pool, `SELECT id || ' ' || (execution_config->'options')::text FROM schedules ORDER BY id`,
		`1 [{"id": "worktree", "value": true}, {"id": "baseRef", "value": "main"}]`, `2 []`)
	wantPGRows(t, pool, `SELECT task_id || ' ' || COALESCE(intent->'config'->'options', 'null')::text FROM execution_attempts ORDER BY task_id`,
		`1 []`,
		`2 [{"id": "worktree", "value": true}]`,
		`6 [{"id": "worktree", "value": true}, {"id": "baseRef", "value": "feat-a"}]`)
	wantPGRows(t, pool, `SELECT task_id || ' ' || COALESCE(tree_id::text, '-') || ' ' || COALESCE(source_session_id::text, '-') || ' ' || attempt || ' ' || kind || ' ' || event_type || ' ' || created_by_user_id FROM journal_entries ORDER BY id`,
		"6 1 1 2 event task_event 1", "7 1 - 0 event task_event 1", "9 1 - 0 event task_event 1")
	wantPGRows(t, pool, `SELECT task_id || ' ' || text FROM journal_entries ORDER BY id`,
		"6 Predecessor bases were removed: this task now starts its worktree from origin/main, not its predecessor's branch. The handoff carries the branch the predecessor reported.",
		"7 Predecessor bases were removed: this task no longer starts from its predecessor's branch. Its worktree now starts from the harness default. The handoff carries the branch the predecessor reported.",
		"9 Predecessor bases were removed: this task no longer starts from its predecessor's branch. Set a base ref before it starts (T3 needs one for a new worktree). The handoff carries the branch the predecessor reported.")
}

// launchBasesSeed (0034): a task and schedule with workspaces and a launch
// base record.
var launchBasesSeed = []string{
	`INSERT INTO harness_connections (id, machine_id, harness) VALUES (2, 1, 't3')`,
	`INSERT INTO projects (id, title) VALUES (1, 'P')`,
	`INSERT INTO tasks (id, project_id, title, prompt, connection_id, workspace, execution_config) VALUES (1, 1, 'T', 'p', 2, '{"type":"worktree","baseRef":"main"}', '{"model":"","options":[{"id":"worktree","value":true}],"permission":"","mode":""}')`,
	`INSERT INTO schedules (id, project_id, title, prompt, cron, tz, connection_id, workspace) VALUES (1, 1, 'S', 'p', '@daily', 'UTC', 2, '{"type":"root"}')`,
	`INSERT INTO task_launch_bases (task_id, attempt, base_ref, start_from_origin, source) VALUES (1, 1, 'main', false, 'fallback')`,
}

// checkV0034DropWorkspaces: the workspace columns and launch bases are
// gone, rows and their execution configs stay.
func checkV0034DropWorkspaces(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = 'workspace' AND table_name IN ('tasks', 'schedules')`, "0")
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'task_launch_bases'`, "0")
	wantPGRows(t, pool, `SELECT id || ' ' || (execution_config->'options')::text FROM tasks`, `1 [{"id": "worktree", "value": true}]`)
	wantPGRows(t, pool, `SELECT count(*)::text FROM schedules`, "1")
	seedV0032(`INSERT INTO tasks (id, project_id, title, prompt, connection_id) VALUES (2, 1, 'New', 'p', 2)`)(t, pool)
}

const v0035Evidence = `{ "threadId" : "legacy-1", "threadLink": "https://example.com/session", "executionState":"settled", "reply":"kept", "artifacts":[{"label":"old"}], "historicalSettledAt":"2026-11-03T00:00:00Z" }`
const v0035Request = `{ "requestId" : "original", "revision": 1, "note": "kept" }`

func seedV0035DropSettled(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`INSERT INTO harness_connections(id,harness,machine_id) VALUES(5,'t3',1)`,
		`INSERT INTO projects(id,title) VALUES(1,'P')`,
		`INSERT INTO session_identities(id,connection_id,external_id) VALUES(6,5,'legacy-1')`,
		`INSERT INTO tasks(id,project_id,title,prompt,state,finished_at,settled_at,connection_id,session_id) VALUES
 (7,1,'Historical needle','p','settled','2026-11-01T00:00:00Z','2026-11-03T00:00:00Z',5,6),
 (8,1,'Reopened','p','settled',NULL,'2026-11-04T00:00:00Z',5,NULL)`,
		`INSERT INTO task_acceptances(id,task_id,provenance,evidence,source_session_id) VALUES
 (11,7,'historical_settlement','`+v0035Evidence+`',6),(12,8,'historical_settlement','{}',NULL)`,
		`UPDATE tasks SET acceptance_id=11,acceptance_revision=1 WHERE id=7`,
		`UPDATE tasks SET acceptance_revision=2 WHERE id=8`,
		`INSERT INTO acceptance_requests VALUES(7,'original','`+v0035Request+`','{"revision":1,"acceptanceId":11}')`,
		`INSERT INTO task_events(id,task_id,from_state,to_state,detail) VALUES
 (1,7,'running','settled','original settled detail'),(2,8,'settled','running','original reopened detail')`,
		`INSERT INTO journal_entries(id,kind,task_id,text,request_id) VALUES(1,'note',7,'original settled note','n')`,
		`INSERT INTO notifications(id,event,task_id,title,url,session_id) VALUES(15,'settled',7,'legacy','/tasks/7',6)`,
		`UPDATE preferences SET default_connection_id=5, notify_events='["done","settled","needs_input","settled","ready","failed"]'`,
	)(t, pool)
}

func checkV0035DropSettled(t *testing.T, pool *sql.DB) {
	t.Helper()
	ctx := t.Context()
	for _, q := range []string{
		`SELECT count(*) = 1 FROM tasks WHERE id=7 AND state='done' AND finished_at='2026-11-01T00:00:00Z' AND acceptance_id=11 AND acceptance_revision=1`,
		`SELECT count(*) = 1 FROM tasks WHERE id=8 AND state='done' AND finished_at='2026-11-04T00:00:00Z' AND acceptance_id IS NULL AND acceptance_revision=2`,
		`SELECT count(*) = 0 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='tasks' AND column_name='settled_at'`,
		`SELECT count(*) = 1 FROM task_events WHERE id=1 AND task_id=7 AND from_state='running' AND to_state='done' AND detail='original settled detail'`,
		`SELECT count(*) = 1 FROM task_events WHERE id=2 AND task_id=8 AND from_state='done' AND to_state='running' AND detail='original reopened detail'`,
		`SELECT count(*) = 1 FROM journal_entries WHERE id=1 AND text='original settled note'`,
		`SELECT count(*) = 1 FROM notifications WHERE id=15 AND event='done' AND task_id=7 AND session_id=6`,
		`SELECT count(*) = 1 FROM preferences WHERE id=1 AND default_connection_id=5 AND notify_events='["done","needs_input","ready","failed"]'`,
		`SELECT count(*) = 1 FROM task_acceptances WHERE id=11 AND provenance='historical_settlement' AND evidence='` + v0035Evidence + `'`,
		`SELECT count(*) = 1 FROM acceptance_requests WHERE request_id='original' AND input='` + v0035Request + `'`,
	} {
		var ok bool
		if err := pool.QueryRowContext(ctx, q).Scan(&ok); err != nil || !ok {
			t.Errorf("%s: got %t, %v", q, ok, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO tasks(project_id,title,prompt,state,connection_id) VALUES(1,'T','p','settled',5)`,
		`INSERT INTO notifications(event,title,url) VALUES('settled','T','/tasks/7')`,
	} {
		_, err := pool.ExecContext(ctx, q)
		var state interface{ SQLState() string }
		if !errors.As(err, &state) || state.SQLState() != "23514" {
			t.Fatalf("%s: want CHECK violation, got %v", q, err)
		}
	}
}

func checkV0035EmptyPreferences(t *testing.T, pool *sql.DB) {
	t.Helper()
	ctx := t.Context()
	var events string
	if err := pool.QueryRowContext(ctx, `SELECT notify_events FROM preferences WHERE id=1`).Scan(&events); err != nil || events != "[]" {
		t.Fatalf("empty preferences: %s, %v", events, err)
	}
	if _, err := pool.ExecContext(ctx, `UPDATE preferences SET notify_events=DEFAULT WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	var defaultMatches bool
	if err := pool.QueryRowContext(ctx, `SELECT notify_events='["needs_input","failed","done"]' FROM preferences WHERE id=1`).Scan(&defaultMatches); err != nil || !defaultMatches {
		t.Fatalf("Postgres notification default: %v, %v", defaultMatches, err)
	}
}

func seedV0037ConnectionFacts(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`INSERT INTO harness_connections(id,machine_id,harness,identity,label) VALUES(42,1,'opencode','instance','Desk')`,
		`INSERT INTO projects(id,title) VALUES(1,'P')`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id,execution_config) VALUES(1,1,'T','p',42,'{"options":[{"id":"worktree","value":false}]}')`,
	)(t, pool)
}

func checkV0037ConnectionFacts(t *testing.T, pool *sql.DB) {
	wantPGRows(t, pool, `SELECT id || '|' || identity || '|' || label || '|' || COALESCE(last_known_facts,'NULL') FROM harness_connections WHERE id=42`, "42|instance|Desk|NULL")
	wantPGRows(t, pool, `SELECT connection_id || '|' || (execution_config->'options'->0->>'value') FROM tasks WHERE id=1`, "42|false")
}

func seedV0038ProjectIdentity(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`INSERT INTO harness_connections(id,machine_id,harness) VALUES (42,1,'opencode'),(43,1,'t3')`,
		`INSERT INTO projects(id,title,archived_at,archive_owner) VALUES
		 (1,'User archived','2026-11-01T00:00:00.000000Z','user'),
		 (2,'Harness archived','2026-11-02T00:00:00.000000Z','harness'),
		 (3,'Open',NULL,NULL),(4,'Another',NULL,NULL)`,
		`INSERT INTO project_bindings(id,project_id,connection_id,external_project_id,workspace,origin,active) VALUES
		 (1,1,42,'manual','/manual','manual',TRUE),(2,2,42,'imported','/imported','imported',TRUE),
		 (3,3,42,'path','/path','path',TRUE),(4,4,42,'remote','/remote','remote',TRUE),
		 (5,1,42,'manual','/old','path',FALSE)`,
		`INSERT INTO external_projects(connection_id,external_id,title,workspace,available,repo,repo_path,declined_at) VALUES
		 (42,'manual','M','/manual',TRUE,'Example.org/Org/RePo','.',NULL),
		 (42,'manual','M','/old',FALSE,'','',NULL),
		 (42,'imported','I','/imported',TRUE,'','',NULL),(42,'path','P','/path',TRUE,'','',NULL),
		 (42,'remote','R','/remote',TRUE,'','',NULL),
		 (42,'declined','D','/d',TRUE,'EXAMPLE.org/A%#B','Dir%#X','2026-11-01T00:00:00.000000Z'),
		 (42,'declined','D','/other',TRUE,'','', '2026-11-02T00:00:00.000000Z'),
		 (42,'second','D','/d2',TRUE,'EXAMPLE.org/A%#B','Dir%#X','2026-11-03T00:00:00.000000Z'),
		 (42,'pathless','D','',TRUE,'EXAMPLE.org/Pathless','.','2026-11-02T00:00:00.000000Z'),
		 (42,'unknown-subpath','D','/unknown',TRUE,'EXAMPLE.org/Unknown','','2026-11-02T00:00:00.000000Z'),
		 (43,'declined','D','/d',TRUE,'EXAMPLE.org/A%#B','Dir%#X','2026-11-01T00:00:00.000000Z')`,
		`INSERT INTO shared_paths(connection_id,harness_root,stage_root) VALUES(42,'/h','/s')`,
		`INSERT INTO tasks(id,project_id,title,prompt,connection_id) VALUES(1,1,'T','p',42)`,
		`INSERT INTO schedules(id,project_id,title,prompt,cron,tz,connection_id) VALUES(1,1,'S','p','0 0 * * *','UTC',42)`,
	)(t, pool)
}

func checkV0038ProjectIdentity(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT id || '|' || rule || '|' || CASE WHEN is_primary THEN 'primary' ELSE 'secondary' END
	 FROM project_bindings ORDER BY id`,
		"1|manual|primary", "2|new|primary", "3|local|primary", "4|remote|primary", "5|local|secondary")
	wantPGRows(t, pool, `SELECT external_id || '|' || workspace || '|' || resolution || '|' || resolution_rule
	 FROM external_projects WHERE external_id IN ('manual','imported','path','remote') ORDER BY external_id,workspace`,
		"imported|/imported|bound|existing", "manual|/manual|bound|existing", "manual|/old||", "path|/path|bound|existing", "remote|/remote|bound|existing")
	wantPGRows(t, pool, `SELECT repo || '|' || repo_path FROM external_projects WHERE workspace='/manual'`, "example.org/org/repo|.")
	wantPGRows(t, pool, `SELECT 'legacy' FROM external_projects WHERE workspace='/manual' AND file_host IS NULL
	 AND canonical_path='' AND checkout_key='' AND inode_hint='' AND evidence_at IS NULL AND evidence_source=''
	 AND resolution_reason='' AND candidates='[]'`, "legacy")
	wantPGRows(t, pool, `SELECT id || '' FROM projects WHERE archived_at = '2026-11-01T00:00:00.000000Z'
	 OR archived_at = '2026-11-02T00:00:00.000000Z' ORDER BY id`, "1", "2")
	wantPGRows(t, pool, `SELECT id || '' FROM projects WHERE archived_at IS NULL ORDER BY id`, "3", "4")
	wantPGRows(t, pool, `SELECT connection_id || '|' || identity_key || '|' ||
	 CASE declined_at WHEN '2026-11-01T00:00:00.000000Z' THEN '1' WHEN '2026-11-02T00:00:00.000000Z' THEN '2'
	 WHEN '2026-11-03T00:00:00.000000Z' THEN '3' ELSE '?' END
	 FROM workspace_declines ORDER BY connection_id,identity_key`,
		"42|external:42:declined|2", "42|external:42:pathless|2", "42|external:42:second|3",
		"42|external:42:unknown-subpath|2", "42|remote:example.org/a%25%23b#Dir%25%23X|3",
		"43|external:43:declined|1", "43|remote:example.org/a%25%23b#Dir%25%23X|1")

	wantPGRows(t, pool, `SELECT 'legacy' FROM information_schema.columns
	 WHERE table_schema=current_schema() AND (table_name,column_name) IN
	 (('projects','archive_owner'),('project_bindings','origin'),('external_projects','declined_at'))`)
	wantPGRows(t, pool, `SELECT 'legacy' WHERE to_regclass('shared_paths') IS NOT NULL OR to_regclass('project_binding_active') IS NOT NULL`)

	bindingsUnset := `SELECT 'task' FROM tasks WHERE id=1 AND binding_id IS NULL
	 UNION ALL SELECT 'schedule' FROM schedules WHERE id=1 AND binding_id IS NULL ORDER BY 1`
	wantPGRows(t, pool, bindingsUnset, "schedule", "task")
	seedV0032(
		`INSERT INTO project_bindings(id,project_id,connection_id,external_project_id,workspace) VALUES (6,1,42,'extra','/extra')`,
		`INSERT INTO project_bindings(id,project_id,connection_id,external_project_id,workspace,is_primary,active)
		 VALUES (7,1,42,'inactive','/inactive',TRUE,FALSE),(8,1,43,'extra','/extra',TRUE,TRUE)`,
		`UPDATE tasks SET binding_id=6 WHERE id=1`,
		`UPDATE schedules SET binding_id=6 WHERE id=1`,
	)(t, pool)
	wantPGRows(t, pool, `SELECT id || '' FROM project_bindings WHERE project_id=1 AND connection_id=42 AND active ORDER BY id`, "1", "6")
	wantPGRows(t, pool, `SELECT rule FROM project_bindings WHERE id=6 AND NOT is_primary`, "manual")

	for why, q := range map[string]string{
		"second active primary":       `UPDATE project_bindings SET is_primary=TRUE WHERE id=6`,
		"duplicate active workspace":  `INSERT INTO project_bindings(id,project_id,connection_id,external_project_id,workspace) VALUES (9,2,42,'extra','/extra')`,
		"unknown file host":           `UPDATE external_projects SET file_host=999 WHERE workspace='/manual'`,
		"candidates must be an array": `UPDATE external_projects SET candidates='{}' WHERE workspace='/manual'`,
		"invalid dismissal pair":      `INSERT INTO project_merge_dismissals(project_id,other_id) VALUES (2,1)`,
		"invalid task binding":        `UPDATE tasks SET binding_id=999 WHERE id=1`,
		"invalid schedule binding":    `UPDATE schedules SET binding_id=999 WHERE id=1`,
	} {
		if _, err := pool.ExecContext(t.Context(), q); err == nil {
			t.Errorf("%s: %s accepted", why, q)
		}
	}

	seedV0032(`DELETE FROM project_bindings WHERE id=6`)(t, pool)
	wantPGRows(t, pool, bindingsUnset, "schedule", "task")
}

func checkV0039ObservationProducers(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT CAST(count(*) AS TEXT) FROM observation_producers`, "0")
	wantPGRows(t, pool, `SELECT CAST(count(*) AS TEXT) FROM observation_dispositions`, "0")
	for _, q := range []string{
		`INSERT INTO machines (id, label) VALUES (2, 'Worker')`,
		`INSERT INTO observation_producers (machine_id, producer, active, cursor) VALUES (2, 'old', false, 1)`,
		`INSERT INTO observation_producers (machine_id, producer) VALUES (2, 'current')`,
		`INSERT INTO observation_dispositions (machine_id, producer, cursor, code, lost) VALUES (2, 'old', 1, 'invalid_record', '0')`,
	} {
		if _, err := pool.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO observation_producers (machine_id, producer) VALUES (2, 'second-current')`,
		`INSERT INTO observation_dispositions (machine_id, producer, cursor, code, lost) VALUES (1, 'old', 1, 'invalid_record', '0')`,
	} {
		if _, err := pool.ExecContext(context.Background(), q); err == nil {
			t.Fatalf("expected constraint failure: %s", q)
		}
	}
	q := `DELETE FROM machines WHERE id=2`
	if _, err := pool.ExecContext(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	wantPGRows(t, pool, `SELECT CAST(count(*) AS TEXT) FROM observation_producers`, "0")
	wantPGRows(t, pool, `SELECT CAST(count(*) AS TEXT) FROM observation_dispositions`, "0")
}

// v0063StartAtSeed matches SQLite's: a user's one-shot start on a tree
// member with past attempts, a cron-spawned task not launched yet and a
// finished task.
var v0063StartAtSeed = []string{
	`INSERT INTO projects(id,title) VALUES(4,'P')`,
	`INSERT INTO harness_connections(id,machine_id,harness) VALUES(4,1,'t3')`,
	`INSERT INTO session_identities(id,connection_id,external_id) VALUES(5,4,'sess')`,
	`INSERT INTO task_trees(id,title) VALUES(1,'tree')`,
	`INSERT INTO schedules(id,project_id,title,prompt,cron,tz,connection_id) VALUES(1,4,'S','p','*/5 * * * *','UTC',4)`,
	`INSERT INTO tasks(id,project_id,title,prompt,state,tree_id,session_id,launch_attempt,schedule_id,start_at,start_tz,connection_id) VALUES
	 (6,4,'One-shot','p','backlog',1,5,2,NULL,'2026-12-01T09:30:00Z','Asia/Kolkata',4),
	 (7,4,'Spawned','p','backlog',NULL,NULL,0,1,'2026-12-01T10:00:00Z','UTC',4),
	 (8,4,'Needle done','p','done',NULL,NULL,1,NULL,NULL,NULL,4)`,
	`INSERT INTO schedule_runs(schedule_id,fire_at,outcome,task_id) VALUES(1,'2026-12-01T10:00:00Z','started',7)`,
}

func checkV0063DropStartAt(t *testing.T, pool *sql.DB) {
	t.Helper()
	wantPGRows(t, pool, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'tasks' AND column_name IN ('start_at', 'start_tz')`, "0")
	wantPGRows(t, pool, `SELECT count(*)::text FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'tasks_due_start_idx'`, "0")
	wantPGRows(t, pool, `SELECT count(*)::text FROM pg_constraint WHERE conname = 'tasks_start_pair'`, "0")
	// Only the user's one-shot start is noted; the spawned task still launches.
	wantPGRows(t, pool, `SELECT concat_ws('|', task_id, tree_id, source_session_id, attempt, text) FROM journal_entries WHERE kind='event' AND event_type='task_event'`,
		"6|1|5|2|One-shot starts were removed: this task no longer starts at 2026-12-01 09:30 UTC. Start it manually.")
	wantPGRows(t, pool, `SELECT concat_ws('|', id, state, launch_attempt, COALESCE(schedule_id::text, 'NULL')) FROM tasks ORDER BY id`,
		"6|backlog|2|NULL", "7|backlog|0|1", "8|done|1|NULL")
}

func checkV0069AgentQuestions(t *testing.T, pool *sql.DB) {
	t.Helper()
	seedV0032(
		`INSERT INTO agent_claims(id,task_id,launch_attempt,actor) VALUES(1,6,0,'agent')`,
		`INSERT INTO agent_questions(task_id,claim_id,request_id,digest,question,asked_by) VALUES(6,1,'a','d','Which?','agent')`,
	)(t, pool)
	for _, q := range []string{
		`INSERT INTO agent_questions(task_id,claim_id,request_id,digest,question,asked_by) VALUES(6,1,'b','d','Second?','agent')`,
		`INSERT INTO agent_questions(task_id,claim_id,request_id,digest,question,asked_by,closed_at) VALUES(6,1,'a','d','Again?','agent',now())`,
		`INSERT INTO agent_questions(task_id,claim_id,request_id,digest,question,asked_by,closed_at) VALUES(6,1,'c','d','Who?','robot',now())`,
		`UPDATE agent_questions SET closed_at=now(), close_reason='expired'`,
		`UPDATE agent_questions SET answer='x', answered_by='robot', answered_at=now()`,
	} {
		if _, err := pool.Exec(q); err == nil {
			t.Fatalf("accepted %s", q)
		}
	}
	seedV0032(
		`UPDATE agent_questions SET answer='Yes', answered_by='user', answered_at=now()`,
		`INSERT INTO agent_questions(task_id,claim_id,request_id,digest,question,options,asked_by) VALUES(6,1,'b','d','Next?','["A","B"]','user')`,
	)(t, pool)
	wantPGRows(t, pool, `SELECT concat_ws('|', request_id, options, COALESCE(answer, 'null')) FROM agent_questions ORDER BY id`, `a|[]|Yes`, `b|["A","B"]|null`)
	seedV0032(`DELETE FROM tasks WHERE id=6`)(t, pool)
	wantPGRows(t, pool, `SELECT count(*)::text FROM agent_questions`, "0")
}
