package agenttools

import "strings"

// SkillRepo is the GitHub repository `npx skills` installs the Stage skill
// from (skills/stage/SKILL.md).
const SkillRepo = "flexdinesh/stage"

// SkillCommand installs the Stage skill globally for the agents the user
// picks; without -g it installs for one project.
const SkillCommand = "npx skills add " + SkillRepo + " -g"

// SkillUpdateCommand refreshes installed skills.
const SkillUpdateCommand = "npx skills update"

// AgentSetup is how a user sets up their agents on a machine with Stage:
// what the CLI prints after install, update and `stage setup`, and what
// Settings shows (GET /api/agent-setup). Stage installs none of it.
type AgentSetup struct {
	// CLI is the Stage CLI on this machine's PATH.
	CLI string `json:"cli"`
	// SkillCommand installs the Stage skill (npx skills, global).
	SkillCommand string `json:"skillCommand"`
	// SkillUpdateCommand refreshes an installed skill.
	SkillUpdateCommand string `json:"skillUpdateCommand"`
	// Snippet is the block to add to a global agent instructions file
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

// instructionSnippet is the instruction block: a pointer to the skill and the guide,
// then the core workflow, naming cli.
func instructionSnippet(cli string) string {
	var b strings.Builder
	b.WriteString("## Stage (task queue)\n\n")
	b.WriteString("Use `" + cli + "` to queue, plan and track work in Stage. Load the `stage` skill for the workflow; `" + cli + " guide` and `" + cli + " help` cover the rest.")
	if cli != "stage" {
		b.WriteString(" The skill says `stage`; on this machine the CLI is `" + cli + "`.")
	}
	b.WriteString("\n\n")
	for _, l := range []string{
		"`" + cli + " context`: your session, project, owning task and tree",
		"`" + cli + " task add --title TITLE --prompt PROMPT`: queue a task (`--claim` to take it yourself)",
		"`" + cli + " next --claim`: take the next ready task and print its brief",
		"`" + cli + " task done ID --summary TEXT`: report a task finished",
		"`" + cli + " task notes ID add --text TEXT`: record a finding or decision",
	} {
		b.WriteString("- " + l + "\n")
	}
	return b.String()
}
