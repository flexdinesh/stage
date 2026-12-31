import type { Project, Task, TaskState } from "../api/types.ts";
import { isPaused } from "./tasks.ts";

/** The lists where changing or clearing the project filter keeps the current view. */
export function isScopedPath(pathname: string): boolean {
  return pathname === "/" || /^\/(tasks|trees|notes|schedules|stats)\/?$/i.test(pathname);
}

/** The phone pages under the bottom tabs: the lists above, and Machines, which has no project. */
export function isTabPage(pathname: string): boolean {
  return isScopedPath(pathname) || /^\/machines\/?$/i.test(pathname);
}

/** Where picking a project leads: null on a list it filters in place, the notes list from a note, else the Dashboard. */
export function scopedHome(pathname: string): string | null {
  if (isScopedPath(pathname)) return null;
  return pathname.startsWith("/notes/") ? "/notes" : "/";
}

/**
 * Open work the Dashboard, Tasks view and sidebar read, including finished work awaiting review.
 */
export const LIVE_STATES: readonly TaskState[] = [
  "needs_input",
  "done",
  "backlog",
  "launching",
  "running",
  "failed",
  "interrupted",
  "cancelled",
];

/** What a task asks of the user (the Dashboard groups), or that it runs; null when neither. */
export type Attention = "need" | "review" | "ready" | "failed" | "run";

export function attentionOf(t: Pick<Task, "state" | "readiness" | "acceptanceId" | "closedAt" | "pause" | "treePaused">): Attention | null {
  if (t.state === "needs_input") return "need";
  if (t.state === "launching" || t.state === "running") return "run";
  if (t.acceptanceId !== null || isPaused(t)) return null;
  if (t.state === "done") return "review";
  // Status failed covers failed, interrupted and cancelled runs (ADR 0031).
  if (t.state === "failed" || t.state === "interrupted" || t.state === "cancelled") return "failed";
  if (t.state === "backlog" && t.readiness === "ready" && t.treePaused !== true) return "ready";
  return null;
}

/** One project's open work, for its sidebar row. */
export interface ProjectLoad {
  /** Needs input. */
  need: number;
  /** Awaiting review, ready or failed: the rest of what the Dashboard asks of the user. */
  waiting: number;
  /** Launching or running. */
  run: number;
  /** Anything not yet completed: the above plus backlog. */
  open: number;
}

export const EMPTY_LOAD: ProjectLoad = { need: 0, waiting: 0, run: 0, open: 0 };

/** Open work per project id. */
export function projectLoads(tasks: readonly Task[]): Map<number, ProjectLoad> {
  const out = new Map<number, ProjectLoad>();
  for (const t of tasks) {
    const kind = attentionOf(t);
    const backlog = t.state === "backlog" && t.acceptanceId === null;
    if (kind === null && !backlog) continue;
    const load = { ...(out.get(t.projectId) ?? EMPTY_LOAD) };
    load.open += 1;
    if (kind === "need") load.need += 1;
    else if (kind === "run") load.run += 1;
    else if (kind !== null) load.waiting += 1;
    out.set(t.projectId, load);
  }
  return out;
}

/** Sums loads (the All projects row). */
export function totalLoad(loads: Iterable<ProjectLoad>): ProjectLoad {
  const sum = { ...EMPTY_LOAD };
  for (const l of loads) {
    sum.need += l.need;
    sum.waiting += l.waiting;
    sum.run += l.run;
    sum.open += l.open;
  }
  return sum;
}

/** The sidebar's project lists. */
export interface SidebarProjects {
  pinned: Project[];
  /** Not pinned, with open work (or held: selected and gone quiet since). */
  active: Project[];
  /** Not pinned, nothing open: folded away. Selecting one leaves it here. */
  quiet: Project[];
}

const activity = (p: Project) => (p.lastActivityAt === null ? 0 : new Date(p.lastActivityAt).getTime());

/** Most recent activity first; never-active projects last, by title. */
export const byActivity = (a: Project, b: Project) => activity(b) - activity(a) || a.title.localeCompare(b.title);

/**
 * Sections follow state, never selection: a project is active while it has open work. `held` (the selected project, once
 * seen active) stays active after it goes quiet, so its row does not move under the user.
 */
export function sidebarProjects(
  projects: readonly Project[],
  loads: ReadonlyMap<number, ProjectLoad>,
  pinned: readonly number[],
  held: number | null,
): SidebarProjects {
  const out: SidebarProjects = { pinned: [], active: [], quiet: [] };
  for (const p of projects.toSorted(byActivity)) {
    if (pinned.includes(p.id)) out.pinned.push(p);
    else if ((loads.get(p.id)?.open ?? 0) > 0 || p.id === held) out.active.push(p);
    else out.quiet.push(p);
  }
  return out;
}

const ids = (v: unknown): number[] | null =>
  Array.isArray(v) ? v.filter((n): n is number => Number.isSafeInteger(n) && n > 0) : null;

/** Stored scope: a project id, or null (All projects) when missing or malformed. */
export function parseScope(raw: string | null): number | null {
  if (raw === null) return null;
  const n = Number(raw);
  return Number.isSafeInteger(n) && n > 0 ? n : null;
}

/** Stored pinned project ids; missing or malformed storage reads as none. */
export function parsePinned(raw: string | null): number[] {
  if (raw === null) return [];
  try {
    return ids(JSON.parse(raw)) ?? [];
  } catch {
    return [];
  }
}

export const togglePin = (pinned: readonly number[], id: number): number[] =>
  pinned.includes(id) ? pinned.filter((p) => p !== id) : [...pinned, id];
