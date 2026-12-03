import type { Api } from "../api/client.ts";
import type { Destination, GroupEditInput, GroupWorkspace, Harness, Project, ProjectGroup } from "../api/types.ts";
import type { HostConnection } from "../platform/index.ts";
import { groupHarnesses } from "./harnessSets.ts";
import { hostAccessScope } from "./host.ts";

export const isCurrentGroup = (group: ProjectGroup): boolean =>
  group.archivedAt === null && group.state === "current";

export function groupWorkspaceSummary(group: ProjectGroup): string {
  const [only] = group.members;
  if (only === undefined) return "No workspaces";
  if (group.members.length === 1) return only.path || only.title;
  return `${group.members.length} workspaces`;
}

/** Why the harness won't start a session in this listed workspace, or null. */
export function groupWorkspaceBlocked(workspace: GroupWorkspace): string | null {
  return workspace.catalogState === "listed" && workspace.blockedReason ? workspace.blockedReason : null;
}

/**
 * A listed workspace in this exact group runs project actions, also one its harness won't start in: an action may fix that.
 * A member its harness archived runs them too (restoring it is one); it is never a destination, so the server checks its group.
 */
export function canRunProjectActions(projectId: number, workspace: GroupWorkspace, destinations: readonly Destination[] | undefined): boolean {
  if (workspace.catalogState === "archived") return true;
  return workspace.catalogState === "listed" && destinations?.some((row) =>
    (row.available || Boolean(row.reason)) && row.connectionId === workspace.connectionId && row.workspaceId === workspace.workspaceId &&
    row.groupProjectId === projectId,
  ) === true;
}

/** The title a rename saves: the trimmed input, or null (just close) when it is blank or unchanged. */
export function renamedTitle(input: string, current: string): string | null {
  const next = input.trim();
  return next === "" || next === current ? null : next;
}

/** What can tell a project apart from others with the same title. */
export interface DuplicateFacts {
  id: number;
  title: string;
  /** Labels of its live connections; of its replaced ones when none is live. */
  connections: readonly string[];
  /** The harnesses it runs on now, as its marks show them. */
  harnesses: readonly string[];
  /** Its primary workspace path ("" when unknown). */
  path: string;
  /** Whether any of its workspaces is on a live connection. */
  live: boolean;
}

/**
 * The one thing that tells a project from its same-named copies: its connection's label, its harness (the marks
 * already say it, so no text), the shortest folder that differs, `empty` on a copy with no listed workspace on a live
 * connection, else its id.
 */
export type DuplicateHint =
  | { kind: "connection"; text: string }
  | { kind: "harness" }
  | { kind: "folder"; text: string }
  | { kind: "empty" }
  | { kind: "id"; text: string };

/**
 * Hints for projects whose title (ignoring case) is shared. Within each set of copies, the first factor that is known
 * and different for every copy wins: connection, harness, folder, liveness, then id. Unique titles get none; with
 * liveness, only the empty copies get one.
 */
export function duplicateHints(projects: readonly DuplicateFacts[]): Map<number, DuplicateHint> {
  const byTitle = new Map<string, DuplicateFacts[]>();
  for (const project of projects) {
    const title = project.title.toLowerCase();
    byTitle.set(title, [...(byTitle.get(title) ?? []), project]);
  }
  const hints = new Map<number, DuplicateHint>();
  for (const copies of byTitle.values()) {
    if (copies.length < 2) continue;
    for (const [id, hint] of copyHints(copies)) hints.set(id, hint);
  }
  return hints;
}

function copyHints(copies: readonly DuplicateFacts[]): [number, DuplicateHint][] {
  if (allDistinct(copies.map((c) => setKey(c.connections))))
    return copies.map((c) => [c.id, { kind: "connection", text: unique(c.connections).join(", ") }]);
  if (allDistinct(copies.map((c) => setKey(c.harnesses)))) return copies.map((c) => [c.id, { kind: "harness" }]);
  const folders = distinctFolders(copies.map((c) => c.path));
  if (folders !== null) return copies.map((c, i) => [c.id, { kind: "folder", text: `${folders[i] ?? ""}/` }]);
  if (allDistinct(copies.map((c) => (c.live ? "live" : "empty"))))
    return copies.filter((c) => !c.live).map((c) => [c.id, { kind: "empty" }]);
  return copies.map((c) => [c.id, { kind: "id", text: `#${c.id}` }]);
}

