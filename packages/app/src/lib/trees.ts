import type { Review, RunBy, Task, Tree, TreeCounts, TreeDetail, TreeSummary } from "../api/types.ts";
import { age, relativeTime } from "./format.ts";
import { finishedByLabel, REVIEW_LABELS, type StatusChip } from "./tasks.ts";
import { privateWord } from "./visibility.ts";

/** What layout and graph helpers need of a member. */
type Node = Pick<Task, "id" | "needs">;

/** Needs restricted to members of `nodes` (ids outside the set are ignored). */
function needsWithin<T extends Node>(nodes: readonly T[]): Map<number, number[]> {
  const ids = new Set(nodes.map((n) => n.id));
  return new Map(nodes.map((n) => [n.id, n.needs.filter((id) => ids.has(id) && id !== n.id)]));
}

/** Level per id: 0 for roots, else 1 + the deepest need (longest path from a root). Cycle-safe. */
function levelsById<T extends Node>(nodes: readonly T[]): Map<number, number> {
  const needs = needsWithin(nodes);
  const level = new Map<number, number>();
  const visiting = new Set<number>();
  const visit = (id: number): number => {
    const known = level.get(id);
    if (known !== undefined) return known;
    if (visiting.has(id)) return 0; // a loop (never valid server-side): stop descending
    visiting.add(id);
    let deepest = -1;
    for (const need of needs.get(id) ?? []) deepest = Math.max(deepest, visit(need));
    visiting.delete(id);
    level.set(id, deepest + 1);
    return deepest + 1;
  };
  for (const n of nodes) visit(n.id);
  return level;
}

/**
 * Member ids per level, roots first. A task's level is its longest need path from a root. Roots order by id; each
 * later band orders by the mean position of its needs in their own bands (so dependents sit under what they need),
 * ties by id.
 */
export function layoutLevels<T extends Node>(nodes: readonly T[]): number[][] {
  const level = levelsById(nodes);
  const needs = needsWithin(nodes);
  const bands: number[][] = [];
  for (const n of nodes) {
    const l = level.get(n.id) ?? 0;
    while (bands.length <= l) bands.push([]);
    bands[l]?.push(n.id);
  }
  const position = new Map<number, number>();
  const mean = (id: number): number => {
    const at = (needs.get(id) ?? []).map((need) => position.get(need)).filter((p) => p !== undefined);
    return at.length === 0 ? 0 : at.reduce((a, b) => a + b, 0) / at.length;
  };
  return bands.map((band, i) => {
    const keyed = band.map((id) => ({ id, key: i === 0 ? 0 : mean(id) }));
    const ordered = keyed.toSorted((a, b) => a.key - b.key || a.id - b.id).map((k) => k.id);
    ordered.forEach((id, p) => position.set(id, p));
    return ordered;
  });
}

/** True when `taskId` needing `needId` would close a loop: needId is the task or already (transitively) needs it. */
export function wouldCycle<T extends Node>(nodes: readonly T[], taskId: number, needId: number): boolean {
  if (taskId === needId) return true;
  const needs = needsWithin(nodes);
  const seen = new Set<number>();
  const stack = [needId];
  for (let id = stack.pop(); id !== undefined; id = stack.pop()) {
    if (id === taskId) return true;
    if (seen.has(id)) continue;
    seen.add(id);
    stack.push(...(needs.get(id) ?? []));
  }
  return false;
}

/** Members `taskId` may add as a need: not itself, not already a need, and not one that would loop. By id. */
export function needCandidates<T extends Node>(nodes: readonly T[], taskId: number): T[] {
  const task = nodes.find((n) => n.id === taskId);
  if (task === undefined) return [];
  return nodes
    .filter((n) => n.id !== taskId && !task.needs.includes(n.id) && !wouldCycle(nodes, taskId, n.id))
    .toSorted((a, b) => a.id - b.id);
}

// ---- Graph ----

/** A level's execution step: live work (or a ready task) in it, every member completed or closed, or still waiting. */
export type BandState = "now" | "done" | "waits";

