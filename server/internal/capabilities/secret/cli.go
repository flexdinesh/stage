package secret

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
)

const help = `stage secret: let a program use a private value you never see

From the session Stage launched for a task, and only when stage context reports
support. The owner gives the value and approves the command in Stage. Every
field here is public: never pass a value.

Usage:
  stage secret request --request-id UUID --key LABEL --purpose TEXT
                 [--dir DIR -- EXECUTABLE [ARG...]]
                                      ask for it; with the command, one approval
                                      covers both. Reuse the UUID only for
                                      identical retries
  stage secret run --ref REF --dir DIR -- EXECUTABLE [ARG...]
                                      propose the command for a ready ref
  stage secret status --ref REF [--wait-seconds 0..25]
                                      ref, state and expiry only

The task and attempt are your session's. --task ID and --attempt N name them,
--caller-connection ID --caller-session ID the session.
stage task request-secret|run-with-secret|secret-status ID --attempt N are the
same commands for a named task.
Exit 0: the state was read, also of a denied or failed request.
Global flags (--url, --json, --team): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "")
	switch v {
	case "request", "run", "status":
		return command(ctx, cli("secret "+v), v, rest, false)
	case "":
		if _, err := cli("secret").Parse(rest); errors.Is(err, flag.ErrHelp) {
			return err
		}
	}
	// What was typed may be a secret: never repeat it.
	return capability.Missingf("secret: want request, run or status")
}

// RunTask is `stage task request-secret|run-with-secret|secret-status ID
// --attempt N`.
func RunTask(ctx context.Context, c *capability.Command, verb string, args []string) error {
	return command(ctx, c, map[string]string{
		"request-secret": "request", "run-with-secret": "run", "secret-status": "status",
	}[verb], args, true)
}

// command runs verb. named: the positional argument is the task, and the
// attempt is required.
func command(ctx context.Context, c *capability.Command, verb string, args []string, named bool) error {
	var scope Scope
	var task int64
	var attempt, wait int
	var request client.SecretRequest
	var dir, ref string
	caller := c.SessionFlags("caller")
	c.Flags.IntVar(&attempt, "attempt", 0, "current launch attempt")
	if !named {
		c.Flags.Int64Var(&task, "task", 0, "the session's task")
	}
	if verb == "request" {
		c.Flags.StringVar(&request.RequestID, "request-id", "", "UUID for identical retries")
		c.Flags.StringVar(&request.Key, "key", "", "public label")
		c.Flags.StringVar(&request.Purpose, "purpose", "", "public purpose")
	} else {
		c.Flags.StringVar(&ref, "ref", "", "request reference")
	}
	if verb == "status" {
		c.Flags.IntVar(&wait, "wait-seconds", 0, "wait up to 25 seconds")
	} else {
		c.Flags.StringVar(&dir, "dir", "", "absolute working directory")
	}
	// Take an exact argument vector before parsing Stage flags. Never
	// reinterpret consumer flags, expand paths or replace invalid UTF-8.
	for _, arg := range args {
		if !utf8.ValidString(arg) {
			return capability.Usagef("expected UTF-8 arguments")
		}
	}
	var argv []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, argv = args[:i], args[i+1:]
		if verb == "status" || len(argv) == 0 {
			return capability.Usagef("unexpected or empty command")
		}
	}
	pos, err := c.Parse(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return capability.Usagef("invalid flags for %s", c.Flags.Name())
	}
	human := c.Flags.Lookup("human")
	person := human != nil && human.Value.String() == "true"
	scope.Attempt = capability.IfGiven(c, "attempt", attempt)
	if named {
		id, err := c.OneID(pos)
		if err != nil || attempt < 1 || person {
			return capability.Usagef("supply task ID and --attempt N as the current agent")
		}
		scope.TaskID = &id
	} else {
		scope.TaskID = capability.IfGiven(c, "task", task)
		if len(pos) > 0 || person || scope.TaskID != nil && task < 1 || scope.Attempt != nil && attempt < 1 {
			return capability.Usagef("supply flags only, as the current agent, with a positive --task and --attempt if any")
		}
	}
	if scope.CallerSession, err = caller(); err != nil {
		return err
	}
	if verb != "request" && ref == "" {
		return capability.Usagef("supply --ref UUID")
	}
	if argv != nil || c.Given("dir") || verb == "run" {
		if dir == "" || len(argv) == 0 {
			return capability.Usagef("supply --dir DIR -- EXECUTABLE [ARG...] together")
		}
		request.Command = &client.SecretCommand{Executable: argv[0], Args: argv[1:], Dir: dir}
	}
	var status client.SecretStatus
	switch verb {
	case "request":
		if request.RequestID == "" || request.Key == "" || request.Purpose == "" {
			return capability.Usagef("supply --request-id UUID, --key and --purpose")
		}
		status, err = Request(ctx, c.API(), RequestArgs{Scope: scope, SecretRequest: request})
	case "run":
		status, err = Run(ctx, c.API(), RunArgs{Scope: scope, Ref: ref, Command: *request.Command})
	case "status":
		status, err = Status(ctx, c.API(), StatusArgs{Scope: scope, Ref: ref, WaitSeconds: wait})
	}
	if err != nil {
		return err
	}
	return c.Out(status, func(w io.Writer) {
		fmt.Fprintf(w, "%s  %s  expires %s\n", status.Ref, status.State, status.Expires.Format(time.RFC3339))
	})
}
