// Machines and one machine's page (DESIGN.md "Machines"): paths, tabs and which machine a link means.
import type { Machine } from "../api/types.ts";

export const MACHINES_PATH = "/machines";

export type MachineTab = "overview" | "harnesses" | "setup" | "commands" | "settings";

export const machinePath = (id: number, tab: MachineTab = "overview"): string => `${MACHINES_PATH}/${id}${tab === "overview" ? "" : `/${tab}`}`;

/** The tab a machine page's last path step names; null for one it has not. */
export function machineTab(step: string | undefined): MachineTab | null {
  return step === undefined ? "overview" : step === "harnesses" || step === "setup" || step === "commands" || step === "settings" ? step : null;
}

/** A connection's row on its machine, for a link that knows only the connection: Machines leads on to it (`connectionRowPath`). */
export const connectionSettingsPath = (id: number): string => `${MACHINES_PATH}?connection=${id}`;

/** The row of connection `id`, outlined on its machine's Harnesses tab; null when no machine has it now (a previous one, on Machines itself). */
export function connectionRowPath(machines: readonly Pick<Machine, "id" | "connections">[], id: number): string | null {
  const machine = machines.find((m) => m.connections.some((c) => c.id === id));
  return machine === undefined ? null : `${machinePath(machine.id, "harnesses")}?connection=${id}`;
}

/** Where a link to the old Settings › Connections leads: the machine it named, else Machines with what it asked for. */
export function oldConnectionsPath(search: string): string {
  const machine = Number(new URLSearchParams(search).get("machine") ?? Number.NaN);
  return Number.isInteger(machine) && machine > 0 ? machinePath(machine) : `${MACHINES_PATH}${search}`;
}
