package schema

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

func TestMaxVersionIncludesBackfills(t *testing.T) {
	steps := []backfill.Step{{Version: 2}, {Version: 4}}
	if got := maxVersion(3, steps); got != 4 {
		t.Fatalf("latest migration is a backfill: got %d, want 4", got)
	}
	if got := maxVersion(5, steps); got != 5 {
		t.Fatalf("latest migration is SQL: got %d, want 5", got)
	}
}
