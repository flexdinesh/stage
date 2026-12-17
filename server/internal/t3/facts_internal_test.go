package t3

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// countingClient counts catalog reads and can fail them.
type countingClient struct {
	*Fake
	reads int
	err   error
}

func (c *countingClient) Capabilities(ctx context.Context) (Catalog, error) {
	c.reads++
	if c.err != nil {
		return Catalog{}, c.err
	}
	return Catalog{Providers: []Provider{{ProviderInstanceID: "claudeAgent", DisplayName: "Claude"}}}, nil
}

func (c *countingClient) ListProjects(context.Context) ([]Project, error) {
	return []Project{{ID: "project", WorkspaceRoot: "/src/octo"}}, c.err
}

func values(facts []execution.Fact) map[string]string {
	out := map[string]string{}
	for _, f := range facts {
		out[f.ID] = f.Value
	}
	return out
}

func TestThreadFacts(t *testing.T) {
	start := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	end := start.Add(16*time.Minute + 4*time.Second)
	d := ThreadDetail{
		Thread: Thread{ProjectID: "project", ProviderInstanceID: "claudeAgent", Model: "claude-test", RuntimeMode: "full-access", InteractionMode: "plan",
			ParentThreadID: "parent", RelationshipToParent: "fork",
			PullRequests: []PullRequest{
				{Repository: "dee/octo", Number: 212, URL: "https://github.com/dee/octo/pull/212", State: "open"},
				{URL: "https://example.test/pr"},
			}},
		RunCount: 3,
		RecentRuns: []Run{
			{Model: "claude-test", ExecutedModel: "claude-other", StartedAt: &end},
			{StartedAt: &start, CompletedAt: &end},
		},
	}
	client := &countingClient{}
	a := NewAdapter(client)
	facts := a.facts(t.Context(), d)
	if err := execution.ValidateFacts(facts); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"provider": "Claude", "model": "claude-test", "executedModel": "claude-other", "permission": "full-access", "mode": "plan",
		"projectFolder": "/src/octo", "runs": "3", "lastRun": "16m 4s", "pullRequest1": "dee/octo#212 open",
		"pullRequest2": "https://example.test/pr", "parent": "parent",
	}
	got := values(facts)
	if len(got) != len(want) {
		t.Fatalf("facts %+v", facts)
	}
	for id, value := range want {
		if got[id] != value {
			t.Fatalf("%s is %q, want %q", id, got[id], value)
		}
	}
	for _, f := range facts {
		if f.ID == "pullRequest1" && f.Link != "https://github.com/dee/octo/pull/212" || f.ID == "parent" && f.Label != "Forked from" {
			t.Fatalf("fact %+v", f)
		}
	}
	d.WorktreePath = "/src/octo-worktree"
	if _, ok := values(a.facts(t.Context(), d))["projectFolder"]; ok {
		t.Fatal("a worktree thread named the project folder too")
	}
	if client.reads != 1 {
		t.Fatalf("%d catalog reads for two observations", client.reads)
	}
}

func TestThreadFactsWithoutACatalog(t *testing.T) {
	client := &countingClient{err: errors.New("offline")}
	a := NewAdapter(client)
	d := ThreadDetail{Thread: Thread{ProjectID: "project", ProviderInstanceID: "claudeAgent"}}
	for range 2 {
		if got := values(a.facts(t.Context(), d)); len(got) != 1 || got["provider"] != "claudeAgent" {
			t.Fatalf("facts %+v", got)
		}
	}
	if client.reads != 1 {
		t.Fatalf("a failed catalog read was retried at once: %d reads", client.reads)
	}
}
