//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

// Two processes starting the same database at 0087 apply the Teams cutover
// once: goose's session locker serializes them, the second finds 0088
// applied, and the mapping and its marker commit once.
func TestTeamsCutoverConcurrentStartups(t *testing.T) {
	ctx := context.Background()
	url := freshURL(t)
	pools := make([]*sql.DB, 4)
	for i := range pools {
		pool, err := sql.Open("pgx", url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Close() })
		pools[i] = pool
	}
	if err := MigrateTo(ctx, pools[0], backfill.TeamsCutover.Version-1); err != nil {
		t.Fatal(err)
	}
	seedV0032(`INSERT INTO users(id, display_name, email, email_key) VALUES (8, 'Bob', 'bob@example.test', 'bob@example.test')`)(t, pools[0])
	start := make(chan struct{})
	errs := make([]error, len(pools))
	var wg sync.WaitGroup
	for i, pool := range pools {
		wg.Go(func() {
			<-start
			errs[i] = Migrate(ctx, pool)
		})
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("startup %d: %v", i, err)
		}
	}
	wantTeamRows(t, pools[0], `SELECT count(*) FROM goose_db_version WHERE version_id = 88`, "1")
	wantTeamRows(t, pools[0], `SELECT user_id, role, status, generation FROM team_memberships ORDER BY user_id`, "1|admin|active|1", "8|member|active|1")
	wantTeamRows(t, pools[0], `SELECT CASE WHEN reconciled_at IS NULL THEN 'unset' ELSE 'set' END FROM installation_teams`, "set")
}
