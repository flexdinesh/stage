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
	// KindWorkerAgentFilesSkills is no message: a worker that lists it takes
	// AgentFilesRequest.Skills.
	KindWorkerAgentFilesSkills = "worker.agent_files.skills"
	// KindAgentSkill (worker -> main, while KindWorkerAgentFiles runs) gets
	// part of a skill's packed files (SkillPartRequest, SkillPart).
	KindAgentSkill = "agent_files.skill"
)

// SkillPartBytes is the most of a skill one message carries, so a slow line
// never looks like a silent one.
const SkillPartBytes = 512 << 10

// CodeAgentNotFound: the request names an agent that is not on the machine.
const CodeAgentNotFound = "agent_not_found"

// AgentFilesRequest is KindWorkerAgentFiles' body.
type AgentFilesRequest struct {
	Instructions *InstructionsRequest `json:"instructions,omitempty"`
	Skills       *SkillsRequest       `json:"skills,omitempty"`
}

// SkillsRequest is the wanted skills, by name and hash only. The worker asks
// for the files it does not have.
type SkillsRequest struct {
	Skills []agentfiles.WantedSkill `json:"skills"`
	// Use is a folder that makes way for the shared skill (nil: none does).
	Use *agentfiles.UseSkill `json:"use,omitempty"`
}

// SkillPartRequest asks for the packed files with this hash from Offset on.
type SkillPartRequest struct {
	Hash   string `json:"hash"`
	Offset int64  `json:"offset"`
}

// SkillPart is at most SkillPartBytes of them, and how many there are in all.
type SkillPart struct {
	Data []byte `json:"data"`
	Size int64  `json:"size"`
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
	Instructions *agentfiles.State       `json:"instructions,omitempty"`
	Skills       *agentfiles.SkillsState `json:"skills,omitempty"`
}

// AgentFilesFound is KindWorkerAgentFilesRead's result.
type AgentFilesFound struct {
	Instructions []agentfiles.Existing `json:"instructions"`
}
