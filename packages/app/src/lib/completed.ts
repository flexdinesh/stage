import type { Task, TreeSummary } from "../api/types.ts";
import { outcomeAt } from "./tasks.ts";

/** Days the Completed groups (Tasks and Trees) look back. */
export const COMPLETED_DAYS = 7;

/** Start of the Completed window, floored to the hour so a query key stays stable between renders. */
export function completedWindowStart(now: number = Date.now()): string {
  const d = new Date(now - COMPLETED_DAYS * 24 * 3600 * 1000);
  d.setMinutes(0, 0, 0);
  return d.toISOString();
}

/**
 * Start of the Dashboard's recently completed read (rows completed there linger before leaving, and the live query
 * drops completed tasks): an hour back, floored to the hour so the query key stays stable.
 */
export function recentlyCompletedStart(now: number = Date.now()): string {
  const d = new Date(now - 3600 * 1000);
  d.setMinutes(0, 0, 0);
  return d.toISOString();
}

/** A completed (or closed) task or tree. */
export type CompletedItem = { kind: "task"; task: Task } | { kind: "tree"; tree: TreeSummary };

const completedAt = (item: CompletedItem): string | null =>
  item.kind === "task" ? outcomeAt(item.task) : item.tree.completedAt;

const completedMs = (item: CompletedItem): number => {
  const iso = completedAt(item);
  const ms = iso === null ? Number.NaN : new Date(iso).getTime();
  return Number.isNaN(ms) ? Number.NEGATIVE_INFINITY : ms;
};

/** Tasks and trees interleaved, newest completion (or close) first. Entries without one come last. */
export function mergeCompleted(tasks: readonly Task[], trees: readonly TreeSummary[] = []): CompletedItem[] {
  const items: CompletedItem[] = [
    ...tasks.map((task): CompletedItem => ({ kind: "task", task })),
    ...trees.map((tree): CompletedItem => ({ kind: "tree", tree })),
  ];
  return items.toSorted((a, b) => {
    const x = completedMs(a);
    const y = completedMs(b);
    return x === y ? 0 : y > x ? 1 : -1;
  });
}
