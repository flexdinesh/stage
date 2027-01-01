package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
)

func runSecret(ctx context.Context, c *cmd, verb string, args []string) error {
	var scope agenttools.SecretScope
	var request client.SecretRequest
	var dir, ref string
	var wait int
	caller := c.sessionFlags("caller")
	c.fs.IntVar(&scope.Attempt, "attempt", 0, "current launch attempt")
	if verb == "request-secret" {
		c.fs.StringVar(&request.RequestID, "request-id", "", "UUID for identical retries")
		c.fs.StringVar(&request.Key, "key", "", "public label")
		c.fs.StringVar(&request.Purpose, "purpose", "", "public purpose")
	} else {
		c.fs.StringVar(&ref, "ref", "", "request reference")
	}
	if verb == "secret-status" {
		c.fs.IntVar(&wait, "wait-seconds", 0, "wait up to 25 seconds")
	} else {
		c.fs.StringVar(&dir, "dir", "", "absolute working directory")
	}
	// Take an exact argument vector before parsing Stage flags. Never
	// reinterpret consumer flags, expand paths or replace invalid UTF-8.
	for _, arg := range args {
		if !utf8.ValidString(arg) {
			return Usagef("expected UTF-8 arguments")
		}
	}
	var argv []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, argv = args[:i], args[i+1:]
		if verb == "secret-status" || len(argv) == 0 {
			return Usagef("unexpected or empty command")
		}
	}
	if err := c.parse(args); err != nil {
		if err == flag.ErrHelp {
			return err
		}
		return Usagef("invalid flags for task %s", verb)
	}
	var err error
	scope.TaskID, err = c.oneID()
	if err != nil || scope.Attempt < 1 || c.human {
		return Usagef("supply task ID and --attempt N as the current agent")
	}
	scope.CallerSession, err = caller()
	if err != nil {
		return err
	}
	if verb != "request-secret" && ref == "" {
		return Usagef("supply --ref UUID")
	}
	if argv != nil || c.set("dir") || verb == "run-with-secret" {
		if dir == "" || len(argv) == 0 {
			return Usagef("supply --dir DIR -- EXECUTABLE [ARG...] together")
		}
		request.Command = &client.SecretCommand{Executable: argv[0], Args: argv[1:], Dir: dir}
	}
	var status client.SecretStatus
	ops := c.ops()
	switch verb {
	case "request-secret":
		if request.RequestID == "" || request.Key == "" || request.Purpose == "" {
			return Usagef("supply --request-id UUID, --key and --purpose")
		}
		status, err = ops.RequestSecret(ctx, agenttools.RequestSecretArgs{SecretScope: scope, SecretRequest: request})
	case "run-with-secret":
		status, err = ops.RunWithSecret(ctx, agenttools.RunWithSecretArgs{SecretScope: scope, Ref: ref, Command: *request.Command})
	case "secret-status":
		status, err = ops.GetSecretRequest(ctx, agenttools.GetSecretRequestArgs{SecretScope: scope, Ref: ref, WaitSeconds: wait})
	}
	if err != nil {
		return err
	}
	return c.out(status, func(w io.Writer) {
		fmt.Fprintf(w, "%s  %s  expires %s\n", status.Ref, status.State, status.Expires.Format(time.RFC3339))
	})
}
