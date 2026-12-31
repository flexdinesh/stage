// Which machines need the user: the header of Machines, its square in the navigation and the phone More tab read one count.
// Logic: lib/machineState.ts.
import { useHarnesses, useMachines } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import { machineAttention, type BrokenConnection } from "../lib/machineState.ts";
import { useNow } from "../lib/now.ts";
import { connectionOnly } from "../lib/sharing.ts";
import { useConnectionAvailability } from "./LaunchGate.tsx";

/** A machine's connections that need repair. */
export function useBrokenConnections(): (m: Pick<Machine, "connections">) => BrokenConnection[] {
  const harnesses = useHarnesses();
  const { broken, availability } = useConnectionAvailability();
  return (m) => m.connections.filter((c) => broken.includes(c.id)).map((c) => {
    const state = availability(harnesses.connection(c.id));
    return { name: harnesses.kindName(c.harness), state: state.kind === "broken" ? state.label : "unavailable" };
  });
}

/** The machines that need the user, worst tone first in `tone`. One reached only through its connections is its owner's to fix. */
export function useMachineAttention(): { machines: Machine[]; tone: "need" | "bad" | null } {
  const { machines } = useMachines();
  const brokenOn = useBrokenConnections();
  // A worker turns from away to missing with time alone.
  const now = useNow(60_000);
  const found = machines.flatMap((machine) => {
    const tone = connectionOnly(machine) ? null : machineAttention(machine, brokenOn(machine), now);
    return tone === null ? [] : [{ machine, tone }];
  });
  return { machines: found.map((f) => f.machine), tone: found.some((f) => f.tone === "bad") ? "bad" : found.length > 0 ? "need" : null };
}

export const attentionText = (n: number): string => `${n} ${n === 1 ? "needs" : "need"} attention`;
