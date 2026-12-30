package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// textFlags collects repeated text values in order (a value may hold commas).
type textFlags []string

func (f *textFlags) String() string { return strings.Join(*f, ", ") }

func (f *textFlags) Set(v string) error {
	*f = append(*f, v)
	return nil
}

// noteOps are the ops for a note write. A note records whether a person or
// an agent changed it last, and a personal server takes a plain request for
// the person's: from an agent's session, send it as the agent's.
func (c *cmd) noteOps(ctx context.Context) (*agenttools.Ops, error) {
	ops := c.ops()
	caller, err := ops.ActionCaller(ctx, agenttools.CallerArgs{})
	if err != nil {
		return nil, err
	}
	if caller.Agent {
		ops.Client = ops.Client.AsToolTransport()
	}
	return ops, nil
}

// bodyFlags register --body and --body-file ("-" reads stdin in both) and
// return their text, nil when neither is given.
func (c *cmd) bodyFlags() func() (*string, error) {
	var body, file string
	c.fs.StringVar(&body, "body", "", "markdown (- = stdin)")
	c.fs.StringVar(&file, "body-file", "", "read the markdown from a file (- = stdin)")
	return func() (*string, error) {
		switch {
		case c.set("body") && c.set("body-file"):
			return nil, Usagef("%s: choose --body or --body-file", c.fs.Name())
		case c.set("body") && body != "-":
			return &body, nil
		case c.set("body") || file == "-":
			return c.stdinText()
		case c.set("body-file"):
			b, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			text := string(b)
			return &text, nil
		}
		return nil, nil
	}
}

func (c *cmd) stdinText() (*string, error) {
	b, err := io.ReadAll(c.env.Stdin)
	if err != nil {
		return nil, err
	}
	text := string(b)
	return &text, nil
}

func runNote(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	c := newCmd(env, "note "+v)
	// write runs a change to the note named by the only argument.
	write := func(change func(ops *agenttools.Ops, id int64) (contract.Note, error)) error {
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ops, err := c.noteOps(ctx)
		if err != nil {
			return err
		}
		n, err := change(ops, id)
		if err != nil {
			return err
		}
		return c.out(n, func(w io.Writer) { printNote(w, n) })
	}
	switch v {
	case "ls", "list":
		var a agenttools.ListNotesArgs
		var task int64
		c.fs.StringVar(&a.Status, "status", "", "open|archived|all (default open)")
		c.fs.StringVar(&a.Project, "project", "", "project")
		c.fs.Int64Var(&task, "task", 0, "only notes linked to this task id")
		c.fs.StringVar(&a.Q, "q", "", "text in the title or body")
		c.fs.BoolVar(&a.Unticked, "unticked", false, "only notes with unticked items")
		if err := c.parse(rest); err != nil {
			return err
		}
		if len(c.pos) > 0 {
			return Usagef("note ls: unexpected %q (search with --q)", c.pos[0])
		}
		a.Task = int64Flag(c, "task", task)
		res, err := c.ops().ListNotes(ctx, a)
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { printNoteRows(w, res) })
	case "show", "get":
		var raw bool
		c.fs.BoolVar(&raw, "raw", false, "the markdown only")
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		n, err := c.ops().GetNote(ctx, agenttools.NoteIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(n, func(w io.Writer) {
			if raw {
				fmt.Fprintln(w, n.Body)
				return
			}
			printNote(w, n)
		})
	case "add", "new", "create":
		var a agenttools.CreateNoteArgs
		var project, task int64
		c.fs.StringVar(&a.Title, "title", "", "note title")
		body := c.bodyFlags()
		c.fs.Int64Var(&project, "project", 0, "project id (default: the task's, or none)")
		c.fs.Int64Var(&task, "task", 0, "link to a task id")
		c.fs.BoolVar(&a.Pinned, "pin", false, "keep it at the top of the list")
		c.fs.StringVar(&a.Visibility, "visibility", "", "team|private")
		if err := c.parse(rest); err != nil {
			return err
		}
		if strings.TrimSpace(a.Title) == "" || len(c.pos) > 0 {
			return Usagef("note add: want --title, and the text with --body or --body-file")
		}
		text, err := body()
		if err != nil {
			return err
		}
		if text != nil {
			a.Body = *text
		}
		a.ProjectID, a.TaskID = int64Flag(c, "project", project), int64Flag(c, "task", task)
		ops, err := c.noteOps(ctx)
		if err != nil {
			return err
		}
		n, err := ops.CreateNote(ctx, a)
		if err != nil {
			return err
		}
		return c.out(n, func(w io.Writer) { printNote(w, n) })
	case "append":
		body := c.bodyFlags()
		if err := c.parse(rest); err != nil {
			return err
		}
		text, err := body()
		if err != nil {
			return err
		}
		if text == nil && len(c.pos) == 2 {
			if text = &c.pos[1]; *text == "-" {
				if text, err = c.stdinText(); err != nil {
					return err
				}
			}
			c.pos = c.pos[:1]
		}
		if text == nil || strings.TrimSpace(*text) == "" {
			return Usagef("note append: want ID and the markdown to add (TEXT, - or --body-file)")
		}
		return write(func(ops *agenttools.Ops, id int64) (contract.Note, error) {
			return ops.EditNote(ctx, agenttools.EditNoteArgs{ID: id, Append: *text})
		})
	case "edit", "update":
		return runNoteEdit(ctx, c, rest, write)
	case "tick", "untick":
		if err := c.parse(rest); err != nil {
			return err
		}
		if len(c.pos) < 2 {
			return Usagef("note %s: want ID and item numbers from note show", v)
		}
		var items []int
		for _, arg := range c.pos[1:] {
			n, err := parseID(arg)
			if err != nil {
				return err
			}
			items = append(items, int(n))
		}
		c.pos = c.pos[:1]
		return write(func(ops *agenttools.Ops, id int64) (contract.Note, error) {
			return ops.TickNoteItems(ctx, agenttools.TickNoteItemsArgs{ID: id, Items: items, Done: v == "tick"})
		})
	case "pin", "unpin", "archive", "restore", "unarchive":
		if err := c.parse(rest); err != nil {
			return err
		}
		return write(func(ops *agenttools.Ops, id int64) (contract.Note, error) {
			on := v == "pin" || v == "archive"
			if v == "pin" || v == "unpin" {
				return ops.EditNote(ctx, agenttools.EditNoteArgs{ID: id, Pinned: &on})
			}
			return ops.ArchiveNote(ctx, agenttools.ArchiveNoteArgs{ID: id, Archived: &on})
		})
	case "rm", "delete":
		if err := c.parse(rest); err != nil {
			return err
		}
		id, err := c.oneID()
		if err != nil {
			return err
		}
		ops, err := c.noteOps(ctx)
		if err != nil {
			return err
		}
		res, err := ops.DeleteNote(ctx, agenttools.NoteIDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.out(res, func(w io.Writer) { Success(w, "Deleted note %d", id) })
	}
	return missingf("note %s: unknown", v)
}

func runNoteEdit(ctx context.Context, c *cmd, args []string, write func(func(*agenttools.Ops, int64) (contract.Note, error)) error) error {
	var title string
	var replace, with textFlags
	var project, task, revision int64
	var noProject, noTask bool
	c.fs.StringVar(&title, "title", "", "note title")
	c.fs.Var(&replace, "replace", "exact text to replace, in the note once (repeatable, each with --with)")
	c.fs.Var(&with, "with", "the text to put in its place (\"\" removes it)")
	body := c.bodyFlags()
	c.fs.Int64Var(&revision, "revision", 0, "the revision you read; required with --body")
	c.fs.Int64Var(&project, "project", 0, "move to project id")
	c.fs.BoolVar(&noProject, "no-project", false, "take it out of its project")
	c.fs.Int64Var(&task, "task", 0, "link to task id")
	c.fs.BoolVar(&noTask, "no-task", false, "unlink its task")
	if err := c.parse(args); err != nil {
		return err
	}
	if len(replace) != len(with) {
		return Usagef("note edit: every --replace needs its --with")
	}
	text, err := body()
	if err != nil {
		return err
	}
	if text != nil && !c.set("revision") {
		return Usagef("note edit: --body replaces the whole text: add --revision from note show, or change part of it with --replace and --with")
	}
	a := agenttools.EditNoteArgs{Title: strFlag(c, "title", title), Body: text, Revision: int64Flag(c, "revision", revision)}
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
		return Usagef("note edit: want --title, --replace with --with, --body, --project, --no-project, --task or --no-task")
	}
	return write(func(ops *agenttools.Ops, id int64) (contract.Note, error) {
		a.ID = id
		return ops.EditNote(ctx, a)
	})
}

