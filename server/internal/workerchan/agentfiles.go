package workerchan

import "github.com/flexdinesh/stage/server/internal/agentfiles"

// What Stage keeps in the folders of a worker machine's agents for its owner
// (ADR 0052). Each part is its own field, and a missing part is left as it is.
const (
	// KindWorkerAgentFiles (main -> worker) carries the whole wanted state.
	// The worker applies it and answers AgentFiles, which Ready also carries.
	KindWorkerAgentFiles = "worker.agent_files"
	// KindWorkerAgentFilesRead (main -> worker) answers AgentFilesFound: the
	// files that are there now.
	KindWorkerAgentFilesRead = "worker.agent_files.read"
)

// CodeAgentNotFound: the request names an agent that is not on the machine.
const CodeAgentNotFound = "agent_not_found"

// AgentFilesRequest is KindWorkerAgentFiles' body.
type AgentFilesRequest struct {
	Instructions *InstructionsRequest `json:"instructions,omitempty"`
}

// InstructionsRequest is the wanted instructions.
type InstructionsRequest struct {
	agentfiles.Wanted
	// Use names an agent (its harness kind) whose own, edited or deleted file
	// makes way for the shared one.
	Use string `json:"use,omitempty"`
}

// AgentFiles is the state of each part (nil: the worker cannot tell yet).
type AgentFiles struct {
	Instructions *agentfiles.State `json:"instructions,omitempty"`
}

// AgentFilesFound is KindWorkerAgentFilesRead's result.
type AgentFilesFound struct {
	Instructions []agentfiles.Existing `json:"instructions"`
}
