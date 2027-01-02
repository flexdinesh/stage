package notify

import (
	"context"
	"crypto/rand"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
)

const help = `stage notify: tell the user something now, without waiting

Usage:
  stage notify user TEXT|- [--task ID] [--request-id KEY]
                                      a notification on the user's devices; the task does not change

Rare: only what the user asked to be told or would want to be interrupted for.
To get an answer: stage ask user. Progress goes in the journal, and finishing a
task already notifies.

TEXT is plain text, at most 500 characters, never a secret; - reads stdin. Only
the session working on the task can notify, 3 times in 10 minutes and 20 in a
day. Without --task: the task your session works. Reuse a KEY only to retry the
same message (default: a new one). Takes --caller-connection ID
--caller-session ID. Global flags (--url, --json, --human, --team): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "")
	c := cli(strings.TrimSpace("notify " + v))
	switch v {
	case "user":
		var a UserArgs
		var task int64
		caller := c.SessionFlags("caller")
		c.Flags.Int64Var(&task, "task", 0, "the task (default: the one your session works)")
		c.Flags.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: generated once)")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return capability.Usagef("notify user: want one TEXT (quote it), or - for stdin")
		}
		a.Text, a.TaskID = pos[0], capability.IfGiven(c, "task", task)
		if a.Text == "-" {
			text, err := c.ReadStdin()
			if err != nil {
				return err
			}
			a.Text = *text
		}
		if a.RequestID == "" {
			a.RequestID = rand.Text()
		}
		if a.CallerSession, err = caller(); err != nil {
			return err
		}
		res, err := User(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			if res.Notified {
				capability.Success(w, "Notified the user")
			} else {
				capability.Warn(w, "%s", res.Message)
			}
		})
	case "":
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		return capability.Usagef("notify: want user")
	}
	return capability.Missingf("notify %s: unknown", v)
}
