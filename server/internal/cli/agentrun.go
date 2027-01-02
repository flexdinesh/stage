package cli

import (
	"context"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenttools"
)

// runTaskDiscard is `task discard-run ID` (ADR 0029).
func runTaskDiscard(ctx context.Context, c *cmd, rest []string) error {
	caller := c.sessionFlags("caller")
	var noStop bool
	var prompt string
	var attempt int
	c.fs.BoolVar(&noStop, "no-stop", false, "leave an active session running (default: stop it first)")
	c.fs.StringVar(&prompt, "prompt", "", "replace the prompt for the next run (- = stdin)")
	c.fs.IntVar(&attempt, "attempt", 0, "the attempt to discard (default: the task's current attempt)")
	if err := c.parse(rest); err != nil {
		return err
	}
	id, err := c.oneID()
	if err != nil {
		return err
	}
	ca, err := caller()
	if err != nil {
		return err
	}
	a := agenttools.DiscardRunArgs{CallerArgs: agenttools.CallerArgs{CallerSession: ca}, TaskID: id, Attempt: attempt, Stop: new(!noStop)}
	if c.set("prompt") {
		if prompt == "-" {
			b, err := io.ReadAll(c.env.Stdin)
			if err != nil {
				return err
			}
			prompt = string(b)
		}
		if strings.TrimSpace(prompt) == "" {
			return Usagef("task discard-run: --prompt must not be empty")
		}
		a.Prompt = &prompt
	}
	res, err := c.ops().DiscardRun(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) {
		if res.Replayed {
			Warn(w, "Task %d's run was already discarded", id)
			return
		}
		Success(w, "Discarded task %d's run; back to backlog. Start it to run attempt %d", id, res.Task.LaunchAttempt+1)
	})
}
