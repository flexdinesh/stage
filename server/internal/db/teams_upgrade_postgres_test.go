//go:build postgres

package db

import (
	"context"
	"database/sql"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/postgres"
	"github.com/flexdinesh/stage/server/internal/db/postgres/pgtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func TestTeamsUpgradePostgres(t *testing.T) {
	checkTeamsUpgrade(t, func(t *testing.T) teamsUpgradeDB {
		url := pgtest.DatabaseURL(t, pgtest.CreateDatabase(t, pgtest.Locale))
		pool, err := sql.Open("pgx", url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Close() })
		if err := postgres.MigrateTo(t.Context(), pool, 79); err != nil {
			t.Fatal(err)
		}
		return teamsUpgradeDB{
			pool:    pool,
			migrate: func(v int64) error { return postgres.MigrateTo(context.Background(), pool, v) },
			head:    postgres.MaxVersion(),
			engine: func() store.Engine {
				engine, err := postgres.Open(t.Context(), url, postgres.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { engine.Close() })
				return engine
			},
		}
	})
}
