package opencode

import (
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
)

func TestSessionFacts(t *testing.T) {
	s := session{Agent: "build", ParentID: "ses_parent", Model: &wireModel{ID: "gpt-test", ProviderID: "openai", Variant: "high"}}
	want := []execution.Fact{
		{ID: "mode", Label: "Agent", Value: "build"},
		{ID: "model", Label: "Model", Value: "openai/gpt-test"},
		{ID: "variant", Label: "Variant", Value: "high"},
		{ID: "parent", Label: "Parent session", Value: "ses_parent"},
	}
	if got := s.facts(); !slices.Equal(got, want) {
		t.Fatalf("facts %+v", got)
	}
	if got := (session{}).facts(); len(got) != 0 {
		t.Fatalf("unknown values became facts: %+v", got)
	}
}
