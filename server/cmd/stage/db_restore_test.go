package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/instance"
	"github.com/flexdinesh/stage/server/internal/rollout"
)

// Restore a snapshot with shared accounts and credentials, taken before
// the attribution migration.
const restoredVersion = 43

const restoreEmail = "restore@example.test"
const restorePassword = "lavender opens winter shutters"

type restoredAccessFixture struct {
	state       store.InstallationAccess
	project     db.Project
	machine     db.MachineGrant
	invite      string
	reset       string
	credentials []restoredCredential
}

// restoredCredential is a session token the backup holds, with its audience.
type restoredCredential struct {
	token    string
	audience store.SessionAudience
}

// seedRestoredWorker stores a joined worker as a Stage at restoredVersion
// did (the machine, its redeemed pairing code and its token), in SQL: the
// current store writes columns that schema does not have yet.
func seedRestoredWorker(t *testing.T, exec func(query string, args ...any) error) db.MachineGrant {
	t.Helper()
	const secret = "restoredworkersecret"
	sum := sha256.Sum256([]byte(secret))
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO machines(id,label,created_by_user_id,last_seen_at,version) VALUES(2,'Restored worker',1,'2026-11-01T00:00:00.000000Z','test-worker')`, nil},
		{`INSERT INTO pairing_codes(secret_hash,label,created_by_user_id,expires_at,redeemed_at,machine_id) VALUES($1,'Restored worker',1,'2026-11-01T00:10:00.000000Z','2026-11-01T00:00:00.000000Z',2)`, []any{sum[:]}},
		{`INSERT INTO machine_tokens(id,machine_id,secret_hash) VALUES(1,2,$1)`, []any{sum[:]}},
	} {
		if err := exec(q.query, q.args...); err != nil {
			t.Fatalf("%s: %v", q.query, err)
		}
	}
	return db.MachineGrant{MachineID: 2, Label: "Restored worker", Token: db.MachineTokenPrefix + "1_" + secret}
}

// restoredVerifier is a password verifier for restorePassword, derived by
// the current account service on a scratch database at the head: verifiers
// are self-contained, so a restored row can hold it.
func restoredVerifier(t *testing.T) string {
	t.Helper()
	ctx := t.Context()
	scratch, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), sqlite.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer scratch.Close()
	if err := sqlite.Migrate(ctx, scratch); err != nil {
		t.Fatal(err)
	}
	svc := auth.New(db.NewStore(scratch), "https://stage.example.test", nil, rollout.Teams{})
	shared := true
	_, setup, err := svc.Start(ctx, &shared)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimSetup(ctx, restoreLinkToken(t, setup), restoreEmail, "Restored Owner", restorePassword); err != nil {
		t.Fatal(err)
	}
	var verifier string
	if err := scratch.QueryRowContext(ctx, `SELECT password_verifier FROM local_credentials`).Scan(&verifier); err != nil {
		t.Fatal(err)
	}
	return verifier
}

// restoredToken is an opaque credential in the account service's format
// (base64url of 32 random bytes) and the SHA-256 digest a row stores.
func restoredToken(t *testing.T) (string, []byte) {
	t.Helper()
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:]), sum[:]
}

// seedRestoredAccess stores a claimed shared installation as a Stage at
// restoredVersion did, in SQL: a project, user 1 claimed with a local password, a
// browser, CLI and agent session, an open invitation and an open owner
// reset. The current account store reads and writes columns that schema
// does not have yet.
func seedRestoredAccess(t *testing.T, engine store.Engine, exec func(query string, args ...any) error) restoredAccessFixture {
	t.Helper()
	project := db.Project{ID: 40, Title: "Project from backup"}
	if err := exec(`INSERT INTO projects(id, title) VALUES ($1, $2)`, project.ID, project.Title); err != nil {
		t.Fatal(err)
	}
	machine := seedRestoredWorker(t, exec)
	const created, expires = "2026-11-01T00:00:00.000000Z", "2099-01-01T00:00:00.000000Z"
	fixture := restoredAccessFixture{
		state: store.InstallationAccess{ID: "restored-installation", Mode: store.AccessClaimed}, project: project, machine: machine,
	}
	type row struct {
		query string
		args  []any
	}
	rows := []row{
		{`UPDATE users SET display_name = 'Restored Owner', email = $1, email_key = $1 WHERE id = 1`, []any{restoreEmail}},
		{`UPDATE installation_access SET installation_id = $1, mode = 'claimed', claimed_at = $2 WHERE id = 1`, []any{fixture.state.ID, created}},
		{`INSERT INTO identities(id, user_id, provider, subject) VALUES (50, 1, 'local', 'user:1')`, nil},
		{`INSERT INTO local_credentials(identity_id, password_verifier) VALUES (50, $1)`, []any{restoredVerifier(t)}},
	}
	_, setupDigest := restoredToken(t)
	rows = append(rows, row{`INSERT INTO auth_grants(token_digest, purpose, created_at, expires_at, consumed_at) VALUES ($1, 'setup', $2, $3, $2)`,
		[]any{setupDigest, created, expires}})
	for _, audience := range []store.SessionAudience{store.SessionBrowser, store.SessionCLI, store.SessionAgent} {
		token, digest := restoredToken(t)
		fixture.credentials = append(fixture.credentials, restoredCredential{token, audience})
		rows = append(rows, row{`INSERT INTO auth_sessions(token_digest, user_id, audience, created_at, expires_at) VALUES ($1, 1, $2, $3, $4)`,
			[]any{digest, string(audience), created, expires}})
	}
	var inviteDigest, resetDigest []byte
	fixture.invite, inviteDigest = restoredToken(t)
	fixture.reset, resetDigest = restoredToken(t)
	rows = append(rows,
		row{`INSERT INTO auth_grants(token_digest, purpose, issuer_user_id, email, email_key, created_at, expires_at)
			VALUES ($1, 'invite', 1, 'invited@example.test', 'invited@example.test', $2, $3)`, []any{inviteDigest, created, expires}},
		row{`INSERT INTO auth_grants(token_digest, purpose, target_user_id, created_at, expires_at) VALUES ($1, 'password_reset', 1, $2, $3)`,
			[]any{resetDigest, created, expires}},
	)
	for _, q := range rows {
		if err := exec(q.query, q.args...); err != nil {
			t.Fatalf("%s: %v", q.query, err)
		}
	}
	return fixture
}

func (fixture restoredAccessFixture) verify(t *testing.T, eng store.Engine, invalidated bool) {
	t.Helper()
	ctx := t.Context()
	database := db.NewStore(eng)
	state, err := database.ConfigureAccess(ctx, nil)
	if err != nil || state.ID != fixture.state.ID || state.Mode != store.AccessClaimed {
		t.Fatalf("restored installation: %+v %v", state, err)
	}
	project, err := database.GetProject(ctx, fixture.project.ID)
	if err != nil || project.Title != fixture.project.Title {
		t.Fatalf("restored project: %+v %v", project, err)
	}
	machine, err := database.AuthenticateMachine(ctx, fixture.machine.Token)
	if err != nil || machine != fixture.machine.MachineID {
		t.Fatalf("restored worker pairing: %d %v", machine, err)
	}
	svc := auth.New(database, "https://stage.example.test", nil, rollout.Teams{})
	for _, credential := range fixture.credentials {
		_, err := svc.Authenticate(ctx, credential.token, credential.audience, false)
		if !invalidated && err != nil || invalidated && !errors.Is(err, auth.ErrSession) {
			t.Fatalf("restored %s session: %v", credential.audience, err)
		}
	}
	_, err = svc.InspectGrant(ctx, fixture.invite, store.GrantInvite)
	if !invalidated && err != nil || invalidated && !errors.Is(err, auth.ErrInvite) {
		t.Fatalf("restored invitation: %v", err)
	}
	_, err = svc.InspectGrant(ctx, fixture.reset, store.GrantPasswordReset)
	if !invalidated && err != nil || invalidated && !errors.Is(err, auth.ErrReset) {
		t.Fatalf("restored reset: %v", err)
	}
	user, err := svc.SignIn(ctx, restoreEmail, restorePassword, netip.Addr{}, store.SessionBrowser)
	if err != nil || user.Account.ID != db.DefaultUser || user.Account.Role != store.RoleAdmin {
		t.Fatalf("restored admin sign-in: %v", err)
	}
	team, err := teamsOf(ctx, database)
	if err != nil || team.Role != store.TeamAdmin {
		t.Fatalf("restored owner's default team membership: %+v %v", team, err)
	}
}

// teamsOf is user 1's effective default team membership.
func teamsOf(ctx context.Context, database *db.Store) (store.TeamMembership, error) {
	var m store.TeamMembership
	err := database.ReadAccess(ctx, func(r store.Access) error {
		team, err := r.DefaultTeam(ctx)
		if err != nil {
			return err
		}
		m, err = r.ActiveMembership(ctx, team.ID, db.DefaultUser)
		return err
	})
	return m, err
}

func restoreLinkToken(t *testing.T, link auth.Link) string {
	t.Helper()
	_, token, ok := strings.Cut(link.URL(), "#token=")
	if !ok || token == "" {
		t.Fatal("missing token in account link")
	}
	return token
}

func TestDBInvalidateAccessSQLite(t *testing.T) {
	ctx := t.Context()
	source := t.TempDir()
	database, err := sqlite.Open(ctx, filepath.Join(source, sqlite.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := sqlite.MigrateTo(ctx, database, restoredVersion); err != nil {
		t.Fatal(err)
	}
	fixture := seedRestoredAccess(t, database, func(query string, args ...any) error {
		_, err := database.ExecContext(ctx, query, args...)
		return err
	})
	backup, err := sqlite.Backup(ctx, database, source, restoredVersion, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	restoredDir := t.TempDir()
	restoredPath := filepath.Join(restoredDir, sqlite.DBFile)
	if err := os.Rename(backup, restoredPath); err != nil {
		t.Fatal(err)
	}
	_, environ := env(t)
	environ = append(environ, "STAGE_DATA_DIR="+restoredDir)
	holder, err := instance.Lock(restoredDir)
	if err != nil {
		t.Fatal(err)
	}
	code, stderr := runMain(t, environ, "db", "invalidate-access")
	holder.Release()
	if code != 75 || !strings.Contains(stderr, "in use by another stage server") {
		t.Fatalf("held SQLite directory: %d %s", code, stderr)
	}
	if code, stderr := runMain(t, environ, "db", "invalidate-access"); code != 0 {
		t.Fatalf("invalidate restored SQLite access: %d %s", code, stderr)
	}
	backups, err := filepath.Glob(filepath.Join(restoredDir, sqlite.BackupsDir, "stage-schema*.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("pre-migration backups: %v %v", backups, err)
	}
	snapshot, err := sqlite.Open(ctx, backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	if v, err := snapshot.Migrator().Current(ctx); err != nil || v != restoredVersion {
		t.Fatalf("backup schema: %d %v, want %d", v, err, restoredVersion)
	}
	restored, err := sqlite.Open(ctx, restoredPath)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	version, err := restored.Migrator().Current(ctx)
	if err != nil || version != restored.Migrator().Max() {
		t.Fatalf("restored schema version: %d %v", version, err)
	}
	fixture.verify(t, restored, true)
	// An ordinary startup migration of the same backup keeps credentials.
	if err := sqlite.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	fixture.verify(t, database, false)
}

func TestDBInvalidateAccessRefusesMissingOrNewerDatabase(t *testing.T) {
	_, environ := env(t)
	if code, stderr := runMain(t, environ, "db", "invalidate-access"); code != 78 || !strings.Contains(stderr, "Set STAGE_DATA_DIR") {
		t.Fatalf("ambient data directory: %d %s", code, stderr)
	}
	dir := t.TempDir()
	environ = append(environ, "STAGE_DATA_DIR="+dir)
	path := filepath.Join(dir, sqlite.DBFile)
	if code, stderr := runMain(t, environ, "db", "invalidate-access"); code != 78 || !strings.Contains(stderr, "Restore stage.db") {
		t.Fatalf("missing database: %d %s", code, stderr)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing database was created: %v", err)
	}
	database, err := sqlite.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrator().Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(t.Context(), "INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)", database.Migrator().Max()+1); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if code, stderr := runMain(t, environ, "db", "invalidate-access"); code != 78 || !strings.Contains(stderr, "is newer than this Stage") {
		t.Fatalf("newer database: %d %s", code, stderr)
	}
}
