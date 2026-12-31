import type { Capabilities, Destination, HarnessConnection, Machine, Task } from "../api/types.ts";
import type { HarnessSummary } from "./connections.ts";
import { relativeTime } from "./format.ts";
import { machineSetupState } from "./machines.ts";
import { canStart } from "./tasks.ts";

/** Copy for the task detail banner of a launch Stage has not confirmed; `name` is the harness's name. */
export interface LaunchNotice {
  title: string;
  /** The session the harness returned ("title · state"); null when none was seen. */
  session: string | null;
  /** Why the last check failed; null when none failed yet. */
  reason: string | null;
  /** Failed checks, the next retry and when the launch started; null when nothing failed yet. */
  meta: string | null;
  body: string;
  /** Nothing was sent yet and nothing failed: no one has to act. */
  waiting: boolean;
}

export function launchNotice(t: Pick<Task, "launch" | "stateSince" | "lastError">, name: string, now: number = Date.now()): LaunchNotice {
  const launch = t.launch;
  const seen = launch?.session ?? null;
  const reason = launch === undefined || launch.reason === "" ? null : launch.reason;
  const meta = launch === undefined || launch.retryCount === 0 ? null : retryMeta(launch.retryCount, launch.retryAt, t.stateSince, now);
  if (seen === null && launch?.phase === "prepared") {
    return t.lastError === null
      ? { title: "Launching", session: null, reason: null, meta: null, body: `Stage is sending this task to ${name}. It can wait its turn when several start at once.`, waiting: true }
      : { title: "Not sent yet", session: null, reason: t.lastError, meta: null, body: `Nothing was sent to ${name}. Stage keeps trying.`, waiting: false };
  }
  if (seen === null) {
    return { waiting: false, title: "Launch unconfirmed", session: null, reason, meta, body: `${name} may have received the prompt. Stage is checking the existing attempt to avoid starting the task twice.` };
  }
  return {
    waiting: false,
    title: `Launched in ${name}; Stage can't record it`,
    session: `${seen.title === "" ? seen.externalSessionId : seen.title} · ${seen.state.replaceAll("_", " ")}`,
    reason: reason === null ? null : `Recording failed: ${reason}`,
    meta,
    body: "New work on this task stays blocked until Stage records the session. Stage keeps retrying.",
  };
}

function retryMeta(failed: number, retryAt: string | null, since: string | null, now: number): string {
  const parts = [`${failed} failed ${failed === 1 ? "check" : "checks"}`];
  if (retryAt !== null) parts.push(new Date(retryAt).getTime() > now ? `next retry ${relativeTime(retryAt, now)}` : "retrying now");
  if (since !== null) parts.push(`started ${relativeTime(since, now)}`);
  return parts.join(" · ");
}

/** Why a task's connection cannot launch it right now. */
export type LaunchBlockKind = "disconnected" | "offline" | "negotiating" | "needs_update" | "unreachable" | "unbound" | "operation" | "access";

export type SessionOperation = "launch" | "stop" | "send";

const operationTarget = { launch: "start this task", stop: "stop this task", send: "send messages" };
const operationName = { launch: "starting tasks", stop: "stopping tasks", send: "sending messages" };

/** An operation is usable only when the connection has explicitly advertised it. */
export function operationReason(op: SessionOperation, capabilities: Capabilities | undefined, error: Error | null = null): string | null {
  const declaration = capabilities?.operations?.[op];
  if (error !== null) return error.message;
  if (declaration?.available === true) return null;
  if (capabilities === undefined) return `Checking whether this connection supports ${operationName[op]}.`;
  return declaration?.reason?.trim() || `This connection does not support ${operationName[op]}.`;
}

/** A task Start refuses before the request: why (a sentence for an Alert or a tooltip) and where the user fixes it. */
export interface LaunchBlock {
  kind: LaunchBlockKind;
  reason: string;
  /** The machine `reason` names, so the UI can draw it with its glyph (MachineText). */
  machine?: string | undefined;
  /** The page that fixes it; null when waiting for the machine to connect. */
  fix: { label: string; to: string } | null;
  /** Nothing is wrong: what Start needs is still being read. Start waits, and the page prints no reason. */
  checking?: true;
}

/** A block worth telling the person about: none while it is only being checked. */
export const launchProblem = (block: LaunchBlock | null): LaunchBlock | null => (block?.checking === true ? null : block);

