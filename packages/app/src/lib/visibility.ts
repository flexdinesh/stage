// Teams v1 work visibility in the app (docs/api.md#visibility, ADR 0033): Team work is every member's, private work
// is its owner's and the owner's agents'. The server decides every read and write; these helpers pick what a form sends
// and explain the choices it cannot make. Legacy and personal servers send no visibility and are sent none.
import type { Visibility } from "../api/types.ts";

/** What carries a scope: a task, tree, schedule or a tree prefill. Undefined on legacy servers. */
export interface Scoped {
  visibility?: Visibility | undefined;
}

export const VISIBILITY_LABELS: Record<Visibility, string> = { team: "Team", private: "Private" };

/** The form's one-line meaning of each choice. */
export function visibilityHint(v: Visibility, team: string | undefined): string {
  if (v === "private") return "Only you and your agents.";
  return team === undefined ? "Everyone in the team can see and edit it." : `Everyone in ${team} can see and edit it.`;
}

/** The mono meta word of private work (rows, detail meta, palette); null for Team work and legacy rows. */
export const privateWord = (w: Scoped): "private" | null => (w.visibility === "private" ? "private" : null);

/** The private word's tooltip: only its owner sees private work, so the viewer is the owner. */
export const PRIVATE_TITLE = "Private: only you and your agents see it";

/** Visibility of work on a legacy row reads as nothing: no control, no marker, nothing sent. */
const scopeOf = (w: Scoped): Visibility | null => w.visibility ?? null;

/** Two scopes conflict only when both are known and differ (legacy rows carry none). */
export function scopesDiffer(a: Scoped, b: Scoped): boolean {
  const x = scopeOf(a);
  const y = scopeOf(b);
  return x !== null && y !== null && x !== y;
}

/**
 * Why `task` cannot join `tree` (a tree and its members share one visibility; visibility never changes after
 * creation, so a move never widens or narrows it); null when it can. Shown on the tree row of Add to tree.
 */
export function treeJoinReason(task: Scoped & { id: number }, tree: Scoped): string | null {
  if (!scopesDiffer(task, tree)) return null;
  return tree.visibility === "private"
    ? `Private tree: #${task.id} is Team work and stays Team.`
    : `Team tree: #${task.id} is private and stays private.`;
}

/** Why a task cannot be added to `tree` (Add existing task's task rows); null when it can. */
export function memberJoinReason(task: Scoped, tree: Scoped): string | null {
  if (!scopesDiffer(task, tree)) return null;
  return task.visibility === "private" ? "Private: can't join a Team tree" : "Team work: can't join a private tree";
}

/** Why a new tree rooted at `task` cannot take `choice`: a new tree takes its root's visibility. */
export function newTreeReason(task: Scoped & { id: number }, choice: Visibility): string | null {
  const root = scopeOf(task);
  if (root === null || root === choice) return null;
  return `A new tree takes its root's visibility: #${task.id} is ${root === "private" ? "private" : "Team work"}.`;
}

/**
 * The read-only visibility line of a form that cannot choose it: an edit (set at creation only), a duplicate (copies
 * its source) or a new member of a tree (takes the tree's). Null on legacy servers.
 */
export function visibilityLine(w: Scoped, from: { kind: "own" } | { kind: "copy"; sourceId: number } | { kind: "tree"; title: string }, team: string | undefined): string | null {
  const v = scopeOf(w);
  if (v === null) return null;
  const meaning = v === "private" ? "only you and your agents" : team === undefined ? "everyone in the team" : `everyone in ${team}`;
  const origin = from.kind === "copy" ? ` · copies #${from.sourceId}` : from.kind === "tree" ? ` · from tree ${from.title}` : "";
  return `${VISIBILITY_LABELS[v]} · ${meaning}${origin}`;
}

/**
 * The visibility a create request sends: the chosen one on a Teams server for work that chooses (a standalone task or
 * a schedule); nothing on legacy servers (they reject the field) or for work that inherits a tree's scope.
 */
export function createVisibility(teams: boolean, choice: Visibility, inherits: boolean): { visibility?: Visibility } {
  return teams && !inherits ? { visibility: choice } : {};
}
