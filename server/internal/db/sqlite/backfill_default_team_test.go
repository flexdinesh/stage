package sqlite

import (
	"context"
	"testing"
)

// The default team backfill seeds once: run again over an installation
// whose memberships changed since, it changes nothing.
func TestDefaultTeamBackfillSeedsOnce(t *testing.T) {
	ctx := context.Background()
	pool := openUnmigrated(t)
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(`UPDATE team_memberships SET status = 'removed', generation = 2 WHERE user_id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(`INSERT INTO users(id, display_name, email, email_key) VALUES (5, 'Late', 'late@example.test', 'late@example.test')`); err != nil {
		t.Fatal(err)
	}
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
	var teams, members int
	var status string
	if err := pool.QueryRow(`SELECT (SELECT count(*) FROM teams), (SELECT count(*) FROM team_memberships),
		(SELECT status FROM team_memberships WHERE user_id = 1)`).Scan(&teams, &members, &status); err != nil {
		t.Fatal(err)
	}
	if teams != 1 || members != 1 || status != "removed" {
		t.Fatalf("rerun changed the default team: %d teams, %d memberships, user 1 %s", teams, members, status)
	}
}