/** Connection status used to gate session operations. */
interface ConnectionContext {
  connection: Pick<HarnessConnection, "active" | "configured"> | undefined;
  machine: Pick<Machine, "kind" | "status" | "label" | "statusReason"> | undefined;
  /** Its live status on its machine; undefined until read (checking blocks nothing). */
  live: Pick<HarnessSummary, "tone" | "label"> | undefined;
  /** The connection's display name ("T3", or "T3 · desk" with two or more machines). */
  name: string;
  /** "on desk" with two or more machines, else "". */
  where: string;
  /** Where Settings fixes a connection. */
  settings: string;
}

export interface LaunchContext extends ConnectionContext {
  destinations?: readonly Destination[];
  destinationError?: boolean;
}

/** Stage keeps a stop for an offline machine and sends it once it is back, so the machine's absence never blocks Stop. */
export const stopWaits = (machine: Pick<Machine, "kind" | "status"> | undefined): boolean =>
  machine !== undefined && machineSetupState(machine) === "offline";

/**
 * A connection problem that blocks the requested operation. Callers handle retired connections separately.
 */
export function connectionBlock(c: ConnectionContext, op: SessionOperation): LaunchBlock | null {
  const { connection, machine, live, name, where, settings } = c;
  const target = operationTarget[op];
  const action = target.charAt(0).toUpperCase() + target.slice(1);
  // The machine `name` and `where` name (two or more machines).
  const named = where === "" ? undefined : machine?.label;
  if (connection === undefined || !connection.active) return null;
  // The machine first: an offline worker's connection can read not set up (after a main server restart) and is offline.
  if (machine !== undefined) {
    const state = machineSetupState(machine);
    switch (state) {
      case "offline":
        return { kind: "offline", reason: `${machine.label} is offline. ${action} once it is back.`, machine: machine.label, fix: null };
      case "negotiating":
        return { kind: state, reason: `${machine.label} is connecting. ${action} when it is online.`, machine: machine.label, fix: null };
      case "needs_update":
        return { kind: state, reason: machine.statusReason || (op === "launch" ? "A Stage update is required before this task can start." : `Update Stage to ${target}.`), fix: { label: "Open Settings", to: settings } };
      case "ready":
        break;
    }
  }
  if (!connection.configured) {
    return { kind: "disconnected", reason: `${name} is disconnected. Connect it to ${target}.`, machine: named, fix: { label: "Connect in Machines", to: settings } };
  }
  if (live !== undefined && (live.tone === "bad" || live.tone === "need")) {
    const reason = op === "launch" ? "this task cannot start" : `Stage cannot ${target}`;
    return { kind: "unreachable", reason: `${live.label}${where === "" ? "" : ` ${where}`}, so ${reason}.`, machine: named, fix: { label: "Fix in Machines", to: settings } };
  }
  return null;
}

/**
 * `id` lets the gate block a task whose run target is an unsaved draft (components/RunTarget.tsx). `startEligibility`
 * is the server's hint for the caller (Teams v1; absent elsewhere).
 */
export type LaunchTarget = Pick<Task, "connectionId" | "workspaceId"> & Partial<Pick<Task, "startEligibility" | "state" | "harness" | "projectId" | "autoMachine">> & { id?: number };

/**
 * Teams v1: the caller cannot use the task's destination (no grant, another team's, a removed machine or a replaced
 * connection). The server never names it, so neither does the reason. Agents can still claim the work.
 */
export const ACCESS_BLOCK: LaunchBlock = {
  kind: "access",
  reason: "You don't have access to this destination. Ask its owner to share it, or choose another in Edit.",
  fix: null,
};

/**
 * A refused start, in words. The server is authoritative over a Start that looked enabled: `destination_unavailable`
 * means access changed since the hint, so the caller refreshes eligibility and never retries on its own. Other errors
 * pass through unchanged.
 */
export function startError(err: unknown): unknown {
  if (typeof err === "object" && err !== null && "code" in err && err.code === "destination_unavailable") {
    return new Error("Start was refused: you no longer have access to this destination. Nothing started.");
  }
  return err;
}

/** Whether a refused start changed what the caller may use: refresh connections and eligibility. */
export const accessChanged = (err: unknown): boolean =>
  typeof err === "object" && err !== null && "code" in err && err.code === "destination_unavailable";

/** Teams v1, before the caller's access to a destination is known: an uncertain launch stays disabled. */
export const CHECKING_ACCESS_BLOCK: LaunchBlock = { kind: "access", reason: "Checking access to this destination…", fix: null, checking: true };

