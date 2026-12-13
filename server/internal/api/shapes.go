package api

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type taskJSON struct {
	Links execution.Links `json:"links"`
	db.Task
}

type taskDetailJSON struct {
	FinalReply *execution.Reply `json:"finalReply,omitempty"`
	Usage      *execution.Usage `json:"usage,omitempty"` // the current session's, when its harness reports one
	// SessionPush: the current session's pushed data changes (native queue,
	// usage); omitted when its harness has pushed none.
	SessionPush *sessionPushJSON `json:"sessionPush,omitempty"`
	Facts       []execution.Fact `json:"facts,omitempty"`
	// SessionOperations: the current session's own availability of the
	// message operations (execution.SessionOps) its harness reports, which
	// narrows the connection's; omitted when it reports none.
	SessionOperations map[execution.Op]execution.Availability `json:"sessionOperations,omitempty"`
	Sessions          []taskSessionJSON                       `json:"sessions"`
	// Reported: the branch and directory the current session's harness reports
	// (its observation); omitted when it reports neither.
	Reported    *reportedJSON   `json:"reported,omitempty"`
	Acceptances []db.Acceptance `json:"acceptances"`
	taskJSON
	Events []db.TaskEvent `json:"events"`
	// Tree: the task's tree (null outside one).
	Tree *treeDetailJSON `json:"tree"`
	// CurrentHandoffs: what the current launch attempt appended, one per
	// need (empty when none).
	CurrentHandoffs []db.Handoff `json:"currentHandoffs"`
	// AgentInbox: questions and messages between the agent and the user
	// under the agent claim agentRun shows (null without one).
	AgentInbox *db.AgentInbox `json:"agentInbox"`
	// Brief: the pickup brief (GET /api/tasks/:id?brief=1, Full brief);
	// omitted otherwise.
	Brief *string `json:"brief,omitempty"`
}

// sessionPushJSON tells a reader of on-demand session data when to re-read.
// ChangedAt: the latest pushed change. Live: the connection's event stream
// has no current error, so a reader may rely on ChangedAt and poll slowly.
type sessionPushJSON struct {
	ChangedAt time.Time `json:"changedAt"`
	Live      bool      `json:"live"`
}

// reportedJSON is where a session's harness says it works; "" when it does not say.
type reportedJSON struct {
	Branch    string `json:"branch,omitempty"`
	Directory string `json:"directory,omitempty"`
}

// treeDetailJSON is db.TreeDetail with API task shapes.
type treeDetailJSON struct {
	db.Tree
	db.TreeTimes
	Tasks  []taskJSON     `json:"tasks"`
	Edges  []db.TreeEdge  `json:"edges"`
	Levels [][]int64      `json:"levels"`
	Events []db.TaskEvent `json:"events"`
}

// workScope drops the Teams-only scope fields (visibility, ownerId) on a
// legacy server: no wire change before cutover (ADR 0033).
func (s *server) workScope(f *store.WorkScopeFields) {
	if !s.Teams.Enabled() {
		f.ClearScope()
	}
}

// treeSummaries are list rows with their scope fields shaped.
func (s *server) treeSummaries(trees []db.TreeSummary) []db.TreeSummary {
	for i := range trees {
		s.workScope(&trees[i].WorkScopeFields)
	}
	return trees
}

func (s *server) treeDetail(t db.TreeDetail) treeDetailJSON {
	s.workScope(&t.WorkScopeFields)
	return treeDetailJSON{Tree: t.Tree, TreeTimes: t.TreeTimes, Tasks: s.tasks(t.Tasks), Edges: t.Edges,
		Levels: t.Levels, Events: t.Events}
}

func (s *server) task(t db.Task) taskJSON {
	ctx := context.Background()
	s.loadTaskAttempt(ctx, &t)
	t.ExecutionConfig = configForClient(t.ExecutionConfig)
	if t.WorkspacePin != nil {
		t.WorkspaceID = db.WorkspaceID(t.Connection(), t.WorkspacePin.ExternalID, t.WorkspacePin.Root)
	}
	t.MarkClaimStale(s.claimStaleAfter(), time.Now())
	s.workScope(&t.WorkScopeFields)
	out := taskJSON{Task: t}
	if t.Session != nil {
		out.Links = s.sessionLinks(ctx, t.Session.ConnectionID, &t.Session.ExternalSessionID)
	}
	return out
}

// claimStaleAfter is the configured stale time of agent claims (ADR 0025).
func (s *server) claimStaleAfter() time.Duration {
	if s.Engine == nil || s.Engine.Coordinator == nil {
		return 0
	}
	return s.Engine.Coordinator.ClaimStaleAfter
}

func configForClient(config *execution.Config) *execution.Config {
	if config == nil || config.Options != nil {
		return config
	}
	out := *config
	out.Options = []execution.ModelOption{}
	return &out
}

func (s *server) loadTaskAttempt(ctx context.Context, t *db.Task) {
	if a, e := s.Store.Attempt(ctx, t.ID, t.LaunchAttempt); e == nil {
		if a.Session != nil {
			if o, err := s.Store.Observation(ctx, a.Session.SessionRef); err == nil {
				a.Session.Links = &o.Links
			} else if a.Session.Links == nil {
				a.Session.Links = &execution.Links{}
			}
		}
		t.Launch = &a
	}
}

// sessionLinks returns the links from the session's latest stored observation.
func (s *server) sessionLinks(ctx context.Context, id int64, external *string) execution.Links {
	if external == nil {
		return execution.Links{}
	}
	ref := db.SessionRef{ConnectionID: id, ExternalSessionID: *external}
	if o, err := s.Store.Observation(ctx, ref); err == nil {
		return o.Links
	}
	return execution.Links{}
}

func (s *server) tasks(ts []db.Task) []taskJSON {
	out := make([]taskJSON, len(ts))
	for i, t := range ts {
		out[i] = s.task(t)
	}
	return out
}
