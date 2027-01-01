// Request bodies the task form (components/TaskForm.tsx) saves: a new task, a task edit, or a schedule.
import type { CreateScheduleRequest, CreateTaskRequest, Destination, ExecutionConfig, Harness, Review, RunBy, Schedule, Task, TaskWorkspace, UpdateScheduleRequest, UpdateTaskRequest, Visibility, Workspace, WorkspaceInventory } from "../api/types.ts";
import { changedFields } from "./changes.ts";
import type { TargetConnection } from "./runTarget.ts";
import { buildCron, parseCron } from "./schedules.ts";
import { taskEditBaseline, taskEditChanges } from "./tasks.ts";

/** The task-shaped config shared by task and schedule forms. */
export interface TaskTemplate {
  projectId?: number;
  title: string;
  prompt: string;
  /** Null: no harness yet (backlog, or a paused schedule); then no workspace and no execution config. */
  connectionId: number | null;
  workspaceId?: string | null;
  executionConfig?: ExecutionConfig;
  /** Stage picks the machine at start (a task with a workspace only; docs/adr/0040-auto-machine.md). */
  autoMachine?: true;
}

type SelectableWorkspace = Workspace & { workspaceId: string };

/** When Stage last created a task in the workspace; -Infinity (after every dated one) with none or an unreadable time. */
function lastTask(row: Workspace) {
  const at = row.lastTaskAt === null ? Number.NaN : Date.parse(row.lastTaskAt);
  return Number.isNaN(at) ? -Infinity : at;
}

/** Newest task first; workspaces without one tie. */
function byLastTask(a: Workspace, b: Workspace) {
  const x = lastTask(a);
  const y = lastTask(b);
  return x === y ? 0 : y > x ? 1 : -1;
}

function listedTaskWorkspaces(inventory: WorkspaceInventory | undefined, connectionId: number, projectId: number | undefined) {
  // Offline: the machine's last complete inventory (the server marks it unavailable when that refresh failed).
  const state = inventory?.inventory?.state;
  if (inventory === undefined || (state !== "ready" && state !== "offline")) return [];
  const inProject = (row: Workspace) => Number(row.groupProjectId === projectId);
  return inventory.workspaces.filter((row): row is SelectableWorkspace => (
    row.connectionId === connectionId && row.available && !row.harnessArchived && !!row.workspaceId
  )).toSorted((a, b) => inProject(b) - inProject(a) || byLastTask(a, b) ||
    a.title.localeCompare(b.title) || a.workspace.localeCompare(b.workspace));
}

/** Listed workspaces on the connection the harness will start sessions in: the project's first, then the most recent task's, then A-Z. */
export function availableTaskWorkspaces(inventory: WorkspaceInventory | undefined, connectionId: number, projectId: number | undefined) {
  return listedTaskWorkspaces(inventory, connectionId, projectId).filter((row) => !row.blockedReason);
}

/** Listed workspaces the harness won't start sessions in (blockedReason), shown but not choosable. */
export function blockedTaskWorkspaces(inventory: WorkspaceInventory | undefined, connectionId: number, projectId: number | undefined) {
  return listedTaskWorkspaces(inventory, connectionId, projectId).filter((row) => !!row.blockedReason);
}

/**
 * The project the server moves an edit to (a preview; the server decides). Work moved to another workspace stays in a
 * project that workspace belongs to (its group or its binding); otherwise it moves to the workspace's group project,
 * else its bound one, when that is a project the viewer can see (their team's); otherwise it keeps its own.
 */
export function editedProject(current: number, moved: boolean, workspace: Pick<Workspace, "projectId" | "groupProjectId"> | undefined,
  visible: (projectId: number) => boolean): number {
  if (!moved || workspace === undefined) return current;
  const homes = [workspace.groupProjectId ?? null, workspace.projectId].filter((id) => id !== null);
  if (homes.includes(current)) return current;
  return homes.find(visible) ?? current;
}

