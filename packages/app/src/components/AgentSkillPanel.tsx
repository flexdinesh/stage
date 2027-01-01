// A machine's Agent skill (its Settings tab, DESIGN.md "Machines"): how the Stage skill of its agents stands, where it is,
// and the actions on it. Stage installs and updates it by itself; only an edit or a failed write asks for the user.
import { useChangeMachineSkill, useHarnesses } from "../api/queries.ts";
import type { Machine, MachineSkill, MachineSkillAction } from "../api/types.ts";
import { placeReaders, skillProblem } from "../lib/agentSkill.ts";
import { Alert, Button, CommandBox, Detail, Details, ErrorText, Marker, Panel } from "./ui.tsx";

interface SkillAction {
  label: string;
  action: MachineSkillAction;
  primary?: boolean;
}

const REMOVE: SkillAction = { label: "Remove", action: "remove" };

const ACTIONS: Record<MachineSkill["status"], readonly SkillAction[]> = {
  current: [REMOVE],
  edited: [{ label: "Replace with Stage’s", action: "install", primary: true }, REMOVE],
  failed: [{ label: "Try again", action: "install", primary: true }],
  removed: [{ label: "Install", action: "install", primary: true }],
  none: [],
  worker_outdated: [],
};

const LINE: Partial<Record<MachineSkill["status"], string>> = {
  current: "Up to date. It updates with Stage.",
  removed: "Removed. Stage won’t add it back until you install it.",
  none: "No agents found. Stage adds it once Claude Code, Codex or OpenCode is there.",
  worker_outdated: "Update this worker first. Stage then adds the skill to its agents.",
};

export function AgentSkillPanel({ machine: m }: { machine: Machine }) {
  const { kindName } = useHarnesses();
  const change = useChangeMachineSkill();
  const skill = m.skill ?? null;
  if (skill === null) return null;
  const line = LINE[skill.status];
  const actions = ACTIONS[skill.status];
  const shown = skill.status === "removed" ? [] : skill.places;
  const pressed = change.isPending ? change.variables.action : null;
  return (
    <Panel title="Agent skill">
      <div className="flex flex-col gap-2.5">
        {line === undefined ? <SkillAlert skill={skill} machine={m.label} /> : (
          <div className="flex items-baseline gap-2 text-detail text-muted">
            <Marker tone={skill.status === "current" ? "ok" : "idle"} />
            <p className="min-w-0" role="status">{line}</p>
          </div>
        )}
        {shown.length === 0 ? null : (
          <Details>
            {shown.map((p) => (
              <Detail key={p.dir} label={placeReaders(p, kindName)}>
                {p.dir}
                {p.status === "edited" ? <span className="text-need-fg"> · edited</span>
                  : p.status === "failed" ? <span className="text-need-fg"> · couldn’t write</span>
                  : p.status === "removed" ? <span className="text-muted"> · removed</span> : null}
              </Detail>
            ))}
          </Details>
        )}
        {actions.length === 0 ? null : (
          <div className="flex flex-wrap gap-2">
            {actions.map((a) => (
              <Button key={a.action} small variant={a.primary === true ? "primary" : "secondary"} className="max-md:h-11" busy={pressed === a.action} disabled={pressed !== null}
                onClick={() => change.mutate({ id: m.id, action: a.action })} aria-label={`${a.label}: Stage skill on ${m.label}`}>
                {a.label}
              </Button>
            ))}
          </div>
        )}
        <ErrorText error={change.error} />
      </div>
    </Panel>
  );
}

function SkillAlert({ skill, machine }: { skill: MachineSkill; machine: string }) {
  const problem = skillProblem(skill);
  return (
    <Alert tone="need">
      <div className="flex min-w-0 flex-col gap-1.5">
        {problem === null ? (
          <>
            <p className="font-semibold text-fg">You edited this skill</p>
            <p>
              Stage won’t change your copy, so it can miss new features. Replacing it keeps yours next to it as <code className="font-mono">SKILL.md.edited</code>.
            </p>
          </>
        ) : (
          <>
            <p className="font-semibold text-fg">Couldn’t install on {machine}</p>
            <p className="wrap-anywhere">{problem.message}</p>
            {problem.command === undefined ? null : <CommandBox command={problem.command} />}
          </>
        )}
      </div>
    </Alert>
  );
}
