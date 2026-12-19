// Connection operations and launch readiness for task and session controls. Read each connection's declarations
// once for the whole app and reuse the status row's live queries.
import { useMutation, useQueries, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { createContext, useContext, type ReactNode } from "react";
import { connectionCapabilityOptions, keys, useConnections, useDestinations, useHarnesses, useInvalidateWork, useMachines } from "../api/queries.ts";
import { useApi } from "../platform/context.tsx";
import { useConnectionStatuses } from "../harnesses/index.ts";
import type { HarnessConnection, StartTreeResponse, Task } from "../api/types.ts";
import { connectionAvailability, connectionChoices, connectionSettingsPath, type ConnectionAvailability } from "../lib/connectionAvailability.ts";
import { statusTargets, type HarnessSummary } from "../lib/connections.ts";
import { NO_HARNESS_BLOCK, accessBlock, accessChanged, startError, connectionBlock, launchBlock, operationReason, readyBlocked, readyTreeStarts, type LaunchBlock, type LaunchTarget, type SessionOperation } from "../lib/launch.ts";
import { canStart, canStop } from "../lib/tasks.ts";
import { retiredHint } from "../lib/harnesses.ts";
import { machineSetupState, machineTag, withMachine } from "../lib/machines.ts";
import { POLL } from "../lib/polling.ts";
import { MachineText } from "./MachineText.tsx";
import { useRunDrafts } from "./RunDrafts.tsx";
import { useArmNotifyAsk } from "./NotifyAsk.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { Alert, Hint, TextLink, cx, errorText } from "./ui.tsx";

/** The block on launching a task on its saved destination, or null. */
export type LaunchGate = (t: LaunchTarget) => LaunchBlock | null;

/** Null `connectionId`: no harness yet, so every operation is blocked. */
type OperationGate = (connectionId: number | null, operation: SessionOperation) => LaunchBlock | null;
type Availability = (connection: HarnessConnection | undefined) => ConnectionAvailability;
type Picker = ReturnType<typeof connectionChoices<HarnessConnection>> & { availability: Availability };
const CHECKING: LaunchBlock = { kind: "operation", reason: "Checking harness capabilities.", fix: null, checking: true };
/** Teams v1 destination access: `usable` is undefined until the caller's connections load (legacy: teams false). */
export interface DestinationAccess {
  teams: boolean;
  usable: ((connectionId: number) => boolean) | undefined;
}
const LaunchGateContext = createContext<{ launch: LaunchGate; operation: OperationGate; picker: Picker; access: DestinationAccess }>({
  launch: () => CHECKING,
  operation: () => CHECKING,
  picker: { availability: () => ({ kind: "hidden" }), choices: [], broken: [], sole: undefined },
  access: { teams: false, usable: undefined },
});

export const useLaunchGate = (): LaunchGate => useContext(LaunchGateContext).launch;
export const useOperationGate = (): OperationGate => useContext(LaunchGateContext).operation;
/** A ready task its connection cannot launch reads backlog; one with no harness yet stays ready (readyBlocked). */
export const useReadyBlocked = (task: LaunchTarget): boolean => readyBlocked(task, useLaunchGate()(task));

/** Each connection's availability for new work (connectionAvailability), from the live statuses the gate reads. */
export const useConnectionAvailability = (): Picker => useContext(LaunchGateContext).picker;

/** Which destinations the caller may start on (Teams v1), for actions without a server hint (schedule Run now). */
export const useDestinationAccess = (): DestinationAccess => useContext(LaunchGateContext).access;

export function LaunchGateProvider({ children }: { children: ReactNode }) {
  const api = useApi();
  const connections = useConnections();
  const harnesses = useHarnesses();
  const { machines, data } = useMachines();
  const destinations = useDestinations();
  const { drafts } = useRunDrafts();
  // Teams v1: Start needs the caller's access to the destination; GET /api/connections lists only usable ones.
  const teams = useActiveTeam() !== null;
  const listed = connections.data?.connections;
  const usable = listed === undefined ? undefined
    : (id: number) => listed.some((c) => c.id === id && (c.access === undefined || c.access.use));
  const loaded = harnesses.loaded && data !== undefined;
  const targets = loaded ? statusTargets(machines, harnesses.connection) : [];
  const reads = useConnectionStatuses(
    targets.filter((t) => machineSetupState(t.machine) === "ready"),
    harnesses.kindName,
    { poll: false },
  );
  const byId = new Map<number, HarnessSummary>(reads.map(({ connection, view }) => [connection.connectionId, view.summary]));
  const availability: Availability = (c) => c === undefined ? { kind: "hidden" }
    : connectionAvailability(c, machines.find((m) => m.id === c.machineId), byId.get(c.id));
  const picker = { availability, ...connectionChoices(harnesses.activeList, availability, loaded ? machines : []) };
  const configured = connections.data?.connections.filter((c) => c.active && c.configured) ?? [];
  const capabilities = useQueries({
    queries: configured.map((c) => {
      const machine = machines.find((m) => m.id === c.machineId);
      return {
        ...connectionCapabilityOptions(api, c.id),
        enabled: machine !== undefined && machineSetupState(machine) === "ready",
        refetchInterval: POLL.slow,
      };
    }),
  });
  const capsById = new Map(configured.map((c, i) => [c.id, capabilities[i]]));
  const context = (id: number) => {
    const c = harnesses.connection(id);
    const machineId = c?.machineId ?? 0;
    const tag = machineTag(machines, machineId);
    return {
      connection: c,
      machine: machines.find((m) => m.id === machineId),
      live: byId.get(id),
      name: withMachine(harnesses.name(id), tag),
      where: tag === undefined ? "" : `on ${tag}`,
      settings: connectionSettingsPath(id),
    };
  };
  const operation: OperationGate = (id, op) => {
    if (id === null) return NO_HARNESS_BLOCK;
    const c = context(id);
    const block = connectionBlock(c, op);
    if (block !== null) return block;
    const caps = capsById.get(id);
    const read = c.machine === undefined ? undefined : caps?.data;
    const failure = caps?.error ?? connections.error;
    const reason = c.connection?.active === false
      ? retiredHint(c.name)
      : connections.isSuccess && c.connection === undefined
        ? "Connect a harness in Settings."
        : operationReason(op, read, failure);
    const checking = c.connection?.active !== false && !(connections.isSuccess && c.connection === undefined) && read === undefined && failure === null;
    return reason === null ? null : { kind: "operation", reason, machine: c.where === "" ? undefined : c.machine?.label, fix: null, ...(checking ? { checking } : {}) };
  };
  const launch: LaunchGate = (t) => {
    // A draft run target is not saved: Start would launch the old one, so it waits for the cleared box.
    const draft = t.id === undefined ? undefined : drafts.get(t.id);
    if (draft !== undefined) return { kind: "operation", reason: draft.reason, fix: null };
    const id = t.connectionId;
    if (id === null) return NO_HARNESS_BLOCK;
    // Access first: an inaccessible connection is not listed, so its health would read as "connect a harness".
    const access = accessBlock(t, { teams, usable });
    if (access !== null) return access;
    return launchBlock(t, {
      ...context(id),
      ...(destinations.data?.destinations === undefined ? {} : { destinations: destinations.data.destinations }),
      destinationError: destinations.data?.destinations === undefined && !destinations.isPending,
    }) ?? operation(id, "launch");
  };
  return <LaunchGateContext.Provider value={{ launch, operation, picker, access: { teams, usable } }}>{children}</LaunchGateContext.Provider>;
}

export function useStartTask(task: Task | undefined, onStarted?: () => void) {
  const api = useApi();
  const qc = useQueryClient();
  const invalidate = useInvalidateWork();
  const gate = useLaunchGate();
  const armNotifyAsk = useArmNotifyAsk();
  const block = task === undefined ? CHECKING : gate(task);
  const start = useMutation({
    mutationFn: async () => {
      if (block !== null) throw new Error(block.reason);
      if (task === undefined || !canStart(task)) throw new Error("This task cannot start yet.");
      try {
        return await api.startTask(task.id);
      } catch (error) {
        throw startError(error);
      }
    },
    onSuccess: () => {
      armNotifyAsk();
      onStarted?.();
    },
    // A refusal refreshes eligibility (the task and its connections) and leaves Start for the person to try again.
    onError: (error) => accessRefresh(qc, error),
    onSettled: () => Promise.all([invalidate(), qc.invalidateQueries({ queryKey: keys.notifications })]),
  });
  return { start, block };
}

/** After a start refused for access, the connection list (what the gate reads as usable) is stale too. */
function accessRefresh(qc: QueryClient, error: unknown) {
  return accessChanged(error) ? qc.invalidateQueries({ queryKey: keys.connections }) : undefined;
}

/** A refused start or Run now refreshes the caller's usable connections (what the gate reads); see accessChanged. */
export function useAccessRefresh(): (error: unknown) => Promise<void> | undefined {
  const qc = useQueryClient();
  return (error) => accessRefresh(qc, error);
}

export function useStopTask(task: Task, enabled: boolean) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const gate = useOperationGate();
  const block = enabled ? gate(task.connectionId, "stop") : null;
  const stop = useMutation({
    mutationFn: () => {
      if (block !== null) throw new Error(block.reason);
      if (!canStop(task)) throw new Error("This task has no running session to stop.");
      return api.stopTask(task.id);
    },
    onSettled: invalidate,
  });
  return { stop, block };
}

