// Machines (GET /api/machines): hosts that run harness connections. Machine 1 is local (the main machine, Stage's own process); others
// run `stage worker` and join by pairing. Settings lists them; connection pickers name a connection's machine only when
// more than one exists, so a single-machine install reads exactly as before. Rendering: components/Machines.tsx.
import type { Harness, HarnessConnection, Machine, MachineOS, MachinePairing, MachineUpdatePolicy, PairingStatus, RemovedMachine } from "../api/types.ts";
import type { ComboboxOption } from "./combobox.ts";
import { relativeTime } from "./format.ts";

/** The server's own machine (GET /api/machines lists it first). */
export const LOCAL_MACHINE_ID = 1;

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

/** The machine's marker tone: ok while online, idle otherwise. */
export const machineTone = (m: Pick<Machine, "status">): "ok" | "idle" => (m.status === "online" ? "ok" : "idle");

const MACHINE_STATUS_LABEL: Record<Machine["status"], string> = {
  online: "online",
  offline: "offline",
  negotiating: "Negotiating",
  needs_update: "needs update",
};

export const machineStatusLabel = (status: Machine["status"]): string => MACHINE_STATUS_LABEL[status];

/** Mono status line: "online · v1.6.0", "offline · seen 4m ago · v1.5.0", "offline · never seen". */
export function machineStatusLine(m: Pick<Machine, "status" | "lastSeenAt" | "version">, now: number = Date.now()): string {
  const parts = [machineStatusLabel(m.status)];
  if (m.status === "offline") parts.push(m.lastSeenAt === null ? "never seen" : `seen ${relativeTime(m.lastSeenAt, now)}`);
  if (m.version !== null) parts.push(m.version);
  return parts.join(" · ");
}

/** Remaining time on a pairing code as m:ss ("0:00" once past). */
export function countdown(expiresAt: string, now: number = Date.now()): string {
  const left = Math.max(0, Math.ceil((Date.parse(expiresAt) - now) / 1000));
  if (Number.isNaN(left)) return "0:00";
  return `${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")}`;
}

/** The pairing as the Add machine drawer shows it: the server's state, else expired by the clock while it says waiting. */
export function pairingPhase(status: Pick<PairingStatus, "state"> | undefined, expiresAt: string, now: number = Date.now()): PairingStatus["state"] {
  if (status !== undefined && status.state !== "waiting") return status.state;
  return Date.parse(expiresAt) <= now ? "expired" : "waiting";
}

/** A machine's connection in the remove confirmation; usage counts when GET /connections lists it. */
export type RemovedConnection = Pick<HarnessConnection, "harness" | "label"> & Partial<Pick<HarnessConnection, "tasks" | "bindings">>;

/** "T3 env-a (12 tasks · 2 bindings)", or "T3 env-a" when its counts are unknown. */
function connectionUsage(c: RemovedConnection, kindName: (k: Harness) => string): string {
  const name = c.label === "" ? kindName(c.harness) : `${kindName(c.harness)} ${c.label}`;
  return c.tasks === undefined || c.bindings === undefined ? name : `${name} (${count(c.tasks, "task")} · ${count(c.bindings, "binding")})`;
}

/**
 * The remove confirmation: what happens to the worker, its connections and their tasks (DELETE /api/machines/{id}).
 * `connections`: the machine's active connections, with usage counts where GET /connections has them.
 */
export function removePrompt(
  m: Pick<Machine, "label">,
  connections: readonly RemovedConnection[],
  kindName: (k: Harness) => string,
): string[] {
  const lines = [`Remove ${m.label}? Its worker is signed out at its next request and stops.`];
  if (connections.length === 0) {
    lines.push("It has no harness connections.");
  } else {
    lines.push(
      `${connections.map((c) => connectionUsage(c, kindName)).join(", ")} ${connections.length === 1 ? "becomes" : "become"} read-only history: tasks, sessions and bindings stay, but Stage no longer launches on or follows ${connections.length === 1 ? "it" : "them"}, including tasks running there. A connection with nothing recorded is deleted.`,
      "Backlog tasks and schedules on these connections stay until you move them to another harness.",
    );
  }
  lines.push("If its worker joins again, the machine comes back with its id and tasks; its connections return when it reconnects the same harnesses.");
  return lines;
}

const OS_LABEL: Record<MachineOS, string> = { macos: "macOS", linux: "Linux", other: "Other OS" };

/** A machine's OS as text: "macOS", "Linux", "Other OS", or "OS unknown" (an older worker reports none). */
export const osLabel = (os: MachineOS | "" | null): string => (os === null || os === "" ? "OS unknown" : OS_LABEL[os]);

