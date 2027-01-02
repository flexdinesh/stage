package context

import (
	"context"
	"fmt"
	"io"

	"github.com/flexdinesh/stage/server/internal/capability"
)

const help = `stage context: your session, project and task, and what a Stage link names

Usage:
  stage context [show] [--cwd DIR]    your session and how it was found, its project, task, tree and
                                      launch attempt, and whether that attempt can request secrets
  stage context read REF              the task, tree, schedule, note, project, journal entry or session
                                      that REF names: a Stage link or a markdown link to one, a
                                      harness's own session link, or #TASK_ID
  stage context read --target-connection ID --target-session ID
                                      a session by its connection and external id

stage show REF is short for context read REF.

show takes --caller-connection ID --caller-session ID. Without them it reads
STAGE_CALLER_SESSION, then your harness's session variable. --cwd never picks a
project.

Without a verb: show. Global flags (--url, --json, --team; read also --human):
stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "show")
	if v != "show" {
		return capability.Missingf("context %s: unknown", v)
	}
	c := cli("context show")
	var a capability.CallerArgs
	caller := c.SessionFlags("caller")
	c.Flags.StringVar(&a.Cwd, "cwd", "", "working directory")
	pos, err := c.Parse(rest)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return capability.Usagef("context show: unexpected %q (read a link with context read REF)", pos[0])
	}
	if a.CallerSession, err = caller(); err != nil {
		return err
	}
	res, err := Show(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) { printShow(w, res) })
}

func printShow(w io.Writer, c ShowOut) {
	session := ""
	if c.Session != nil {
		session = fmt.Sprintf("%s (connection %d)", c.Session.ExternalSessionID, c.Session.ConnectionID)
		if c.SessionSource != "" {
			session += ", from " + c.SessionSource
		}
	} else if c.CallerWarning != "" {
		session = "- (" + c.CallerWarning + ")"
	}
	fmt.Fprintf(w, "session  %s\ncwd      %s\napi      %s\n", capability.OrDash(&session), capability.OrDash(&c.Cwd), c.APIURL)
	if c.Project != nil {
		fmt.Fprintf(w, "project  %d %s (from %s)\n", c.Project.ID, c.Project.Title, c.ProjectSource)
	} else {
		fmt.Fprintf(w, "project  - (%s)\n", c.ProjectError)
	}
	if c.BindingID != nil {
		fmt.Fprintf(w, "binding  %d\n", *c.BindingID)
	}
	if c.WorkspaceID != "" {
		fmt.Fprintf(w, "workspace %s\n", c.WorkspaceID)
	}
	if c.TreeID != nil {
		fmt.Fprintf(w, "tree     %d %s\n", *c.TreeID, capability.OrDash(c.TreeTitle))
	}
	if c.CallerTaskID != nil {
		fmt.Fprintf(w, "task     %d\n", *c.CallerTaskID)
	}
	if c.LaunchAttempt > 0 {
		fmt.Fprintf(w, "attempt  %d, secret requests available: %t\n", c.LaunchAttempt, c.SecretRequestsAvailable)
		if c.SecretRequestsReason != "" {
			fmt.Fprintln(w, c.SecretRequestsReason)
		}
	}
	if c.Machines != "" {
		fmt.Fprintf(w, "machines %s\n", c.Machines)
	}
}