export function suggestedTaskWorkspace(rows: readonly SelectableWorkspace[], projectId: number | undefined) {
  const candidates = projectId === undefined ? rows : rows.filter((row) => row.groupProjectId === projectId);
  return candidates.length === 1 ? candidates[0] : undefined;
}

/** What identifies a workspace across connections and across form openings. */
export interface WorkspaceIdentity {
  identityKey: string;
  title: string;
  remote: string;
  groupProjectId: number | null;
}

export function workspaceIdentity(row: Workspace): WorkspaceIdentity {
  return { identityKey: row.identityKey, title: row.title, remote: row.remote, groupProjectId: row.groupProjectId ?? null };
}

/**
 * The same workspace among another connection's rows: its discovery identity (repository and subpath, or one directory
 * on one file host), narrowed by title when several share it; else the only row with its title in the same repository
 * or project. Undefined when none, or more than one, matches.
 */
export function matchingTaskWorkspace<T extends Workspace>(rows: readonly T[], like: WorkspaceIdentity): T | undefined {
  const only = (pool: readonly T[]) => (pool.length === 1 ? pool[0] : undefined);
  const titled = (pool: readonly T[]) => pool.filter((row) => row.title === like.title);
  const same = like.identityKey === "" ? [] : rows.filter((row) => row.identityKey === like.identityKey);
  if (same.length > 0) return only(same) ?? only(titled(same));
  return only(titled(rows).filter((row) => (like.remote !== "" && row.remote === like.remote) ||
    (like.groupProjectId !== null && row.groupProjectId === like.groupProjectId)));
}

/** Connections (of `choices`, in picker order) with an available workspace in the project. */
export function projectConnections(choices: readonly number[], destinations: readonly Destination[], projectId: number): number[] {
  return choices.filter((id) => destinations.some((d) => d.connectionId === id && d.available && d.groupProjectId === projectId));
}

/** When Stage last created a task in the project on the connection, from its inventory; -Infinity with none. */
export function projectRecency(inventory: WorkspaceInventory | undefined, connectionId: number, projectId: number): number {
  let newest = -Infinity;
  for (const row of inventory?.workspaces ?? []) {
    if (row.connectionId === connectionId && row.groupProjectId === projectId) newest = Math.max(newest, lastTask(row));
  }
  return newest;
}

export interface StartingConnection {
  connectionId: number | null;
  /** The start it replaced: that connection has no workspace in the form's project. */
  fellBackFrom: number | null;
}

/**
 * Where a new form opens: `start` (the last connection used on this device, else the default), unless the form has a
 * project that `start` has no workspace in and some connection does (`candidates`, from projectConnections). Then the
 * default when it is a candidate, else the only candidate, else the one with the project's newest task (`recency`),
 * else the first in picker order. Undefined: that needs `recency`, which is not read yet.
 */
export function startingConnection(s: {
  start: number | null;
  defaultId: number | null;
  projectId: number | undefined;
  candidates: readonly number[];
  recency: ((connectionId: number, projectId: number) => number) | undefined;
}): StartingConnection | undefined {
  const [first, ...rest] = s.candidates;
  const projectId = s.projectId;
  if (s.start === null || projectId === undefined || first === undefined || s.candidates.includes(s.start)) {
    return { connectionId: s.start, fellBackFrom: null };
  }
  const fallBack = (connectionId: number) => ({ connectionId, fellBackFrom: s.start });
  if (s.defaultId !== null && s.candidates.includes(s.defaultId)) return fallBack(s.defaultId);
  if (rest.length === 0) return fallBack(first);
  const recency = s.recency;
  if (recency === undefined) return undefined;
  return fallBack(rest.reduce((best, id) => (recency(id, projectId) > recency(best, projectId) ? id : best), first));
}

/** The harness after picking a machine (`kinds`: what it runs, in list order): the one in hand, else the last used there, else the first. */
export function machineHarness(kinds: readonly Harness[], inHand: Harness | null, lastThere: Harness | undefined): Harness | undefined {
  return [inHand, lastThere].find((kind) => kind != null && kinds.includes(kind)) ?? kinds[0];
}

