import type { HarnessConnection, Task, TreeSummary } from "../api/types.ts";
import { isStaleClaim } from "./agentRun.ts";
import type { ProjectLoad } from "./scope.ts";
import type { StatusItem } from "./status.ts";
import { isPaused } from "./tasks.ts";
import { byTreeGroup, treeGroup } from "./trees.ts";

/**
 * Task groups. The Tasks view lists `GROUP_KEYS` in order; the Dashboard lists `DASHBOARD_GROUPS`, which adds `stale`
 * (open agent claims gone quiet, ADR 0025).
 */
export type GroupKey = "needs" | "stale" | "done" | "ready" | "pickup" | "failed" | "running" | "paused" | "backlog" | "scheduled";

export const GROUP_KEYS: readonly GroupKey[] = ["needs", "done", "ready", "pickup", "failed", "running", "paused", "backlog", "scheduled"];

/**
 * The Dashboard's groups, in its order: what asks for the user (questions, stale claims, review, failures), then work
 * in motion and what is paused, then ready starts, then work waiting for an agent to pick it up.
 */
export const DASHBOARD_GROUPS: readonly GroupKey[] = ["needs", "stale", "done", "failed", "running", "paused", "ready", "pickup"];

/** Groups that ask nothing of the user: Running, Paused (they chose it) and Ready for pickup (an agent takes it). */
export const QUIET_GROUPS: readonly GroupKey[] = ["running", "paused", "pickup"];

export const parseGroupKey = (v: string | null): GroupKey | null => GROUP_KEYS.find((k) => k === v) ?? null;

type Grouped = Pick<Task, "id" | "state" | "readiness" | "runBy" | "acceptanceId" | "completedAt" | "closedAt" | "agentRun" | "pause" | "treePaused">;

/** Ready work an agent may take (ADR 0025): ready backlog run by agent, its tree not paused. A person can still Start it. */
export const readyForPickup = (t: Pick<Task, "state" | "readiness" | "runBy" | "acceptanceId" | "closedAt" | "treePaused">) =>
  t.treePaused !== true && t.acceptanceId === null && t.closedAt === null && t.state === "backlog" && t.readiness === "ready" && t.runBy === "agent";

/**
 * Whether a task lists in a group. Needs input and running hold every such task; the rest only work neither completed
 * nor closed in Stage. Backlog splits into ready to start, ready for pickup (run by agent) and the rest. Stale holds open claims
 * quiet past their stale time at `now` (the Dashboard lists them instead of under Running). Scheduled lists schedules,
 * never tasks. A task completed here lingers in Awaiting review.
 */
export function inGroup(key: GroupKey, t: Grouped, lingering: ReadonlySet<number>, now: number = Date.now()): boolean {
  switch (key) {
    case "stale":
      return isStaleClaim(t.agentRun, now);
    case "needs":
      return t.state === "needs_input";
    case "running":
      return t.state === "launching" || t.state === "running";
    case "done":
      return awaitingReview(t, lingering);
  }
  if (t.acceptanceId !== null || t.closedAt !== null) return false;
  if (key === "paused") return isPaused(t);
  if (isPaused(t)) return false;
  switch (key) {
    case "failed":
      // Status failed: a failed, interrupted or cancelled run (ADR 0031).
      return t.state === "failed" || t.state === "interrupted" || t.state === "cancelled";
    case "ready":
      return t.state === "backlog" && t.readiness === "ready" && t.runBy !== "agent" && t.treePaused !== true;
    case "pickup":
      return readyForPickup(t);
    case "backlog":
      // Ready work of a paused tree waits here until the tree resumes.
      return t.state === "backlog" && (t.readiness !== "ready" || t.treePaused === true);
    case "scheduled":
      return false;
  }
}

type Ordered = Grouped & Pick<Task, "createdAt" | "stateSince" | "readyAt">;

/** When a task entered a group: the key its row sorts on, so updates while it stays there never move it. */
function enteredGroup(key: GroupKey, t: Ordered): string {
  switch (key) {
    case "ready":
    case "pickup":
      return t.readyAt ?? t.stateSince ?? t.createdAt;
    case "backlog":
      return t.createdAt;
    case "paused":
      return t.pause?.pausedAt ?? t.stateSince ?? t.createdAt;
    default:
      return t.stateSince ?? t.createdAt;
  }
}

/**
 * A group's tasks in stable order: oldest arrival first (a queue: new rows append); ties by id. A row moves only when
 * it changes group.
 */
