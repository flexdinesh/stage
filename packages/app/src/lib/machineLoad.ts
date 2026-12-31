// Machine load (GET /api/machines `load`; docs/adr/0038-machine-load.md): whether a machine has room for work. The server
// judges; this words it. Its history: lib/loadHistory.ts. Rendering: components/MachineLoad.tsx.
import type { LoadResource, Machine, MachineLoad } from "../api/types.ts";
import { duration } from "./format.ts";

type LoadMachine = Pick<Machine, "status" | "os" | "load">;

/** Bytes in GB (1024-based, as the server words its reasons), or TB: one decimal under 10. */
export function gb(bytes: number): string {
  const n = bytes / 1024 ** 3;
  if (n >= 1000) return `${(n / 1024).toFixed(1)} TB`;
  return `${n < 10 ? n.toFixed(1) : n.toFixed(0)} GB`;
}

const percent = (n: number) => `${Math.round(n)}%`;

export const memoryUsedPercent = (m: { totalBytes: number; availableBytes: number }): number => (100 * (m.totalBytes - m.availableBytes)) / m.totalBytes;

export interface MachineReading {
  key: LoadResource;
  /** "23%", or for the disk what is free. */
  value: string;
  /** How full it is, 0 to 100. */
  percent: number;
  /** What it is out of ("of 14 cores"), or how long it has been short ("busy for 6m"). */
  detail: string;
}

/** The machine's current cpu, memory and disk; nothing while it is away or was never read. */
export function machineReadings(m: LoadMachine, now: number): MachineReading[] {
  const load = m.load;
  if (load?.sampledAt === undefined || load.level === "unknown" || m.status !== "online") return [];
  const short = (key: LoadResource): string | null => {
    const reason = load.reasons?.find((r) => r.resource === key);
    const since = reason === undefined ? null : duration(reason.since, new Date(now).toISOString());
    return reason === undefined ? null : `${reason.level}${since === null ? "" : ` for ${since}`}`;
  };
  const { cpu, memory, disk } = load;
  const out: MachineReading[] = [];
  if (cpu !== undefined) out.push({ key: "cpu", value: percent(cpu.usedPercent), percent: cpu.usedPercent, detail: short("cpu") ?? `of ${coresText(cpu.cores)}` });
  if (memory !== undefined) {
    const used = memoryUsedPercent(memory);
    out.push({ key: "memory", value: percent(used), percent: used, detail: short("memory") ?? memoryText(memory) });
  }
  if (disk !== undefined) {
    out.push({
      key: "disk", value: `${gb(disk.freeBytes)} free`, percent: memoryUsedPercent({ totalBytes: disk.totalBytes, availableBytes: disk.freeBytes }),
      detail: short("disk") ?? `of ${gb(disk.totalBytes)}`,
    });
  }
  return out;
}

export const coresText = (n: number): string => `${Number(n.toFixed(1))} core${n === 1 ? "" : "s"}`;

/** "19 GB of 39 GB". */
export const memoryText = (m: NonNullable<MachineLoad["memory"]>): string => `${gb(m.totalBytes - m.availableBytes)} of ${gb(m.totalBytes)}${m.limited === true ? " limit" : ""}`;

/** Why a machine that answers shows no readings; null when it has them, is away, or its server never says. */
export function noReadings(m: LoadMachine): string | null {
  const load = m.load;
  if (load?.level !== "unknown" || m.status !== "online" || load.unknownReason === "offline") return null;
  return load.unknownReason !== "unsupported" ? "Collecting stats"
    : m.os === "linux" || m.os === "macos" ? "Update this worker to see its stats"
    : "No stats on this system";
}

/** A picker row's chip for a machine without room, the level alone so names fit beside it; null when it has room or nobody knows. */
export function loadChip(m: LoadMachine | undefined): { chip: string; chipTone: "need" | "bad" } | null {
  const level = m?.status === "online" ? m.load?.level : undefined;
  if (level !== "busy" && level !== "overloaded") return null;
  return { chip: level, chipTone: level === "busy" ? "need" : "bad" };
}

/** "studio is overloaded: memory low, 1.2 GB free, 4 runs", for a machine that is; else null. */
export function overloadText(m: LoadMachine & Pick<Machine, "label">): string | null {
  if (m.status !== "online" || m.load?.level !== "overloaded") return null;
  const why = m.load.reasons?.[0]?.message;
  const runs = m.load.activeRuns ?? 0;
  const parts = [...(why === undefined ? [] : [why]), ...(runs === 0 ? [] : [`${runs} run${runs === 1 ? "" : "s"}`])];
  return `${m.label} is overloaded${parts.length === 0 ? "" : `: ${parts.join(", ")}`}`;
}
