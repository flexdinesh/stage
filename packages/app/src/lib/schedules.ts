// Repeat presets <-> 5-field cron, summaries, and wall-time helpers for IANA zones.
// Pure: no React, no fetch (tests/schedules.test.mjs).

import type { RunBy, TaskState } from "../api/types.ts";

export const REPEAT_PRESETS = ["hourly", "daily", "weekdays", "weekly", "cron"] as const;
export type RepeatPreset = (typeof REPEAT_PRESETS)[number];

/** Form state of a repeat: preset fields plus the raw expression (used by "cron"). */
export interface RepeatSpec {
  preset: RepeatPreset;
  /** 0-59. */
  minute: number;
  /** 0-23 (ignored by hourly). */
  hour: number;
  /** 0 Sunday .. 6 Saturday (weekly only). */
  weekday: number;
  /** Raw expression (cron preset). */
  cron: string;
}

export const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"] as const;

export const DEFAULT_REPEAT: RepeatSpec = { preset: "daily", minute: 0, hour: 9, weekday: 1, cron: "0 9 * * *" };

const pad = (n: number) => String(n).padStart(2, "0");

/** The cron expression a spec saves as. */
export function buildCron(spec: RepeatSpec): string {
  switch (spec.preset) {
    case "hourly":
      return `${spec.minute} * * * *`;
    case "daily":
      return `${spec.minute} ${spec.hour} * * *`;
    case "weekdays":
      return `${spec.minute} ${spec.hour} * * 1-5`;
    case "weekly":
      return `${spec.minute} ${spec.hour} * * ${spec.weekday}`;
    case "cron":
      return spec.cron.trim().replace(/\s+/g, " ");
  }
}

function int(field: string, max: number): number | null {
  if (!/^\d{1,2}$/.test(field)) return null;
  const n = Number(field);
  return n <= max ? n : null;
}

/** Reads an expression back into the preset it matches, else the raw "cron" preset. */
export function parseCron(expr: string): RepeatSpec {
  const cron = expr.trim().replace(/\s+/g, " ");
  const raw: RepeatSpec = { ...DEFAULT_REPEAT, preset: "cron", cron };
  const f = cron.split(" ");
  if (f.length !== 5) return raw;
  const [mi = "", h = "", dom = "", mon = "", dow = ""] = f;
  const minute = int(mi, 59);
  if (minute === null || dom !== "*" || mon !== "*") return raw;
  if (h === "*" && dow === "*") return { ...raw, preset: "hourly", minute };
  const hour = int(h, 23);
  if (hour === null) return raw;
  if (dow === "*") return { ...raw, preset: "daily", minute, hour };
  if (dow === "1-5") return { ...raw, preset: "weekdays", minute, hour };
  const day = int(dow, 7);
  if (day === null) return raw;
  return { ...raw, preset: "weekly", minute, hour, weekday: day % 7 };
}

/** "every day at 02:00", "weekdays at 09:30", "every hour at :15", "Mondays at 02:00", "cron 0 *\/6 * * *". */
export function repeatSummary(spec: RepeatSpec): string {
  const at = `${pad(spec.hour)}:${pad(spec.minute)}`;
  switch (spec.preset) {
    case "hourly":
      return `every hour at :${pad(spec.minute)}`;
    case "daily":
      return `every day at ${at}`;
    case "weekdays":
      return `weekdays at ${at}`;
    case "weekly":
      return `${WEEKDAYS[spec.weekday] ?? "Sunday"}s at ${at}`;
    case "cron":
      return `cron ${buildCron(spec)}`;
  }
}

/** Summary straight from a stored expression. */
export const cronSummary = (expr: string) => repeatSummary(parseCron(expr));

// ---- Zones and wall time ----

export function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  } catch {
    return "UTC";
  }
}

/** IANA zones for a picker; always contains UTC and `include`. */
export function timeZones(include: string): string[] {
  let list: string[] = [];
  try {
    list = Intl.supportedValuesOf("timeZone");
  } catch {
    list = [];
  }
  const out = new Set(list);
  out.add("UTC");
  if (include !== "") out.add(include);
  return [...out].toSorted();
}

/**
 * A schedule preview input as one string, so a debounced copy compares by value and stays stable between renders
 * (a fresh object each render would restart the debounce forever). Neither a cron nor a zone holds a newline.
 */
export function previewKey(cron: string, tz: string): string {
  return `${cron}\n${tz}`;
}

/** The preview input a `previewKey` names; null for none. */
export function parsePreviewKey(key: string | null): { cron: string; tz: string } | null {
  if (key === null) return null;
  const at = key.indexOf("\n");
  return at < 0 ? null : { cron: key.slice(0, at), tz: key.slice(at + 1) };
}

