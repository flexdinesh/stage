package serve_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/db/store"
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
// once, but never dispatches an unattended schedule fire written by a
// legacy path: it has no recorded authorizer, so it waits for a member
// who can start it to confirm it (ADR 0033 "Automation", #899).
func TestRolloutTeamsClaimResumesWorkOnce(t *testing.T) {
	sharedClaimResumesWorkOnce(t, serve.RunTeams, false)
}

// Only a Teams v1 server runs the one-time Teams reconciliation: a legacy
// boot leaves it pending; the first Teams boot maps accounts written by
// legacy paths after the migration onto the default team; later boots, on
// either path, never recreate a membership removed since.
func TestRolloutTeamsStartupReconcilesOnce(t *testing.T) {
	short := isolate(t)
	c := cfg(t, t.TempDir(), "unix:"+filepath.Join(short, "r.sock"))
	boot := func(run runFunc) {
		t.Helper()
		i := startRun(t, run, c, newT3(), quiet())
		if err := i.stop(t); err != nil {
			t.Fatal(err)
		}
	}
	onDisk := func(fn func(*db.Store, store.Team)) {
		t.Helper()
		disk, err := sqlite.Open(t.Context(), filepath.Join(c.DataDir, sqlite.DBFile))
		if err != nil {
			t.Fatal(err)
		}
		defer disk.Close()
		s := db.NewStore(disk)
		var team store.Team
		if err := s.ReadAccess(t.Context(), func(r store.Access) error {
			team, err = r.DefaultTeam(t.Context())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		fn(s, team)
	}
	membership := func(s *db.Store, team, user int64) (store.TeamMembership, *time.Time) {
		t.Helper()
		var m store.TeamMembership
		var at *time.Time
		if err := s.ReadAccess(t.Context(), func(r store.Access) error {
			var err error
			if m, err = r.Membership(t.Context(), team, user); err != nil && !errors.Is(err, db.ErrNotFound) {
				return err
			}
			at, err = r.TeamsReconciledAt(t.Context())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return m, at
	}

	boot(serve.Run)
	onDisk(func(s *db.Store, team store.Team) {
		if _, at := membership(s, team.ID, db.DefaultUser); at != nil {
			t.Fatalf("legacy boot reconciled at %v", at)
		}
	})
	// A legacy account write after the migration.
	legacyWrite, err := sqlite.Open(t.Context(), filepath.Join(c.DataDir, sqlite.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacyWrite.Exec(`INSERT INTO users(id, display_name, email, email_key, role) VALUES (7, 'Ada', 'ada@example.test', 'ada@example.test', 'admin')`); err != nil {
		t.Fatal(err)
	}
	legacyWrite.Close()

	boot(serve.RunTeams)
	onDisk(func(s *db.Store, team store.Team) {
		m, at := membership(s, team.ID, 7)
		if at == nil || m.Role != store.TeamAdmin || m.Status != store.MembershipActive {
			t.Fatalf("Teams boot: membership %+v, marker %v", m, at)
		}
		if err := s.WriteAccess(t.Context(), func(r store.Access) error {
			_, err := r.PutMembership(t.Context(), store.TeamMembership{TeamID: team.ID, UserID: 7, Role: store.TeamAdmin, Status: store.MembershipRemoved}, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	})
	for _, run := range []runFunc{serve.RunTeams, serve.Run} {
		boot(run)
		onDisk(func(s *db.Store, team store.Team) {
			if m, _ := membership(s, team.ID, 7); m.Status != store.MembershipRemoved {
				t.Fatalf("a later boot recreated a removed membership: %+v", m)
			}
		})
	}
}
