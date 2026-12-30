// Which connections new work can pick (task and schedule forms, Add workspace) and which need repair in Settings. One
// rule for every picker and Settings' attention count: a placeholder never set up and a retired connection are not
// listed; an offline machine's connection stays choosable (it comes back); a broken one is fixed in Settings.
import type { HarnessConnection, Machine } from "../api/types.ts";
import type { HarnessSummary } from "./connections.ts";
import { isDisconnected } from "./harnesses.ts";
import { machineSetupAlert, machineSetupState } from "./machines.ts";
import { SETTINGS_PATH } from "./settings.ts";

export type ConnectionAvailability =
  /** Not a choice: retired, or a placeholder never set up (it holds nothing). */
  | { kind: "hidden" }
  /** Runs now (or its live status is still being read). */
  | { kind: "runnable" }
  /** Its machine is offline or still connecting: work can be planned and starts once it is back. */
  | { kind: "offline"; lastSeenAt: string | null }
  /** Needs repair in Settings: `label` is its chip, `reason` why. */
  | { kind: "broken"; label: string; reason: string };

type Connection = Pick<HarnessConnection, "active" | "configured" | "label" | "tasks" | "bindings">;

/**
 * After filtering empty placeholders, check the machine first. An offline worker's connection may read not set up after a
 * main server restart, and is still offline, not broken. `live` is its status on a ready machine (undefined while
 * checking). A machine may also record a connection omitted from the planning API (see connectionChoices).
 */
export function connectionAvailability(
  connection: Connection | undefined,
  machine: Pick<Machine, "kind" | "status" | "label" | "statusReason" | "lastSeenAt"> | undefined,
  live: Pick<HarnessSummary, "tone" | "state" | "label"> | undefined,
): ConnectionAvailability {
  if (connection === undefined || !connection.active) return { kind: "hidden" };
  const placeholder = !connection.configured && !isDisconnected(connection);
  if (placeholder) return { kind: "hidden" };
  const state = machine === undefined ? "ready" : machineSetupState(machine);
  if (state === "offline" || state === "negotiating") return { kind: "offline", lastSeenAt: machine?.lastSeenAt ?? null };
  if (state === "needs_update") return { kind: "broken", label: "needs update", reason: (machine === undefined ? null : machineSetupAlert(machine)) ?? "" };
  if (!connection.configured) return { kind: "broken", label: "disconnected", reason: "Not connected. Reconnect it in Settings." };
  if (live !== undefined && (live.tone === "need" || live.tone === "bad")) return { kind: "broken", label: live.state, reason: live.label };
  return { kind: "runnable" };
}

/** Preserve list order and saved selections. Only a runnable connection can be picked implicitly. */
export function connectionChoices<T extends { id: number }>(
  connections: readonly T[],
  availability: (c: T) => ConnectionAvailability,
  machines: readonly Pick<Machine, "kind" | "status" | "connections">[],
) {
  const choices: T[] = [];
  const runnable: number[] = [];
  const broken: number[] = [];
  for (const c of connections) {
    const state = availability(c);
    if (state.kind === "runnable" || state.kind === "offline") choices.push(c);
    if (state.kind === "runnable") runnable.push(c.id);
    if (state.kind === "broken") broken.push(c.id);
  }
  // GET /machines also lists recorded connections the machine profile no longer permits.
  // They have a Settings row, but GET /connections leaves them out of the planning catalog.
  const known = new Set(connections.map((c) => c.id));
  for (const machine of machines) {
    const state = machineSetupState(machine);
    if (state === "offline" || state === "negotiating") continue;
    for (const c of machine.connections) {
      if (!known.has(c.id) && c.label !== "") broken.push(c.id);
    }
  }
  return { choices, broken, sole: runnable.length === 1 ? runnable[0] : undefined };
}

/** Settings › Connections, scrolled to one connection's row (outlined there). */
export const connectionSettingsPath = (id: number): string => `${SETTINGS_PATH.connections}?connection=${id}`;

/** The picker footer: how many broken connections are left out, linked to the first one; else Manage connections. */
export function pickerFooter(broken: readonly number[]): { text: string | null; link: string; to: string } {
  const first = broken[0];
  if (first === undefined) return { text: null, link: "Manage connections", to: SETTINGS_PATH.connections };
  return { text: `${broken.length} unavailable`, link: "Fix in Settings", to: connectionSettingsPath(first) };
}
