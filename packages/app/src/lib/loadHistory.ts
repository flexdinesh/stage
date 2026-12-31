// A machine's load over time (GET /api/machines/{id}/load/history; docs/adr/0038-machine-load.md), grouped into equal
// steps that line up with the local clock. Color follows how much is used, not the server's level: it shows busy and
// quiet hours on a machine that is never short of room. Rendering: components/LoadHistory.tsx.
import type { LoadBucket } from "../api/types.ts";
import { clockTime } from "./format.ts";

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;

/** What a chart shows: how many steps of how many minutes. `strip` is a machine row's. */
export const LOAD_VIEWS = {
  "1h": { step: 1, count: 60 },
  "24h": { step: 30, count: 48 },
  "7d": { step: 120, count: 84 },
  strip: { step: 60, count: 24 },
} as const;
export type LoadView = keyof typeof LOAD_VIEWS;
export type LoadRange = Exclude<LoadView, "strip">;

export interface LoadWindow { from: number; step: number; count: number }

/** The view's steps ending with the one under way, on whole local steps (half hours are not UTC's everywhere). */
export function loadWindow(view: LoadView, now: number): LoadWindow {
  const { step, count } = LOAD_VIEWS[view];
  const ms = step * MINUTE;
  const offset = new Date(now).getTimezoneOffset() * MINUTE;
  const end = (Math.floor((now - offset) / ms) + 1) * ms + offset;
  return { from: end - count * ms, step, count };
}

export type LoadSeries = "cpu" | "memory";

export interface LoadSlot {
  at: number;
  end: number;
  /** Average percent used; null where nothing was read. */
  cpu: number | null;
  cpuPeak: number | null;
  memory: number | null;
  memoryPeak: number | null;
  /** The most tasks that ran at once. */
  runs: number;
}

/** One slot per step of the window, whatever the server's clock made of its ends. */
export function loadSlots(w: LoadWindow, buckets: readonly LoadBucket[]): LoadSlot[] {
  const byTime = new Map(buckets.map((b) => [Date.parse(b.at), b]));
  return Array.from({ length: w.count }, (_, i) => {
    const at = w.from + i * w.step * MINUTE;
    const b = byTime.get(at);
    return {
      at,
      end: at + w.step * MINUTE,
      cpu: b?.cpuPercent ?? null,
      cpuPeak: b?.cpuPeak ?? null,
      memory: b?.memoryPercent ?? null,
      memoryPeak: b?.memoryPeak ?? null,
      runs: b?.runs ?? 0,
    };
  });
}

export const LOAD_HEATS = ["low", "medium", "high", "full"] as const;
export type LoadHeat = (typeof LOAD_HEATS)[number];

/** Where medium, high and full start, in percent used. Memory sits high on a healthy machine. */
export const HEAT_FROM: Record<LoadSeries, readonly [number, number, number]> = { cpu: [50, 80, 90], memory: [70, 85, 95] };

export function loadHeat(series: LoadSeries, percent: number): LoadHeat {
  const [medium, high, full] = HEAT_FROM[series];
  return percent >= full ? "full" : percent >= high ? "high" : percent >= medium ? "medium" : "low";
}

/** "14:00", local. */
export const clock = (ms: number): string => clockTime(new Date(ms).toISOString());

/** "14:00 to 17:00" */
export const spanText = (from: number, to: number): string => `${clock(from)} to ${clock(to)}`;

const SPAN = 3 * HOUR;
/** Less of the day than this has no busiest or quietest part. */
const ENOUGH = 9 * HOUR;
/** Percentage points between them, under which a day is steady. */
const STEADY = 10;

/** A day in a line: its busiest and quietest three hours by cpu. */
export function daySummary(slots: readonly LoadSlot[]): string {
  const read = slots.filter((s) => s.cpu !== null);
  const [first] = read;
  if (first === undefined) return "No readings yet";
  const each = first.end - first.at;
  if (read.length * each < ENOUGH) return `Readings since ${clock(first.at)}`;
  const size = SPAN / each;
  const spans = slots.flatMap((s, i) => {
    const part = slots.slice(i, i + size);
    const cpu = part.flatMap((p) => p.cpu ?? []);
    return cpu.length < size ? [] : [{ at: s.at, cpu: average(cpu) }];
  });
  const [any] = spans;
  if (any === undefined) return `Readings since ${clock(first.at)}`;
  const busiest = spans.reduce((a, b) => (b.cpu > a.cpu ? b : a), any);
  const quietest = spans.reduce((a, b) => (b.cpu < a.cpu ? b : a), any);
  if (busiest.cpu - quietest.cpu < STEADY) return "Steady all day";
  return `Busiest ${spanText(busiest.at, busiest.at + SPAN)}, quietest ${spanText(quietest.at, quietest.at + SPAN)}`;
}

const average = (values: readonly number[]) => values.reduce((a, b) => a + b, 0) / values.length;

/** The cpu average and peak over the slots; null without readings. */
export function cpuTotals(slots: readonly LoadSlot[]): { average: number; peak: number } | null {
  const cpu = slots.flatMap((s) => s.cpu ?? []);
  return cpu.length === 0 ? null : { average: average(cpu), peak: Math.max(...slots.map((s) => s.cpuPeak ?? 0)) };
}

/** A week in a line: what it shows, or where its readings stop short of now ("Last readings Sun, 14:00"). */
export function weekSummary(slots: readonly LoadSlot[]): string {
  const last = slots.findLastIndex((s) => s.cpu !== null);
  const slot = slots[last];
  if (slot === undefined) return "No readings yet";
  return last >= slots.length - 2 ? "The last 7 days, in steps of two hours" : `Last readings ${weekday(slot.at)}, ${clock(slot.end)}`;
}

export const weekday = (ms: number): string => WEEKDAYS[new Date(ms).getDay()] ?? "";
const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

/** Axis labels, each at its place from 0 to 1: the days of a week, every six hours of a day, or the ends and middle of an hour. */
export function loadTicks(range: LoadRange, slots: readonly LoadSlot[]): { x: number; text: string }[] {
  if (range === "1h") return [{ x: 0, text: "1h ago" }, { x: 0.5, text: "30m ago" }, { x: 1, text: "now" }];
  if (range === "7d") {
    return slots.flatMap((s, i) => {
      const before = slots[i - 1];
      return before !== undefined && new Date(before.at).getDay() !== new Date(s.at).getDay() ? [{ x: i / slots.length, text: weekday(s.at) }] : [];
    });
  }
  return slots.flatMap((s, i) => {
    const d = new Date(s.at);
    return d.getHours() % 6 === 0 && d.getMinutes() === 0 ? [{ x: i / slots.length, text: clock(s.at) }] : [];
  });
}