/**
 * The connection an Auto choice reads its workspace and models from, among those running the harness: one that runs
 * now and has the project (`candidates`), the `current` one first.
 */
export function autoHome<T extends TargetConnection>(s: {
  harness: Harness;
  choices: readonly T[];
  runnable: (c: T) => boolean;
  candidates: readonly number[];
  current: number | null;
}): number | null {
  const on = s.choices.filter((c) => c.harness === s.harness);
  const online = on.filter(s.runnable);
  const pool = online.length > 0 ? online : on;
  const having = pool.filter((c) => s.candidates.includes(c.id));
  const best = having.length > 0 ? having : pool;
  return (best.find((c) => c.id === s.current) ?? best[0])?.id ?? null;
}

/** The Workspace line after changing machine or harness when the new one does not list the chosen workspace (null: Auto). */
export const noMatchingWorkspace = (machine: string | null) => `No matching workspace${machine === null ? "" : ` on ${machine}`}. Choose one.`;

/** The Workspace line when a new form opened on another machine or harness than the last used (or default) one. */
export const fallbackHint = (project: string | undefined, from: string, to: string) =>
  `No ${project === undefined ? "project" : project} workspace on ${from}. Using ${to}.`;

/** Preference storage key for the destination of the last work created on this device. */
export const LAST_DESTINATION_KEY = "stage-last-task-destination";

/** The destination a new form opens on: the last one used on this device. Work saved with no harness yet leaves it. */
export interface LastDestination {
  connectionId: number;
  /** Stage picked the machine: the connection gives the harness and workspace. */
  auto: boolean;
  workspace: WorkspaceIdentity | null;
  /** The harness last used on each machine, by machine id. */
  harnesses: Record<string, Harness>;
}

/** The last destination after creating work on `connection`. Auto names no machine, so it leaves their harnesses. */
export function rememberDestination(before: LastDestination | null, made: {
  connection: TargetConnection;
  auto: boolean;
  workspace: WorkspaceIdentity | null;
}): LastDestination {
  const { id, machineId, harness } = made.connection;
  return {
    connectionId: id, auto: made.auto, workspace: made.workspace,
    harnesses: { ...before?.harnesses, ...(made.auto ? {} : { [machineId]: harness }) },
  };
}

function parseIdentity(v: unknown): WorkspaceIdentity | null {
  if (typeof v !== "object" || v === null) return null;
  const identityKey = "identityKey" in v ? v.identityKey : null;
  const title = "title" in v ? v.title : null;
  const remote = "remote" in v ? v.remote : null;
  const groupProjectId = "groupProjectId" in v ? v.groupProjectId : null;
  if (typeof identityKey !== "string" || typeof title !== "string" || typeof remote !== "string") return null;
  if (groupProjectId !== null && typeof groupProjectId !== "number") return null;
  return { identityKey, title, remote, groupProjectId };
}

function parseHarnesses(v: unknown): Record<string, Harness> {
  if (typeof v !== "object" || v === null) return {};
  return Object.fromEntries(Object.entries(v).filter((e): e is [string, string] => typeof e[1] === "string"));
}

/** Null when unset or unreadable. Values saved before `auto` and `harnesses` read as without them. */
export function parseLastDestination(raw: string | null): LastDestination | null {
  if (raw === null) return null;
  let v: unknown;
  try {
    v = JSON.parse(raw);
  } catch {
    return null;
  }
  if (typeof v !== "object" || v === null || !("connectionId" in v)) return null;
  const connectionId = v.connectionId;
  if (typeof connectionId !== "number" || !Number.isInteger(connectionId)) return null;
  return {
    connectionId,
    auto: "auto" in v && v.auto === true,
    workspace: parseIdentity("workspace" in v ? v.workspace : null),
    harnesses: parseHarnesses("harnesses" in v ? v.harnesses : null),
  };
}

