package agenttools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// An agent keeps notes over MCP, never over text it has not read.
func TestNoteTools(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/notes")
	cs := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport()})
	task, err := e.client.CreateTask(t.Context(), client.CreateTask{Title: "Ship", Prompt: "p", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}

	var n contract.Note
	mustCall(t, cs, "create_note", map[string]any{"title": "Finish the release", "taskId": task.ID, "body": "- [ ] Add the DNS record\n- [ ] Turn it on"}, &n)
	if n.TaskID == nil || *n.TaskID != task.ID || n.ProjectID == nil || *n.ProjectID != p.ID || n.UpdatedBy != contract.ByAgent || n.Unticked != 2 {
		t.Fatalf("create_note %+v", n)
	}
	read := n.Revision
	mustCall(t, cs, "tick_note_items", map[string]any{"id": n.ID, "items": []int{1}, "done": true, "revision": read}, &n)
	mustCall(t, cs, "edit_note", map[string]any{"id": n.ID, "edits": []map[string]any{{"old": "Turn it on", "new": "Turn on the flag"}}, "append": "- [ ] Tell support", "projectId": nil}, &n)
	if n.Body != "- [x] Add the DNS record\n- [ ] Turn on the flag\n- [ ] Tell support" || n.ProjectID != nil || n.TaskID == nil {
		t.Fatalf("edit_note %+v", n)
	}
	if msg := call(t, cs, "edit_note", map[string]any{"id": n.ID, "body": "mine", "revision": read}, nil); !strings.Contains(msg, "Read it again") {
		t.Errorf("stale body: %q", msg)
	}
	if msg := call(t, cs, "edit_note", map[string]any{"id": n.ID, "body": "mine"}, nil); !strings.Contains(msg, "revision") {
		t.Errorf("body without a revision: %q", msg)
	}

	var list agenttools.NotesOut
	for label, c := range map[string]struct {
		args map[string]any
		want int
	}{
		"task":      {map[string]any{"task": task.ID, "unticked": true}, 1},
		"text":      {map[string]any{"q": "dns"}, 1},
		"project":   {map[string]any{"project": p.Title}, 0},
		"not there": {map[string]any{"status": "archived"}, 0},
	} {
		mustCall(t, cs, "list_notes", c.args, &list)
		if list.Notes == nil || len(list.Notes) != c.want {
			t.Errorf("list_notes by %s: %+v", label, list)
		}
	}
	var ref agenttools.RefOut
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("stage://notes/%d", n.ID)}, &ref)
	if ref.Kind != "note" || ref.Note == nil || ref.Note.Body != n.Body {
		t.Fatalf("read_ref %+v", ref)
	}

	mustCall(t, cs, "archive_note", map[string]any{"id": n.ID}, &n)
	if n.ArchivedAt == nil {
		t.Fatalf("archive_note %+v", n)
	}
	mustCall(t, cs, "archive_note", map[string]any{"id": n.ID, "archived": false}, &n)
	if n.ArchivedAt != nil {
		t.Fatalf("restored %+v", n)
	}
	mustCall(t, cs, "delete_note", map[string]any{"id": n.ID}, nil)
	if _, err := e.client.Note(t.Context(), n.ID); !client.IsStatus(err, 404) {
		t.Fatalf("deleted note: %v", err)
	}
}

// Agents that learned append_note before it became append_journal keep
// writing; only the new name is listed.
func TestAppendNoteAlias(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/notes")
	cs := connect(t, &agenttools.Ops{Client: e.client, Profile: agenttools.ProfileRunner})
	task, err := e.client.CreateTask(t.Context(), client.CreateTask{Title: "Ship", Prompt: "p", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	var entry contract.JournalEntry
	mustCall(t, cs, "append_note", map[string]any{"taskId": task.ID, "text": "progress", "requestId": "a"}, &entry)
	if entry.Text != "progress" {
		t.Fatalf("entry %+v", entry)
	}
	for tool, err := range cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Name == "append_note" {
			t.Fatal("append_note is listed")
		}
	}
}
