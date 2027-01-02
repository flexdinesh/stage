package snippet

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage snippet: saved prompt text, global or for one project

A person inserts a snippet into a task prompt or journal entry by typing / in
Stage.

Usage:
  stage snippet list
  stage snippet show ID
  stage snippet create --name N --body TEXT|- | --body-file F  [--project ID]
                                      without --project it is global
  stage snippet edit ID [--name N] [--body TEXT|- | --body-file F] [--project ID | --no-project]
  stage snippet delete ID             for good

- as TEXT or F reads stdin. ls, add and rm are short for list, create and delete.
Without a verb: list. Global flags (--url, --json, --human, --team): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	c := cli("snippet " + v)
	print := func(s contract.Snippet, err error) error {
		if err != nil {
			return err
		}
		return c.Out(s, func(w io.Writer) {
			fmt.Fprintf(w, "snippet %d  %s\n  %s\n\n%s\n", s.ID, s.Name, scope(s), strings.TrimRight(s.Body, "\n"))
		})
	}
	switch v {
	case "list", "ls":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) > 0 {
			return capability.Usagef("snippet list: unexpected %q", pos[0])
		}
		res, err := List(ctx, c.API(), struct{}{})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printRows(w, res) })
	case "show", "get":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		return print(Show(ctx, c.API(), IDArgs{ID: id}))
	case "create", "add", "new":
		var a CreateArgs
		var project int64
		c.Flags.StringVar(&a.Name, "name", "", "unique name")
		body := c.BodyFlags()
		c.Flags.Int64Var(&project, "project", 0, "only for this project id (default: global)")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		text, err := body()
		if err != nil {
			return err
		}
		if strings.TrimSpace(a.Name) == "" || text == nil || len(pos) > 0 {
			return capability.Usagef("snippet create: want --name, and the text with --body or --body-file")
		}
		a.Body, a.ProjectID = *text, capability.IfGiven(c, "project", project)
		return print(Create(ctx, c.API(), a))
	case "edit", "update":
		var name string
		var project int64
		var noProject bool
		c.Flags.StringVar(&name, "name", "", "unique name")
		body := c.BodyFlags()
		c.Flags.Int64Var(&project, "project", 0, "only for this project id")
		c.Flags.BoolVar(&noProject, "no-project", false, "make it global")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		a := EditArgs{ID: id, Name: capability.IfGiven(c, "name", name)}
		if a.Body, err = body(); err != nil {
			return err
		}
		if a.ProjectID, err = c.ClearableID("project", project, noProject); err != nil {
			return err
		}
		if a.Name == nil && a.Body == nil && !a.ProjectID.Set {
			return capability.Usagef("snippet edit: want --name, --body, --body-file, --project or --no-project")
		}
		return print(Edit(ctx, c.API(), a))
	case "delete", "rm":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		res, err := Delete(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { capability.Success(w, "Deleted snippet %d", id) })
	}
	return capability.Missingf("snippet %s: unknown", v)
}

func scope(s contract.Snippet) string {
	if s.ProjectID == nil {
		return "global"
	}
	return fmt.Sprintf("project %d", *s.ProjectID)
}

func printRows(w io.Writer, res ListOut) {
	if len(res.Snippets) == 0 {
		fmt.Fprintln(w, "no snippets")
		return
	}
	capability.Table(w, "ID\tSCOPE\tUPDATED\tNAME", func(tw io.Writer) {
		for _, s := range res.Snippets {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", s.ID, scope(s), capability.Time(&s.UpdatedAt), s.Name)
		}
	})
}
