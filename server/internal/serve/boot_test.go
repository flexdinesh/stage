package serve_test

import (
	"path/filepath"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
)

// The schema before shared access (migration 0040).
const preSharedSchema = 39

// assertProjectRoundTrip creates a project on the instance and reads it back.
func assertProjectRoundTrip(t *testing.T, i *inst, title string) {
	t.Helper()
	c := clientFor(i.ready.Listeners[0])
	created, err := c.CreateProject(t.Context(), title)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	got, err := c.Project(t.Context(), created.ID)
	if err != nil || got.Title != title {
		t.Fatalf("read project = %+v, %v", got, err)
	}
}

// A database from before shared access migrates through the Teams cutover
// and keeps serving its work in personal mode, before and after a restart.
func TestSeededDatabaseBootsPersonal(t *testing.T) {
	short := isolate(t)
	data := t.TempDir()
	pool := seedDB(t, data, preSharedSchema)
	if _, err := pool.Exec(`INSERT INTO projects (id, title) VALUES (1, 'Before shared access')`); err != nil {
		t.Fatal(err)
	}
	c := cfg(t, data, "unix:"+filepath.Join(short, "s.sock"))
	for boot := range 2 {
		i := start(t, c, newT3())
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
}
