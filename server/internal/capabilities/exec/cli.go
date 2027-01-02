package exec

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

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage exec: run one command the user approves

From a task's session, for a command that needs root, asks for a password or
needs the user's approval. Run ordinary commands in your own shell. The user
reads it in Stage, approves it, types the password there and answers what it
asks. Nothing runs without the approval, as root or not.

Usage:
  stage exec run [--root] [--machine ID|LABEL] [--reason TEXT] [--dir DIR] [--wait 100s] -- COMMAND [ARG...]
                                      as the user, with --root as root. Leave
                                      --root out for a program that calls sudo
                                      itself (brew, yay, a script). --machine:
                                      there, not on this session's machine
                                      (stage machine list), in its user's home
                                      unless --dir names a folder there
  stage exec status ID [--wait 100s]  state and output of such a command

Its output goes to stdout, everything else to stderr. Exits with the command's
code; 1: it did not run to its end; 3: not ended yet, Stage messages the
session when it ends.
stage sudo ... -- COMMAND is short for exec run --root, with --as-me for exec
run without it, and stage sudo status ID for exec status ID.
--caller-connection ID --caller-session ID name the session.
Global flags (--url, --json, --team): stage help.
`

// defaultWait is how long the CLI waits by default: below the two minutes
// after which agent harnesses commonly end a command.
const defaultWait = 100 * time.Second

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "")
	switch v {
	case "run":
		c := newCommand(cli("exec run"), "exec status")
		c.runFlags()
		root := c.Flags.Bool("root", false, "run as root, not as the user")
		pos, argv, err := c.parse(rest)
		switch {
		case err != nil:
			return err
		case len(argv) == 0 || len(pos) > 0:
			return capability.Usagef("exec run: want [--root] [--machine ID|LABEL] [--reason TEXT] -- COMMAND [ARG...]")
		case argv[0] == "sudo":
			return capability.Usagef("exec run: leave out sudo, --root runs the command as root")
		}
		return c.run(ctx, argv, *root)
	case "status":
		c := newCommand(cli("exec status"), "exec status")
		pos, argv, err := c.parse(rest)
		switch {
		case err != nil:
			return err
		case len(argv) > 0 || len(pos) != 1:
			return capability.Usagef("exec status: want one ID")
		}
		return c.showStatus(ctx, pos[0])
	case "":
		if _, err := cli("exec").Parse(rest); errors.Is(err, flag.ErrHelp) {
			return err
		}
		return capability.Usagef("exec: want run or status")
	}
	return capability.Missingf("exec %s: unknown", v)
}

// RunSudo is `stage sudo [flags] -- COMMAND [ARG...]` and `stage sudo
// status ID`: exec as root unless --as-me.
func RunSudo(ctx context.Context, cmd *capability.Command, args []string) error {
	c := newCommand(cmd, "sudo status")
	c.runFlags()
	asMe := c.Flags.Bool("as-me", false, "run as the user, not root")
	pos, argv, err := c.parse(args)
	switch {
	case err != nil:
		return err
	case len(argv) == 0 && len(pos) == 2 && pos[0] == "status":
		return c.showStatus(ctx, pos[1])
	case len(argv) == 0 || len(pos) > 0:
		return capability.Usagef("sudo: want [--machine ID|LABEL] [--reason TEXT] [--as-me] -- COMMAND [ARG...], or status ID")
	case argv[0] == "sudo":
		return capability.Usagef("sudo: leave out sudo, the command already runs as root (or use --as-me for a command that calls it)")
	}
	return c.run(ctx, argv, !*asMe)
}

// command is one CLI command on a command the user approves. Its exit code
// is that command's. 3: not ended yet.
type command struct {
	*capability.Command
	// again is the CLI command that reads the state later.
	again       string
	api         *capability.API
	who         capability.CallerArgs
	session     func() (*contract.SessionRef, error)
	reason, dir string
	machine     string
	wait        time.Duration
}

