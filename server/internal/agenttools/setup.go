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
// when to use Stage, then the core commands, naming cli.
func instructionSnippet(cli string) string {
	var b strings.Builder
	b.WriteString("## Stage (tasks for future sessions)\n\n")
	b.WriteString("Stage holds tasks for future work: saved prompts that run later as their own agent sessions. Use `" + cli + "` only when I ask you to create or manage Stage tasks, or to work one. Create tasks on your own only when I have told you to. Do not check Stage for other requests: it is not this session's todo list, backlog or decision log.\n\n")
	b.WriteString("Load the `stage` skill for the workflow; `" + cli + " guide` and `" + cli + " help` cover the rest.")
	if cli != "stage" {
		b.WriteString(" The skill says `stage`; on this machine the CLI is `" + cli + "`.")
	}
	b.WriteString("\n\n")
	for _, l := range []string{
		"`" + cli + " task add --title TITLE --prompt PROMPT`: save a task to the backlog for a future session",
		"`" + cli + " next --claim`: when asked to work Stage tasks, take the next ready one and print its brief",
		"`" + cli + " context`: while working a Stage task, your session, project, owning task and tree",
		"`" + cli + " task journal ID add --text TEXT`: record a finding or decision on the Stage task you are working",
		"`" + cli + " task done ID --summary TEXT`: report that task finished",
	} {
		b.WriteString("- " + l + "\n")
	}
	return b.String()
}
