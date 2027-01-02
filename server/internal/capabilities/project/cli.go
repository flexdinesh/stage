package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/contract"
)

const help = `stage project: projects, their workspaces and where to launch work

A project groups the workspaces (folders in a harness) that belong together.
project list shows each workspace with the --connection and --workspace-id a
task or schedule takes.

Usage:
  stage project list [--archived false|true|all]
  stage project show ID
  stage project create --title T      an empty project
  stage project edit ID [--title T] [--archived true|false]
  stage project events ID             merges, splits, moved and added workspaces
  stage project group list [--archived false|true|all]
  stage project group show ID         a project id, or the id of one merged into it
  stage project membership preview --connection ID --workspace-id ID [--project ID]
                                      what moving a workspace to a project changes; without
                                      --project: to a new project of its own
  stage project membership set (the same flags) --preview-token TOKEN
                                      do what the preview said
  stage project workspace sources --connection ID
                                      how the harness adds workspaces
  stage project workspace add --connection ID --source S [--input JSON|-] [--project ID]
                 [--request-id KEY] [--confirm]
                                      ask the harness to add one; the caller is
                                      --caller-connection and --caller-session, else your session

ls, add and get are short for list, create and show. stage workspaces VERB is
stage project workspace VERB.
Without a verb: list. Global flags (--url, --json, --human, --team): stage help.
`

// parts are the parts of a project with verbs of their own, each with the
// verb it runs without one ("": it needs one).
var parts = map[string]string{"group": "list", "membership": "", "workspace": "sources"}

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "list")
	if def, ok := parts[v]; ok {
		var sub string
		sub, rest = capability.Verb(rest, def)
		v += " " + sub
	}
	c := cli("project " + v)
	switch v {
	case "list", "ls":
		var a ListArgs
		c.Flags.StringVar(&a.Archived, "archived", "", "false|true|all (default false: active projects)")
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		res, err := List(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) { printList(w, res) })
	case "show", "get", "group show", "group get":
		id, err := parseID(c, rest)
		if err != nil {
			return err
		}
		if strings.HasPrefix(v, "group") {
			g, err := GroupShow(ctx, c.API(), GroupIDArgs{ID: id})
			if err != nil {
				return err
			}
			return c.Out(g, func(w io.Writer) { printProject(w, contract.ProjectSummary(g)) })
		}
		p, err := Show(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(p, func(w io.Writer) { printProject(w, p) })
	case "create", "add", "new":
		var a CreateArgs
		c.Flags.StringVar(&a.Title, "title", "", "project title")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) != 0 {
			return capability.Usagef("project create: takes --title, not an id")
		}
		p, err := Create(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(p, func(w io.Writer) { printProject(w, p) })
	case "edit", "update":
		var title, archived string
		c.Flags.StringVar(&title, "title", "", "project title")
		c.Flags.StringVar(&archived, "archived", "", "true archives, false unarchives (omitted keeps it)")
		id, err := parseID(c, rest)
		if err != nil {
			return err
		}
		a := EditArgs{ID: id, Title: capability.IfGiven(c, "title", title)}
		if c.Given("archived") {
			on, err := strconv.ParseBool(archived)
			if err != nil {
				return capability.Usagef("--archived: want true or false")
			}
			a.Archived = &on
		}
		p, err := Edit(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(p, func(w io.Writer) { printProject(w, p) })
	case "events":
		id, err := parseID(c, rest)
		if err != nil {
			return err
		}
		res, err := Events(ctx, c.API(), IDArgs{ID: id})
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			if len(res.Events) == 0 {
				fmt.Fprintln(w, "no events")
			}
			for _, e := range res.Events {
				fmt.Fprintf(w, "%s  %s  %s\n", capability.Time(&e.CreatedAt), e.Type, e.Text)
			}
		})
	case "group list", "group ls":
		var a GroupListArgs
		c.Flags.StringVar(&a.Archived, "archived", "", "false|true|all (default false: unarchived groups)")
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		res, err := GroupList(ctx, c.API(), a)
		if err != nil {
			return err
		}
		return c.Out(res, func(w io.Writer) {
			if len(res.Groups) == 0 {
				fmt.Fprintln(w, "no projects")
			}
			for _, g := range res.Groups {
				printProject(w, contract.ProjectSummary(g))
			}
		})
	case "membership preview", "membership set":
		return runMembership(ctx, c, v == "membership set", rest)
	case "workspace sources":
		return runWorkspaceSources(ctx, c, rest)
	case "workspace add":
		return runWorkspaceAdd(ctx, c, rest)
	case "workspaces":
		return capability.Usagef("projects workspaces was retired. Use projects ls for exact destinations or open Projects for workspace history.")
	case "merge", "split":
		return capability.Usagef("projects %s was retired. Use Projects to move or separate an exact workspace.", v)
	}
	return capability.Missingf("project %s: unknown", strings.TrimSpace(v))
}