/** A mixed tree starts only its eligible members. Keep the per-task errors and launch order of Start ready. */
export function useStartReadyTasks(tasks: readonly Task[] | undefined, readError: unknown = null) {
  const api = useApi();
  const qc = useQueryClient();
  const gate = useLaunchGate();
  const invalidate = useInvalidateWork();
  const armNotifyAsk = useArmNotifyAsk();
  const { tasks: eligible, readyCount, firstBlock } = readyTreeStarts(tasks ?? [], gate);
  const reason = errorText(readError) ?? (eligible.length > 0 ? null : tasks === undefined ? "Checking ready tasks." : firstBlock?.reason ?? "No task is ready");
  // The machine `reason` names, when it is the first block's.
  const machine = reason === firstBlock?.reason ? firstBlock?.machine : undefined;
  // Waiting for what Start needs, not refused: no page prints it.
  const checking = readError === null && eligible.length === 0 && (tasks === undefined || firstBlock?.checking === true);
  const start = useMutation({
    mutationFn: async (): Promise<StartTreeResponse> => {
      if (reason !== null) throw new Error(reason);
      const started: Task[] = [];
      const errors: StartTreeResponse["errors"] = [];
      for (const task of eligible) {
        try {
          started.push(await api.startTask(task.id));
        } catch (error) {
          // One refusal never stops the rest: each member keeps its own outcome, in launch order.
          if (accessChanged(error)) void qc.invalidateQueries({ queryKey: keys.connections });
          errors.push({ taskId: task.id, error: errorText(startError(error)) ?? "Could not start the task." });
        }
      }
      return { started, errors };
    },
    onSuccess: ({ started }) => {
      if (started.length > 0) armNotifyAsk();
    },
    onSettled: () => Promise.all([invalidate(), qc.invalidateQueries({ queryKey: keys.notifications })]),
  });
  return { start, count: eligible.length, readyCount, reason, machine, checking };
}