func newCommand(c *capability.Command, again string) *command {
	x := &command{Command: c, again: again, session: c.SessionFlags("caller")}
	c.Flags.DurationVar(&x.wait, "wait", defaultWait, "how long to wait for the result")
	return x
}

func (c *command) runFlags() {
	c.Flags.StringVar(&c.reason, "reason", "", "why, shown to the user")
	c.Flags.StringVar(&c.dir, "dir", "", "working directory")
	c.Flags.StringVar(&c.machine, "machine", "", "machine id or label to run on (default: this session's)")
}

// parse returns the positional args and the command after "--", which is
// taken exactly, before any flag is read.
func (c *command) parse(args []string) (pos, argv []string, err error) {
	if i := slices.Index(args, "--"); i >= 0 {
		args, argv = args[:i], args[i+1:]
	}
	if pos, err = c.Parse(args); err != nil {
		return nil, nil, err
	}
	c.api = c.API()
	c.who.CallerSession, err = c.session()
	return pos, argv, err
}

func (c *command) run(ctx context.Context, argv []string, root bool) error {
	a := RunArgs{CallerArgs: c.who, Command: argv, Root: root, Dir: c.dir, Reason: c.reason}
	if c.Given("machine") {
		// A folder here means nothing there.
		if a.Dir != "" && !filepath.IsAbs(a.Dir) {
			return capability.Usagef("%s: --dir must be an absolute path on that machine", c.Flags.Name())
		}
		id, err := c.api.MachineID(ctx, c.Flags.Name(), c.machine)
		if err != nil {
			return err
		}
		a.MachineID = &id
	} else {
		if a.Dir == "" {
			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			a.Dir = wd
		}
		dir, err := filepath.Abs(a.Dir)
		if err != nil {
			return err
		}
		a.Dir = dir
	}
	st, err := Run(ctx, c.api, a)
	return c.follow(ctx, st, err)
}

func (c *command) showStatus(ctx context.Context, id string) error {
	st, err := Status(ctx, c.api, StatusArgs{CallerArgs: c.who, ID: id})
	return c.follow(ctx, st, err)
}

// follow waits for st to end, prints it and returns its exit code.
func (c *command) follow(ctx context.Context, st client.ElevatedStatus, err error) error {
	for end := time.Now().Add(c.wait); err == nil && !st.Ended() && ctx.Err() == nil; {
		left := time.Until(end)
		if left <= 0 {
			break
		}
		var next client.ElevatedStatus
		if next, err = Status(ctx, c.api, StatusArgs{CallerArgs: c.who, ID: st.ID, WaitSeconds: min(25, int(left/time.Second)+1)}); err == nil {
			st = next
		}
	}
	if err != nil {
		if st.ID != "" {
			return fmt.Errorf("%w (command %s: %s %s %s)", err, st.ID, c.CLI, c.again, st.ID)
		}
		return err
	}
	if err := c.Out(st, func(w io.Writer) { c.print(w, st) }); err != nil {
		return err
	}
	switch {
	case !st.Ended():
		return capability.ExitError{Code: 3}
	case st.ExitCode != nil && *st.ExitCode != 0:
		return capability.ExitError{Code: *st.ExitCode}
	case st.State != "succeeded":
		return capability.ExitError{Code: 1}
	}
	return nil
}

// print writes the command's output alone to w, so it can be piped like the
// command's own.
func (c *command) print(w io.Writer, st client.ElevatedStatus) {
	if st.Output != "" {
		fmt.Fprintln(w, strings.TrimSuffix(st.Output, "\n"))
	}
	if st.State == "succeeded" {
		return
	}
	on := ""
	if st.MachineLabel != "" {
		on = st.MachineLabel + ": "
	}
	fmt.Fprintf(c.Stderr, "stage: %s%s\n", on, st.Message)
	if !st.Ended() {
		fmt.Fprintf(c.Stderr, "stage: command %s. End your turn if nothing else is left: Stage messages this session when it ends. Or wait: %s %s %s\n", st.ID, c.CLI, c.again, st.ID)
	}
}
