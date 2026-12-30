//go:build postgres

package postgres

import (
	"context"
	"testing"
)

// The default team backfill seeds once: run again over an installation
// whose memberships changed since, it changes nothing.
func TestDefaultTeamBackfillSeedsOnce(t *testing.T) {
	ctx := context.Background()
	pool := freshDB(t)
	if err := MigrateTo(ctx, pool, MaxVersion()); err != nil {
		t.Fatal(err)
	}
	seedV0032(
		`UPDATE team_memberships SET status = 'removed', generation = 2 WHERE user_id = 1`,
		`INSERT INTO users(id, display_name, email, email_key) VALUES (5, 'Late', 'late@example.test', 'late@example.test')`,
	)(t, pool)
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := runDefaultTeam(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	wantTeamRows(t, pool, `SELECT (SELECT count(*) FROM teams), (SELECT count(*) FROM team_memberships),
		(SELECT status FROM team_memberships WHERE user_id = 1)`, "1|1|removed")
}
