// One item per set-up harness connection on every machine (lib/connections.ts connectionStatusItem): the Dashboard's
// alerts and a machine's Harnesses panel read them.

import type { Harness } from "../api/types.ts";
import type { MachinePresence } from "./machines.ts";

export type StatusTone = "ok" | "need" | "bad" | "idle";

export interface StatusItem {
  key: string;
  name: string;
  tone: StatusTone;
  /** Short state ("connected", "expired"); its machine's while that cannot answer ("offline · 4d"), see `ownState`. */
  state: string;
  /** Sentence naming the item and its state ("T3 pairing expired"). */
  label: string;
  /** Its machine, which `label` may name (drawn with its glyph). */
  machine?: string | undefined;
  /** How its machine reads; unset on a single machine. */
  machinePresence?: MachinePresence;
  /** The harness `name` names (drawn with its mark). */
  harness?: Harness | undefined;
}

const RANK: Record<StatusTone, number> = { ok: 0, idle: 1, need: 2, bad: 3 };

/** Worst first, otherwise in the given order. */
export const problemsFirst = (items: readonly StatusItem[]): StatusItem[] => items.toSorted((a, b) => RANK[b.tone] - RANK[a.tone]);

/** The state a connection's row shows: its own, or null while its machine cannot answer (the machine's chip says why). */
export function ownState(item: Pick<StatusItem, "state" | "machinePresence">): string | null {
  return item.machinePresence === undefined || item.machinePresence.kind === "online" ? item.state : null;
}
