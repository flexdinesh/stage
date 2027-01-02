package agenttools_test

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
)

func TestContextTracksCurrentTreeAndNoteSource(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/context-journal")
	sessionID := e.session(p, "Contributor")
	cs := connect(t, &capability.API{Client: e.client, Caller: agentctx.Caller{Session: &db.SessionRef{ConnectionID: e.store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: sessionID}}})
	var mine client.TaskClaim
	mustCall(t, cs, "task_create", map[string]any{"project": "1", "title": "Contributor", "prompt": "contribute", "claim": true}, &mine)
	var first client.TreeDetail
	mustCall(t, cs, "tree_create", map[string]any{
		"title": "First", "runBy": "agent", "tasks": []map[string]any{{"id": mine.Task.ID}},
	}, &first)
	var contextOut contextcap.ShowOut
	mustCall(t, cs, "context_show", nil, &contextOut)
	if contextOut.TreeID == nil || *contextOut.TreeID != first.ID || contextOut.TreeTitle == nil || *contextOut.TreeTitle != "First" {
		t.Fatalf("first tree context %+v", contextOut)
	}
	var entry db.JournalEntry
	mustCall(t, cs, "journal_add", map[string]any{
		"treeId": first.ID, "sourceTaskId": mine.Task.ID, "requestId": "tree-first", "text": "conclusion",
	}, &entry)
	if entry.TreeID == nil || *entry.TreeID != first.ID || entry.TaskID != nil ||
		entry.SourceSession == nil || *entry.SourceSession != *e.t3(sessionID) ||
		entry.SourceTaskID == nil || *entry.SourceTaskID != mine.Task.ID {
		t.Fatalf("provenance %+v", entry)
	}
	var second client.TreeDetail
	mustCall(t, cs, "tree_create", map[string]any{
		"title": "Second", "runBy": "agent", "tasks": []map[string]any{{"id": mine.Task.ID}},
	}, &second)
	mustCall(t, cs, "context_show", nil, &contextOut)
	if contextOut.TreeID == nil || *contextOut.TreeID != second.ID || contextOut.TreeTitle == nil || *contextOut.TreeTitle != "Second" {
		t.Fatalf("moved tree context %+v", contextOut)
	}
	if msg := call(t, cs, "journal_add", map[string]any{
		"treeId": first.ID, "sourceTaskId": mine.Task.ID, "requestId": "stale-membership", "text": "stale",
	}, nil); !strings.Contains(msg, "409") {
		t.Fatalf("stale tree source: %q", msg)
	}
	mustCall(t, cs, "tree_remove", map[string]any{"taskId": mine.Task.ID}, nil)
	mustCall(t, cs, "context_show", nil, &contextOut)
	if contextOut.CallerTaskID == nil || *contextOut.CallerTaskID != mine.Task.ID || contextOut.TreeID != nil || contextOut.TreeTitle != nil {
		t.Fatalf("detached context %+v", contextOut)
	}
}