/** A blocked Start's notice: the reason, then the link that fixes it as the Alert's action; `after` follows the reason. */
export function LaunchBlockAlert({ block, tone, after }: { block: LaunchBlock; tone?: "need" | "plain"; after?: string }) {
  return (
    <Alert
      {...(tone === undefined ? {} : { tone })}
      {...(block.fix === null
        ? {}
        : {
            actions: (
              <TextLink to={block.fix.to} variant="rest">
                {block.fix.label}
              </TextLink>
            ),
          })}
    >
      <MachineText text={block.reason} machine={block.machine} />
      {after === undefined ? null : ` ${after}`}
    </Alert>
  );
}

/**
 * A disabled button's reason. The wrapper receives hover since the button cannot, and can show the reason on phones.
 * `machine`: the machine the reason names, drawn with its glyph on the phone line (the tooltip stays text).
 */
export function BlockedReason({ reason, machine, className, showOnPhone, children }: { reason: string | undefined; machine?: string | undefined; className?: string; showOnPhone?: boolean; children: ReactNode }) {
  if (reason === undefined) return children;
  return (
    <span title={reason} className={cx("inline-flex min-w-0", showOnPhone && "max-md:flex-col max-md:items-start max-md:gap-1", className)}>
      {children}
      {showOnPhone ? <Hint inline className="max-w-[24ch] wrap-anywhere md:hidden"><MachineText text={reason} machine={machine} /></Hint> : null}
    </span>
  );
}
