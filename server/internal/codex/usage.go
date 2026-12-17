package codex

import (
	"encoding/json"

	"github.com/flexdinesh/stage/server/internal/execution"
)

const notifyUsage = "thread/tokenUsage/updated"

// tokenBreakdown counts tokens; cached and cache-write input are part of
// InputTokens, reasoning is part of OutputTokens.
type tokenBreakdown struct {
	TotalTokens           int64 `json:"totalTokens"`
	InputTokens           int64 `json:"inputTokens"`
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	CacheWriteInputTokens int64 `json:"cacheWriteInputTokens"`
	OutputTokens          int64 `json:"outputTokens"`
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
}

// noteUsage keeps the usage Codex pushes to a thread's subscribers after
// each model response. Nothing else reports it: a resume replays it only
// with the deprecated full history (live, 0.178), so a thread has none
// until it responds while Stage watches.
func (a *Adapter) noteUsage(n notification) {
	if n.Method != notifyUsage {
		return
	}
	var p struct {
		ThreadID   string `json:"threadId"`
		TokenUsage struct {
			Total              tokenBreakdown `json:"total"`
			Last               tokenBreakdown `json:"last"`
			ModelContextWindow *int64         `json:"modelContextWindow"`
		} `json:"tokenUsage"`
	}
	if json.Unmarshal(n.Params, &p) != nil || !threadID.MatchString(p.ThreadID) || p.TokenUsage.Total.TotalTokens <= 0 {
		return
	}
	total := p.TokenUsage.Total
	u := execution.Usage{
		InputTokens:     max(0, total.InputTokens-total.CachedInputTokens-total.CacheWriteInputTokens),
		CacheReadTokens: total.CachedInputTokens, CacheWriteTokens: total.CacheWriteInputTokens,
		OutputTokens: total.OutputTokens, ReasoningTokens: total.ReasoningOutputTokens,
		ContextTokens: p.TokenUsage.Last.TotalTokens,
	}
	if w := p.TokenUsage.ModelContextWindow; w != nil {
		u.ContextWindow = *w
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.usage == nil {
		a.usage = map[string]execution.Usage{}
	}
	a.usage[p.ThreadID] = u
}

// lastUsage is the thread's last pushed usage; nil when Codex pushed none
// since the adapter started (Stage keeps the stored one).
func (a *Adapter) lastUsage(id string) *execution.Usage {
	a.mu.Lock()
	defer a.mu.Unlock()
	if u, ok := a.usage[id]; ok {
		return &u
	}
	return nil
}