// parseID parses args, which name one project.
func parseID(c *capability.Command, args []string) (int64, error) {
	pos, err := c.Parse(args)
	if err != nil {
		return 0, err
	}
	return c.OneID(pos)
}

func runMembership(ctx context.Context, c *capability.Command, apply bool, args []string) error {
	var a MembershipSetArgs
	var target int64
	c.Flags.Int64Var(&a.ConnectionID, "connection", 0, "the workspace's connection from project list")
	c.Flags.StringVar(&a.WorkspaceID, "workspace-id", "", "the exact workspace from project list")
	c.Flags.Int64Var(&target, "project", 0, "project to move it into (default: a new one of its own)")
	if apply {
		c.Flags.StringVar(&a.PreviewToken, "preview-token", "", "the token membership preview printed")
	}
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || a.ConnectionID <= 0 || a.WorkspaceID == "" || apply && a.PreviewToken == "" {
		want := "--connection ID --workspace-id ID"
		if apply {
			want += " --preview-token TOKEN (from project membership preview)"
		}
		return capability.Usagef("%s: want %s", c.Flags.Name(), want)
	}
	a.TargetProjectID = capability.IfGiven(c, "project", target)
	var res contract.GroupEdit
	if apply {
		res, err = MembershipSet(ctx, c.API(), a)
	} else {
		res, err = MembershipPreview(ctx, c.API(), a.MembershipArgs)
	}
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		to := fmt.Sprintf("a new project %q", res.NewTitle)
		if res.Target != nil {
			to = fmt.Sprintf("#%d %s", res.Target.ID, res.Target.Title)
		}
		move := fmt.Sprintf("%s %s from #%d %s to %s", res.Workspace.WorkspaceID, res.Workspace.Title, res.Source.ID, res.Source.Title, to)
		if res.Applied {
			capability.Success(w, "Moved %s", move)
			return
		}
		fmt.Fprintf(w, "Would move %s\n", move)
		if res.Blocked != nil {
			capability.Warn(w, "Blocked: %s", res.Blocked.Reason)
			return
		}
		fmt.Fprintf(w, "  preview token %s\n", res.PreviewToken)
	})
}

func runWorkspaceSources(ctx context.Context, c *capability.Command, args []string) error {
	var a WorkspaceSourcesArgs
	c.Flags.Int64Var(&a.ConnectionID, "connection", 0, "harness connection ID")
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || a.ConnectionID <= 0 {
		return capability.Usagef("project workspace sources: want --connection ID")
	}
	res, err := WorkspaceSources(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		if !res.Availability.Available {
			fmt.Fprintf(w, "Unavailable (%s)\n", res.Availability.Reason)
		}
		for _, s := range res.Sources {
			fmt.Fprintf(w, "%s  %s\n", s.ID, s.Label)
			if s.Help != "" {
				fmt.Fprintln(w, "  "+s.Help)
			}
			if !s.Availability.Available {
				fmt.Fprintf(w, "  Unavailable (%s)\n", s.Availability.Reason)
			}
			if s.Confirm != "" {
				fmt.Fprintf(w, "  %s (requires --confirm)\n", s.Confirm)
			}
			for _, f := range s.Input {
				required := ""
				if f.Required {
					required = ", required"
				}
				fmt.Fprintf(w, "  %s  %s (%s%s)\n", f.ID, f.Label, f.Kind, required)
			}
		}
	})
}

