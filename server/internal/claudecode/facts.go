package claudecode

import (
	"slices"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// facts is what Claude Code records about a session, in its own words; a
// value it does not record is left out.
func (s session) facts() []execution.Fact {
	t := s.transcript
	facts := execution.AppendFact(nil, execution.FactModel, "Model", t.Model)
	facts = execution.AppendFact(facts, optionEffort, "Effort", effortLabel(t.Effort))
	facts = execution.AppendFact(facts, execution.FactPermission, "Permissions", permissionLabel(t.PermissionMode))
	facts = execution.AppendFact(facts, "kind", "Session type", s.kindLabel())
	if n := len(s.subagents()); n > 0 {
		facts = execution.AppendFact(facts, "subagents", "Subagents", strconv.Itoa(n))
	}
	return execution.AppendFact(facts, "version", "Claude Code version", t.Version)
}

func effortLabel(id string) string {
	for _, e := range efforts {
		if e.id == id {
			return e.label
		}
	}
	return id
}

func permissionLabel(id string) string {
	// Transcripts name the manual mode "default".
	if id == "default" {
		id = "manual"
	}
	if i := slices.IndexFunc(permissions, func(p execution.Choice) bool { return p.ID == id }); i >= 0 {
		return permissions[i].Label
	}
	return id
}

// kindLabel is whether the session runs in the background or in a terminal.
func (s session) kindLabel() string {
	switch {
	case s.listed && s.entry.Background(), !s.listed && s.transcript.Background:
		return "Background"
	case s.listed && s.entry.Kind == KindInteractive:
		return "Interactive"
	}
	return ""
}
