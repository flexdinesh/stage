// How one machine stands, for its row on Machines and its page (DESIGN.md "Machines"): its chip, what needs a look, and
// whether anything does.
import type { Machine } from "../api/types.ts";
import { age, dateTime } from "./format.ts";
import { loadChip } from "./machineLoad.ts";
import { autoUpdateStuck, machinePresence, shortRef, updateFailed, updateNeedsUser, updateRetry } from "./machines.ts";

export interface MachineChip {
  tone: "ok" | "idle" | "need" | "bad";
  text: string;
  title?: string;
}

/** The machine's one chip: its presence, or its load level while it has no room. */
export function machineChip(m: Pick<Machine, "kind" | "status" | "lastSeenAt" | "os" | "load">, now: number): MachineChip {
  const load = loadChip(m);
  if (load !== null) return { tone: load.chipTone, text: load.chip };
  const { kind, tone, chip } = machinePresence(m, now);
  return { tone, text: chip, ...(m.lastSeenAt === null || kind === "online" ? {} : { title: `Last seen ${dateTime(m.lastSeenAt)}` }) };
}

/** A connection that needs repair, by its harness's name and its state. */
export interface BrokenConnection {
  name: string;
  state: string;
}

/**
 * What needs a look on a machine that answers, in a line; null when nothing does. Its chip already says it is
 * overloaded, offline or needs an update, so none of these repeats here, nor does what follows from them.
 */
export function machineProblem(m: Pick<Machine, "status" | "update" | "build">, broken: readonly BrokenConnection[]): string | null {
  if (m.status !== "online") return null;
  const parts = [...broken.map((c) => `${c.name} ${c.state}`), ...updateTrouble(m)];
  return parts.length === 0 ? null : parts.join(" · ");
}

/** A stuck update in words; none while Stage retries it. An older server names no problem. */
function updateTrouble(m: Pick<Machine, "status" | "update" | "build">): string[] {
  const problem = updateNeedsUser(m);
  if (problem !== null) return [`update needs you: ${problem.summary}`];
  if (m.update?.retry !== undefined) return [];
  return autoUpdateStuck(m) ? ["can't update itself"] : updateFailed(m) ? ["last update failed"] : [];
}

/** The tone of a machine that needs the user; null for one that does not. Busy does not count: it is working. */
export function machineAttention(m: Parameters<typeof machineProblem>[0] & Parameters<typeof machineChip>[0], broken: readonly BrokenConnection[], now: number): "need" | "bad" | null {
  const { tone, text } = machineChip(m, now);
  if (tone === "bad") return "bad";
  return machineProblem(m, broken) !== null || (tone === "need" && text !== "busy") ? "need" : null;
}

/** A machine's update in its quiet line: "retrying update in 4m", "behind"; null when it has nothing to say. */
export function machineUpdateNote(m: Pick<Machine, "status" | "label" | "update">, now: number): string | null {
  return updateRetry(m, now)?.short ?? (m.update?.status === "behind" ? "behind" : null);
}

/** The machines in a line, for the navigation: the one that needs the user and why, how many do, or who is online. */
export interface MachinesSummary<M> {
  tone: MachineChip["tone"];
  text: string;
  /** The one machine that needs the user and its reason; `text` is both. */
  one?: { machine: M; reason: string };
}

export function machinesSummary<M extends Pick<Machine, "label" | "online">>(machines: readonly M[], needing: readonly { machine: M; tone: "need" | "bad"; reason: string }[]): MachinesSummary<M> | null {
  const [first] = needing;
  if (first !== undefined) {
    if (needing.length > 1) return { tone: needing.some((n) => n.tone === "bad") ? "bad" : "need", text: attentionText(needing.length) };
    return { tone: first.tone, text: `${first.machine.label} · ${first.reason}`, one: { machine: first.machine, reason: first.reason } };
  }
  if (machines.length === 0) return null;
  const online = machines.filter((m) => m.online).length;
  const away = machines.length - online;
  return away === 0 ? { tone: "ok", text: `${online} online` }
    : { tone: "idle", text: [...(online === 0 ? [] : [`${online} online`]), `${away} offline`].join(" · ") };
}

export const attentionText = (n: number): string => `${n} ${n === 1 ? "needs" : "need"} attention`;

/** "updating to 1a2b3c4d5e6f · 3m" while an update runs on the machine; else null. */
export function machineUpdating(m: Pick<Machine, "update">, now: number): string | null {
  const last = m.update?.last;
  return last?.state === "running" ? `updating to ${shortRef(last.target)} · ${age(last.startedAt, now)}` : null;
}
