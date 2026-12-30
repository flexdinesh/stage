// Package sqlitetest holds SQLite test fixtures that need raw SQL (the
// storage boundary keeps SQL in the adapters).
package sqlitetest

import (
	"context"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
)

// SeedT3Connection inserts T3 connection 1 on the local machine (unpaired,
// identity unstamped), as every install before migration 0032 had, scoped
// to the local machine's registration team as the Teams cutover (0088)
// leaves it. d must be at the head schema.
func SeedT3Connection(t testing.TB, d *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, `INSERT INTO harness_connections (id, machine_id, harness, stable_identity) VALUES (1, 1, 't3', true)`); err != nil {
		t.Fatalf("seed t3 connection: %v", err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO connection_scopes (connection_id, machine_id, team_id) SELECT 1, 1, team_id FROM machine_registrations WHERE machine_id = 1`); err != nil {
		t.Fatalf("seed t3 connection scope: %v", err)
	}
}
