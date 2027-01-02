package cli

import (
	"fmt"
	"io"

	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/capabilities/journal"
	notes "github.com/flexdinesh/stage/server/internal/capabilities/note"
	"github.com/flexdinesh/stage/server/internal/capabilities/schedule"
	"github.com/flexdinesh/stage/server/internal/capabilities/task"
	"github.com/flexdinesh/stage/server/internal/capabilities/tree"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

func printAnyTask(w io.Writer, v any) {
	switch t := v.(type) {
	case client.Task:
		printTask(w, t)
	case client.TaskDetail:
		task.PrintDetail(w, t)
	default:
		fmt.Fprintf(w, "%v\n", v)
	}
}

// printMessages: the user's messages for the agent, oldest first.
func printMessages(w io.Writer, ms []contract.AgentMessage) {
	for _, m := range ms {
		fmt.Fprintf(w, "  message %d  %s  %s\n", m.ID, m.CreatedAt.Local().Format("2006-01-02 15:04:05"), m.Text)
	}
}

func printSessionDetail(w io.Writer, d client.SessionContext) {
	project := "-"
	if d.Project != nil {
		project = d.Project.Title
	}
	fmt.Fprintf(w, "session %s (connection %d)  %s  %s\n", d.Session.ExternalSessionID, d.Session.ConnectionID, d.Title, project)
	if d.Task != nil {
		fmt.Fprintf(w, "  task  %d %s\n", d.Task.ID, d.Task.Title)
	}
}

// printRef prints what a reference names: a task (with its session id), a
// tree, a schedule, a project, a journal entry, or a session (with its task),
// then how to read the full conversation.
func printRef(w io.Writer, r contextcap.ReadOut) {
	switch {
	case r.Tree != nil:
		tree.Print(w, *r.Tree)
	case r.Schedule != nil:
		schedule.PrintDetail(w, *r.Schedule)
	case r.Note != nil:
		notes.Print(w, *r.Note)
	case r.Project != nil:
		fmt.Fprintf(w, "project %d  %s\n", r.Project.ID, r.Project.Title)
	case r.Entry != nil:
		journal.Print(w, *r.Entry)
	case r.Kind == "session" && r.Session != nil:
		printSessionDetail(w, *r.Session)
	case r.Task != nil:
		task.PrintDetail(w, *r.Task)
	}
	if r.SessionRef != nil && r.Session == nil {
		fmt.Fprintf(w, "session %s (connection %d)  %s\n", r.SessionRef.ExternalSessionID, r.SessionRef.ConnectionID, r.SessionTitle)
	}
	for _, link := range []string{r.Links.Web, r.Links.Native} {
		if link != "" {
			fmt.Fprintln(w, link)
		}
	}
	if r.Next != "" {
		fmt.Fprintf(w, "\n%s\n", r.Next)
	}
}
