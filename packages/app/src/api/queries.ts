import { keepPreviousData, queryOptions, useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";
import { useApi } from "../platform/context.tsx";
import { ApiError, type ArchivedFilter, type HarnessApi } from "./client.ts";
import { useHarnessApi, useScopedKey } from "./harnessScope.tsx";
import { harnessLookup, type Harnesses } from "../lib/harnesses.ts";
import { commandOpen } from "../lib/elevated.ts";
import { serviceStarting } from "../lib/packages.ts";
import { loadSlots, loadWindow, type LoadView } from "../lib/loadHistory.ts";
import { tickNote, tickSummary } from "../lib/notes.ts";
import { PAGE_SIZE } from "../lib/pages.ts";
import { POLL, pollFirstPage } from "../lib/polling.ts";
import { moveQueued, queuePoll, taskQueueKey, type QueueSession } from "../lib/sessionQueue.ts";
import type { InboxFilter } from "../lib/notification-inbox.ts";
import type { AppIconSettings, ElevatedCommand, ExecutionConfig, GrantResourceKind, RevocationDisposition, GrantSubject, Harness, QueuedMessage, RequestResponse, SendMessageRequest, SessionPush, SessionRequest, HarnessConnection, HarnessDescriptor, HarnessStatus, EnrollmentKey, EnrollmentKeyInput, Machine, MachineInstructions, MachineSkillAction, MachineColor, MachineIconName, MachineUpdatePolicy, RemovedMachine, OperationId, JournalOwner, JournalQuery, Note, NoteList, NoteListQuery, ScheduleListQuery, SchedulePreviewRequest, StatsPullRequestQuery, StatsQuery, TaskListQuery, TreeListQuery } from "./types.ts";

export const keys = {
  /** A harness's generic status (`[...harnessStatus, kind]`); a harness with its own status reader keeps its own key (src/harnesses/). */
  harnessStatus: ["harness-status"],
  connections: ["connections"],
  machines: ["machines"],
  removedMachines: ["machines", "removed"],
  enrollmentKeys: ["machines", "enrollment-keys"],
  pairing: ["pairing"],
  /** Teams v1 sharing: `[...grants, kind, id]` and `[...grants, kind, id, "recipients"]` (owners only). */
  grants: ["grants"],
  /** A machine's load history: `[...machineLoad, machineId, view]`. */
  machineLoad: ["machine-load"],
  /** Teams v1 owner run control: `[...machineRuns, machineId]` (owners only). */
  machineRuns: ["machine-runs"],
  /** Elevated commands: `[...commands, "task"|"machine", id]`. */
  commands: ["commands"],
  /** `[...machinePackages, machineId, the command that ended last]`. */
  machinePackages: ["machine-packages"],
  /** `[...instructions, "shared"]`, `[...instructions, "machine", id]` and `[...instructions, "files", id]`. */
  instructions: ["instructions"],
  harnesses: ["harnesses"],
  projects: ["projects"],
  workspaces: ["workspaces"],
  projectActions: ["project-actions"],
  tasks: ["tasks"],
  task: ["task"],
  snippets: ["snippets"],
  /** `[...notes, "list", query]` and `[...notes, id]`: a write refreshes both. */
  notes: ["notes"],
  /** `[...stats, query]` and `[...stats, "pull-requests", query]`. */
  stats: ["stats"],
  preferences: ["preferences"],
  appIcon: ["app-icon"],
  me: ["me"],
  health: ["health"],
  agentSetup: ["agent-setup"],
  badge: ["badge"],
  notifications: ["notifications"],
  schedules: ["schedules"],
  schedule: ["schedule"],
  schedulePreview: ["schedulePreview"],
  trees: ["trees"],
  tree: ["tree"],
  journal: ["journal"],
  journalEntry: ["journalEntry"],
  /** A task's pending session requests (approvals, questions). */
  requests: ["requests"],
  /** This device's state (not the server's): its push subscription, and the one-time notification ask. */
  device: { push: ["device", "push"], notifyAsk: ["device", "notify-ask"] },
  /** The native host's state (desktop): login startup and diagnostics. */
  host: {
    backgroundAtLogin: ["host", "backgroundAtLogin"],
    openAppAtLogin: ["host", "openAppAtLogin"],
    diagnostics: ["host", "diagnostics"],
  },
} as const;

/** Harness connections (live: sync counts and activity move on their own). */
export function useConnections() {
  const api = useApi();
  return useQuery({ queryKey: keys.connections, queryFn: api.connections, refetchInterval: POLL.live });
}

type Connections = { connections: HarnessConnection[] };

const NO_MACHINES: Machine[] = [];

/** Machines not removed, local first (poll faster while a worker is negotiating). */
export function useMachines() {
  const api = useApi();
  const q = useQuery({
    queryKey: keys.machines,
    queryFn: api.machines,
    // Live while a worker negotiates or updates (its result arrives when it reconnects).
    refetchInterval: (query) =>
      query.state.data?.machines.some((m) => m.status === "negotiating" || m.update?.last?.state === "running") ? POLL.live : POLL.slow,
  });
  return { ...q, machines: q.data?.machines ?? NO_MACHINES };
}

const NO_REMOVED: RemovedMachine[] = [];

/** Removed machines a pairing code can re-pair (GET /api/machines/removed); refreshed with the machines. */
export function useRemovedMachines() {
  const api = useApi();
  const q = useQuery({ queryKey: keys.removedMachines, queryFn: api.removedMachines });
  return { ...q, machines: q.data?.machines ?? NO_REMOVED };
}

const NO_KEYS: EnrollmentKey[] = [];

/** Enrollment keys for unattended workers (GET /api/machines/enrollment-keys), newest first. */
export function useEnrollmentKeys() {
  const api = useApi();
  const q = useQuery({ queryKey: keys.enrollmentKeys, queryFn: api.enrollmentKeys });
  return { ...q, keys: q.data?.keys ?? NO_KEYS };
}

export function useCreateEnrollmentKey() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: EnrollmentKeyInput) => api.createEnrollmentKey(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.enrollmentKeys }),
  });
}

