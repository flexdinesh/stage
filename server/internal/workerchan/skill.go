package workerchan

import "github.com/flexdinesh/stage/server/internal/agentskill"

// KindWorkerSkill (main -> worker) installs or removes the Stage skill of the
// worker machine's agents (ADR 0047). The worker answers its new
// agentskill.State, which Ready.Skill also carries.
const KindWorkerSkill = "worker.skill"

// CodeSkillUnmanaged: this worker was not installed by the Stage installer,
// so it does not manage the skill.
const CodeSkillUnmanaged = "skill_unmanaged"

// SkillRequest is KindWorkerSkill's body.
type SkillRequest struct {
	// Action is agentskill.ActionInstall or ActionRemove.
	Action string `json:"action"`
}

// SkillReply is KindWorkerSkill's result.
type SkillReply struct {
	Skill *agentskill.State `json:"skill"`
}
