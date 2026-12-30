package api

import (
	"net/http"

	"github.com/flexdinesh/stage/server/internal/agenttools"
)

// cliName is the Stage CLI on this server machine's PATH (the name launch
// instructions use; default stage).
func (s *server) cliName() string {
	if s.Engine == nil || s.Engine.Coordinator == nil || s.Engine.Coordinator.CLI == "" {
		return "stage"
	}
	return s.Engine.Coordinator.CLI
}

// agentSetup is GET /api/agent-setup: how to set up agents on a machine with
// Stage (skill command, instructions snippet, stdio MCP commands), naming
// this server machine's CLI. The CLI prints the same text.
func (s *server) agentSetup(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, agenttools.NewAgentSetup(s.cliName()))
	return nil
}
