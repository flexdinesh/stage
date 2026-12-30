// The sidebar status: one kind, one tone and one sentence over everything Stage depends on: every set-up harness
// connection on every machine (lib/connections.ts connectionStatusItem). The settings menu's cog carries a badge for
// problems (statusBadge); its Status section lists the items.

import type { Harness } from "../api/types.ts";
import type { MachineLook, MachinePresence } from "./machines.ts";

export type StatusTone = "ok" | "need" | "bad" | "idle";

export interface StatusItem {
  key: string;
  /** Panel section ("Harnesses"). */
  group: string;
  name: string;
  tone: StatusTone;
  /** Short state ("connected", "expired"); its machine's while that cannot answer ("offline · 4d"), see `ownState`. */
  state: string;
  /** Sentence naming the item and its state ("T3 pairing expired"); the row's text when it is the only problem. */
  label: string;
  /** Its machine, which `group` and `label` may name (drawn with its glyph). */
  machine?: string | undefined;
  machineId?: number;
  machineLook?: MachineLook;
  /** How its machine reads, for the chip on the machine's header; unset on a single machine, which has no header. */
  machinePresence?: MachinePresence;
  /** The harness `name` names (drawn with its mark). */
  harness?: Harness | undefined;
  /** An expected absence (its machine offline a short while): idle, yet neither a problem nor still checking. */
  away?: true | undefined;
}

/** All healthy, a problem in its tone, still checking, or nothing set up. */
export type StatusKind = "ok" | "need" | "bad" | "checking" | "empty";

export interface StatusRow {
  kind: StatusKind;
  tone: StatusTone;
  text: string;
  /** Problems first (worst first), otherwise in the given order. */
  items: StatusItem[];
  problems: number;
}

const RANK: Record<StatusTone, number> = { ok: 0, idle: 1, need: 2, bad: 3 };
const isProblem = (i: StatusItem) => i.tone === "need" || i.tone === "bad";

/** `checking`: the item list itself is still loading. `empty`: the text with nothing set up. */
export function statusRow(items: readonly StatusItem[], opts: { checking: boolean; empty: string }): StatusRow {
  const sorted = items
    .map((item, i) => ({ item, i }))
    .toSorted((a, b) => RANK[b.item.tone] - RANK[a.item.tone] || a.i - b.i)
    .map(({ item }) => item);
  const problems = sorted.filter(isProblem);
  const base = { items: sorted, problems: problems.length };
  const first = problems[0];
  if (first !== undefined) {
    const text = problems.length === 1 ? first.label : `${problems.length} need attention`;
    return { ...base, kind: first.tone === "bad" ? "bad" : "need", tone: first.tone, text };
  }
  if (sorted.length === 0) {
    return opts.checking ? { ...base, kind: "checking", tone: "idle", text: "Checking" } : { ...base, kind: "empty", tone: "idle", text: opts.empty };
  }
  if (opts.checking || sorted.some((i) => i.tone === "idle" && i.away !== true)) return { ...base, kind: "checking", tone: "idle", text: "Checking" };
  const away = [...new Set(sorted.filter((i) => i.away === true).map((i) => i.machine ?? i.name))];
  if (away.length > 0) return { ...base, kind: "ok", tone: "idle", text: away.length === 1 ? `${away[0]} offline` : `${away.length} machines offline` };
  return { ...base, kind: "ok", tone: "ok", text: "All connected" };
}

/** The state a connection's row shows: its own, or null while its machine cannot answer (the machine's chip says why). */
export function ownState(item: Pick<StatusItem, "state" | "machinePresence">): string | null {
  return item.machinePresence === undefined || item.machinePresence.kind === "online" ? item.state : null;
}

/** Groups in first-seen order, for the panel's sections. */
export function statusGroups(items: readonly StatusItem[]): { group: string; items: StatusItem[] }[] {
  const groups = new Map<number | string, { group: string; items: StatusItem[] }>();
  for (const item of items) {
    const key = item.machineId ?? item.group;
    const group = groups.get(key);
    if (group === undefined) groups.set(key, { group: item.group, items: [item] });
    else group.items.push(item);
  }
  return [...groups.values()];
}

/** The settings cog's corner badge: the problem count in the worst tone (red over yellow); none without a problem. */
export function statusBadge(row: StatusRow): { count: number; tone: "need" | "bad" } | null {
  if (row.problems === 0) return null;
  return { count: row.problems, tone: row.kind === "bad" ? "bad" : "need" };
}
