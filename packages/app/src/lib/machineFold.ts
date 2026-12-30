// Settings › Connections: what a machine's folded row and its Machine settings row say (DESIGN.md "Connections").
import type { Machine } from "../api/types.ts";
import { loadView, overloadText } from "./machineLoad.ts";
import { age } from "./format.ts";
import { autoUpdateStuck, shortRef, updateFailed } from "./machines.ts";

export interface MachineProblem {
  tone: "need" | "bad";
  text: string;
}

/**
 * What needs a look on a machine, for its folded row; null when nothing does. `broken`: its connections that need
 * repair, by harness name and state. Its chip already says it is offline or needs an update, so neither repeats here,
 * nor does what follows from them.
 */
export function machineProblem(m: Pick<Machine, "status" | "os" | "load" | "label" | "update" | "build">, broken: readonly { name: string; state: string }[]): MachineProblem | null {
  if (m.status !== "online") return null;
  const overloaded = overloadText(m) !== null;
  const parts = [
    ...(overloaded ? ["overloaded"] : []),
    ...broken.map((c) => `${c.name} ${c.state}`),
    ...(autoUpdateStuck(m) ? ["can't update itself"] : updateFailed(m) ? ["last update failed"] : []),
  ];
  return parts.length === 0 ? null : { tone: overloaded ? "bad" : "need", text: parts.join(" · ") };
}

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

/** "2 connections · 6 runs"; idle machines leave the runs out. */
export function machineContents(connections: number, m: Pick<Machine, "load">): string {
  const runs = m.load?.activeRuns ?? 0;
  return [connections === 0 ? "no connections" : count(connections, "connection"), ...(runs === 0 ? [] : [count(runs, "run")])].join(" · ");
}

/** "updating to 1a2b3c4d5e6f · 3m" while an update runs on the machine; else null. */
export function machineUpdating(m: Pick<Machine, "update">, now: number): string | null {
  const last = m.update?.last;
  return last?.state === "running" ? `updating to ${shortRef(last.target)} · ${age(last.startedAt, now)}` : null;
}

const UPDATE_WORD = { up_to_date: "up to date", behind: "behind", ahead: "newer build", diverged: "different build", unsupported: "updates by hand", unknown: null } as const;

/** "load ok · behind · updates auto": the settings a machine's drawer opens to, as they stand. */
export function machineSettingsLine(m: Pick<Machine, "status" | "os" | "load" | "update">, now: number): string {
  const word = loadView(m, now)?.word ?? null;
  const u = m.update;
  const parts = [word === null || word === "overloaded" ? word : `load ${word}`];
  if (u !== null) {
    if (u.last?.state === "running") parts.push("updating");
    else if (updateFailed(m)) parts.push("last update failed");
    else if (m.status !== "offline") parts.push(UPDATE_WORD[u.status]);
    parts.push(`updates ${u.policy}`);
  }
  return parts.filter((p) => p !== null).join(" · ");
}
