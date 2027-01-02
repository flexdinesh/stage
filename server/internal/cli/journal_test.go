package cli_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
)

func TestTaskInitialNoteAndScheduleTemplateCommands(t *testing.T) {
	h := newHarness(t)
	p := h.project("/w/cli-notes")
	h.caller = agentctx.Caller{Cwd: "/w/cli-notes"}
	code, out, stderr := h.run("", "task", "add", "--project", "1", "--connection", "1", "--title", "T", "--prompt", "P", "--initial-note", "initial", "--json")
	if code != 0 {
		t.Fatalf("create: %s", stderr)
	}
	task := decode[client.Task](t, out)
	code, out, stderr = h.run("", "task", "notes", fmt.Sprint(task.ID), "--json")
	if code != 0 {
		t.Fatalf("notes: %s", stderr)
	}
	page := decode[db.JournalPage](t, out)
	if len(page.Entries) != 1 || page.Entries[0].Text != "initial" {
		t.Fatalf("initial note %+v", page)
	}
	code, out, stderr = h.run("", "schedule", "add", "--connection", "1", "--workspace-id", h.workspaceID(p), "--title", "S", "--prompt", "P", "--cron", "@daily", "--tz", "UTC", "--notes", "template", "--json")
	if code != 0 {
		t.Fatalf("schedule add: %s", stderr)
	}
	schedule := decode[db.Schedule](t, out)
	if schedule.Notes != "template" {
		t.Fatalf("template %+v", schedule)
	}
	for _, note := range []string{"edited", ""} {
		code, out, stderr = h.run("", "schedule", "edit", fmt.Sprint(schedule.ID), "--notes", note, "--json")
		if code != 0 || decode[db.Schedule](t, out).Notes != note {
			t.Fatalf("schedule edit: %d %s %s", code, out, stderr)
		}
	}
	// A task has an initial note, not notes.
	for _, args := range [][]string{
		{"task", "add", "--project", "1", "--title", "T", "--prompt", "P", "--notes", "legacy"},
		{"task", "edit", "1", "--notes", "legacy"},
		{"task", "edit", "1", "--initial-note", "legacy"},
	} {
		if code, _, _ := h.run("", args...); code != 2 {
			t.Fatalf("%v: %d", args, code)
		}
	}
}
