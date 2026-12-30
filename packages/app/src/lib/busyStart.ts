// Start asks first when it would put work on a busy machine (DESIGN.md "Start on a busy machine", docs/adr/0040-auto-machine.md):
// the picked machine is busy, or an Auto task finds every machine it can use busy. The server says who is busy
// (Machine.busy); this counts the tasks of one Start against it, as the server places them. Rendering: components/StartWhileBusy.tsx.
import type { HarnessConnection, Machine, Task } from "../api/types.ts";

export type StartingTask = Pick<Task, "state" | "connectionId" | "harness" | "projectId" | "launchBlock" | "autoMachine">;

export interface BusyStart {
  /** Tasks this Start covers, and how many of them land on a busy machine. */
  total: number;
  over: number;
  /** Every task that lands on a busy machine is Auto: all its machines are busy. */
  auto: boolean;
  /** Stage already waits to start all of them once a machine is free. */
  waits: boolean;
  /** Where the first of them goes. */
  target: Machine;
  machines: { machine: Machine; why: string }[];
}

/** Whether Start on this task lets Stage pick the machine: a started one stays where it ran. */
export const placesOnStart = (t: Pick<Task, "state" | "autoMachine">): boolean => t.autoMachine === true && t.state === "backlog";

/** The connections an Auto task can start on: its harness, on an online machine that has its project. */
export function autoConnections<C extends Pick<HarnessConnection, "id" | "machineId" | "harness" | "active" | "configured">>(
  t: Pick<Task, "harness" | "projectId">, connections: readonly C[], machines: readonly Machine[], hasProject: (connectionId: number, projectId: number) => boolean,
): C[] {
  return connections.filter((c) => c.active && c.configured && c.harness === t.harness && hasProject(c.id, t.projectId)
    && machines.some((m) => m.id === c.machineId && m.status === "online"));
}

export function busyStart(tasks: readonly StartingTask[], s: {
  machines: readonly Machine[];
  connections: readonly Pick<HarnessConnection, "id" | "machineId" | "harness" | "active" | "configured">[];
  hasProject: (connectionId: number, projectId: number) => boolean;
}): BusyStart | null {
  const added = new Map<number, number>();
  const runs = (m: Machine) => (m.load?.activeRuns ?? 0) + (added.get(m.id) ?? 0);
  const why = (m: Machine): string | null => {
    if (m.busy != null) return m.busy;
    const limit = m.runLimit ?? null;
    return limit !== null && runs(m) >= limit ? `${runs(m)} of ${limit} runs with these` : null;
  };
  const busy = new Map<number, { machine: Machine; why: string }>();
  let target: Machine | undefined;
  const over: StartingTask[] = [];
  for (const t of tasks) {
    const hosts = placesOnStart(t) ? autoConnections(t, s.connections, s.machines, s.hasProject) : s.connections.filter((c) => c.id === t.connectionId);
    const candidates = s.machines.filter((m) => hosts.some((c) => c.machineId === m.id))
      .toSorted((a, b) => Number(why(a) !== null) - Number(why(b) !== null) || runs(a) - runs(b));
    const [picked] = candidates;
    if (picked === undefined) continue;
    if (why(picked) !== null) {
      over.push(t);
      target ??= picked;
      for (const machine of candidates) if (!busy.has(machine.id)) busy.set(machine.id, { machine, why: why(machine) ?? "busy" });
    }
    added.set(picked.id, (added.get(picked.id) ?? 0) + 1);
  }
  if (target === undefined) return null;
  return {
    total: tasks.length, over: over.length, target, machines: [...busy.values()],
    auto: over.every(placesOnStart),
    waits: over.length === tasks.length && over.every((t) => t.launchBlock?.code === "machines_busy"),
  };
}

/** The dialog's question. `machine`: the one it leads with, so the UI can draw its glyph. */
export function busyQuestion(b: BusyStart): { text: string; machine: Machine | null } {
  const ask = b.total === 1 ? "Start anyway?" : `Start ${b.total} tasks anyway?`;
  if (b.over < b.total) return { text: `${b.over} of ${b.total} tasks would start on a busy machine. Start all anyway?`, machine: null };
  if (b.auto) return { text: `All machines are busy. ${ask}`, machine: null };
  if (b.machines.length === 1) return { text: `${b.target.label} is busy. ${ask}`, machine: b.target };
  return { text: `These machines are busy. ${ask}`, machine: null };
}