export function bandState(members: readonly Member[]): BandState {
  const live = members.some(
    (m) => m.state === "launching" || m.state === "running" || m.state === "needs_input" || (m.state === "backlog" && m.readiness === "ready"),
  );
  if (live) return "now";
  if (members.length > 0 && members.every((m) => m.acceptanceId !== null || m.closedAt !== null)) return "done";
  return "waits";
}

/**
 * A need edge: met once the need completes, failed while it failed or is closed (a closed need never releases its
 * dependents), else waiting.
 */
export type EdgeState = "met" | "waiting" | "failed";

export function edgeState(need: Pick<Task, "status">): EdgeState {
  if (need.status === "completed") return "met";
  if (need.status === "failed" || need.status === "closed") return "failed";
  return "waiting";
}

export type GraphSize = { nodeW: number; nodeH: number; gapX: number; gapY: number };

export type GraphLayout = {
  width: number;
  height: number;
  /** Ids per level, as `layoutLevels`. */
  levels: number[][];
  /** Top-left corner of each node, in level order. */
  nodes: { id: number; level: number; x: number; y: number }[];
  /** Need -> dependent: a cubic from the need's bottom centre to just above the dependent, and its arrowhead. */
  edges: { from: number; to: number; path: string; arrow: string }[];
};

/**
 * Top-down layered layout: one row per level (`layoutLevels` order, so crossings stay low), each row centred on the
 * widest. Edges run from the bottom centre of a need to the top centre of its dependent.
 */
export function graphLayout<T extends Node>(nodes: readonly T[], size: GraphSize): GraphLayout {
  const { nodeW, nodeH, gapX, gapY } = size;
  const levels = layoutLevels(nodes);
  const widest = Math.max(0, ...levels.map((band) => band.length));
  const width = widest === 0 ? 0 : widest * nodeW + (widest - 1) * gapX;
  const height = levels.length === 0 ? 0 : levels.length * nodeH + (levels.length - 1) * gapY;
  const placed: GraphLayout["nodes"] = [];
  const at = new Map<number, { x: number; y: number }>();
  levels.forEach((band, level) => {
    const row = band.length * nodeW + (band.length - 1) * gapX;
    band.forEach((id, i) => {
      const p = { x: (width - row) / 2 + i * (nodeW + gapX), y: level * (nodeH + gapY) };
      at.set(id, p);
      placed.push({ id, level, ...p });
    });
  });
  const needs = needsWithin(nodes);
  const edges: GraphLayout["edges"] = [];
  for (const { id } of placed) {
    const b = at.get(id);
    if (b === undefined) continue;
    for (const need of needs.get(id) ?? []) {
      const a = at.get(need);
      if (a === undefined) continue;
      const x1 = a.x + nodeW / 2;
      const y1 = a.y + nodeH;
      const x2 = b.x + nodeW / 2;
      const y2 = b.y - 2;
      const bend = Math.max(gapY / 2, (y2 - y1) / 2);
      edges.push({
        from: need,
        to: id,
        path: `M${x1} ${y1}C${x1} ${y1 + bend} ${x2} ${y2 - bend} ${x2} ${y2}`,
        arrow: `M${x2 - 4} ${y2 - 5}L${x2} ${y2}L${x2 + 4} ${y2 - 5}`,
      });
    }
  }
  return { width, height, levels, nodes: placed, edges };
}

/** Fit both axes at the same scale, without enlarging a graph that already fits. */
export function graphFitScale(width: number, height: number, availableWidth: number, availableHeight: number): number {
  if (availableWidth <= 0 || availableHeight <= 0) return 1;
  return Math.min(1, availableWidth / width, availableHeight / height);
}

export const GRAPH_MAX_ZOOM = 2;

export function graphMinZoom(fitScale: number): number {
  return Math.min(0.35, fitScale);
}

export function clampGraphZoom(scale: number, fitScale: number): number {
  return Math.max(graphMinZoom(fitScale), Math.min(GRAPH_MAX_ZOOM, scale));
}

