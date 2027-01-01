package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
)

// sudoWait is how long `stage sudo` waits by default: below the two minutes
// after which agent harnesses commonly end a command.
const sudoWait = 100 * time.Second

// runSudo is `stage sudo [flags] -- COMMAND [ARG...]` and `stage sudo
// status ID`. Its exit code is the command's. 3: not ended yet.
func runSudo(ctx context.Context, env Env, args []string) error {
	// The command is taken exactly, before any flag is read.
	var argv []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, argv = args[:i], args[i+1:]
	}
	c := newCmd(env, "sudo")
	caller := c.sessionFlags("caller")
	reason := c.fs.String("reason", "", "why, shown to the user")
	asMe := c.fs.Bool("as-me", false, "run as the user, not root")
	dir := c.fs.String("dir", "", "working directory")
	wait := c.fs.Duration("wait", sudoWait, "how long to wait for the result")
	if err := c.parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	ref, err := caller()
	if err != nil {
		return err
	}
	who := agenttools.CallerArgs{CallerSession: ref}
	ops := c.ops()
	var st client.ElevatedStatus
	switch {
	case len(argv) == 0 && len(c.pos) == 2 && c.pos[0] == "status":
		st, err = ops.GetElevated(ctx, agenttools.GetElevatedArgs{CallerArgs: who, ID: c.pos[1]})
	case len(argv) > 0 && len(c.pos) == 0:
		if argv[0] == "sudo" {
			return Usagef("sudo: leave out sudo, the command already runs as root (or use --as-me for a command that calls it)")
		}
		if *dir == "" {
			if *dir, err = os.Getwd(); err != nil {
				return err
			}
		}
		if *dir, err = filepath.Abs(*dir); err != nil {
			return err
		}
		st, err = ops.RequestElevated(ctx, agenttools.RequestElevatedArgs{CallerArgs: who, Command: argv, AsUser: *asMe, Dir: *dir, Reason: *reason})
	default:
		return Usagef("sudo: want [--reason TEXT] [--as-me] -- COMMAND [ARG...], or status ID")
	}
	for end := time.Now().Add(*wait); err == nil && !st.Ended() && ctx.Err() == nil; {
		left := time.Until(end)
		if left <= 0 {
			break
		}
		var next client.ElevatedStatus
		if next, err = ops.GetElevated(ctx, agenttools.GetElevatedArgs{CallerArgs: who, ID: st.ID, WaitSeconds: min(25, int(left/time.Second)+1)}); err == nil {
			st = next
		}
	}
	if err != nil {
		if st.ID != "" {
			return fmt.Errorf("%w (command %s: %s sudo status %s)", err, st.ID, env.CLIName(), st.ID)
		}
		return err
	}
	if err := c.out(st, func(w io.Writer) { printElevated(w, env.Stderr, env.CLIName(), st) }); err != nil {
		return err
	}
	switch {
	case !st.Ended():
		return errTimeout
	case st.ExitCode != nil && *st.ExitCode != 0:
		return ExitError{*st.ExitCode}
	case st.State != "succeeded":
		return ExitError{1}
	}
	return nil
}

// printElevated writes the command's output alone to w, so it can be piped
// like the command's own.
func printElevated(w, stage io.Writer, cli string, st client.ElevatedStatus) {
	if st.Output != "" {
		fmt.Fprintln(w, strings.TrimSuffix(st.Output, "\n"))
	}
	if st.State == "succeeded" {
		return
	}
	fmt.Fprintf(stage, "stage: %s\n", st.Message)
	if !st.Ended() {
		fmt.Fprintf(stage, "stage: command %s. End your turn if nothing else is left: Stage messages this session when it ends. Or wait: %s sudo status %s\n", st.ID, cli, st.ID)
	}
}