// clearableID is --NAME ID, --no-NAME (null) or neither.
func clearableID(c *cmd, name string, id int64, none bool) (contract.Optional[int64], error) {
	switch {
	case none && c.set(name):
		return contract.Optional[int64]{}, Usagef("%s: choose --%s or --no-%s", c.fs.Name(), name, name)
	case none:
		return contract.Optional[int64]{Set: true, Null: true}, nil
	case c.set(name):
		return contract.Optional[int64]{Set: true, V: id}, nil
	}
	return contract.Optional[int64]{}, nil
}

func noteProgress(n contract.NoteSummary) string {
	if len(n.Items) == 0 {
		return "-"
	}
	return fmt.Sprintf("%d of %d", len(n.Items)-n.Unticked, len(n.Items))
}

func printNoteRows(w io.Writer, res agenttools.NotesOut) {
	if len(res.Notes) == 0 {
		fmt.Fprintln(w, "no notes")
		return
	}
	table(w, "ID\tSTATUS\tTICKED\tTASK\tPROJECT\tUPDATED\tTITLE", func(tw io.Writer) {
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
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", n.ID, status, noteProgress(n), task, orDash(n.ProjectTitle), ts(&n.UpdatedAt), n.Title)
		}
	})
}

// printNote prints a note's text with its checklist items numbered, the
// numbers `note tick` takes.
func printNote(w io.Writer, n contract.Note) {
	fmt.Fprintf(w, "note %d  %s\n", n.ID, n.Title)
	printStageLink(w, n.StageLink)
	meta := []string{"project " + orDash(n.ProjectTitle)}
	if n.TaskID != nil {
		meta = append(meta, fmt.Sprintf("task #%d %s", *n.TaskID, orDash(n.TaskTitle)))
	}
	if n.Pinned {
		meta = append(meta, "pinned")
	}
	if n.ArchivedAt != nil {
		meta = append(meta, "archived "+ts(n.ArchivedAt))
	}
	if len(n.Items) > 0 {
		meta = append(meta, noteProgress(n.NoteSummary)+" ticked")
	}
	meta = append(meta, fmt.Sprintf("revision %d by %s %s", n.Revision, n.UpdatedBy, ts(&n.UpdatedAt)))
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