/** Find the scroll offset that keeps the same point under the zoom anchor, accounting for centered content. */
export function graphZoomScroll(
  scroll: number,
  anchor: number,
  previousScale: number,
  scale: number,
  contentSize: number,
  viewportSize: number,
  centered = false,
): number {
  const offset = (zoom: number) => centered ? Math.max(0, (viewportSize - contentSize * zoom) / 2) : 0;
  const point = (scroll + anchor - offset(previousScale)) / previousScale;
  const maxScroll = Math.max(0, Math.ceil(contentSize * scale) - viewportSize);
  return Math.max(0, Math.min(maxScroll, point * scale + offset(scale) - anchor));
}

// ---- Roll-up ----

/** What a member needs to roll up. */
type Member = Pick<Task, "state" | "readiness" | "acceptanceId" | "closedAt">;

/** Member counts by status; blocked and ready split backlog (same shape the server returns on tree lists). */
export function countMembers(members: readonly Pick<Task, "status" | "readiness">[]): TreeCounts {
  const c: TreeCounts = { total: members.length, backlog: 0, blocked: 0, ready: 0, running: 0, needsInput: 0, toReview: 0, failed: 0, completed: 0, closed: 0 };
  for (const m of members) {
    switch (m.status) {
      case "backlog":
        c.backlog++;
        if (m.readiness === "blocked") c.blocked++;
        if (m.readiness === "ready") c.ready++;
        break;
      case "needs_input":
        c.needsInput++;
        break;
      case "to_review":
        c.toReview++;
        break;
      default:
        c[m.status]++;
    }
  }
  return c;
}

/** One stretch of the state progress bar. `hollow` stretches have not started (blocked or waiting backlog). */
export interface Segment {
  key: "completed" | "closed" | "to_review" | "running" | "needs_input" | "failed" | "ready" | "waiting";
  label: string;
  tone: "ok" | "review" | "run" | "need" | "bad" | "idle";
  count: number;
  hollow: boolean;
}

/** The tree's most pressing next step: answer > start > retry > complete > running > waiting > done. */
export type NextAction =
  | { kind: "answer"; count: number }
  | { kind: "start"; count: number }
  | { kind: "retry"; count: number }
  | { kind: "complete"; count: number }
  | { kind: "running"; count: number }
  | { kind: "waiting"; count: number }
  | { kind: "done"; count: number };

export interface Rollup {
  counts: TreeCounts;
  /** Non-empty stretches, finished work first. */
  segments: Segment[];
  next: NextAction;
}

export function treeRollup(counts: TreeCounts): Rollup {
  const waiting = counts.backlog - counts.ready;
  const all: Segment[] = [
    { key: "completed", label: "completed", tone: "ok", count: counts.completed, hollow: false },
    { key: "closed", label: "closed", tone: "idle", count: counts.closed, hollow: false },
    { key: "to_review", label: "to review", tone: "review", count: counts.toReview, hollow: false },
    { key: "running", label: "running", tone: "run", count: counts.running, hollow: false },
    { key: "needs_input", label: "needs input", tone: "need", count: counts.needsInput, hollow: false },
    { key: "failed", label: "failed", tone: "bad", count: counts.failed, hollow: false },
    { key: "ready", label: "ready", tone: "idle", count: counts.ready, hollow: false },
    { key: "waiting", label: counts.blocked > 0 ? "blocked" : "backlog", tone: "idle", count: waiting, hollow: true },
  ];
  const next: NextAction =
    counts.needsInput > 0
      ? { kind: "answer", count: counts.needsInput }
      : counts.ready > 0
        ? { kind: "start", count: counts.ready }
        : counts.failed > 0
          ? { kind: "retry", count: counts.failed }
          : counts.toReview > 0
            ? { kind: "complete", count: counts.toReview }
            : counts.running > 0
              ? { kind: "running", count: counts.running }
              : waiting > 0
                ? { kind: "waiting", count: waiting }
                : { kind: "done", count: counts.completed + counts.closed };
  return { counts, segments: all.filter((s) => s.count > 0), next };
}