export function groupOrder<T extends Ordered>(key: GroupKey, tasks: readonly T[]): T[] {
  return tasks.toSorted((a, b) => Date.parse(enteredGroup(key, a)) - Date.parse(enteredGroup(key, b)) || a.id - b.id);
}

/** The tasks listing in a group (`inGroup`), in `groupOrder`. */
export const groupTasks = <T extends Ordered>(key: GroupKey, tasks: readonly T[], lingering: ReadonlySet<number>, now: number = Date.now()): T[] =>
  groupOrder(key, tasks.filter((t) => inGroup(key, t, lingering, now)));

type DashboardTask = Ordered & Pick<Task, "treeId">;
type DashboardTree = Pick<TreeSummary, "id" | "createdAt" | "status" | "counts" | "completedAt" | "pausedAt" | "runBy">;

/** A tree's Dashboard group: its Trees view group, with a ready tree run by agent under Ready for pickup. */
export function dashboardTreeGroup(tree: DashboardTree): GroupKey | null {
  const key = treeGroup(tree);
  if (key === "ready") return tree.runBy === "agent" ? "pickup" : "ready";
  return key === "waiting" || key === "completed" ? null : key;
}

/** One Dashboard group: its open trees, then its tasks outside any tree. */
export interface DashboardGroup<T extends DashboardTask, R extends DashboardTree> {
  key: GroupKey;
  trees: R[];
  tasks: T[];
}

/**
 * The Dashboard's non-empty groups in `DASHBOARD_GROUPS` order. A tree member never lists on its own: its open tree
 * lists once, under its most pressing step (`dashboardTreeGroup`); waiting and completed trees, and closed trees with
 * their members, stay off. The one exception is Stale: a stale claim lists on its own, a tree member's included (in an
 * open tree), so Release is one click away; it leaves Running. Trees list oldest created first (`byTreeGroup`), tasks
 * in `groupOrder`.
 */
export function dashboardGroups<T extends DashboardTask, R extends DashboardTree>(
  tasks: readonly T[],
  trees: readonly R[],
  lingering: ReadonlySet<number>,
  now: number = Date.now(),
): DashboardGroup<T, R>[] {
  const open = byTreeGroup(trees.filter((t) => t.status === "open"));
  const openTrees = new Set(open.map((t) => t.id));
  const stale = groupTasks("stale", tasks.filter((t) => t.treeId === null || openTrees.has(t.treeId)), lingering, now);
  const staleIds = new Set(stale.map((t) => t.id));
  const loose = tasks.filter((t) => t.treeId === null && !staleIds.has(t.id));
  return DASHBOARD_GROUPS.map((key) => ({
    key,
    trees: key === "stale" ? [] : open.filter((t) => dashboardTreeGroup(t) === key),
    tasks: key === "stale" ? stale : groupTasks(key, loose, lingering, now),
  })).filter((g) => g.trees.length + g.tasks.length > 0);
}

const rows = (g: Pick<DashboardGroup<DashboardTask, DashboardTree>, "trees" | "tasks">) => g.trees.length + g.tasks.length;

/** Rows that ask for the user: every group but the quiet ones, a tree counting once. */
export const needsYouCount = (groups: readonly DashboardGroup<DashboardTask, DashboardTree>[]) =>
  groups.reduce((n, g) => n + (QUIET_GROUPS.includes(g.key) ? 0 : rows(g)), 0);

/** The Dashboard's rows as a sidebar load (a tree counts once; no backlog). Paused and Ready for pickup count only as open. */
export function dashboardLoad(groups: readonly DashboardGroup<DashboardTask, DashboardTree>[]): ProjectLoad {
  const load = { need: 0, waiting: 0, run: 0, open: 0 };
  for (const g of groups) {
    const n = rows(g);
    load.open += n;
    if (g.key === "needs") load.need += n;
    else if (g.key === "running") load.run += n;
    else if (g.key !== "pickup" && g.key !== "paused") load.waiting += n;
  }
  return load;
}

/**
 * The harness notice above the Dashboard: `connect` when no connection of any harness is set up anywhere, else none
 * (a set-up connection's problems are the settings menu Status's: dashboardProblems). None while connections load (null).
 */
export function harnessNotice(connections: readonly Pick<HarnessConnection, "active" | "configured">[] | null): "connect" | null {
  if (connections === null) return null;
  return connections.some((c) => c.active && c.configured) ? null : "connect";
}

