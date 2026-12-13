package serve_test

import (
	"path/filepath"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/serve"
)

// The schema before shared access (migration 0040).
const preSharedSchema = 39

// assertProjectRoundTrip creates a project on the instance and reads it back.
func assertProjectRoundTrip(t *testing.T, i *inst, title string) {
	t.Helper()
	c := clientFor(i.ready.Listeners[0])
	created, err := c.CreateProject(t.Context(), title)
	if err != nil {
		t.Fatalf("create project on %s: %v", i.ready.Teams(), err)
	}
	got, err := c.Project(t.Context(), created.ID)
	if err != nil || got.Title != title {
		t.Fatalf("read project on %s = %+v, %v", i.ready.Teams(), got, err)
	}
}

// The public entry point always composes the legacy behavior.
func TestRolloutPublicRunSelectsLegacy(t *testing.T) {
	short := isolate(t)
	i := start(t, cfg(t, t.TempDir(), "unix:"+filepath.Join(short, "l.sock")), newT3())
	if i.ready.Teams().Enabled() {
		t.Fatalf("serve.Run selected %s", i.ready.Teams())
	}
	assertProjectRoundTrip(t, i, "Legacy work")
}

// Selections are per server: a legacy and a Teams v1 server in one process
// keep their own, with no shared state between them.
func TestRolloutSimultaneousSelectionsStayIndependent(t *testing.T) {
	short := isolate(t)
	legacy := start(t, cfg(t, t.TempDir(), "unix:"+filepath.Join(short, "a.sock")), newT3())
	teams := startRun(t, serve.RunTeams, cfg(t, t.TempDir(), "unix:"+filepath.Join(short, "b.sock")), newT3(), quiet())
	again := start(t, cfg(t, t.TempDir(), "unix:"+filepath.Join(short, "c.sock")), newT3())
	if legacy.ready.Teams().Enabled() || again.ready.Teams().Enabled() {
		t.Fatalf("legacy servers selected %s and %s", legacy.ready.Teams(), again.ready.Teams())
	}
	if !teams.ready.Teams().Enabled() {
		t.Fatalf("RunTeams selected %s", teams.ready.Teams())
	}
	for _, i := range []*inst{legacy, teams, again} {
		assertProjectRoundTrip(t, i, "Work on "+i.ready.Teams().String())
	}
	if legacy.ready.Meta.InstanceID == teams.ready.Meta.InstanceID {
		t.Fatal("servers share an instance")
	}
}

// A database from before shared access migrates and keeps serving its work
// on the legacy path, before and after the migration. The internal Teams v1
// selection changes nothing yet.
func TestRolloutSeededDatabaseBootsLegacy(t *testing.T) {
	for _, tc := range []struct {
		name  string
		run   runFunc
		teams bool
	}{
		{"legacy", serve.Run, false},
		{"teams", serve.RunTeams, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			short := isolate(t)
			data := t.TempDir()
			pool := seedDB(t, data, preSharedSchema)
			if _, err := pool.Exec(`INSERT INTO projects (id, title) VALUES (1, 'Before shared access')`); err != nil {
				t.Fatal(err)
			}
			c := cfg(t, data, "unix:"+filepath.Join(short, "s.sock"))
			for boot := range 2 {
				i := startRun(t, tc.run, c, newT3(), quiet())
				if i.ready.Teams().Enabled() != tc.teams {
					t.Fatalf("boot %d selected %s", boot, i.ready.Teams())
				}
				if v := version(t, pool); v != sqlite.MaxVersion() {
					t.Fatalf("boot %d schema %d, want %d", boot, v, sqlite.MaxVersion())
				}
				h := health(t, i.ready.Listeners[0])
				if h.SharedAccess || h.SetupPending {
					t.Fatalf("boot %d left personal mode: %+v", boot, h)
				}
				got, err := clientFor(i.ready.Listeners[0]).Project(t.Context(), 1)
				if err != nil || got.Title != "Before shared access" {
					t.Fatalf("boot %d seeded project = %+v, %v", boot, got, err)
				}
				assertProjectRoundTrip(t, i, "After migration")
				if err := i.stop(t); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// The internal Teams v1 selection keeps shared boot: pending denial, the
// reissue path and refusal of an explicit false setting.
func TestRolloutTeamsKeepsSharedBoot(t *testing.T) {
	short := isolate(t)
	c := cfg(t, filepath.Join(short, "data"), "unix:"+filepath.Join(short, "shared.sock"))
	sharedDataNeverStartsPersonalRuntime(t, serve.RunTeams, c)
}

// The internal Teams v1 selection keeps one claim and resumes paused work
// once.
func TestRolloutTeamsClaimResumesWorkOnce(t *testing.T) {
	sharedClaimResumesWorkOnce(t, serve.RunTeams)
}