/** Trees view state cells, most pressing first: needs input, review, ready, failed, running, waiting, completed. */
export type TreeGroupKey = "needs" | "done" | "ready" | "failed" | "running" | "waiting" | "completed";

export const TREE_GROUP_KEYS: readonly TreeGroupKey[] = ["needs", "done", "ready", "failed", "running", "waiting", "completed"];

const NEXT_GROUP: Record<NextAction["kind"], TreeGroupKey> = {
  answer: "needs",
  complete: "done",
  start: "ready",
  retry: "failed",
  running: "running",
  waiting: "waiting",
  done: "completed",
};

export const parseTreeGroup = (v: string | null): TreeGroupKey | null => TREE_GROUP_KEYS.find((k) => k === v) ?? null;

/** A tree enters Completed when every member is completed or closed. Otherwise it follows its next step. */
export function treeGroup(tree: Pick<TreeSummary, "counts" | "completedAt">): TreeGroupKey {
  if (tree.completedAt !== null) return "completed";
  if (tree.counts.total === 0) return "waiting";
  return NEXT_GROUP[treeRollup(tree.counts).next.kind];
}

/** Trees in group order, most pressing first; within a group oldest created first, then id, so activity never moves a row. */
export function byTreeGroup<T extends Pick<TreeSummary, "id" | "createdAt" | "counts" | "completedAt">>(trees: readonly T[]): T[] {
  const rank = (t: T) => TREE_GROUP_KEYS.indexOf(treeGroup(t));
  return trees.toSorted((a, b) => rank(a) - rank(b) || Date.parse(a.createdAt) - Date.parse(b.createdAt) || a.id - b.id);
}

/** "7 tasks: 2 completed, 1 closed, 4 blocked" (state bar label). */
export function rollupLabel(r: Rollup): string {
  const n = r.counts.total;
  const parts = r.segments.map((s) => `${s.count} ${s.label}`);
  return `${n} task${n === 1 ? "" : "s"}${parts.length === 0 ? "" : `: ${parts.join(", ")}`}`;
}

/** Short mono status for the next action: "1 needs input", "2 ready", "2 to review", "all completed". */
export function nextActionText(next: NextAction): string {
  switch (next.kind) {
    case "answer":
      return `${next.count} need${next.count === 1 ? "s" : ""} input`;
    case "start":
      return `${next.count} ready`;
    case "retry":
      return `${next.count} failed`;
    case "complete":
      return `${next.count} to review`;
    case "running":
      return `${next.count} running`;
    case "waiting":
      return "waiting on needs";
    case "done":
      return "all completed";
  }
}

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

/** Distinct current-member project titles, sorted for tree lists and details. */
export function treeProjects(tree: TreeSummary | TreeDetail): string[] {
  const projects = "tasks" in tree ? tree.tasks.map((task) => task.projectTitle) : tree.projects;
  return [...new Set(projects)].toSorted();
}

/** A tree's member project as a row names it; `id` is null when an older server sent only titles (shown unlinked). */
export interface TreeProject {
  id: number | null;
  title: string;
}

/** Distinct current-member projects, sorted by title then id, for a tree list row or detail to name and link. */
export function treeProjectRefs(tree: TreeSummary | TreeDetail): TreeProject[] {
  if (!("tasks" in tree) && tree.projectRefs === undefined) return treeProjects(tree).map((title) => ({ id: null, title }));
  const refs = "tasks" in tree ? tree.tasks.map((task) => ({ id: task.projectId, title: task.projectTitle })) : (tree.projectRefs ?? []);
  const byId = new Map(refs.map((ref) => [ref.id, ref]));
  return [...byId.values()].toSorted((a, b) => (a.title < b.title ? -1 : a.title > b.title ? 1 : a.id - b.id));
}

