package db

import "github.com/flexdinesh/stage/server/internal/db/backfill"

// TeamsCutoverError stops migration 0088, the one-time Teams v1
// reconciliation (docs/storage.md "Teams cutover"): rows the default team
// mapping could not scope, by check and count (never row contents). The
// migration rolls back, so the database is unchanged at schema 0087 and
// startup fails; match it with errors.As.
type TeamsCutoverError = backfill.CutoverError
