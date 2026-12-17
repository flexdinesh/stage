package claudecode

import (
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
)

func TestSessionFactsFollowTheTranscript(t *testing.T) {
	transcript, err := parseTranscript(strings.NewReader(strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-17T08:00:00Z","permissionMode":"default","sessionKind":"bg","message":{"content":"Go"}}`,
		`{"type":"assistant","version":"2.1.0","timestamp":"2026-12-17T08:00:01Z","effort":"high","message":{"id":"a","model":"claude-test","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":40,"cache_creation_input_tokens":500,"output_tokens":7}}}`,
		`{"type":"permission-mode","permissionMode":"acceptEdits"}`,
		// A sidechain and a synthetic message say nothing about the session.
		`{"type":"assistant","isSidechain":true,"version":"9.9.9","timestamp":"2026-12-17T08:00:02Z","effort":"low","message":{"model":"claude-side","content":[],"usage":{"input_tokens":900}}}`,
		`{"type":"assistant","timestamp":"2026-12-17T08:00:03Z","effort":"low","message":{"model":"<synthetic>","content":[],"usage":{"input_tokens":0}}}`,
		`{"type":"assistant","timestamp":"2026-12-17T08:00:04Z","version":"2.1.1","effort":"high","perTurnEffort":"max","message":{"id":"b","model":"claude-test","content":[]}}`,
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if transcript.ContextTokens != 543 {
		t.Fatalf("context %d", transcript.ContextTokens)
	}
	want := []execution.Fact{
		{ID: "model", Label: "Model", Value: "claude-test"},
		{ID: "effort", Label: "Effort", Value: "Maximum"},
		{ID: "permission", Label: "Permissions", Value: "Accept edits"},
		{ID: "kind", Label: "Session type", Value: "Background"},
		{ID: "version", Label: "Claude Code version", Value: "2.1.1"},
	}
	if got := (session{transcript: transcript, hasLog: true}).facts(); !slices.Equal(got, want) {
		t.Fatalf("facts %+v", got)
	}
	interactive := session{listed: true, entry: Entry{Kind: KindInteractive}, transcript: Transcript{PermissionMode: "default"}}
	if got := interactive.facts(); !slices.Equal(got, []execution.Fact{
		{ID: "permission", Label: "Permissions", Value: "Ask before acting"}, {ID: "kind", Label: "Session type", Value: "Interactive"},
	}) {
		t.Fatalf("interactive facts %+v", got)
	}
}