/** A phone tree row's project: the one project's name, else "2 projects" ("No member projects" when empty). */
export function treeShortProject(tree: TreeSummary | TreeDetail): string {
  const projects = treeProjects(tree);
  if (projects.length === 0) return "No member projects";
  return projects.length === 1 ? projects[0] ?? "" : `${projects.length} projects`;
}

/** Distinct projects among a tree's members: member rows name the project only when there is more than one. */
export function memberProjectCount(tasks: Iterable<Pick<Task, "projectId">>): number {
  return new Set(Array.from(tasks, (t) => t.projectId)).size;
}

/**
 * "7 tasks · 2 projects · run by Stage" (then "review required" when it is, and "private" for private work inside a
 * team, `teams`) for a palette hit or a picker row.
 */
export function treeMeta(tree: TreeSummary | TreeDetail, teams: boolean): string {
  return treeMetaParts(tree, teams).join(" · ");
}

/** The parts of `treeMeta` up to the private word, the task count first. */
function plainMetaParts(tree: TreeSummary | TreeDetail): [tasks: string, projects: string, ...rest: string[]] {
  const tasks = "tasks" in tree ? tree.tasks.length : tree.counts.total;
  const projects = "tasks" in tree ? memberProjectCount(tree.tasks) : tree.projects.length;
  const parts: [string, string, ...string[]] = [plural(tasks, "task"), plural(projects, "project"), `run by ${runByLabel(tree.runBy)}`];
  // Agent may complete is the default, so only the exception is said; so is private, Team the default.
  return tree.review === "required" ? [...parts, "review required"] : parts;
}

/** The parts of `treeMeta`, the task count first. */
export function treeMetaParts(tree: TreeSummary | TreeDetail, teams: boolean): [tasks: string, ...rest: string[]] {
  const parts = plainMetaParts(tree);
  const word = privateWord(tree, teams);
  return word === null ? parts : [...parts, word];
}

/**
 * A tree list row's meta parts: `treeMetaParts` less the project count, since the row names its projects, and less
 * the private word, which the row marks itself (with its tooltip, and on phones too).
 */
export function treeRowMetaParts(tree: TreeSummary | TreeDetail): [tasks: string, ...rest: string[]] {
  const [tasks, , ...rest] = plainMetaParts(tree);
  return [tasks, ...rest];
}

/** What inState reads of a member. */
type Timed = Pick<Task, "state" | "readiness" | "stateSince" | "readyAt" | "createdAt" | "launchedAt" | "finishedAt" | "closedAt">;

/**
 * A member's time in its current state, for tree rows: "running 18m", "waiting 6m", "done 22h ago",
 * "ready 3h", "queued 2d", "closed 1d ago". `at` is the instant it counts from (exact time on hover). `blocked`: its
 * connection cannot launch it now, so a ready task reads queued.
 */
export function inState(t: Timed, now: number = Date.now(), { blocked = false }: { blocked?: boolean } = {}): { text: string; at: string } {
  const since = (fallback: string | null) => t.stateSince ?? fallback ?? t.createdAt;
  if (t.closedAt !== null) return { text: `closed ${relativeTime(t.closedAt, now)}`, at: t.closedAt };
  switch (t.state) {
    case "done": {
      const at = t.finishedAt ?? since(null);
      return { text: `done ${relativeTime(at, now)}`, at };
    }
    case "launching":
    case "running": {
      const at = since(t.launchedAt);
      return { text: `${t.state} ${age(at, now)}`, at };
    }
    case "needs_input": {
      const at = since(null);
      return { text: `waiting ${age(at, now)}`, at };
    }
    case "failed":
    case "interrupted":
    case "cancelled": {
      const at = since(t.finishedAt);
      return { text: `${t.state} ${relativeTime(at, now)}`, at };
    }
    case "backlog": {
      // A ready task its connection cannot launch (launchBlock) waits like any other: queued.
      if (t.readiness === "ready" && !blocked) {
        const at = t.readyAt ?? since(null);
        return { text: `ready ${age(at, now)}`, at };
      }
      const at = since(null);
      return { text: `queued ${age(at, now)}`, at };
    }
  }
}

