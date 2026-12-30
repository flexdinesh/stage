// The Stats page's dates (DESIGN.md "Stats"): one day, week, month or year, everything, or any first and last day.
// A day is a local calendar day counted from 1970-01-01, so stepping never drifts over a clock change; it becomes an
// instant only for the API. Pure: no React.

const DAY_MS = 86_400_000;
const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

export const PERIOD_UNITS = ["day", "week", "month", "year", "all"] as const;
export type PeriodUnit = (typeof PERIOD_UNITS)[number];
const DEFAULT_UNIT: PeriodUnit = "month";

/**
 * `first` and `last` span the whole unit, so the last day can be ahead of today, and all time starts at 0
 * (`periodDays` keeps what can have work). "custom" is a range picked by hand.
 */
export interface Period {
  unit: PeriodUnit | "custom";
  first: number;
  last: number;
}

/** The days there is something to count on: the first recorded work to today. */
export interface PeriodBounds {
  since: number;
  today: number;
}

/** The local calendar day an instant falls on. */
export function dayOf(ms: number): number {
  const d = new Date(ms);
  return Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / DAY_MS;
}

const utc = (day: number) => new Date(day * DAY_MS);
const year = (day: number) => utc(day).getUTCFullYear();
const month = (day: number) => utc(day).getUTCMonth();
export const dayOfMonth = (day: number) => utc(day).getUTCDate();
/** 0 for Monday to 6 for Sunday. */
export const weekday = (day: number) => (((day + 3) % 7) + 7) % 7;
const dayAt = (y: number, m: number, d: number) => Date.UTC(y, m, d) / DAY_MS;

/** Local midnight at the start of a day, as the API takes it. */
function dayStart(day: number): string {
  const d = utc(day);
  return new Date(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()).toISOString();
}

const isoDay = (day: number) => utc(day).toISOString().slice(0, 10);

function parseDay(value: string | null): number | null {
  if (value === null || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return null;
  const ms = Date.parse(`${value}T00:00:00Z`);
  return Number.isNaN(ms) ? null : ms / DAY_MS;
}

/** The unit a day falls in. */
export function periodAt(unit: PeriodUnit, day: number, today: number): Period {
  const y = year(day);
  const m = month(day);
  switch (unit) {
    case "day": return { unit, first: day, last: day };
    case "week": return { unit, first: day - weekday(day), last: day - weekday(day) + 6 };
    case "month": return { unit, first: dayAt(y, m, 1), last: dayAt(y, m + 1, 0) };
    case "year": return { unit, first: dayAt(y, 0, 1), last: dayAt(y, 11, 31) };
    case "all": return { unit, first: 0, last: today };
  }
}

/** Another size around the same dates: the last day shown stays in view. */
export const resizePeriod = (p: Period, unit: PeriodUnit, today: number) => periodAt(unit, Math.min(p.last, today), today);

/** The days of a period that can have work. */
export function periodDays(p: Period, { since, today }: PeriodBounds): { first: number; last: number } {
  const last = Math.min(p.last, today);
  return { first: Math.min(Math.max(p.first, since), last), last };
}

/** The period before (-1) or after (1), as long as this one; null when nothing was recorded there, or it is ahead. */
export function stepPeriod(p: Period, by: -1 | 1, { since, today }: PeriodBounds): Period | null {
  if (p.unit === "all") return null;
  const length = p.last - p.first + 1;
  const next: Period = p.unit === "custom"
    ? { unit: "custom", first: p.first + by * length, last: p.last + by * length }
    : periodAt(p.unit, by < 0 ? p.first - 1 : p.last + 1, today);
  return next.last < since || next.first > today ? null : next;
}

/** The API's `from` (inclusive) and `to` (exclusive); neither for all time. */
export function periodQuery(p: Period): { from?: string; to?: string } {
  return p.unit === "all" ? {} : { from: dayStart(p.first), to: dayStart(p.last + 1) };
}

// ---- In the address ----

/** Every param a period uses; null leaves it out. The current month, the default, needs none. */
export function periodParams(p: Period, today: number): Record<"period" | "on" | "from" | "to", string | null> {
  if (p.unit === "custom") return { period: null, on: null, from: isoDay(p.first), to: isoDay(p.last) };
  const current = p.unit === "all" || p.last >= today;
  return { period: p.unit === DEFAULT_UNIT ? null : p.unit, on: current ? null : isoDay(p.last), from: null, to: null };
}

export function parsePeriod(params: URLSearchParams, today: number): Period {
  const from = parseDay(params.get("from"));
  const to = parseDay(params.get("to"));
  if (from !== null && to !== null) return customPeriod(from, to, today);
  const unit = PERIOD_UNITS.find((u) => u === params.get("period")) ?? DEFAULT_UNIT;
  return periodAt(unit, Math.min(parseDay(params.get("on")) ?? today, today), today);
}

/** Two picked days, in either order; the same day twice is that day. */
export function customPeriod(a: number, b: number, today: number): Period {
  if (a === b) return periodAt("day", Math.min(a, today), today);
  return { unit: "custom", first: Math.min(a, b, today), last: Math.min(Math.max(a, b), today) };
}

// ---- Words ----

/** A year is named only when it is not this one. */
const yearSuffix = (day: number, today: number) => (year(day) === year(today) ? "" : ` ${year(day)}`);
const shortMonth = (day: number) => (MONTHS[month(day)] ?? "").slice(0, 3);
export const monthTitle = (day: number) => `${MONTHS[month(day)] ?? ""} ${year(day)}`;

/** "3 Dec", "3 Dec 2025". */
export const dayText = (day: number, today: number) => `${dayOfMonth(day)} ${shortMonth(day)}${yearSuffix(day, today)}`;

/** "Sun 29 Nov". */
export const weekdayText = (day: number, today: number) => `${WEEKDAYS[weekday(day)] ?? ""} ${dayText(day, today)}`;

/** "14 to 20 Dec", "30 Nov to 6 Dec", "29 Dec 2025 to 4 Jan"; one day as "Sun 29 Nov". */
export function daysText(first: number, last: number, today: number): string {
  if (first === last) return weekdayText(first, today);
  const end = dayText(last, today);
  if (year(first) !== year(last)) return `${dayText(first, today)} to ${end}`;
  return `${dayOfMonth(first)}${month(first) === month(last) ? "" : ` ${shortMonth(first)}`} to ${end}`;
}

/** What the period is called between its arrows. */
export function periodLabel(p: Period, today: number): string {
  switch (p.unit) {
    case "all": return "All time";
    case "year": return String(year(p.first));
    case "month": return `${MONTHS[month(p.first)] ?? ""}${yearSuffix(p.first, today)}`;
    case "week": {
      const weeks = (periodAt("week", today, today).first - p.first) / 7;
      return weeks === 0 ? "This week" : weeks === 1 ? "Last week" : daysText(p.first, p.last, today);
    }
    case "day": return p.first === today ? "Today" : p.first === today - 1 ? "Yesterday" : weekdayText(p.first, today);
    case "custom": return daysText(p.first, p.last, today);
  }
}

// ---- Calendar ----

/** The first day of a day's month, `by` months away. */
export const monthStart = (day: number, by = 0) => dayAt(year(day), month(day) + by, 1);

/** The days of the month that starts on `first`, in order. */
export function monthDays(first: number): number[] {
  const count = monthStart(first, 1) - first;
  return Array.from({ length: count }, (_, i) => first + i);
}

/** The same day `by` months away, or that month's last day. */
export const addMonths = (day: number, by: number) => Math.min(monthStart(day, by) + dayOfMonth(day) - 1, monthStart(day, by + 1) - 1);