export function useRevokeEnrollmentKey() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.revokeEnrollmentKey(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.enrollmentKeys }),
  });
}

export function useRenameMachine() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, label }: { id: number; label: string }) => api.renameMachine(id, label),
    // The local machine's label names the app and derives its badge initials.
    onSuccess: () => Promise.all([qc.invalidateQueries({ queryKey: keys.machines }), qc.invalidateQueries({ queryKey: keys.appIcon })]),
  });
}

export function useSetMachineColor() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, color }: { id: number; color: MachineColor | "auto" }) => api.setMachineColor(id, color),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.machines, exact: true }),
  });
}

export function useSetMachineIcon() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, icon }: { id: number; icon: MachineIconName | "auto" }) => api.setMachineIcon(id, icon),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.machines, exact: true }),
  });
}

export function useSetMachineUpdatePolicy() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, policy }: { id: number; policy: MachineUpdatePolicy }) => api.setMachineUpdatePolicy(id, policy),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.machines }),
  });
}

/** Updates several workers at once; resolves to the ones that refused, each with its error. */
export function useUpdateMachines() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (ids: readonly number[]) => {
      const results = await Promise.allSettled(ids.map((id) => api.updateMachine(id, "", false)));
      return results.flatMap((r, i) => {
        const id = ids[i];
        return r.status === "rejected" && id !== undefined ? [{ id, error: r.reason instanceof Error ? r.reason.message : String(r.reason) }] : [];
      });
    },
    onSettled: () => qc.invalidateQueries({ queryKey: keys.machines }),
  });
}

/** Ask a worker to update (its target, or `to`); the run shows in the machine's update. */
export function useUpdateMachine() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, to = "", check = false }: { id: number; to?: string; check?: boolean }) => api.updateMachine(id, to, check),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.machines }),
  });
}

/** Installs or removes the Stage skill of a machine's agents. */
export function useChangeMachineSkill() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, action }: { id: number; action: MachineSkillAction }) => api.changeMachineSkill(id, action),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.machines }),
  });
}

/** Removing a machine retires its connections: everything that names them refreshes. */
export function useRemoveMachine() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.removeMachine(id),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: keys.machines }),
        qc.invalidateQueries({ queryKey: keys.connections }),
        qc.invalidateQueries({ queryKey: keys.projects }),
        invalidateWork(qc),
      ]);
    },
  });
}

/** A resource's own grants (owner only; `enabled` false skips the read). */
export function useGrants(kind: GrantResourceKind, id: number, enabled = true) {
  const api = useApi();
  return useQuery({ queryKey: [...keys.grants, kind, id], queryFn: () => api.grants(kind, id), enabled, retry: false });
}

/** The members the owner can share a resource with. */
export function useGrantRecipients(kind: GrantResourceKind, id: number) {
  const api = useApi();
  return useQuery({ queryKey: [...keys.grants, kind, id, "recipients"], queryFn: () => api.grantRecipients(kind, id), retry: false });
}

/**
 * After a grant changes, everything access shapes refreshes: inventory, settings, project groups and destinations,
 * workspaces, the default connection, capabilities and the grant lists.
 */
export function invalidateAccess(qc: QueryClient): Promise<void> {
  return Promise.all([keys.machines, keys.connections, keys.projects, keys.workspaces, keys.preferences, keys.grants, ["capabilities"]]
    .map((queryKey) => qc.invalidateQueries({ queryKey }))).then(() => undefined);
}

/** Share a resource with a subject; waits for the server, then refreshes what access shapes. */
export function useShareResource() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, id, subject }: { kind: GrantResourceKind; id: number; subject: GrantSubject }) => api.putGrant(kind, id, subject),
    onSettled: () => invalidateAccess(qc),
  });
}

/**
 * Remove one grant, with the run choice when active runs would lose access (`choice`, from the impact route).
 * Refreshes access and the machines' active runs whether it succeeds or not.
 */
export function useRevokeGrant() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ kind, id, grantId, choice }: {
      kind: GrantResourceKind;
      id: number;
      grantId: number;
      choice?: { disposition: RevocationDisposition; impactRevision: string };
    }) => api.revokeGrant(kind, id, grantId, choice),
    onSettled: () => Promise.all([invalidateAccess(qc), qc.invalidateQueries({ queryKey: keys.machineRuns })]),
  });
}

/** Read what revoking a grant would do now (never cached: every confirmation checks afresh). */
export function useGrantImpact() {
  const api = useApi();
  return useMutation({
    mutationFn: ({ kind, id, grantId }: { kind: GrantResourceKind; id: number; grantId: number }) => api.grantImpact(kind, id, grantId),
  });
}

/** How often an owner's active runs refresh while a stop is pending or acknowledged, and otherwise. */
export const RUNS_POLL_STOPPING = 3_000;
export const RUNS_POLL = 15_000;
/** About as often as each view's newest step moves. */
const LOAD_POLL: Record<LoadView, number> = { "1h": POLL.slow, "24h": 60_000, "7d": 5 * 60_000, strip: 5 * 60_000 };

/** A machine's load over time, grouped as `view` shows it. */
export function useLoadHistory(machineId: number, view: LoadView, enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.machineLoad, machineId, view],
    queryFn: async () => {
      const w = loadWindow(view, Date.now());
      return loadSlots(w, (await api.machineLoadHistory(machineId, new Date(w.from).toISOString(), w.step)).buckets);
    },
    enabled,
    refetchInterval: LOAD_POLL[view],
  });
}

