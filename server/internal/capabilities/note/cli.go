package note

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage note: markdown and checklists kept for the user

A line "- [ ] step" is a box the user ticks in Stage. Nothing runs a note, and
it never holds a task back.

Usage:
  stage note list [--status open|archived|all] [--project P] [--task ID] [--q TEXT] [--unticked]
  stage note show ID [--raw]          its text and numbered checklist; --raw: the markdown only
  stage note create --title T [--body TEXT|-] [--body-file F|-] [--project ID] [--task ID] [--pin]
                 [--visibility team|private]
  stage note append ID TEXT|- | --body-file F
                                      add markdown at the end
  stage note edit ID [--title T] [--replace OLD --with NEW]... [--project ID | --no-project]
                 [--task ID | --no-task]
                                      each OLD must be in the note exactly once
  stage note edit ID --body TEXT|- | --body-file F --revision N
                                      replace the whole text you read at revision N (note show)
  stage note tick|untick ID ITEM...   by item number from note show
  stage note pin|unpin ID             keep it at the top of the list, or stop
  stage note archive|restore ID       put it away, or bring it back
  stage note delete ID                for good

- as TEXT or F reads stdin. ls, add and rm are short for list, create and delete.
Without a verb: list. Global flags (--url, --json, --human, --team): stage help.
`

// writer is the API for a note write. A note records whether a person or an
// agent changed it last, and a personal server takes a plain request for the
// person's: from an agent's session, send it as the agent's.
func writer(ctx context.Context, c *capability.Command) (*capability.API, error) {
	api := c.API()
	caller, err := api.ActionCaller(ctx, capability.CallerArgs{})
	if err != nil {
		return nil, err
	}
	if caller.Agent {
		api.Client = api.Client.AsToolTransport()
	}
	return api, nil
}

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	c := cli("note " + v)
	// write runs a change to the note named by the only positional arg.
	write := func(pos []string, change func(api *capability.API, id int64) (contract.Note, error)) error {
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		api, err := writer(ctx, c)
		if err != nil {
			return err
		}
		n, err := change(api, id)
		if err != nil {
			return err
		}
		return c.Out(n, func(w io.Writer) { Print(w, n) })
	}
	switch v {
	case "list", "ls":
		var a ListArgs
		var task int64
		c.Flags.StringVar(&a.Status, "status", "", "open|archived|all (default open)")
		c.Flags.StringVar(&a.Project, "project", "", "project")
		c.Flags.Int64Var(&task, "task", 0, "only notes linked to this task id")
		c.Flags.StringVar(&a.Q, "q", "", "text in the title or body")
		c.Flags.BoolVar(&a.Unticked, "unticked", false, "only notes with unticked items")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) > 0 {
			return capability.Usagef("note list: unexpected %q (search with --q)", pos[0])
		}
		a.Task = capability.IfGiven(c, "task", task)
		res, err := List(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printRows(w, res) })
	case "show", "get":
		var raw bool
		c.Flags.BoolVar(&raw, "raw", false, "the markdown only")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		n, err := Show(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(n, func(w io.Writer) {
			if raw {
				fmt.Fprintln(w, n.Body)
				return
			}
			Print(w, n)
		})
	case "create", "add", "new":
		var a CreateArgs
		var project, task int64
		c.Flags.StringVar(&a.Title, "title", "", "note title")
		body := c.BodyFlags()
		c.Flags.Int64Var(&project, "project", 0, "project id (default: the task's, or none)")
		c.Flags.Int64Var(&task, "task", 0, "link to a task id")
		c.Flags.BoolVar(&a.Pinned, "pin", false, "keep it at the top of the list")
		c.Flags.StringVar(&a.Visibility, "visibility", "", "team|private")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if strings.TrimSpace(a.Title) == "" || len(pos) > 0 {
			return capability.Usagef("note create: want --title, and the text with --body or --body-file")
		}
		text, err := body()
		if err != nil {
			return err
		}
		if text != nil {
			a.Body = *text
		}
		a.ProjectID, a.TaskID = capability.IfGiven(c, "project", project), capability.IfGiven(c, "task", task)
		api, err := writer(ctx, c)
		if err != nil {
			return err
		}
		n, err := Create(ctx, api, a)
		if err != nil {
			return err
		}
		return c.Out(n, func(w io.Writer) { Print(w, n) })
	case "append":
		body := c.BodyFlags()
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		text, err := body()
		if err != nil {
			return err
		}
		if text == nil && len(pos) == 2 {
			if text = &pos[1]; *text == "-" {
				if text, err = c.ReadStdin(); err != nil {
					return err
				}
			}
			pos = pos[:1]
		}
		if text == nil || strings.TrimSpace(*text) == "" {
			return capability.Usagef("note append: want ID and the markdown to add (TEXT, - or --body-file)")
		}
		return write(pos, func(api *capability.API, id int64) (contract.Note, error) {
			return Edit(ctx, api, EditArgs{ID: id, Append: *text})
		})
	case "edit", "update":
		return runEdit(ctx, c, rest, write)
	case "tick", "untick":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) < 2 {
			return capability.Usagef("note %s: want ID and item numbers from note show", v)
		}
		var items []int
		for _, arg := range pos[1:] {
			n, err := capability.ParseID(arg)
			if err != nil {
				return err
			}
			items = append(items, int(n))
		}
		return write(pos[:1], func(api *capability.API, id int64) (contract.Note, error) {
			return Tick(ctx, api, TickArgs{ID: id, Items: items, Done: v == "tick"})
		})
	case "pin", "unpin", "archive", "restore", "unarchive":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		return write(pos, func(api *capability.API, id int64) (contract.Note, error) {
			on := v == "pin" || v == "archive"
			if v == "pin" || v == "unpin" {
				return Edit(ctx, api, EditArgs{ID: id, Pinned: &on})
			}
			return Archive(ctx, api, ArchiveArgs{ID: id, Archived: &on})
		})
	case "delete", "rm":
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		api, err := writer(ctx, c)
		if err != nil {
			return err
		}
		res, err := Delete(ctx, api, IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { capability.Success(w, "Deleted note %d", id) })
	}
	return capability.Missingf("note %s: unknown", v)
}

func runEdit(ctx context.Context, c *capability.Command, args []string, write func([]string, func(*capability.API, int64) (contract.Note, error)) error) error {
	var title string
	var replace, with capability.Texts
	var project, task, revision int64
	var noProject, noTask bool
	c.Flags.StringVar(&title, "title", "", "note title")
	c.Flags.Var(&replace, "replace", "exact text to replace, in the note once (repeatable, each with --with)")
	c.Flags.Var(&with, "with", "the text to put in its place (\"\" removes it)")
	body := c.BodyFlags()
	c.Flags.Int64Var(&revision, "revision", 0, "the revision you read; required with --body")
	c.Flags.Int64Var(&project, "project", 0, "move to project id")
	c.Flags.BoolVar(&noProject, "no-project", false, "take it out of its project")
	c.Flags.Int64Var(&task, "task", 0, "link to task id")
	c.Flags.BoolVar(&noTask, "no-task", false, "unlink its task")
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	if len(replace) != len(with) {
		return capability.Usagef("note edit: every --replace needs its --with")
	}
	text, err := body()
	if err != nil {
		return err
	}
	if text != nil && !c.Given("revision") {
		return capability.Usagef("note edit: --body replaces the whole text: add --revision from note show, or change part of it with --replace and --with")
	}
	a := EditArgs{Title: capability.IfGiven(c, "title", title), Body: text, Revision: capability.IfGiven(c, "revision", revision)}
	for i := range replace {
		a.Edits = append(a.Edits, contract.NoteEdit{Old: replace[i], New: with[i]})
	}
	if a.ProjectID, err = clearableID(c, "project", project, noProject); err != nil {
		return err
	}
	if a.TaskID, err = clearableID(c, "task", task, noTask); err != nil {
		return err
	}
	if a.Title == nil && a.Body == nil && len(a.Edits) == 0 && !a.ProjectID.Set && !a.TaskID.Set {
		return capability.Usagef("note edit: want --title, --replace with --with, --body, --project, --no-project, --task or --no-task")
	}
	return write(pos, func(api *capability.API, id int64) (contract.Note, error) {
		a.ID = id
		return Edit(ctx, api, a)
	})
}

// clearableID is --NAME ID, --no-NAME (null) or neither.
func clearableID(c *capability.Command, name string, id int64, none bool) (contract.Optional[int64], error) {
	switch {
	case none && c.Given(name):
		return contract.Optional[int64]{}, capability.Usagef("%s: choose --%s or --no-%s", c.Flags.Name(), name, name)
	case none:
		return contract.Optional[int64]{Set: true, Null: true}, nil
	case c.Given(name):
		return contract.Optional[int64]{Set: true, V: id}, nil
	}
	return contract.Optional[int64]{}, nil
}

func progress(n contract.NoteSummary) string {
	if len(n.Items) == 0 {
		return "-"
	}
	return fmt.Sprintf("%d of %d", len(n.Items)-n.Unticked, len(n.Items))
}

func printRows(w io.Writer, res ListOut) {
	if len(res.Notes) == 0 {
		fmt.Fprintln(w, "no notes")
		return
	}
	capability.Table(w, "ID\tSTATUS\tTICKED\tTASK\tPROJECT\tUPDATED\tTITLE", func(tw io.Writer) {
		for _, n := range res.Notes {
			status, task := "open", "-"
			switch {
			case n.ArchivedAt != nil:
				status = "archived"
			case n.Pinned:
				status = "pinned"
			}
			if n.TaskID != nil {
				task = fmt.Sprintf("#%d", *n.TaskID)
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", n.ID, status, progress(n), task, capability.OrDash(n.ProjectTitle), capability.Time(&n.UpdatedAt), n.Title)
		}
	})
}

// Print prints a note's text with its checklist items numbered, the
// numbers `note tick` takes.
func Print(w io.Writer, n contract.Note) {
	fmt.Fprintf(w, "note %d  %s\n", n.ID, n.Title)
	capability.PrintStageLink(w, n.StageLink)
	meta := []string{"project " + capability.OrDash(n.ProjectTitle)}
	if n.TaskID != nil {
		meta = append(meta, fmt.Sprintf("task #%d %s", *n.TaskID, capability.OrDash(n.TaskTitle)))
	}
	if n.Pinned {
		meta = append(meta, "pinned")
	}
	if n.ArchivedAt != nil {
		meta = append(meta, "archived "+capability.Time(n.ArchivedAt))
	}
	if len(n.Items) > 0 {
		meta = append(meta, progress(n.NoteSummary)+" ticked")
	}
	meta = append(meta, fmt.Sprintf("revision %d by %s %s", n.Revision, n.UpdatedBy, capability.Time(&n.UpdatedAt)))
	fmt.Fprintf(w, "  %s\n", strings.Join(meta, "; "))
	if n.Body == "" {
		return
	}
	numbers := map[int]int{}
	for _, it := range n.Items {
		numbers[it.Line] = it.N
	}
	fmt.Fprintln(w)
	for i, line := range strings.Split(n.Body, "\n") {
		number := ""
		if v, ok := numbers[i+1]; ok {
			number = fmt.Sprint(v)
		}
		if len(n.Items) > 0 {
			line = fmt.Sprintf("%3s  %s", number, line)
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}
