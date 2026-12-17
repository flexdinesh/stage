package codex

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
)

func TestThreadFactsKeepTheLastPermissions(t *testing.T) {
	model, parent := "gpt-test", "parent-thread"
	a := New(nil, 1, "")
	read := thread{ID: "thread", Model: &model, ReasoningEffort: "xhigh"}
	fact := func(id, label, value string) execution.Fact {
		return execution.Fact{ID: id, Label: label, Value: value}
	}
	base := []execution.Fact{fact("model", "Model", "gpt-test"), fact("effort", "Reasoning", "Extra high")}
	if got := a.facts(read); !slices.Equal(got, base) {
		t.Fatalf("facts before any attach: %+v", got)
	}
	for _, c := range []struct {
		settings threadSettings
		want     []execution.Fact
	}{
		{threadSettings{"on-request", "workspaceWrite"}, []execution.Fact{fact("permission", "Permissions", "Auto")}},
		{threadSettings{"on-request", "readOnly"}, []execution.Fact{fact("permission", "Permissions", "Read only")}},
		{threadSettings{"never", "dangerFullAccess"}, []execution.Fact{fact("permission", "Permissions", "Full access")}},
		{threadSettings{"granular", "externalSandbox"}, []execution.Fact{fact("approvals", "Approvals", "granular"), fact("sandbox", "Sandbox", "External sandbox")}},
		// A read without settings keeps the last ones.
		{threadSettings{}, []execution.Fact{fact("approvals", "Approvals", "granular"), fact("sandbox", "Sandbox", "External sandbox")}},
	} {
		a.rememberSettings("thread", c.settings)
		if got := a.facts(read); !slices.Equal(got, append(slices.Clone(base), c.want...)) {
			t.Fatalf("%+v: %+v", c.settings, got)
		}
	}
	if got := a.facts(thread{ID: "other", ParentThreadID: &parent}); !slices.Equal(got, []execution.Fact{fact("parent", "Parent thread", parent)}) {
		t.Fatalf("another thread: %+v", got)
	}
	var origin thread
	if err := json.Unmarshal([]byte(`{"id":"fork","gitInfo":{"sha":"4be1d2"},"forkedFromId":"source-thread","cliVersion":"0.178.0"}`), &origin); err != nil {
		t.Fatal(err)
	}
	if got := a.facts(origin); !slices.Equal(got, []execution.Fact{
		fact("startCommit", "Start commit", "4be1d2"), fact("version", "Created with", "Codex 0.178.0"), fact("forkedFrom", "Forked from", "source-thread"),
	}) {
		t.Fatalf("origin facts: %+v", got)
	}
}
