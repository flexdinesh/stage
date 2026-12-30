// Machine load (GET /api/machines `load`; docs/adr/0038-machine-load.md): whether a machine has room for work. The server
// judges; this words it. Its history: lib/loadHistory.ts. Rendering: components/MachineLoad.tsx.
import type { LoadLevel, LoadResource, Machine, MachineLoad } from "../api/types.ts";
import { duration } from "./format.ts";

type LoadMachine = Pick<Machine, "status" | "os" | "load">;

export type LoadTone = "ok" | "need" | "bad" | "idle";

const TONE: Record<LoadLevel, LoadTone> = { ok: "ok", busy: "need", overloaded: "bad", unknown: "idle" };

/** Bytes in GB (1024-based, as the server words its reasons): one decimal under 10. */
export function gb(bytes: number): string {
  const n = bytes / 1024 ** 3;
  return `${n < 10 ? n.toFixed(1) : n.toFixed(0)} GB`;
}

const percent = (n: number) => `${Math.round(n)}%`;

export const memoryUsedPercent = (m: { totalBytes: number; availableBytes: number }): number => (100 * (m.totalBytes - m.availableBytes)) / m.totalBytes;

/** One number on the load line; `tone` where its resource is what made the machine busy or overloaded. */
export interface LoadFigure {
  key: LoadResource | "runs";
  before: string;
  value: string;
  after: string;
  tone: LoadTone | null;
}

export interface LoadView {
  tone: LoadTone;
  /** The verdict; null while there is none (then `text` alone says why). */
  word: string | null;
  text: string | null;
  figures: LoadFigure[];
}

/** The machine's load line; null hides it: an older server, or a machine its header already says is away. */
export function loadView(m: LoadMachine, now: number): LoadView | null {
  const load = m.load;
  if (load === undefined || m.status !== "online") return null;
  if (load.level === "unknown") {
    if (load.unknownReason === "offline") return null;
    const text = load.unknownReason !== "unsupported" ? "Collecting stats"
      : m.os === "linux" || m.os === "macos" ? "Update this worker to see its stats"
      : "No stats on this system";
    return { tone: "idle", word: null, text, figures: figures(load) };
  }
  const [worst] = load.reasons ?? [];
  const since = worst === undefined ? null : duration(worst.since, new Date(now).toISOString());
  return {
    tone: TONE[load.level],
    word: load.level,
    text: worst === undefined ? null : `${worst.message}${since === null ? "" : `, for ${since}`}`,
    figures: figures(load),
  };
}

/** Nothing without a reading: a run count alone is no load. */
function figures(load: MachineLoad): LoadFigure[] {
  if (load.sampledAt === undefined) return [];
  const tone = (r: LoadResource) => {
    const reason = load.reasons?.find((x) => x.resource === r);
    return reason === undefined ? null : TONE[reason.level];
  };
  const out: LoadFigure[] = [];
  if (load.cpu !== undefined) out.push({ key: "cpu", before: "cpu ", value: percent(load.cpu.usedPercent), after: "", tone: tone("cpu") });
  if (load.memory !== undefined) out.push({ key: "memory", before: "mem ", value: percent(memoryUsedPercent(load.memory)), after: "", tone: tone("memory") });
  if (load.disk !== undefined) out.push({ key: "disk", before: "disk ", value: gb(load.disk.freeBytes), after: " free", tone: tone("disk") });
  if (load.activeRuns !== undefined) out.push({ key: "runs", before: "", value: String(load.activeRuns), after: load.activeRuns === 1 ? " run" : " runs", tone: null });
  return out;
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

/** Settings › Connections with this machine's settings, its load first, open. */
export const machineStatsPath = (id: number): string => `/settings/connections?machine=${id}`;