/** A removed machine in the re-pair picker: its name, and its OS and last contact as the detail. */
export function removedMachineOption(m: RemovedMachine, now: number = Date.now()): ComboboxOption {
  return {
    value: String(m.id),
    label: m.label,
    detail: `${osLabel(m.os)} · ${m.lastSeenAt === null ? "never seen" : `last seen ${relativeTime(m.lastSeenAt, now)}`}`,
  };
}

/** The connection's machine label when more than one machine exists (the picker's tag); undefined otherwise. */
export function machineTag(machines: readonly Pick<Machine, "id" | "label">[], machineId: number): string | undefined {
  if (machines.length < 2) return undefined;
  return machines.find((m) => m.id === machineId)?.label;
}

/**
 * Options for a connection picker: each connection by its harness name, its machine as the tag when more than one
 * machine exists, ordered by machine (local first).
 */
export function connectionOptions(
  connections: readonly Pick<HarnessConnection, "id" | "harness" | "machineId">[],
  machines: readonly Pick<Machine, "id" | "label">[],
  kindName: (k: Harness) => string,
): ComboboxOption[] {
  const rank = (machineId: number) => {
    const i = machines.findIndex((m) => m.id === machineId);
    return i < 0 ? machines.length : i;
  };
  return connections
    .map((c, i) => ({ c, i }))
    .toSorted((a, b) => rank(a.c.machineId) - rank(b.c.machineId) || a.i - b.i)
    .map(({ c }) => ({
      value: String(c.id),
      label: kindName(c.harness),
      tag: machineTag(machines, c.machineId),
    }));
}

/**
 * Where a resume command must run: the session's machine label when it is a remote machine (a worker), so the
 * command copied here is run there; undefined on the local machine or when only one machine exists.
 */
export function resumeMachine(machines: readonly Pick<Machine, "id" | "label">[], machineId: number): string | undefined {
  return machineId === LOCAL_MACHINE_ID ? undefined : machineTag(machines, machineId);
}

/** The resume command's copy label: "Copy resume command", or "… for <machine>" when it runs on another machine. */
export const resumeLabel = (machine: string | undefined): string => (machine === undefined ? "Copy resume command" : `Copy resume command for ${machine}`);

/** A connection's name with its machine when one is given: "T3 · desk", else "T3". */
export const withMachine = (name: string, tag: string | undefined): string => (tag === undefined ? name : `${name} · ${tag}`);

/** A harness query key on a machine: the local machine (null) keeps key; a remote machine's lives under ["machine", id]. */
/** The harness scope id of a machine: null for the local machine (its own routes and keys), else its id. */
export const machineScopeId = (m: Pick<Machine, "id" | "kind">): number | null => (m.kind === "local" ? null : m.id);

export const machineKey = (machineId: number | null, key: readonly unknown[]): readonly unknown[] =>
  machineId === null ? key : ["machine", machineId, ...key];

/** Only the local machine and an online worker can serve harness setup. */
export type MachineSetupState = "ready" | Exclude<Machine["status"], "online">;

export const machineSetupState = (m: Pick<Machine, "kind" | "status">): MachineSetupState =>
  m.kind === "local" || m.status === "online" ? "ready" : m.status;

/** Why a machine's harness setup cannot be driven (Settings Connections); null when it can. */
export function machineSetupAlert(m: Pick<Machine, "kind" | "status" | "label" | "statusReason">): string | null {
  switch (machineSetupState(m)) {
    case "ready":
      return null;
    case "offline":
      return `${m.label} is offline. Its harness setup returns when its worker reconnects.`;
    case "negotiating":
      return m.statusReason || "Waiting for the worker to finish connecting before harness setup is available.";
    case "needs_update":
      return m.statusReason || "The worker and main machine need compatible Stage versions before harness setup is available.";
  }
}

/** A command to run on a worker machine, with what it does. */
export interface WorkerCommand {
  label: string;
  command: string;
}

/** How to bring an offline worker back, run on that machine (Settings Connections). */
export interface OfflineGuide {
  lead: string;
  /** Starts the worker service: the usual fix. */
  start: string;
  /** Checks and alternatives under "Still offline?". */
  more: WorkerCommand[];
  /** Why a running worker can stay offline. */
  reach: string;
  /** Says the CLI name is a guess; null when the worker reported it. */
  caveat: string | null;
  /** "Still offline?" starts open: its worker likely never connected (joined, service never started). */
  open: boolean;
}