/** The machine's active sessions that Stage did not start; asked only while they show (`enabled`). */
export function useOutsideSessions(machineId: number, enabled: boolean) {
  const api = useApi();
  return useQuery({
    queryKey: ["outside-sessions", machineId],
    queryFn: () => api.outsideSessions(machineId),
    enabled,
    retry: false,
    refetchInterval: POLL.slow,
  });
}

/** The owner's active runs on a machine (`enabled` false, e.g. a grantee: no read). Faster while a stop settles. */
export function useMachineRuns(machineId: number, enabled: boolean) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.machineRuns, machineId],
    queryFn: () => api.machineRuns(machineId),
    enabled,
    retry: false,
    refetchInterval: (query) => (query.state.data?.runs.some((run) => run.stop?.state === "pending" || run.stop?.state === "acknowledged") ? RUNS_POLL_STOPPING : RUNS_POLL),
  });
}

const commandsPoll = (commands: readonly ElevatedCommand[] | undefined, idle: number) => (commands?.some(commandOpen) ? 1000 : idle);

/** The current run's elevated commands, each second while one is open. Its output stays out of the cache after the page. */
export function useTaskCommands(taskId: number) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.commands, "task", taskId],
    queryFn: () => api.taskCommands(taskId),
    gcTime: 0,
    refetchInterval: (query) => commandsPoll(query.state.data?.commands, POLL.live),
  });
}

/** A machine's latest elevated commands and what it can run. */
export function useMachineCommands(machineId: number, enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.commands, "machine", machineId],
    queryFn: () => api.machineCommands(machineId),
    enabled,
    gcTime: 0,
    refetchInterval: (query) => commandsPoll(query.state.data?.commands, POLL.slow),
  });
}

/**
 * A machine's packages, read again once a command there ended (`last`, null: none): until then the earlier list is
 * placeholder data. `enabled`: that is known and the machine can answer.
 */
export function useMachinePackages(machineId: number, last: ElevatedCommand | null, enabled: boolean) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.machinePackages, machineId, last?.id ?? ""],
    queryFn: () => api.machinePackages(machineId),
    enabled,
    retry: false,
    placeholderData: keepPreviousData,
    refetchInterval: (query) => (query.state.data?.packages.some((p) => serviceStarting(p, last, Date.now())) ? 2000 : false),
  });
}

/** Soon again while a machine has not answered yet. */
const instructionsPoll = (machines: readonly MachineInstructions[] = []) => (machines.some((m) => m.status === "pending") ? 2000 : POLL.slow);

/** The person's shared instructions, and how the machines that use them stand. */
export function useSharedInstructions() {
  const api = useApi();
  return useQuery({ queryKey: [...keys.instructions, "shared"], queryFn: api.instructions, refetchInterval: (query) => instructionsPoll(query.state.data?.machines) });
}

/** How a machine uses its owner's instructions (owner only). */
export function useMachineInstructions(machineId: number) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.instructions, "machine", machineId],
    queryFn: () => api.machineInstructions(machineId),
    refetchInterval: (query) => instructionsPoll(query.state.data === undefined ? [] : [query.state.data]),
  });
}

/** Turn a machine's shared instructions on or off, set its extra text, or `use` them in one agent's file. */
export function useChangeMachineInstructions(machineId: number) {
  const api = useApi();
  const qc = useQueryClient();
  const queryKey = [...keys.instructions, "machine", machineId];
  return useMutation({
    mutationFn: (change: { on?: boolean; extra?: string } | { use: Harness }) => ("use" in change ? api.putSharedInstructions(machineId, change.use) : api.setMachineInstructions(machineId, change)),
    onSuccess: async (now) => {
      // A read from before the change must not replace its answer.
      await qc.cancelQueries({ queryKey });
      qc.setQueryData(queryKey, now);
      void qc.invalidateQueries({ queryKey: [...keys.instructions, "shared"] });
    },
  });
}

/** The instructions files a machine has now, read each time it is picked. */
export function useInstructionsFiles(machineId: number | null) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.instructions, "files", machineId],
    queryFn: () => (machineId === null ? { files: [] } : api.instructionsFiles(machineId)),
    enabled: machineId !== null,
    retry: false,
    gcTime: 0,
  });
}

/** Stop one run by handle (owner, without reading it); the runs and work refresh either way. */
export function useStopMachineRun(machineId: number) {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (handle: string) => api.stopMachineRun(machineId, handle),
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: [...keys.machineRuns, machineId] }), invalidateWork(qc)]),
  });
}

const NO_CONNECTIONS: HarnessConnection[] = [];
const NO_DESCRIPTORS: HarnessDescriptor[] = [];

/** The server's harness kinds (names, policies, copy, availability here). They change only with the server build. */
export function useHarnessDescriptors() {
  const api = useApi();
  return useQuery({ queryKey: keys.harnesses, queryFn: api.harnesses, staleTime: Infinity });
}

/** The harness scope's machine and its harness kinds with what it can run and set up (GET /api/machines/{id}/harnesses; the local machine's are useHarnessDescriptors). */
export function useScopedHarnessDescriptors(enabled: boolean) {
  const api = useHarnessApi();
  const key = useScopedKey();
  // Settings needs fresh local setup availability, including when a service starts outside Stage.
  return useQuery({ queryKey: key(keys.harnesses), queryFn: api.harnesses, enabled, staleTime: POLL.pushed, refetchInterval: POLL.pushed });
}

