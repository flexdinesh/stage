// Teams v1 work visibility in the app (docs/api/shared-work.md#visibility, ADR 0033): Team work is every member's, private work
// is its owner's and the owner's agents'. The server decides every read and write; these helpers pick what a form sends
// and explain the choices it cannot make. Visibility is team UX: personal mode carries `visibility` (its implicit team)
// but shows none of it. Each helper that reads a work's scope takes `teams` (an active team: `useActiveTeam() !== null`;
// visibilityLine takes its name) and reads nothing without one.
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

/** Visibility as this view shows it: only inside a team. Personal (and legacy) work reads as having none. */
const scopeOf = (w: Scoped, teams: boolean): Visibility | null => (teams ? (w.visibility ?? null) : null);

/** The mono meta word of private work (rows, detail meta, palette); null for Team work, outside a team and legacy rows. */
export const privateWord = (w: Scoped, teams: boolean): "private" | null => (scopeOf(w, teams) === "private" ? "private" : null);

/** The private word's tooltip: only its owner sees private work, so the viewer is the owner. */
export const PRIVATE_TITLE = "Private: only you and your agents see it";

/** Two scopes conflict only inside a team, when both are known and differ (legacy rows carry none). */
export function scopesDiffer(a: Scoped, b: Scoped, teams: boolean): boolean {
  const x = scopeOf(a, teams);
  const y = scopeOf(b, teams);
  return x !== null && y !== null && x !== y;
}

/**
 * Why `task` cannot join `tree` (a tree and its members share one visibility; visibility never changes after
 * creation, so a move never widens or narrows it); null when it can. Shown on the tree row of Add to tree.
 */
export function treeJoinReason(task: Scoped & { id: number }, tree: Scoped, teams: boolean): string | null {
  if (!scopesDiffer(task, tree, teams)) return null;
  return tree.visibility === "private"
    ? `Private tree: #${task.id} is Team work and stays Team.`
    : `Team tree: #${task.id} is private and stays private.`;
}

/** Why a task cannot be added to `tree` (Add existing task's task rows); null when it can. */
export function memberJoinReason(task: Scoped, tree: Scoped, teams: boolean): string | null {
  if (!scopesDiffer(task, tree, teams)) return null;
  return task.visibility === "private" ? "Private: can't join a Team tree" : "Team work: can't join a private tree";
}

/** Why a new tree rooted at `task` cannot take `choice`: a new tree takes its root's visibility. */
export function newTreeReason(task: Scoped & { id: number }, choice: Visibility, teams: boolean): string | null {
  const root = scopeOf(task, teams);
  if (root === null || root === choice) return null;
  return `A new tree takes its root's visibility: #${task.id} is ${root === "private" ? "private" : "Team work"}.`;
}

/**
 * The read-only visibility line of a form that cannot choose it: an edit (set at creation only), a duplicate (copies
 * its source) or a new member of a tree (takes the tree's). Inside a team only (`team`, its name); null otherwise.
 */
export function visibilityLine(w: Scoped, from: { kind: "own" } | { kind: "copy"; sourceId: number } | { kind: "tree"; title: string }, team: string | null): string | null {
  if (team === null) return null;
  const v = scopeOf(w, true);
  if (v === null) return null;
  const meaning = v === "private" ? "only you and your agents" : `everyone in ${team}`;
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