/**
 * The block on starting a task from destination access alone (Teams v1, `teams`), checked before connection health.
 * The server's `startEligibility` decides when present. Without it (a read that carries none), a connection missing
 * from the caller's usable connections is unavailable for a direct launch, and unknown while those load. A missing
 * destination says nothing else about the work. Legacy and personal servers: null (their connection checks decide).
 */
export function accessBlock(t: LaunchTarget, s: { teams: boolean; usable: ((connectionId: number) => boolean) | undefined }): LaunchBlock | null {
  if (!s.teams || t.connectionId === null) return null;
  const eligibility = t.startEligibility;
  if (eligibility !== undefined) return eligibility.reason === "destination_unavailable" ? ACCESS_BLOCK : null;
  if (s.usable === undefined) return CHECKING_ACCESS_BLOCK;
  return s.usable(t.connectionId) ? null : ACCESS_BLOCK;
}

/** Start on a task with no harness yet: Stage cannot launch it until Edit picks a harness and workspace. */
export const NO_HARNESS_BLOCK: LaunchBlock = { kind: "unbound", reason: "Choose a harness and workspace in Edit before starting.", fix: null };

/** An Auto task that only waits its turn: every machine it can use is busy (docs/adr/0040-auto-machine.md). Nothing is wrong. */
export const waitsForMachine = (t: Pick<Task, "launchBlock">): boolean => t.launchBlock?.code === "machines_busy";

/**
 * Why Stage could not start a task on its own (`launchBlock`) and what happens next, as one line; null when not blocked,
 * or when `live`, the gate on its Start, already says why (or is still checking).
 */
export function autoStartProblem(t: Pick<Task, "launchBlock">, live: LaunchBlock | null, now: number = Date.now()): string | null {
  const b = t.launchBlock;
  if (b === null || live !== null) return null;
  const reason = /[.!?]$/.test(b.reason) ? b.reason : `${b.reason}.`;
  if (waitsForMachine(t)) return `${reason} Stage starts it when a machine is free.`;
  if (b.code === "no_machine") return `${reason} Stage starts it when one can.`;
  const soon = b.retryAt !== null && new Date(b.retryAt).getTime() - now < 1000;
  const next = b.retryAt === null ? "Stage won't retry it: start it when it's repaired."
    : `Stage tries again ${soon ? "soon" : relativeTime(b.retryAt, now)}.`;
  return `Automatic start blocked: ${reason} ${next}`;
}

/** The task's last error; null when it only repeats why its automatic start is blocked (a held scheduled run). */
export const lastErrorText = (t: Pick<Task, "lastError" | "launchBlock">): string | null =>
  t.lastError === t.launchBlock?.reason ? null : t.lastError;

/**
 * Whether a ready task reads backlog because Start is blocked. A task with no harness yet stays ready: Stage won't
 * launch it, but a person or agent can claim it.
 */
export const readyBlocked = (t: Pick<Task, "connectionId">, block: LaunchBlock | null): boolean =>
  t.connectionId !== null && block !== null && block.kind !== "access" && block.checking !== true;
// Access is the viewer's, not the task's: work another member (or an agent) can take still reads ready.

export function launchBlock(t: LaunchTarget, c: LaunchContext): LaunchBlock | null {
  if (t.connectionId === null) return NO_HARNESS_BLOCK;
  const block = connectionBlock(c, "launch");
  if (block !== null) return block;
  if (!t.workspaceId) return { kind: "unbound", reason: "Choose a workspace in Edit before starting.", fix: null };
  if (c.destinations === undefined) {
    return c.destinationError ? { kind: "unbound", reason: "Stage could not check the saved workspace.", fix: null }
      : { kind: "unbound", reason: "Checking the saved workspace…", fix: null, checking: true };
  }
  const row = c.destinations.find((d) => d.connectionId === t.connectionId && d.workspaceId === t.workspaceId);
  return row?.available === true ? null : {
    kind: "unbound",
    reason: row?.reason || "The saved workspace is unavailable. Choose another workspace in Edit.",
    fix: null,
  };
}

/** Start ready includes ready members only, even though an individual Start can also retry a task. */
export function readyTreeStarts(tasks: readonly Task[], gate: (task: Task) => LaunchBlock | null) {
  const ready = tasks.filter((t) => t.readiness === "ready");
  const checked = ready.map((task) => ({ task, block: gate(task) }));
  return {
    tasks: checked.flatMap(({ task, block }) => block === null && canStart(task) ? [task] : []).toSorted((a, b) => a.id - b.id),
    readyCount: ready.length,
    firstBlock: checked.find(({ block }) => block !== null)?.block ?? null,
  };
}