/** Harness lookups by connection id (name, harness, active, label), by kind (descriptor) and the active connection per harness. */
export function useHarnesses(): Harnesses & { loaded: boolean; error: unknown } {
  const connections = useConnections();
  const descriptors = useHarnessDescriptors();
  const list = connections.data?.connections ?? NO_CONNECTIONS;
  const kinds = descriptors.data?.harnesses ?? NO_DESCRIPTORS;
  const lookup = useMemo(() => harnessLookup(list, kinds), [list, kinds]);
  return { ...lookup, loaded: connections.data !== undefined, error: connections.error };
}

/** Forgets a retired or disconnected connection: it leaves Settings (and its machine) and its bindings stop asking for repair. */
export function useForgetConnection() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.forgetConnection(id),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: keys.connections }),
        qc.invalidateQueries({ queryKey: keys.machines }),
        qc.invalidateQueries({ queryKey: keys.projects }),
        invalidateWork(qc),
      ]);
    },
  });
}

/** Toggles a connection's auto-complete; optimistic, reverted on failure. */
export function useSetAutoComplete() {
  const api = useApi();
  const qc = useQueryClient();
  const patch = (id: number, change: (c: HarnessConnection) => HarnessConnection) =>
    qc.setQueryData<Connections>(keys.connections, (prev) =>
      prev === undefined ? prev : { connections: prev.connections.map((c) => (c.id === id ? change(c) : c)) },
    );
  return useMutation({
    mutationFn: ({ id, on }: { id: number; on: boolean }) => api.setAutoComplete(id, on),
    onMutate: async ({ id, on }) => {
      await qc.cancelQueries({ queryKey: keys.connections });
      const previous = qc.getQueryData<Connections>(keys.connections);
      patch(id, (c) => ({ ...c, autoComplete: on }));
      return { previous };
    },
    onError: (_err, _vars, ctx) => {
      if (ctx?.previous !== undefined) qc.setQueryData(keys.connections, ctx.previous);
    },
    onSuccess: ({ connection }) => {
      patch(connection.id, () => connection);
    },
  });
}

/** Sets (or clears, null) a connection's Stage defaults: the model and options new tasks on it start with. */
export function useSetNewTaskConfig() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, config, workspaceId }: { id: number; config: ExecutionConfig | null; workspaceId?: string | undefined }) => api.setNewTaskConfig(id, config, workspaceId),
    onSuccess: ({ connection }) =>
      qc.setQueryData<Connections>(keys.connections, (prev) =>
        prev === undefined ? prev : { connections: prev.connections.map((c) => (c.id === connection.id ? connection : c)) },
      ),
  });
}

/** Makes a connection the one new tasks start on (null clears it). */
export function useSetDefaultConnection() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number | null) => api.setDefaultConnection(id),
    onSuccess: (p) => qc.setQueryData(keys.preferences, p),
  });
}

/** A generic harness's status on a machine (`key`: that machine's scoped harnessStatus key for the kind). */
export const harnessStatusQuery = (api: HarnessApi, key: readonly unknown[], kind: Harness) =>
  queryOptions({ queryKey: key, queryFn: () => api.harnessStatus(kind), refetchInterval: 15000 });

/** A generic harness's status on the harness scope's machine (shared by its card and its Settings row). */
export function useHarnessStatus(kind: Harness) {
  const api = useHarnessApi();
  return useQuery(harnessStatusQuery(api, useScopedKey()([...keys.harnessStatus, kind]), kind));
}

/** Disconnects a generic harness on the harness scope's machine. */
export function useDisconnectHarness(kind: Harness, onDone?: () => void) {
  const api = useHarnessApi();
  const apply = useApplyHarnessStatus(kind);
  return useMutation({
    mutationFn: () => api.disconnectHarness(kind),
    onSuccess: (s) => {
      onDone?.();
      apply(s);
    },
  });
}

/** Puts a setup reply's status in the cache and refreshes what a connection change affects. */
export function useApplyHarnessStatus(kind: string) {
  const qc = useQueryClient();
  const scoped = useScopedKey();
  return (s: HarnessStatus) => {
    qc.setQueryData(scoped([...keys.harnessStatus, kind]), s);
    void invalidateConnectionChange(qc, scoped);
  };
}

/** The first full sync filled projects and sessions: refetch everything that read them empty. */
export function refreshAfterFirstSync(qc: QueryClient): Promise<void> {
  return Promise.all([
    invalidateWork(qc),
    qc.invalidateQueries({ queryKey: keys.projects }),
    qc.invalidateQueries({ queryKey: keys.workspaces }),
  ]).then(() => undefined);
}

/** `enabled: false` reads only what is cached (a picker that needs the list once it opens). */
export const useProjects = (archived: ArchivedFilter = "false", { enabled = true }: { enabled?: boolean } = {}) => {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.projects, "list", archived],
    queryFn: () => api.projects(archived),
    placeholderData: keepPreviousData,
    refetchInterval: POLL.slow,
    enabled,
  });
};

export function useDestinations(enabled = true) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.projects, "destinations"],
    queryFn: ({ signal }) => api.destinations(signal),
    refetchInterval: POLL.slow,
    enabled,
  });
}

/** The server answered 404: the record was deleted or never existed. */
export const isNotFound = (error: unknown): boolean => error instanceof ApiError && error.status === 404;

/** Retries transient failures; a 404 shows its not-found view at once. */
const retryUnlessNotFound = (count: number, error: unknown): boolean => !isNotFound(error) && count < 3;

export const useProject = (id: number) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.projects, "one", id], queryFn: () => api.project(id), retry: retryUnlessNotFound, refetchInterval: POLL.slow });
};

export function useProjectGroups() {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.projects, "groups"],
    queryFn: ({ signal }) => api.projectGroups(signal),
    refetchInterval: POLL.slow,
  });
}

export function useProjectGroup(id: number) {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.projects, "group", id],
    queryFn: ({ signal }) => api.projectGroup(id, signal),
    retry: retryUnlessNotFound,
    refetchInterval: POLL.slow,
  });
}

