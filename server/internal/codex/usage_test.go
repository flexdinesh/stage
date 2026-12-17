package codex_test

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/codex/codextest"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Codex pushes usage only to a thread's subscribers: none before that, the
// latest push after it, and no mixing between threads.
func TestObserveReportsPushedUsage(t *testing.T) {
	r := newRig(t)
	ref := launched(t, r)
	other := r.srv.AddThread(codextest.Thread{ID: "019a0000-0000-7000-8000-00000000ffff", Cwd: "/w/app", Status: "active"})
	observe := func(id string) *execution.Usage {
		t.Helper()
		o, err := r.adapter.Observe(t.Context(), execution.SessionRef{ConnectionID: ref.ConnectionID, ExternalSessionID: id})
		if err != nil {
			t.Fatal(err)
		}
		return o.Usage
	}
	if u := observe(ref.ExternalSessionID); u != nil {
		t.Fatalf("usage before any push: %+v", u)
	}
	track(t, r, ref)
	until(t, "a subscription", func() bool { return r.srv.Subscribed(ref.ExternalSessionID) == 1 })

	breakdown := func(input, cached, write, output, reasoning int) map[string]any {
		return map[string]any{"totalTokens": input + output, "inputTokens": input, "cachedInputTokens": cached,
			"cacheWriteInputTokens": write, "outputTokens": output, "reasoningOutputTokens": reasoning}
	}
	first := breakdown(100, 0, 0, 10, 0)
	r.srv.PushUsage(ref.ExternalSessionID, map[string]any{"total": first, "last": first, "modelContextWindow": nil})
	until(t, "the first usage", func() bool {
		u := observe(ref.ExternalSessionID)
		return u != nil && *u == execution.Usage{InputTokens: 100, OutputTokens: 10, ContextTokens: 110}
	})
	r.srv.PushUsage(ref.ExternalSessionID, map[string]any{
		"total": breakdown(1000, 600, 50, 80, 30), "last": breakdown(900, 600, 50, 70, 30), "modelContextWindow": 475000})
	want := execution.Usage{InputTokens: 350, CacheReadTokens: 600, CacheWriteTokens: 50, OutputTokens: 80, ReasoningTokens: 30,
		ContextTokens: 970, ContextWindow: 475000}
	until(t, "the newest usage", func() bool {
		u := observe(ref.ExternalSessionID)
		return u != nil && *u == want
	})
	if u := observe(other.ID); u != nil {
		t.Fatalf("another thread's usage: %+v", u)
	}
}
