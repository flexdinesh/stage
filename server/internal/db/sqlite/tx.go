package sqlite

import "github.com/flexdinesh/stage/server/internal/db/store"

// tx is the store.Tx over a runner: a deferred query_only transaction (Read)
// or a BEGIN IMMEDIATE one (Write). Each repository embeds the runner.
type tx struct{ r *runner }

func newTx(r *runner) *tx { return &tx{r} }

var _ store.Tx = (*tx)(nil)
