package cli

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/capabilities/journal"
)

// runJournal is `stage task journal` and `stage tree journal` (kind): the
// journal capability's commands for one owner.
func runJournal(ctx context.Context, env Env, kind string, args []string) error {
	return journal.RunOwned(ctx, env.command, kind, args)
}