/** The settings menu Status problems (yellow or red items, worst first) as the Dashboard's alerts. */
export function dashboardProblems(items: readonly StatusItem[]): (StatusItem & { tone: "need" | "bad" })[] {
  return items.flatMap((i) => (i.tone === "need" || i.tone === "bad" ? [{ ...i, tone: i.tone }] : []));
}

/** Tasks view tree filter (`?tree=`): every task, or only tasks outside any tree. */
export type TreeFilter = "any" | "none";

export const parseTreeFilter = (v: string | null): TreeFilter => (v === "none" ? "none" : "any");

/** Tasks the filter keeps, input order. */
export const filterByTree = <T extends Pick<Task, "treeId">>(tasks: readonly T[], filter: TreeFilter): T[] =>
  filter === "none" ? tasks.filter((t) => t.treeId === null) : [...tasks];

/** How long a task completed from the Dashboard keeps its Awaiting review row (with Undo). */
export const LINGER_MS = 6000;

/** Task id -> epoch ms its linger ends. */
export type Linger = ReadonlyMap<number, number>;

export const startLinger = (linger: Linger, id: number, now: number): Linger => new Map(linger).set(id, now + LINGER_MS);

export function endLinger(linger: Linger, id: number): Linger {
  const next = new Map(linger);
  next.delete(id);
  return next;
}

/** Drops ended lingers; returns the same map when none ended. */
export function pruneLinger(linger: Linger, now: number): Linger {
  const live = [...linger].filter(([, until]) => until > now);
  return live.length === linger.size ? linger : new Map(live);
}

/** When the next linger ends; null when none is running. */
export const nextLingerEnd = (linger: Linger): number | null => (linger.size === 0 ? null : Math.min(...linger.values()));

/** Awaiting review: a finished run without a current acceptance (not closed nor paused), or one completed here that still lingers. */
export const awaitingReview = (t: Pick<Task, "id" | "state" | "acceptanceId" | "closedAt" | "pause">, lingering: ReadonlySet<number>) =>
  t.state === "done" && t.closedAt === null && !isPaused(t) && (t.acceptanceId === null || lingering.has(t.id));

/** Per-device Dashboard group disclosure, kept in preference storage. */
export interface GroupFold {
  /** Groups the user collapsed, by key. */
  collapsed: string[];
  /** Needs-input episodes (`needsEpisode`) listed when Needs input was collapsed; any other one reopens it. */
  seen: string[];
}

/** Every group starts open. */
export const DEFAULT_FOLD: GroupFold = { collapsed: [], seen: [] };

/** One needs-input episode: re-entering needs input (a new question) is a new episode. */
export const needsEpisode = (t: Pick<Task, "id" | "stateSince">) => `${t.id}:${t.stateSince ?? ""}`;

const strings = (v: unknown): string[] | null =>
  Array.isArray(v) ? v.filter((s): s is string => typeof s === "string") : null;

/** Reads a stored fold; missing or malformed storage reads as the default. */
export function parseFold(raw: string | null): GroupFold {
  if (raw === null) return DEFAULT_FOLD;
  let v: unknown;
  try {
    v = JSON.parse(raw);
  } catch {
    return DEFAULT_FOLD;
  }
  if (typeof v !== "object" || v === null) return DEFAULT_FOLD;
  const collapsed = strings("collapsed" in v ? v.collapsed : null);
  if (collapsed === null) return DEFAULT_FOLD;
  return { collapsed, seen: strings("seen" in v ? v.seen : null) ?? [] };
}

/**
 * Whether a group renders collapsed. With `episodes` (Needs input's listed episodes), a collapsed group reopens while
 * it lists an episode not seen when it was collapsed.
 */
export const isFolded = (fold: GroupFold, key: string, episodes?: readonly string[]) =>
  fold.collapsed.includes(key) && (episodes?.every((e) => fold.seen.includes(e)) ?? true);

/** Flips a group as rendered. Collapsing with `episodes` records them as seen. */
export function toggleFold(fold: GroupFold, key: string, episodes?: readonly string[]): GroupFold {
  if (isFolded(fold, key, episodes)) return { ...fold, collapsed: fold.collapsed.filter((k) => k !== key) };
  return {
    collapsed: fold.collapsed.includes(key) ? fold.collapsed : [...fold.collapsed, key],
    seen: episodes === undefined ? fold.seen : [...episodes],
  };
}
