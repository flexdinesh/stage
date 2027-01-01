// The Stage skill of a machine's agents (docs/adr/0047-agent-skill.md): what Settings > Agents and the machine's settings
// say about it.
import type { Harness, Machine, MachineSkill, MachineSkillPlace } from "../api/types.ts";
import type { ChipTone } from "../components/ui/tone.tsx";

export interface SkillRow {
  tone: ChipTone;
  state: string;
  /** What happens next, or what stopped it. */
  detail?: string;
  /** The agents there that read it. */
  agents: Harness[];
}

/** The place that couldn't be written; null when all could. */
export const skillProblem = (skill: MachineSkill) => skill.places.find((p) => p.problem !== undefined)?.problem ?? null;

/** A machine's line under Agents; null when Stage doesn't manage a skill there (a container, a build of your own). */
export function skillRow(m: Pick<Machine, "online" | "status" | "skill">): SkillRow | null {
  if (m.status === "needs_update") return { tone: "idle", state: "not connected", detail: "update its worker first", agents: [] };
  if (!m.online) return m.status === "negotiating" ? { tone: "idle", state: "connecting", agents: [] } : { tone: "idle", state: "offline", detail: "updates when it’s back", agents: [] };
  const skill = m.skill ?? null;
  if (skill === null) return null;
  const agents = skill.places.flatMap((p) => p.agents);
  switch (skill.status) {
    case "current":
      return { tone: "ok", state: "up to date", agents };
    case "edited":
      return { tone: "need", state: "edited by you", detail: "Stage won’t update it", agents };
    case "failed": {
      const summary = skillProblem(skill)?.summary;
      return { tone: "need", state: "couldn’t install", ...(summary === undefined ? {} : { detail: summary }), agents };
    }
    case "removed":
      return { tone: "idle", state: "removed", detail: "stays off until you install it", agents };
    case "none":
      return { tone: "idle", state: "no agents found", detail: "installs once one is there", agents };
    case "worker_outdated":
      return { tone: "idle", state: "not added yet", detail: "update its worker first", agents };
  }
}

/** Who reads a place, for its label. */
export const placeReaders = (p: Pick<MachineSkillPlace, "agents">, name: (kind: Harness) => string): string =>
  p.agents.length === 0 ? "Other agents" : p.agents.map(name).join(", ");