/** `live: false` (a picker's one-off list): read once, re-read after 30s, no polling. */
export const useTasks = (q: TaskListQuery = {}, { live = true }: { live?: boolean } = {}) => {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.tasks, q],
    queryFn: () => api.tasks(q),
    placeholderData: keepPreviousData,
    refetchInterval: live ? POLL.live : false,
    staleTime: live ? 0 : 30_000,
  });
};

/**
 * A paged task list, newest first, appended by `fetchNextPage`. Polls while one page is loaded (pollFirstPage);
 * `enabled: false` reads nothing until enabled (e.g. older completed work, on request).
 */
export const useTaskPages = (q: TaskListQuery, { enabled = true }: { enabled?: boolean } = {}) => {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: [...keys.tasks, "pages", q],
    queryFn: ({ pageParam }) => api.taskPage(q, PAGE_SIZE, pageParam === "" ? undefined : pageParam),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    placeholderData: keepPreviousData,
    refetchInterval: (query) => pollFirstPage(query.state.data?.pages.length, POLL.live),
    enabled,
  });
};

export const useTask = (id: number, enabled = true) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.task, id], queryFn: () => api.task(id), refetchInterval: POLL.live, enabled });
};

/** Read the recorded snapshot for an explicitly selected past attempt. */
export function useTaskSession(taskId: number, attempt: number | undefined) {
  const api = useApi();
  return useQuery({
    queryKey: ["task-session", taskId, attempt],
    queryFn: () => api.taskSession(taskId, attempt ?? 0),
    enabled: attempt !== undefined,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
}

/** React Query pauses interval refetches while the document is hidden. */
export function useTaskActivity(taskId: number, attempt: number | undefined, live: boolean, enabled = true, currentAttempt?: number) {
  const api = useApi();
  return useQuery({
    queryKey: ["task-activity", taskId, attempt, currentAttempt],
    queryFn: async () => (await api.getActivity(taskId, attempt === undefined ? {} : { attempt })).activity,
    enabled,
    retry: false,
    refetchInterval: live ? POLL.live : false,
    refetchOnWindowFocus: live,
    refetchOnReconnect: live,
  });
}

/** Read the native queue only while its current session view is mounted. */
export function useTaskQueue(taskId: number, session: QueueSession, live: boolean, push?: SessionPush) {
  const api = useApi();
  return useQuery({
    queryKey: taskQueueKey(taskId, session),
    queryFn: async ({ signal }) => {
      try {
        return (await api.taskQueue(taskId, signal)).messages;
      } catch (error) {
        if (isNotFound(error)) return [];
        throw error;
      }
    },
    retry: false,
    refetchInterval: queuePoll(live, push),
    refetchOnWindowFocus: live,
    refetchOnReconnect: live,
  });
}

/**
 * Re-reads the current session's native queue and recent activity when its harness pushes a change
 * (`TaskDetail.sessionPush`), between their timed reads.
 */
export function useSessionPushRefresh(taskId: number, session: QueueSession, changedAt: string | undefined) {
  const qc = useQueryClient();
  const seen = useRef(changedAt);
  const { launchAttempt, externalSessionId } = session;
  useEffect(() => {
    if (changedAt === undefined || changedAt === seen.current) return;
    seen.current = changedAt;
    void qc.invalidateQueries({ queryKey: taskQueueKey(taskId, { launchAttempt, externalSessionId }), exact: true });
    void qc.invalidateQueries({ queryKey: ["task-activity", taskId, undefined] });
  }, [qc, taskId, launchAttempt, externalSessionId, changedAt]);
}

/** A change to one queued message; `before: null` moves it to the end. */
export type QueueChange =
  | { id: string; action: "cancel" | "steer" }
  | { id: string; action: "edit"; text: string }
  | { id: string; action: "move"; before: string | null };

export function useChangeTaskQueue(taskId: number, session: QueueSession) {
  const api = useApi();
  const qc = useQueryClient();
  const queryKey = taskQueueKey(taskId, session);
  return useMutation({
    mutationFn: async (change: QueueChange): Promise<{ gone: boolean }> => {
      try {
        switch (change.action) {
          case "cancel": await api.cancelQueuedMessage(taskId, change.id); break;
          case "steer": await api.steerQueuedMessage(taskId, change.id); break;
          case "edit": await api.editQueuedMessage(taskId, change.id, change.text); break;
          case "move": await api.moveQueuedMessage(taskId, change.id, change.before); break;
        }
        return { gone: change.action === "cancel" };
      } catch (error) {
        // A cancel or move of a message that already left the queue has nothing left to do; an edit was lost.
        if (isNotFound(error) && change.action !== "edit") return { gone: true };
        throw error;
      }
    },
    onSuccess: async ({ gone }, change) => {
      // A read started before the write may still contain the old row.
      await qc.cancelQueries({ queryKey, exact: true });
      qc.setQueryData<QueuedMessage[]>(queryKey, (messages) => {
        if (messages === undefined) return messages;
        if (gone) return messages.filter((message) => message.id !== change.id);
        if (change.action === "edit") {
          return messages.map((message) => message.id === change.id ? { ...message, text: change.text, truncated: false } : message);
        }
        if (change.action === "move") return moveQueued(messages, change.id, change.before);
        return messages;
      });
    },
    onSettled: () => qc.invalidateQueries({ queryKey, exact: true }),
  });
}

/** Declarations for the current session. A new attempt gets fresh controls and action state. */
export function useTaskActions(task: { id: number; launchAttempt: number; externalSessionId: string | null }, enabled: boolean) {
  const api = useApi();
  const qc = useQueryClient();
  const queryKey = [...keys.task, task.id, "actions", task.launchAttempt, task.externalSessionId];
  const q = useQuery({
    queryKey,
    queryFn: () => api.taskActions(task.id),
    enabled,
    refetchInterval: POLL.slow,
    retry: false,
  });
  const actions = enabled && !q.isError ? q.data ?? [] : [];
  const run = async (id: string, input: Record<string, unknown>, confirmed: boolean) => {
    const action = actions.find((a) => a.id === id && a.callers.includes("user"));
    if (action?.availability.available !== true) throw new Error(action?.availability.reason || "This action is unavailable.");
    try {
      return await api.runTaskAction(task.id, id, input, confirmed);
    } finally {
      void Promise.all([invalidateWork(qc), qc.invalidateQueries({ queryKey: keys.notifications })]);
    }
  };
  return { actions, run };
}

/** `live: false` (a picker's one-off list): read once, re-read after 30s, no polling. */
export const useTrees = (q: TreeListQuery = {}, { live = true }: { live?: boolean } = {}) => {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.trees, q],
    queryFn: () => api.trees(q),
    placeholderData: keepPreviousData,
    refetchInterval: live ? POLL.live : false,
    staleTime: live ? 0 : 30_000,
  });
};