/** The offline guide of a remote machine that is offline; null otherwise. */
export function offlineGuide(m: Pick<Machine, "kind" | "status" | "label" | "cli" | "cliInferred" | "os" | "lastSeenAt">): OfflineGuide | null {
  if (m.kind !== "remote" || m.status !== "offline") return null;
  const cli = m.cli;
  const more: WorkerCommand[] = [
    { label: "check", command: `${cli} worker service status` },
    { label: "logs", command: `${cli} worker service logs` },
    { label: "foreground", command: `${cli} worker run` },
  ];
  // Lingering is a systemd user manager setting: Linux, or an OS the worker never reported.
  if (m.os === null || m.os === "linux") more.push({ label: "after logout", command: `${cli} worker service linger on` });
  return {
    lead: `${m.label} is offline. If its worker stopped, start it on ${m.label}:`,
    start: `${cli} worker service start`,
    more,
    reach: `If it runs but stays offline, ${m.label} can't reach the main machine. It reconnects on its own.`,
    caveat: m.cliInferred ? `Assumes Stage's CLI is ${cli} on ${m.label}. If you installed it under another name, use that.` : null,
    // A join records lastSeenAt; the OS arrives only once the worker connects (an older worker never reports one).
    open: m.lastSeenAt === null || m.os === null,
  };
}

/** The Add machine steps on the machine to add, from the pairing (POST /api/machines/pairings). */
export function pairingSteps(p: Pick<MachinePairing, "cli" | "install">): { install: string | null; start: string; linger: string } {
  return {
    install: p.install === "" ? null : p.install,
    start: `${p.cli} worker service start`,
    linger: `${p.cli} worker service linger on`,
  };
}

/** Setup copy that names the machine where its CLIs run (`remote`: a remote machine's label, null for the local machine). */
export function setupCopy(remote: string | null) {
  return {
    /** "this machine", or the remote machine's label. */
    machine: remote ?? "this machine",
  };
}

/** A commit as 12 hex; a version as is. */
export const shortRef = (ref: string): string => (/^[0-9a-f]{40}$/.test(ref) ? ref.slice(0, 12) : ref);

export const UPDATE_POLICIES: readonly { value: MachineUpdatePolicy; label: string }[] = [
  { value: "off", label: "Off" },
  { value: "notify", label: "Notify" },
  { value: "auto", label: "Auto" },
];

/** A remote machine's update state as Settings shows it (docs/adr/0015-worker-updates.md). */
export interface UpdateView {
  line: string;
  /** Marker tone (ChipTone): ok up to date, need behind, run updating, idle otherwise. */
  tone: "ok" | "need" | "run" | "idle";
  /** An update runs on the worker now. */
  running: boolean;
  /** Update now (to the main machine's build) is offered: behind, able to update itself, not running. */
  canUpdate: boolean;
  /** Another version can be requested: able to update itself, not running. */
  canPick: boolean;
}

/** The update line, tone and actions of machine m (null for the local machine). */
export function updateView(m: Pick<Machine, "update" | "build">): UpdateView | null {
  const u = m.update;
  if (u === null) return null;
  const last = u.last;
  const running = last?.state === "running";
  const updatable = m.build?.updatable === true;
  const view: UpdateView = { line: "", tone: "idle", running, canUpdate: false, canPick: updatable && !running };
  if (running) return { ...view, line: `Updating to ${shortRef(last.target)}…`, tone: "run" };
  const failed = last !== null && (last.state === "failed" || last.state === "rolled_back") && last.target === u.target;
  switch (u.status) {
    case "up_to_date":
      return { ...view, line: "Up to date with the main machine", tone: "ok" };
    case "behind": {
      const target = u.target === null ? "" : ` (${shortRef(u.target)})`;
      let line = `Behind the main machine${target}`;
      if (failed) line += `. Last update ${last.state === "rolled_back" ? "rolled back" : "failed"}${last.message ? `: ${last.message}` : ""}`;
      else if (!updatable && m.build?.reason) line += `. ${m.build.reason}`;
      return { ...view, line, tone: "need", canUpdate: updatable };
    }
    case "ahead":
      return { ...view, line: u.reason || "Newer than the main machine" };
    case "diverged":
      return { ...view, line: u.reason || "Not on the main machine's history" };
    case "unsupported":
      return { ...view, line: u.reason || "Cannot update from Stage: update it by hand once" };
    case "unknown":
      return { ...view, line: u.reason || "Update status unknown" };
  }
}

/** What a manual target must look like for a worker on channel. */
export const targetHint = (channel: string | undefined): string =>
  channel === "dev" ? "A full 40-hex commit of main" : "A release version (X.Y.Z)";