/**
 * A narrow member row's state lead: the time in state ("ready 3h", "waiting 6m", "running 18m"), which starts with the
 * state, except where the status says more than the time: blocked (its tag, its needs follow), to review, completed
 * and closed.
 */
export function memberLeadText(chip: StatusChip, tag: string | null, whenText: string): string {
  if (chip === "backlog" && tag !== null && tag.startsWith("blocked")) return tag;
  if (chip === "to_review") return "to review";
  if (chip === "completed") return "completed";
  if (chip === "closed") return "closed";
  return whenText;
}

/** Every member completed or closed, at least one completed. */
export const treeCompleted = (tasks: readonly Pick<Task, "status">[]) =>
  tasks.some((t) => t.status === "completed") && tasks.every((t) => t.status === "completed" || t.status === "closed");

/** Completed or closed (ADR 0031): nothing starts, the tree and its members refuse changes until reopened. */
export const treeClosed = (tree: Pick<Tree, "status">) => tree.status !== "open";

/**
 * A finished tree's chip: completed in green, closed in grey; null while open. `allFinished`: every member is completed
 * or closed, so an open tree still reads completed in lists.
 */
export function treeOutcomeChip(tree: Pick<Tree, "status">, allFinished = false): { label: string; tone: "ok" | "idle" } | null {
  if (tree.status === "completed" || (tree.status === "open" && allFinished)) return { label: "completed", tone: "ok" };
  if (tree.status === "closed") return { label: "closed", tone: "idle" };
  return null;
}

/** Who finished the tree and why: `closed by you · "approach abandoned"`; null while open or when no one is named. */
export function treeProvenance(tree: Pick<Tree, "status" | "finishedBy" | "finishReason">): string | null {
  if (tree.status === "open" || tree.finishedBy === null) return null;
  const reason = tree.finishReason === null || tree.finishReason.trim() === "" ? "" : ` · "${tree.finishReason.trim()}"`;
  return `${tree.status} by ${finishedByLabel(tree.finishedBy)}${reason}`;
}

/** Why the tree cannot be completed or closed ("#4 is running"); null when no member is in progress. */
export function closeBlocker(tasks: readonly Pick<Task, "id" | "state" | "closedAt">[]): string | null {
  const busy = tasks
    .toSorted((a, b) => a.id - b.id)
    .find((t) => t.closedAt === null && (t.state === "launching" || t.state === "running" || t.state === "needs_input"));
  if (busy === undefined) return null;
  return busy.state === "needs_input" ? `#${busy.id} needs input` : `#${busy.id} is ${busy.state}`;
}

/** Members a Complete tree or Close tree would close with it: neither completed nor closed. */
export const closedWithTree = <T extends Pick<Task, "status">>(tasks: readonly T[]): T[] =>
  tasks.filter((t) => t.status !== "completed" && t.status !== "closed");

/** Row chip for a finished task: archived, or its tree completed or closed; null when open. */
export function taskClosedLabel(t: Pick<Task, "archivedAt" | "treeStatus">): string | null {
  if (t.archivedAt !== null) return "archived";
  if (t.treeStatus === "completed") return "tree completed";
  if (t.treeStatus === "closed") return "tree closed";
  return null;
}

/** Run by choices for a Segmented: Stage or Agent (ADR 0023). */
export const RUN_BY_OPTIONS: { value: RunBy; label: string }[] = [
  { value: "stage", label: "Stage" },
  { value: "agent", label: "Agent" },
];

/** "Stage" or "agent", as prose reads it ("run by Stage", "run by agent"). */
export const runByLabel = (runBy: RunBy) => (runBy === "stage" ? "Stage" : "agent");

/** What run by means for a backlog member: a root never starts on its own, whoever runs the tree. */
export function runByCaption(t: Pick<Task, "needs" | "runBy">): string {
  const agent = t.runBy === "agent";
  if (t.needs.length === 0) return agent ? "A root reads ready for an agent to claim, or for you to start." : "A root never starts on its own: start it, or give it a need.";
  return agent ? "Reads ready when its needs are completed; an agent claims it, or you start it." : "Starts on its own once every need is completed.";
}