/** A paged tree list, newest first; see useTaskPages. */
export const useTreePages = (q: TreeListQuery, { enabled = true }: { enabled?: boolean } = {}) => {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: [...keys.trees, "pages", q],
    queryFn: ({ pageParam }) => api.treePage(q, PAGE_SIZE, pageParam === "" ? undefined : pageParam),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    placeholderData: keepPreviousData,
    refetchInterval: (query) => pollFirstPage(query.state.data?.pages.length, POLL.live),
    enabled,
  });
};

export const useTree = (id: number, enabled = true) => {
  const api = useApi();
  // A deleted tree is a 404; dissolved and empty trees retain their archived identity.
  return useQuery({
    enabled,
    queryKey: [...keys.tree, id],
    queryFn: () => api.tree(id),
    retry: retryUnlessNotFound,
    refetchInterval: POLL.live,
  });
};

export const useSchedules = (q: ScheduleListQuery = {}) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.schedules, q], queryFn: () => api.schedules(q), placeholderData: keepPreviousData, refetchInterval: POLL.slow });
};

/** `active: false` (a hidden tab): keeps its cache but stops polling and refetching. */
export const useJournal = (owner: JournalOwner, q: Omit<JournalQuery, "cursor"> = {}, { active = true }: { active?: boolean } = {}) => {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: [...keys.journal, owner, q],
    queryFn: ({ pageParam }) => api.journal(owner, { ...q, ...(pageParam === "" ? {} : { cursor: pageParam }) }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    refetchInterval: (query) => pollFirstPage(query.state.data?.pages.length, POLL.live),
    subscribed: active,
    retry: false,
  });
};

export const useJournalEntry = (id: number | null, enabled = true) => {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.journalEntry, id],
    queryFn: () => {
      if (id === null) throw new Error("Missing journal entry id");
      return api.journalEntry(id);
    },
    enabled: id !== null && enabled,
    staleTime: Infinity,
    refetchInterval: false,
    retry: false,
  });
};

export const useSchedule = (id: number) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.schedule, id], queryFn: () => api.schedule(id), retry: retryUnlessNotFound, refetchInterval: POLL.slow });
};

/** Next fires for a cron + zone; null input disables the query. Errors carry the parse message. */
export const useSchedulePreview = (body: SchedulePreviewRequest | null) => {
  const api = useApi();
  return useQuery({
    queryKey: [...keys.schedulePreview, body?.cron ?? "", body?.tz ?? ""],
    queryFn: () => (body === null ? Promise.resolve({ next: [] }) : api.previewSchedule(body)),
    enabled: body !== null,
    refetchInterval: false,
    staleTime: 30_000,
    retry: false,
    placeholderData: keepPreviousData,
  });
};

/** Tasks + external sessions needing input (app badge, nav count). */
export const useBadge = () => {
  const api = useApi();
  return useQuery({ queryKey: keys.badge, queryFn: api.badge, refetchInterval: POLL.live });
};

export const latestNotificationsKey = [...keys.notifications, "latest"];

/** Latest notifications + unread count (bell, toasts). Polled. */
export const useNotifications = () => {
  const api = useApi();
  return useQuery({ queryKey: latestNotificationsKey, queryFn: () => api.notifications({ limit: 50 }), refetchInterval: POLL.live });
};

/** Notifications drawer: current needs input first, then recent task/session groups; `unread` keeps unread groups and current needs input. */
export const useNotificationInbox = (filter: InboxFilter) => {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: [...keys.notifications, "inbox", filter],
    queryFn: ({ pageParam }) =>
      api.notificationGroups({ limit: 50, cursor: pageParam === "" ? undefined : pageParam, filter: filter === "unread" ? "unread" : undefined }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    refetchInterval: (query) => pollFirstPage(query.state.data?.pages.length, POLL.live),
  });
};

/** Mounted on expansion; history is notification events, not a run lifecycle. Not polled: it only grows, and read/prune invalidate it. */
export const useNotificationHistory = (group: string) => {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: [...keys.notifications, "history", group],
    queryFn: ({ pageParam }) => api.notifications({ group, limit: 20, before: pageParam === 0 ? undefined : pageParam }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.nextBefore ?? undefined,
  });
};

export const useSnippets = () => {
  const api = useApi();
  return useQuery({ queryKey: keys.snippets, queryFn: api.snippets });
};

/** The work done in a date range, for the Stats page. */
export const useStats = (q: StatsQuery) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.stats, q], queryFn: () => api.stats(q), placeholderData: keepPreviousData, refetchInterval: POLL.pushed });
};

