// Which machines need the user: the header of Machines, its square in the navigation and the phone More tab read one count.
// Logic: lib/machineState.ts.
import { useHarnesses, useMachines } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import { machineAttention, machineChip, machineProblem, machinesSummary, type BrokenConnection, type MachinesSummary } from "../lib/machineState.ts";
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

/**
 * The machines that need the user, the worst tone in `tone`, and every machine in a line (`summary`; null until they
 * load). One reached only through its connections is its owner's to fix.
 */
export function useMachineAttention(): { machines: Machine[]; tone: "need" | "bad" | null; summary: MachinesSummary<Machine> | null } {
  const { machines } = useMachines();
  const brokenOn = useBrokenConnections();
  // A worker turns from away to missing with time alone.
  const now = useNow(60_000);
  const found = machines.flatMap((machine) => {
    const broken = brokenOn(machine);
    const tone = connectionOnly(machine) ? null : machineAttention(machine, broken, now);
    return tone === null ? [] : [{ machine, tone, reason: machineProblem(machine, broken) ?? machineChip(machine, now).text }];
  });
  return {
    machines: found.map((f) => f.machine),
    tone: found.some((f) => f.tone === "bad") ? "bad" : found.length > 0 ? "need" : null,
    summary: machinesSummary(machines, found),
  };
}