/**
 * Who runs it, as the tree and task pages' strip says it: a title and the steps that path takes, read in one line. A
 * tree's roots wait for you; a standalone task has one step each.
 */
export const WHO_RUNS = {
  tree: {
    stage: { title: "Stage runs it", steps: ["you start ready roots", "Stage launches each next task as needs complete", "you review here"] },
    agent: { title: "My agent runs it", steps: ["Stage launches nothing", "paste one prompt into any agent", "it runs one session per task"] },
  },
  task: {
    stage: { title: "Stage runs it", steps: ["Start launches it into your harness and Stage follows the session"] },
    agent: { title: "My agent runs it", steps: ["paste one line into any agent; it claims the task and reports back"] },
  },
} satisfies Record<"tree" | "task", Record<RunBy, { title: string; steps: string[] }>>;

export type WhoRunsScope = keyof typeof WHO_RUNS;

/** One row of How they differ: what each path does, or one line when both do the same. `note` qualifies the label. */
export type WhoRunsRow = { label: string; note?: string } & ({ kind: "differs"; stage: string; agent: string } | { kind: "same"; both: string });

/**
 * How they differ (ADR 0016, 0023, 0025, 0026, 0030): what Stage running it and an agent running it mean for starting,
 * status, completion under `review`, stalls and questions. A tree adds where it runs, its next tasks and handoff.
 */
export function whoRunsDiffer(scope: WhoRunsScope, review: Review): WhoRunsRow[] {
  const required = review === "required";
  if (scope === "task") {
    return [
      { label: "Starts work", kind: "differs", stage: "Start launches it into its harness connection.", agent: "Your agent claims it from one pasted line. You can still Start it." },
      { label: "Status", kind: "differs", stage: "Stage follows the session.", agent: "What the agent reports." },
      {
        label: "Completes",
        note: REVIEW_LABELS[review],
        kind: "differs",
        stage: required ? "Waits for you to accept it once the session is done." : "On its own when done; otherwise you accept it.",
        agent: required ? "The agent's done report waits for you to accept it." : "The agent's done report completes it.",
      },
      { label: "Stalls", kind: "differs", stage: "A failed or interrupted session shows as such.", agent: "Stale with no report for a while (2h by default); you Release it." },
      { label: "Questions", kind: "same", both: "A question lists under Needs input. Answer it here in Stage or directly in the harness session." },
    ];
  }
  return [
    {
      label: "Starts work",
      kind: "differs",
      stage: "You start the ready roots. Stage launches every other task once its needs are completed.",
      agent: "Stage launches nothing. Your agent claims each ready task: one new session per task, or works them in order.",
    },
    { label: "Runs in", kind: "differs", stage: "Each task's harness connection, with its launch options (workspace, model).", agent: "Wherever your agent runs: any harness, its own sessions or subagents." },
    {
      label: "Status",
      kind: "differs",
      stage: "Stage follows the session: launching, running, needs input, then to review or failed.",
      agent: "What the agent reports: a claim moves it to running; it reports done, failed or a question.",
    },
    {
      label: "Completes",
      note: REVIEW_LABELS[review],
      kind: "differs",
      stage: required
        ? "Waits for you to accept it once the session is done."
        : "On its own when the session reports done or closes on an auto-complete connection; otherwise you accept it.",
      agent: required ? "The agent's done report waits for you to accept it." : "The agent's done report completes it.",
    },
    { label: "Next tasks", kind: "differs", stage: "Launch on their own as their needs complete.", agent: "Read ready, list under Ready for pickup and notify you; the agent claims them." },
    {
      label: "Stalls",
      kind: "differs",
      stage: "A failed or interrupted session shows as such; start it again or let an agent take it over.",
      agent: "A claim with no report for a while (2h by default) reads stale; you Release it. Stage never releases on its own.",
    },
    { label: "Questions", kind: "same", both: "A question lists under Needs input. Answer it here in Stage or directly in the harness session." },
    { label: "Context", kind: "same", both: "Each accepted need's result is handed to the next task (launch prompt or claim brief)." },
  ];
}