func runWorkspaceAdd(ctx context.Context, c *capability.Command, args []string) error {
	var a WorkspaceAddArgs
	var input string
	var project int64
	caller := c.SessionFlags("caller")
	c.Flags.Int64Var(&a.ConnectionID, "connection", 0, "harness connection ID")
	c.Flags.StringVar(&a.SourceID, "source", "", "source ID from project workspace sources")
	c.Flags.StringVar(&input, "input", "{}", "source input JSON object (- = stdin)")
	c.Flags.StringVar(&a.RequestID, "request-id", "", "retry key (default: derived from the connection, source, input and project)")
	c.Flags.Int64Var(&project, "project", 0, "Stage project group to put the workspace in")
	c.Flags.BoolVar(&a.Confirmed, "confirm", false, "confirm the source's confirmation text")
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || a.ConnectionID <= 0 || strings.TrimSpace(a.SourceID) == "" {
		return capability.Usagef("project workspace add: want --connection ID --source S")
	}
	if input == "-" {
		text, err := c.ReadStdin()
		if err != nil {
			return err
		}
		input = *text
	}
	if !strings.HasPrefix(strings.TrimSpace(input), "{") || json.Unmarshal([]byte(input), &a.Input) != nil {
		return capability.Usagef("project workspace add: --input must be a JSON object")
	}
	a.ProjectID = capability.IfGiven(c, "project", project)
	if a.RequestID == "" {
		a.RequestID = workspaceRequestID(a)
	}
	if a.CallerSession, err = caller(); err != nil {
		return err
	}
	res, err := WorkspaceAdd(ctx, c.API(), a)
	if err != nil {
		return err
	}
	return c.Out(res, func(w io.Writer) {
		verbText := "Added"
		if res.Existing {
			verbText = "Already in the harness:"
		}
		fmt.Fprintf(w, "%s %s  %s\n", verbText, res.Workspace.WorkspaceID, res.Workspace.Title)
		if res.Workspace.Path != "" {
			fmt.Fprintln(w, "  "+res.Workspace.Path)
		}
		fmt.Fprintf(w, "  project #%d %s\n", res.Group.ID, res.Group.Title)
		if res.Message != "" {
			fmt.Fprintln(w, "  "+res.Message)
		}
	})
}

// workspaceRequestID derives a stable key so a repeated command retries the
// same request.
func workspaceRequestID(a WorkspaceAddArgs) string {
	canonical, _ := json.Marshal(a.Input) // map keys marshal sorted
	var p string
	if a.ProjectID != nil {
		p = strconv.FormatInt(*a.ProjectID, 10)
	}
	sum := sha256.Sum256(bytes.Join([][]byte{[]byte(strconv.FormatInt(a.ConnectionID, 10)), []byte(a.SourceID), canonical, []byte(p)}, []byte{0}))
	return "workspace-add-" + hex.EncodeToString(sum[:12])
}

func printProject(w io.Writer, p contract.ProjectSummary) {
	state := ""
	if p.ArchivedAt != nil {
		state = "  (archived)"
	}
	fmt.Fprintf(w, "#%d  %s%s\n", p.ID, p.Title, state)
}

func printList(w io.Writer, res ListOut) {
	for _, group := range res.Groups {
		fmt.Fprintf(w, "#%d  %s\n", group.ID, group.Title)
	}
	for _, conn := range res.Connections {
		fmt.Fprintf(w, "connection %d  %s\n", conn.ID, conn.Label)
	}
	if len(res.Destinations) == 0 {
		return
	}
	capability.Table(w, "CONNECTION\tWORKSPACE\tTITLE\tMACHINE\tPROJECT\tSTATE", func(tw io.Writer) {
		for _, d := range res.Destinations {
			project, state, title := "—", "unavailable", d.Title
			if d.GroupProjectID != nil {
				project = strconv.FormatInt(*d.GroupProjectID, 10)
			}
			if d.Available {
				state = "available"
			}
			if d.Discriminator != "" {
				title += " (" + d.Discriminator + ")"
			}
			fmt.Fprintf(tw, "%d (%s)\t%s\t%s\t%s\t%s\t%s\n", d.ConnectionID, d.ConnectionLabel, d.WorkspaceID, title, d.MachineLabel, project, state)
		}
	})
}
