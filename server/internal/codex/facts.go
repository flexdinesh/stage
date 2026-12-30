package codex

import (
	"cmp"

	"github.com/flexdinesh/stage/server/internal/execution"
)

var sandboxLabels = map[string]string{
	"readOnly": "Read only", "workspaceWrite": "Workspace write", "dangerFullAccess": "Full access", "externalSandbox": "External sandbox",
}

// facts is what Codex reports about a thread, in its own words; a value it
// does not report is left out.
func (a *Adapter) facts(t thread) []execution.Fact {
	var facts []execution.Fact
	if t.Model != nil {
		facts = execution.AppendFact(facts, execution.FactModel, "Model", *t.Model)
	}
	facts = execution.AppendFact(facts, effortOption, "Reasoning", cmp.Or(reasoningEffortLabels[t.ReasoningEffort], t.ReasoningEffort))
	s := a.lastSettings(t.ID)
	if preset := s.preset(); preset != "" {
		facts = execution.AppendFact(facts, execution.FactPermission, "Permissions", preset)
	} else {
		facts = execution.AppendFact(facts, "approvals", "Approvals", s.ApprovalPolicy)
		facts = execution.AppendFact(facts, "sandbox", "Sandbox", cmp.Or(sandboxLabels[s.Sandbox], s.Sandbox))
	}
	if t.GitInfo != nil && t.GitInfo.SHA != nil {
		facts = execution.AppendFact(facts, "startCommit", "Start commit", *t.GitInfo.SHA)
	}
	facts = execution.AppendFact(facts, "version", "Created with", prefixed("Codex ", t.CLIVersion))
	if t.ParentThreadID != nil {
		facts = execution.AppendFact(facts, "parent", "Parent thread", *t.ParentThreadID)
	}
	if t.ForkedFromID != nil {
		facts = execution.AppendFact(facts, "forkedFrom", "Forked from", *t.ForkedFromID)
	}
	return facts
}

// prefixed is prefix and s, "" when s is.
func prefixed(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

// preset is the label of the permission preset s matches ("" for none). The
// daemon reports sandboxes in camel case and takes them in kebab case.
func (s threadSettings) preset() string {
	sandbox := map[string]string{"readOnly": "read-only", "workspaceWrite": "workspace-write", "dangerFullAccess": "danger-full-access"}[s.Sandbox]
	for _, p := range permissions {
		if sandbox != "" && p.Approval == s.ApprovalPolicy && p.Sandbox == sandbox {
			return p.Label
		}
	}
	return ""
}

func (a *Adapter) rememberSettings(id string, s threadSettings) {
	if s == (threadSettings{}) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings == nil {
		a.settings = map[string]threadSettings{}
	}
	a.settings[id] = s
}

// lastSettings is the thread's permissions from the attached client, else the
// last ones read.
func (a *Adapter) lastSettings(id string) threadSettings {
	if _, s, held := a.heldThread(id); held {
		a.rememberSettings(id, s)
		return s
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings[id]
}
