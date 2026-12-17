package t3

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// maxPullRequestFacts bounds the pull requests listed for one thread.
const maxPullRequestFacts = 10

// facts is what T3 reports about a thread, in its own words; a value it does
// not report is left out.
func (a *Adapter) facts(ctx context.Context, d ThreadDetail) []execution.Fact {
	provider, folder := a.names.lookup(ctx, a.Client, d.ProviderInstanceID, d.ProjectID)
	facts := execution.AppendFact(nil, "provider", "Provider", provider)
	facts = execution.AppendFact(facts, execution.FactModel, "Model", d.Model)
	if len(d.RecentRuns) > 0 && d.RecentRuns[0].ExecutedModel != d.RecentRuns[0].Model {
		facts = execution.AppendFact(facts, "executedModel", "Ran with", d.RecentRuns[0].ExecutedModel)
	}
	facts = execution.AppendFact(facts, execution.FactPermission, "Runtime mode", string(d.RuntimeMode))
	facts = execution.AppendFact(facts, execution.FactMode, "Interaction mode", string(d.InteractionMode))
	if d.WorktreePath == "" {
		facts = execution.AppendFact(facts, "projectFolder", "Project folder", folder)
	}
	if d.RunCount > 0 {
		facts = execution.AppendFact(facts, "runs", "Runs", strconv.Itoa(d.RunCount))
	}
	for _, r := range d.RecentRuns {
		if r.StartedAt != nil && r.CompletedAt != nil && !r.CompletedAt.Before(*r.StartedAt) {
			facts = execution.AppendFact(facts, "lastRun", "Last run took", duration(r.CompletedAt.Sub(*r.StartedAt)))
			break
		}
	}
	for i, pr := range d.PullRequests[:min(len(d.PullRequests), maxPullRequestFacts)] {
		f := execution.Fact{ID: "pullRequest" + strconv.Itoa(i+1), Label: "Pull request", Value: pr.URL, Link: pr.URL}
		if pr.Repository != "" && pr.Number > 0 {
			f.Value = fmt.Sprintf("%s#%d", pr.Repository, pr.Number)
		}
		if pr.State != "" {
			f.Value += " " + pr.State
		}
		facts = append(facts, f)
	}
	label := "Parent thread"
	if d.RelationshipToParent == "fork" {
		label = "Forked from"
	}
	return execution.AppendFact(facts, "parent", label, d.ParentThreadID)
}

// duration is d's two largest units: 23s, 4m 12s, 1h 3m.
func duration(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}

const (
	namesTTL     = 10 * time.Minute
	namesRetry   = time.Minute // after a failed read
	namesTimeout = 2 * time.Second
)

// catalogNames caches T3's provider names and project folders, which a
// thread read carries only as IDs. It reads T3 again after namesTTL, or
// namesRetry when a read failed, so observing a thread stays one call.
type catalogNames struct {
	mu        sync.Mutex
	next      time.Time
	providers map[string]string
	folders   map[string]string
}

// lookup is the provider's display name (its ID when unknown) and the
// project's folder ("" when unknown).
func (n *catalogNames) lookup(ctx context.Context, c Client, provider, project string) (name, folder string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if now := time.Now(); !now.Before(n.next) {
		call, cancel := context.WithTimeout(ctx, namesTimeout)
		defer cancel()
		catalog, catalogErr := c.Capabilities(call)
		if catalogErr == nil {
			n.providers = make(map[string]string, len(catalog.Providers))
			for _, p := range catalog.Providers {
				n.providers[p.ProviderInstanceID] = p.DisplayName
			}
		}
		projects, projectsErr := c.ListProjects(call)
		if projectsErr == nil {
			n.folders = make(map[string]string, len(projects))
			for _, p := range projects {
				n.folders[p.ID] = p.WorkspaceRoot
			}
		}
		n.next = now.Add(namesTTL)
		if catalogErr != nil || projectsErr != nil {
			n.next = now.Add(namesRetry)
		}
	}
	return cmp.Or(n.providers[provider], provider), n.folders[project]
}
