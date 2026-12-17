package opencode

import "github.com/flexdinesh/stage/server/internal/execution"

// facts is what OpenCode reports about a session, in its own words; a value
// it does not report is left out.
func (s session) facts() []execution.Fact {
	facts := execution.AppendFact(nil, execution.FactMode, "Agent", s.Agent)
	if s.Model != nil {
		facts = execution.AppendFact(facts, execution.FactModel, "Model", s.Model.ProviderID+"/"+s.Model.ID)
		facts = execution.AppendFact(facts, "variant", "Variant", s.Model.Variant)
	}
	facts = execution.AppendFact(facts, "parent", "Parent session", s.ParentID)
	if s.Fork != nil {
		facts = execution.AppendFact(facts, "forkedFrom", "Forked from", s.Fork.SessionID)
	}
	return facts
}
