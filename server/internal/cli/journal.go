package cli

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/capabilities/journal"
	"github.com/flexdinesh/stage/server/internal/capability"
)

// runJournal is `stage task journal` and `stage tree journal` (kind): the
// journal capability's commands for one owner.
func runJournal(ctx context.Context, env Env, kind string, args []string) error {
	return journal.RunOwned(ctx, func(name string) *capability.Command { return newCmd(env, name).Command }, kind, args)
}