/** The Workspace line of a task with no harness yet: Stage won't launch it, but any agent can claim it. */
export const NO_HARNESS_TASK_LINE = "Any agent can claim it. Choose a machine to let Stage run it.";
/** The Workspace line of a schedule with no harness yet: it saves paused. */
export const NO_HARNESS_SCHEDULE_LINE = "Saves paused. Choose a machine to resume.";
/** The Workspace line of a schedule run by agent with no harness: it needs none. */
export const NO_HARNESS_AGENT_SCHEDULE_LINE = "Each run waits for an agent to claim it. A machine is optional.";

/**
 * The one line always kept under an editable Workspace field, so the form never moves: the destination status, else
 * what is still being read (`pending`: shown as a bar, the text for screen readers), else a note on the machine, else
 * the path (set in mono), else what is missing. With no harness yet the line says what that means for a task, or for a
 * schedule (`repeat`).
 */
export function workspaceLine(s: {
  status: string | null;
  /** The destination's workspaces are still being read. */
  loading: boolean;
  /** What matters more than the path: where the form opened, or what Auto, an offline or an overloaded machine means. */
  note?: string | null;
  path: string | null;
  checkingLaunch: boolean;
  backlogNeedsWorkspace: boolean;
  hasConnection: boolean;
  /** Saving a schedule: who runs its tasks. */
  repeat?: RunBy;
}): { text: string; isPath: boolean; pending?: true } {
  if (s.status !== null) return { text: s.status, isPath: false };
  if (s.loading) return { text: "Loading workspaces", isPath: false, pending: true };
  if (s.checkingLaunch) return { text: "Checking launch support", isPath: false, pending: true };
  if (s.note != null) return { text: s.note, isPath: false };
  if (s.path !== null) return { text: s.path, isPath: true };
  if (!s.hasConnection) {
    const text = s.repeat === undefined ? NO_HARNESS_TASK_LINE : s.repeat === "agent" ? NO_HARNESS_AGENT_SCHEDULE_LINE : NO_HARNESS_SCHEDULE_LINE;
    return { text, isPath: false };
  }
  if (s.backlogNeedsWorkspace) return { text: "Choose a workspace before starting this backlog task.", isPath: false };
  return { text: "No workspace selected", isPath: false };
}

/** Display the assignment from the task itself, including pathless destinations. */
export function taskWorkspaceLocation(workspace: TaskWorkspace): string {
  return workspace.path || workspace.externalId || `Binding #${workspace.bindingId}`;
}

/** A task's review choice; inherit takes the tree's (optional outside a tree). */
export type ReviewChoice = "inherit" | Review;

/**
 * The review choice a form opens with: the task's own, else inherit. Outside a tree inherit means optional, so an
 * explicit optional reads inherit there (the standalone form offers only Agent may complete and Review required).
 */
export function reviewChoice(review: Review | null, inTree: boolean): ReviewChoice {
  if (review === null || (!inTree && review === "optional")) return "inherit";
  return review;
}

/**
 * A schedule run by Stage with no harness saves paused (a draft); run by agent it needs none and stays live. runBy is
 * always sent, so an edit sees a switch.
 */
export function scheduleBody(
  template: TaskTemplate,
  s: { notes: string; attachmentIds: number[]; cron: string; tz: string; runBy: RunBy },
): CreateScheduleRequest {
  const { workspaceId, autoMachine: _, ...fields } = template;
  return {
    ...fields,
    ...(workspaceId == null ? {} : { workspaceId }),
    notes: s.notes,
    attachmentIds: s.attachmentIds,
    cron: s.cron,
    tz: s.tz,
    runBy: s.runBy,
    ...(template.connectionId === null && s.runBy === "stage" ? { paused: true } : {}),
  };
}

/**
 * A schedule edit sends only changed fields, so other edits keep the saved destination and repeat. Clearing the
 * connection also clears the workspace and pauses it in the same request.
 */