export const useStatsPullRequests = (q: StatsPullRequestQuery) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.stats, "pull-requests", q], queryFn: () => api.statsPullRequests(q), placeholderData: keepPreviousData, refetchInterval: POLL.pushed });
};

/** Notes without their text: pinned first, then last changed. Polled: agents change them too. */
export const useNotes = (q: NoteListQuery = {}) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.notes, "list", q], queryFn: () => api.notes(q), placeholderData: keepPreviousData, refetchInterval: POLL.slow });
};

export const useNote = (id: number | null) => {
  const api = useApi();
  return useQuery({ queryKey: [...keys.notes, id ?? 0], queryFn: () => api.note(id ?? 0), enabled: id !== null, retry: retryUnlessNotFound, refetchInterval: POLL.slow });
};

/** One note write (`mutate((api) => api.updateNote(...))`): pending until the lists that show it have refreshed. */
export function useNoteWrite() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (write: (client: typeof api) => Promise<unknown>) => write(api),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.notes }),
  });
}

/**
 * Ticks note `id`'s items at once, then saves them one after another. An item is named by its number at the revision on
 * screen, so a tick is refused (409 `note_changed`) when the text changed since, unless only by this hook's own ticks.
 */
export function useTickNote(id: number) {
  const api = useApi();
  const qc = useQueryClient();
  const own = useRef(new Map<number, number>());
  const show = (n: number, done: boolean) => {
    qc.setQueryData<Note>([...keys.notes, id], (note) => (note === undefined ? note : tickNote(note, n, done)));
    qc.setQueriesData<NoteList>({ queryKey: [...keys.notes, "list"] }, (list) =>
      list === undefined ? list : { ...list, notes: list.notes.map((note) => (note.id === id ? tickSummary(note, n, done) : note)) });
  };
  const mutationKey = ["tick-note", id];
  return useMutation({
    mutationKey,
    scope: { id: `tick-note-${id}` },
    mutationFn: async ({ n, done, revision }: { n: number; done: boolean; revision: number }) => {
      let at = revision;
      for (let next = own.current.get(at); next !== undefined; next = own.current.get(at)) at = next;
      const note = await api.tickNote(id, { items: [n], done, revision: at });
      if (note.revision !== at) own.current.set(at, note.revision);
      return note;
    },
    onMutate: async ({ n, done }) => {
      show(n, done);
      await qc.cancelQueries({ queryKey: keys.notes });
    },
    onError: (_error, { n, done }) => show(n, !done),
    onSettled: () => (qc.isMutating({ mutationKey }) > 1 ? undefined : qc.invalidateQueries({ queryKey: keys.notes })),
  });
}

// Changes only from Settings; no polling.
export const usePreferences = () => {
  const api = useApi();
  return useQuery({ queryKey: keys.preferences, queryFn: api.preferences, refetchInterval: false, staleTime: 30_000 });
};

/** Pick up changes from another window or device as soon as this one becomes visible. */
export const useAppIcon = () => {
  const api = useApi();
  return useQuery({ queryKey: keys.appIcon, queryFn: api.appIcon, refetchInterval: false, refetchOnWindowFocus: "always", staleTime: 60_000 });
};

/** Applies an app icon choice at once; the response is the new state. */
export function useSetAppIcon() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (settings: AppIconSettings) => api.setAppIcon(settings),
    onSuccess: (icon) => qc.setQueryData(keys.appIcon, icon),
  });
}

/** Stores the app name suffix ("" names the app plain "Stage"); the response is the new state. */
export function useSetAppName() {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (suffix: string) => api.setAppName(suffix),
    onSuccess: (icon) => qc.setQueryData(keys.appIcon, icon),
  });
}

// The acting user (GET /api/me); fixed until sign-in exists, so no polling.
export const useMe = () => {
  const api = useApi();
  return useQuery({ queryKey: keys.me, queryFn: api.me, refetchInterval: false, staleTime: Infinity });
};

/** Task mutations can change any task, session, stat or prefill view: refresh them all. */
export function invalidateWork(qc: QueryClient): Promise<void> {
  return Promise.all(
    [
      keys.tasks,
      keys.task,
      keys.preferences,
      keys.badge,
      keys.schedules,
      keys.schedule,
      keys.trees,
      keys.tree,
      keys.journal,
    ].map((queryKey) =>
      qc.invalidateQueries({ queryKey }),
    ),
  ).then(() => undefined);
}

/**
 * A harness connection changed (connect, pair, disconnect, settings). Everything that names connections or depends on
 * what tasks can start refreshes in the background; the returned promise waits only for the `awaited` setup queries
 * in the harness scope (`scopedKey`), so a setup action finishes when its own status is fresh.
 */
export function invalidateConnectionChange(
  qc: QueryClient,
  scopedKey: (key: readonly unknown[]) => readonly unknown[],
  awaited: readonly (readonly unknown[])[] = [],
): Promise<void> {
  void Promise.all([
    qc.invalidateQueries({ queryKey: keys.connections }),
    qc.invalidateQueries({ queryKey: keys.machines }),
    qc.invalidateQueries({ queryKey: keys.projects }),
    qc.invalidateQueries({ queryKey: keys.workspaces }),
    qc.invalidateQueries({ queryKey: ["capabilities"] }),
    qc.invalidateQueries({ queryKey: scopedKey(keys.harnesses) }),
    qc.invalidateQueries({ queryKey: ["capabilities"] }),
    invalidateWork(qc),
  ]);
  return Promise.all(awaited.map((key) => qc.invalidateQueries({ queryKey: scopedKey(key) }))).then(() => undefined);
}

export function useInvalidateWork(): () => Promise<void> {
  const qc = useQueryClient();
  return () => invalidateWork(qc);
}

