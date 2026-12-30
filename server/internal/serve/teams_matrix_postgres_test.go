//go:build postgres

package serve_test

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db/postgres/pgtest"
)

// The two-team acceptance matrix (#910) on a disposable Postgres database.
func TestPostgresTeamsMatrixAcrossTransports(t *testing.T) {
	rawURL := pgtest.DatabaseURL(t, pgtest.CreateDatabase(t, ""))
	teamsMatrixAcrossTransports(t, func(t *testing.T, dataDir string, listens ...string) config.Config {
		return pgConfig(t, dataDir, rawURL, listens...)
	})
}