export function scheduleUpdateBody(before: Schedule, created: CreateScheduleRequest): UpdateScheduleRequest {
  // Visibility is set at creation only: an edit never sends it.
  const { visibility: _visibility, ...next } = created;
  const body = changedFields<UpdateScheduleRequest>({
    ...taskEditBaseline(before),
    notes: before.notes,
    cron: buildCron(parseCron(before.cron)),
    tz: before.tz,
    paused: before.paused,
    runBy: before.runBy,
  }, next);
  if (body.connectionId === null) return { ...body, workspaceId: null };
  if ((body.connectionId !== undefined || body.workspaceId !== undefined) && next.executionConfig !== undefined) {
    body.executionConfig = next.executionConfig;
  }
  return body;
}

export function taskCreateBody(
  template: TaskTemplate,
  s: {
    notes: string;
    attachmentIds: number[];
    /** Start right away (the Now option). */
    startNow: boolean;
    tree: { treeId: number; needs: number[] } | undefined;
    /** A standalone task's run by (a task joining a tree follows the tree); stage is the default and is not sent. */
    runBy: RunBy;
    /** Unlike run by, a member may override its tree's review; inherit is not sent. */
    review: ReviewChoice;
    /** Teams v1, standalone only (lib/visibility.ts createVisibility); omitted inherits or suits a legacy server. */
    visibility?: Visibility;
  },
): CreateTaskRequest {
  return {
    ...template,
    initialNote: s.notes,
    ...(s.attachmentIds.length === 0 ? {} : { attachmentIds: s.attachmentIds }),
    start: s.startNow,
    ...(s.tree === undefined ? {} : { treeId: s.tree.treeId }),
    ...(s.tree === undefined || s.tree.needs.length === 0 ? {} : { needs: s.tree.needs }),
    ...(s.tree !== undefined || s.runBy === "stage" ? {} : { runBy: s.runBy }),
    ...(s.review === "inherit" ? {} : { review: s.review }),
    ...(s.visibility === undefined || s.tree !== undefined ? {} : { visibility: s.visibility }),
  };
}

/**
 * A task edit body, compared with the task and form as they opened so untouched fields never revert another
 * client's change. A task past backlog changes only its title and review.
 */
export function taskUpdateBody(s: {
  /** The task as the form opened. */
  before: Task;
  full: boolean;
  template: TaskTemplate;
  attachmentIds: number[];
  /** Set when the form edits it (a standalone backlog task), else null. */
  runBy: RunBy | null;
  /** Set when the form edits it, else null. Editable in any state. */
  review: ReviewChoice | null;
}): UpdateTaskRequest {
  const opened = reviewChoice(s.before.review, s.before.treeId !== null);
  const review = s.review === null || s.review === opened ? {} : { review: s.review === "inherit" ? null : s.review };
  if (!s.full) return { title: s.template.title, ...review };
  const baseline = taskEditBaseline(s.before);
  const body: UpdateTaskRequest = { ...taskEditChanges(baseline, { ...s.template, attachmentIds: s.attachmentIds }), ...review };
  if (s.runBy !== null && s.runBy !== s.before.runBy) body.runBy = s.runBy;
  // A new connection or workspace without it pins the task, so Auto is sent again with either.
  const auto = s.template.autoMachine === true;
  if (auto !== (s.before.autoMachine === true) || auto && (body.connectionId !== undefined || body.workspaceId !== undefined)) body.autoMachine = auto;
  else delete body.autoMachine;
  return body;
}

/** Going offline parks a new task. A schedule can still be saved for a future run. */
export function planningMode(mode: "now" | "backlog" | "repeat", offline: boolean) {
  return offline && mode === "now" ? "backlog" : mode;
}

/**
 * Start options a form disables while its harness cannot launch (launchBlock): every one but Backlog, except `keep`,
 * the selected option, so the control never shows its own choice disabled.
 */
export function blockedStartModes<M extends string>(modes: readonly M[], blocked: boolean, keep: M | null): M[] {
  return blocked ? modes.filter((m) => m !== "backlog" && m !== keep) : [];
}