/** Project membership and identity changes affect discovery and the harness catalogs. */
export function useInvalidateProjects(): () => Promise<void> {
  const qc = useQueryClient();
  return async () => {
    await Promise.all([
      qc.invalidateQueries({ queryKey: keys.projects }),
      qc.invalidateQueries({ queryKey: keys.workspaces }),
      qc.invalidateQueries({ queryKey: keys.projectActions }),
      qc.invalidateQueries({ queryKey: keys.snippets }),
      qc.invalidateQueries({ queryKey: keys.notes }),
      qc.invalidateQueries({ queryKey: ["capabilities"] }),
      invalidateWork(qc),
    ]);
  };
}

/** Renames a project: sends only the title, so a stale view never changes its archive state. */
export function useRenameProject() {
  const api = useApi();
  const refresh = useInvalidateProjects();
  return useMutation({
    mutationFn: ({ id, title }: { id: number; title: string }) => api.updateProject(id, { title }),
    onSuccess: refresh,
  });
}

const NO_REQUESTS: SessionRequest[] = [];

/** How often pending requests are re-read while a task needs input: a request can appear or be answered elsewhere at any time. */
const REQUESTS_POLL = 3000;

type CapabilityScope = { workspaceId: string };

/** One cached read per connection and workspace scope. Omit the scope for harness-wide declarations. */
export function connectionCapabilityOptions(api: Pick<ReturnType<typeof useApi>, "capabilities">, connectionId: number, scope?: CapabilityScope) {
  const key = scope === undefined ? ["", false] : ["workspace", scope.workspaceId];
  return queryOptions({
    queryKey: ["capabilities", connectionId, ...key],
    queryFn: ({ signal }) => api.capabilities(connectionId, scope, signal),
    // Reopening a form should recheck an empty workspace catalog immediately.
    staleTime: (query) => query.state.data?.modelListEmptyReason ? 0 : 60_000,
    retry: false,
  });
}

/** Read capabilities while enabled and the connection is set and not retired (null: no harness yet). */
export function useConnectionCapabilities(connectionId: number | null, enabled: boolean, scope?: CapabilityScope) {
  const api = useApi();
  const harnesses = useHarnesses();
  const id = connectionId ?? 0;
  const live = enabled && id > 0 && !harnesses.retired(id);
  const caps = useQuery({ ...connectionCapabilityOptions(api, id, scope), enabled: live });
  return { ...caps, live };
}

/**
 * Whether connection `connectionId` offers operation `op` (its capabilities, cached as NewTaskDefaults reads them), and
 * the harness's reason when it does not. Read only while `enabled`; `known` is false until the capabilities answer (or
 * always, when disabled or retired).
 */
export function useConnectionOperation(connectionId: number | null, op: OperationId, enabled: boolean): { offered: boolean; known: boolean; reason: string | null } {
  const caps = useConnectionCapabilities(connectionId, enabled);
  const o = caps.data?.operations[op];
  return { offered: caps.live && o?.available === true, known: caps.live && (caps.isSuccess || caps.isError), reason: o?.available === false && o.reason !== undefined && o.reason !== "" ? o.reason : null };
}

/**
 * What a task's session waits on, when its connection offers operation `respond`. Read only while the task needs
 * input on an active connection; polled meanwhile. `agentRun`: an agent-run task, whose claimant's question Stage
 * holds, so no connection gate applies. `ready`: whether the list is final for now (nothing to read, or the first read
 * answered), so a caller can tell "no requests" from "not read yet".
 */
export function useSessionRequests({ taskId, connectionId, needsInput, agentRun }: {
  taskId: number | null;
  connectionId: number | null;
  needsInput: boolean;
  agentRun: boolean;
}) {
  const api = useApi();
  const live = needsInput && taskId !== null;
  const respond = useConnectionOperation(connectionId, "respond", live && !agentRun);
  const respondable = agentRun || respond.offered;
  const q = useQuery({
    queryKey: [...keys.requests, taskId],
    queryFn: () => api.taskRequests(taskId ?? 0),
    enabled: live && respondable,
    refetchInterval: REQUESTS_POLL,
    retry: false,
  });
  const ready = !live || ((agentRun || respond.known) && (!respondable || q.isSuccess || q.isError));
  return { requests: live && respondable ? (q.data?.requests ?? NO_REQUESTS) : NO_REQUESTS, error: live && respondable ? q.error : null, ready };
}

/** Answers one of a task's requests; the task, its requests and the inbox refresh either way (a 404 means it was answered elsewhere). */
export function useRespondRequest(taskId: number) {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ requestId, response, expectedStateRevision }: { requestId: string; response: RequestResponse; expectedStateRevision?: number }) =>
      api.respondRequest(taskId, requestId, response, expectedStateRevision),
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: [...keys.requests, taskId] }),
        qc.invalidateQueries({ queryKey: keys.notifications }),
        invalidateWork(qc),
      ]),
  });
}

/**
 * Sends a task's session a follow-up message; the task and the inbox refresh either way (409 `session_busy` names why it can't take one
 * now; 409 `already_answered` when a reply guarded by `expectedStateRevision` lost).
 */
export function useSendMessage(taskId: number) {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ body }: { session: QueueSession; body: SendMessageRequest }) =>
      api.sendMessage(taskId, body.text, body.delivery, body.expectedStateRevision),
    onSettled: async (_data, _error, { session, body }) => {
      const queue = { queryKey: taskQueueKey(taskId, session), exact: true };
      if (body.delivery === "queue") await qc.cancelQueries(queue);
      await Promise.all([
        qc.invalidateQueries({ queryKey: keys.notifications }),
        invalidateWork(qc),
        ...(body.delivery === "queue" ? [qc.invalidateQueries(queue)] : []),
      ]);
    },
  });
}
