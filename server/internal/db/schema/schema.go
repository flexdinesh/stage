// Package schema reports the schema supported by this build without opening a database.
package schema

import (
	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/sqlite/migrations"
)

// MaxVersion includes SQL migrations and shared Go backfills. Every build
// embeds the SQLite catalog. Migration parity tests enforce a common head.
func MaxVersion() int64 {
	return maxVersion(migrations.MaxVersion(), backfill.Steps)
}

func maxVersion(highest int64, steps []backfill.Step) int64 {
	for _, step := range steps {
		highest = max(highest, step.Version)
	}
	return highest
}
