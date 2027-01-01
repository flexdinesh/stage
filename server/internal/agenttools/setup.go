package agenttools

import "github.com/flexdinesh/stage/server/internal/agentskill"

// SkillRepo is the GitHub repository `npx skills` installs the Stage skill
// from (skills/stage/SKILL.md).
const SkillRepo = "flexdinesh/stage"

// SkillCommand installs the Stage skill globally for the agents the user
// picks; without -g it installs for one project. Stage installs it by itself
// for the agents it knows (agentskill); this is for the others.
const SkillCommand = "npx skills add " + SkillRepo + " -g"

// SkillUpdateCommand refreshes installed skills.
const SkillUpdateCommand = "npx skills update"

// AgentSetup is how a user sets up their agents on a machine with Stage:
// what `stage setup` prints and Settings shows (GET /api/agent-setup). Stage
// installs the skill by itself; the rest is optional and left to the user.
type AgentSetup struct {
	// CLI is the Stage CLI on this machine's PATH.
	CLI string `json:"cli"`
	// SkillCommand installs the Stage skill (npx skills, global).
	SkillCommand string `json:"skillCommand"`
	// SkillUpdateCommand refreshes an installed skill.
	SkillUpdateCommand string `json:"skillUpdateCommand"`
	// Snippet is the optional block for a global agent instructions file
	// (~/.claude/CLAUDE.md, ~/.codex/AGENTS.md).
	Snippet string `json:"snippet"`
	// InstructionFiles are the global instruction files the snippet goes in.
	InstructionFiles []string `json:"instructionFiles"`
	// MCPCommand registers stdio MCP with Claude Code and Codex.
	MCPCommand string `json:"mcpCommand"`
	// OpenCodeMCPCommand registers stdio MCP with OpenCode.
	OpenCodeMCPCommand string `json:"opencodeMcpCommand"`
}

// NewAgentSetup is the agent setup naming cli (default stage).
func NewAgentSetup(cli string) AgentSetup {
	if cli == "" {
		cli = "stage"
	}
	return AgentSetup{
		CLI:                cli,
		SkillCommand:       SkillCommand,
		SkillUpdateCommand: SkillUpdateCommand,
		Snippet:            instructionSnippet(cli),
		InstructionFiles:   []string{"~/.claude/CLAUDE.md", "~/.codex/AGENTS.md"},
		MCPCommand:         cli + " setup --mcp",
		OpenCodeMCPCommand: "opencode mcp add stage -- " + cli + " mcp",
	}
}

// instructionSnippet is the optional block for the user's own instructions:
// when to use Stage. It names no command, so it never goes stale; the skill
// and the guide hold those.
func instructionSnippet(cli string) string {
	return "## Stage (tasks for future sessions)\n\n" +
		"Stage holds tasks for future work: saved prompts that run later as their own agent sessions. Use it only when I ask you to create or manage Stage tasks, or to work one. Create tasks on your own only when I have told you to. Do not check Stage for other requests: it is not this session's todo list, backlog or decision log.\n\n" +
		"Before using Stage, load the `" + agentskill.Name(cli) + "` skill.\n"
}