/** Every value known ("" is unknown) and no two alike. */
function allDistinct(values: readonly string[]): boolean {
  return values.every((v) => v !== "") && new Set(values).size === values.length;
}

const unique = (values: readonly string[]): string[] => [...new Set(values)];
const setKey = (values: readonly string[]): string => unique(values).toSorted().join("\n");

/**
 * The shortest tail that differs across the paths: the folder names themselves, else their parent chains one level
 * at a time (`src`, then `work/src`). Null when no depth sets them all apart.
 */
function distinctFolders(paths: readonly string[]): string[] | null {
  const parts = paths.map((path) => path.split(/[\\/]/).filter((part) => part !== ""));
  if (parts.some((p) => p.length === 0)) return null;
  const deepest = Math.max(...parts.map((p) => p.length));
  for (let depth = 0; depth < deepest; depth++) {
    const values = parts.map((p) => (depth === 0 ? (p.at(-1) ?? "") : p.slice(Math.max(0, p.length - 1 - depth), -1).join("/")));
    if (allDistinct(values)) return values;
  }
  return null;
}

/** A project group's facts from its workspaces (the Projects page and the sidebar); `harnesses` are its marks. */
export function groupDuplicateFacts(
  group: Pick<ProjectGroup, "id" | "title" | "members">,
  connection: { label: (id: number) => string; active: (id: number) => boolean },
  harnesses: readonly string[],
): DuplicateFacts {
  const live = group.members.filter((m) => m.catalogState === "listed" && connection.active(m.connectionId));
  const held = live.length > 0 ? live : group.members;
  return {
    id: group.id,
    title: group.title,
    connections: held.map((m) => connection.label(m.connectionId)).filter((label) => label !== ""),
    harnesses,
    path: held[0]?.path ?? "",
    live: live.length > 0,
  };
}

/**
 * The sidebar's harness marks and duplicate hints per project, from its group's workspaces as the Projects page reads
 * them (a legacy binding is history, not liveness). None until the groups and connections load, so a row never
 * flashes a wrong hint or mark; a project without a group counts as having no workspace.
 */
export function sidebarProjectFacts(
  projects: readonly Pick<Project, "id" | "title">[],
  groups: readonly Pick<ProjectGroup, "id" | "members">[] | undefined,
  connection: { label: (id: number) => string; active: (id: number) => boolean; harness: (id: number) => Harness | null },
  order: readonly Harness[],
): { kinds: Map<number, Harness[]>; hints: Map<number, DuplicateHint> } {
  if (groups === undefined) return { kinds: new Map(), hints: new Map() };
  const members = new Map(groups.map((g) => [g.id, g.members]));
  const harnessOf = (id: number) => (connection.active(id) ? connection.harness(id) : null);
  const kinds = new Map<number, Harness[]>();
  const facts = projects.map((p) => {
    const group = { id: p.id, title: p.title, members: members.get(p.id) ?? [] };
    const marks = groupHarnesses(group.members, harnessOf, order);
    kinds.set(p.id, marks);
    return groupDuplicateFacts(group, connection, marks);
  });
  return { kinds, hints: duplicateHints(facts) };
}

/** The hint as words, for an accessible name ("stage, worker"). */
export function duplicateHintText(hint: DuplicateHint, harnessNames: readonly string[]): string {
  if (hint.kind === "harness") return harnessNames.join(", ");
  if (hint.kind === "empty") return "no workspace";
  return hint.text;
}

/** The native bridge routes to the current server, before React can unmount the previous view. */
export async function requestGroupEdit(
  api: Pick<Api, "editProjectGroup">,
  host: HostConnection | undefined,
  scope: string,
  input: GroupEditInput,
  signal: AbortSignal,
  token = "",
) {
  signal.throwIfAborted();
  if (hostAccessScope(host?.current() ?? null) !== scope) throw new Error("The server or account changed.");
  return api.editProjectGroup(input, signal, token);
}