export function validTimeZone(tz: string): boolean {
  if (tz === "") return false;
  try {
    return Intl.DateTimeFormat("en-US", { timeZone: tz }).resolvedOptions().timeZone !== "";
  } catch {
    return false;
  }
}

interface WallParts {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
}

const partFormats = new Map<string, Intl.DateTimeFormat>();

function wallParts(ms: number, tz: string): WallParts {
  let fmt = partFormats.get(tz);
  if (fmt === undefined) {
    fmt = new Intl.DateTimeFormat("en-US", {
      timeZone: tz,
      hourCycle: "h23",
      year: "numeric",
      month: "numeric",
      day: "numeric",
      hour: "numeric",
      minute: "numeric",
      second: "numeric",
    });
    partFormats.set(tz, fmt);
  }
  const get = (type: Intl.DateTimeFormatPartTypes) => Number(fmt.formatToParts(ms).find((p) => p.type === type)?.value ?? 0);
  return { year: get("year"), month: get("month"), day: get("day"), hour: get("hour") % 24, minute: get("minute"), second: get("second") };
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function zoneAbbr(ms: number, tz: string): string {
  try {
    const part = new Intl.DateTimeFormat("en-US", { timeZone: tz, timeZoneName: "short" })
      .formatToParts(ms)
      .find((p) => p.type === "timeZoneName");
    return part?.value ?? tz;
  } catch {
    return tz;
  }
}

/** "Nov 12 02:00" in tz, or "02:00" when it falls on today's date in tz (`short`). */
export function wallTime(iso: string, tz: string, opts: { short?: boolean; zone?: boolean; now?: number } = {}): string {
  const ms = new Date(iso).getTime();
  if (Number.isNaN(ms)) return "-";
  const p = wallParts(ms, tz);
  const n = wallParts(opts.now ?? Date.now(), tz);
  const today = p.year === n.year && p.month === n.month && p.day === n.day;
  const time = `${pad(p.hour)}:${pad(p.minute)}`;
  const date = opts.short === true && today ? time : `${MONTHS[p.month - 1] ?? ""} ${p.day} ${time}`;
  return opts.zone === true ? `${date} ${zoneAbbr(ms, tz)}` : date;
}

/**
 * How a schedule row shows its last spawned task. "quiet": a healthy or
 * finished run, plain meta text. "flag": a state chip, because the run failed
 * or keeps the next fire from spawning (`skip`, mirroring the server's skip
 * rule for launching/running/needs input, and for a backlog task waiting for
 * an agent on a schedule run by agent; run by Stage, backlog is not claimed
 * since only a held or not yet launched spawned task blocks). `runBy` is the
 * schedule's, standing in for the last task's.
 */
export type LastRun = { kind: "quiet"; word: string } | { kind: "flag"; skip: string | null };

export function lastRun(taskId: number, state: TaskState, runBy: RunBy): LastRun {
  switch (state) {
    case "launching":
    case "running":
      return { kind: "flag", skip: `skips while #${taskId} runs` };
    case "needs_input":
      return { kind: "flag", skip: `skips until #${taskId} is answered` };
    case "failed":
    case "interrupted":
      return { kind: "flag", skip: null };
    case "done":
      return { kind: "quiet", word: "finished" };
    case "backlog":
      return runBy === "agent" ? { kind: "flag", skip: `skips until #${taskId} is picked up` } : { kind: "quiet", word: "pending" };
    case "cancelled":
      return { kind: "quiet", word: state };
  }
}

/**
 * Why a schedule run by Stage with no harness yet cannot resume or run (the server answers destination_required); null
 * when it names a connection (the server checks the rest) or is run by agent, which needs none.
 */
export function scheduleDestinationBlock(s: { connectionId: number | null; runBy: RunBy }, action: "resume" | "run"): string | null {
  if (s.connectionId !== null || s.runBy === "agent") return null;
  return `Choose a harness and workspace in Edit before ${action === "resume" ? "resuming" : "running"}.`;
}

/** Run now waits for the caller's connections; nothing is wrong yet. */
export const CHECKING_RUN_ACCESS = "Checking access to this destination…";

/**
 * Teams v1: why Run now of a schedule run by Stage is disabled for this caller, who needs Start at its destination
 * (docs/api/shared-work.md#automation). Schedules carry no eligibility hint, so a destination missing from the caller's usable
 * connections is unavailable, and unknown while they load. Run by agent spawns without launching: never blocked here.
 */
export function scheduleRunAccess(s: { connectionId: number | null; runBy: RunBy }, access: { teams: boolean; usable: ((connectionId: number) => boolean) | undefined }): string | null {
  if (!access.teams || s.runBy !== "stage" || s.connectionId === null) return null;
  if (access.usable === undefined) return CHECKING_RUN_ACCESS;
  return access.usable(s.connectionId) ? null : "You don't have access to this schedule's destination. Ask its owner to share it, or choose another in Edit.";
}