/** How they differ's closing line: what a switch does. A standalone task's switch launches nothing either way. */
export const WHO_RUNS_SWITCH: Record<WhoRunsScope, string> = {
  tree: "Switch any time while the tree is open. To my agent: nothing launches. Back to Stage: tasks whose needs are completed launch now (you confirm); open claims stay.",
  task: "Switch any time while it is in backlog; switching launches nothing.",
};

/**
 * Members Stage launches on its next reconcile when the tree switches back to run by Stage (ADR 0023): backlog
 * members with needs, all completed (they read ready), a harness to launch into and no open claim. Roots wait for a
 * start whoever runs the tree, so they never count.
 */
export const stageLaunches = <T extends Pick<Task, "id" | "state" | "needs" | "readiness" | "connectionId" | "acceptanceId" | "agentRun">>(tasks: readonly T[]): T[] =>
  tasks.filter((t) => t.state === "backlog" && t.needs.length > 0 && t.readiness === "ready" && t.connectionId !== null && t.acceptanceId === null && t.agentRun?.active !== true);

/** Up to this many launches are named by id in the switch's button and preview; more read as a count. */
const NAMED_LAUNCHES = 3;

/** The launches' ids, comma separated: "#2, #6". */
export const launchList = (launches: readonly Pick<Task, "id">[]): string => launches.map((t) => `#${t.id}`).join(", ");

/** What a switch back to Stage starts, named while short: "#69" or "#2 #6"; "5 tasks" past three. */
function launchName(launches: readonly Pick<Task, "id">[]): string {
  if (launches.length > NAMED_LAUNCHES) return `${launches.length} tasks`;
  return launches.map((t) => `#${t.id}`).join(" ");
}

/** The confirm button for a switch back to Stage: "Switch, launch #69". */
export const stageSwitchLabel = (launches: readonly Pick<Task, "id">[]): string => `Switch, launch ${launchName(launches)}`;

/** The first step of Stage's hover preview while a switch would launch: "launches #69 now". */
export const stageSwitchLead = (launches: readonly Pick<Task, "id">[]): string => `launches ${launchName(launches)} now`;

/**
 * Confirm line for a task joining a tree: a parallel root without needs, else runs after them. Notes Stage's launch
 * when every need is already completed in a tree run by Stage.
 */
export function joinSummary(
  taskId: number,
  needs: readonly Pick<Task, "id" | "acceptanceId">[],
  runBy: RunBy,
  treeTitle?: string,
): string {
  if (needs.length === 0) return `#${taskId} joins ${treeTitle ?? "the tree"} as a parallel root`;
  const after = `#${taskId} runs after ${needs.map((n) => `#${n.id}`).join(" ")}`;
  return runBy === "stage" && needs.every((n) => n.acceptanceId !== null) ? `${after}: starts right away` : after;
}

/** Where a member sits in the tree's level order (1-based), and the member count; null when not a member. */
export function treePosition(nodes: readonly Node[], taskId: number): { index: number; total: number } | null {
  const order = layoutLevels(nodes).flat();
  const at = order.indexOf(taskId);
  return at === -1 ? null : { index: at + 1, total: order.length };
}

/** The tree view with a member selected (`?task=`), so returning from task detail keeps the place. */
export function treeTaskPath(treeId: number, taskId: number): string {
  return `/trees/${treeId}?task=${taskId}`;
}

/** The selected member from a `?task=` value: its id when it names a current member, else null. */
export function pickedTask(param: string | null, nodes: readonly Pick<Task, "id">[]): number | null {
  if (param === null || !/^[1-9]\d*$/.test(param)) return null;
  const id = Number(param);
  return nodes.some((n) => n.id === id) ? id : null;
}
