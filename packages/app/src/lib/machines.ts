// Machines (GET /api/machines): hosts that run harness connections. Machine 1 is local (the main machine, Stage's own process); others
// run `stage worker` and join by pairing. Settings lists them; connection pickers name a connection's machine only when
// more than one exists, so a single-machine install reads exactly as before. Rendering: components/Machines.tsx.
import type { Harness, HarnessConnection, Machine, MachineColor, MachineIconName, MachineOS, MachinePairing, MachineUpdatePolicy, MachineUpdateProblem, PairingStatus, RemovedMachine } from "../api/types.ts";
import type { ComboboxOption } from "./combobox.ts";
import { relativeTime } from "./format.ts";

export const MACHINE_COLORS: readonly (MachineColor | "auto")[] = [
  "auto", "berry", "coral", "copper", "amber", "lime", "fern", "mint", "lagoon", "sky", "denim", "violet", "orchid",
];

export function machineColorClass(color: MachineColor | undefined): string | undefined {
  return color !== undefined && MACHINE_COLORS.includes(color) ? `machine-${color}` : undefined;
}

/** The icons an owner can pick, as the picker's rows: operating systems after Auto, then hardware. */
export const MACHINE_ICONS: readonly (readonly (MachineIconName | "auto")[])[] = [
  ["auto", "macos", "arch", "debian", "ubuntu", "windows"],
  ["laptop", "desktop", "server"],
];

export const MACHINE_ICON_LABEL: Record<MachineIconName | "auto", string> = {
  auto: "Auto", macos: "macOS", arch: "Arch", debian: "Debian", ubuntu: "Ubuntu", windows: "Windows",
  laptop: "Laptop", desktop: "Desktop", server: "Server",
};

/** What a machine's icon draws: its shape in its color (components/MachineLabel.tsx MachineIcon). */
export type MachineLook = Pick<Machine, "color" | "icon" | "formFactor">;

/**
 * The icon a machine shows; its form factor when the server sends no icon (an older one) or one this app does not know,
 * else null (a monitor).
 */
export function machineIcon(look: MachineLook | undefined): MachineIconName | null {
  return [look?.icon, look?.formFactor].find((i) => i != null && i in MACHINE_ICON_LABEL) ?? null;
}

/** The server's own machine (GET /api/machines lists it first). */
export const LOCAL_MACHINE_ID = 1;

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

const MACHINE_STATUS_LABEL: Record<Machine["status"], string> = {
  online: "online",
  offline: "offline",
  negotiating: "Negotiating",
  needs_update: "needs update",
};

export const machineStatusLabel = (status: Machine["status"]): string => MACHINE_STATUS_LABEL[status];

/**
 * A worker offline this long reads as a problem; shorter, it is likely asleep or shut down (a laptop over a long
 * weekend). Stage cannot tell a machine that is off from one whose worker broke: both just stop connecting.
 */
export const STALE_AFTER_MS = 3 * 86_400_000;

/**
 * How a machine's presence reads. away: offline under STALE_AFTER_MS, expected. stale: offline longer. never: its
 * worker joined but never connected (no contact, or no OS reported yet; an older worker never reports one).
 */
export type MachinePresenceKind = "online" | "away" | "stale" | "never" | "negotiating" | "needs_update";

export interface MachinePresence {
  kind: MachinePresenceKind;
  /** Chip and marker tone: grey while away, yellow once it needs a look, red only for a Stage version mismatch. */
  tone: "ok" | "idle" | "need" | "bad";
  /** Chip text: "online", "offline · 12m", "offline · 4d", "not connected yet". */
  chip: string;
  /** How long it has been offline ("12m", "4d"); null unless away or stale. */
  since: string | null;
}

/** Compact time since iso, one unit: "45s", "12m", "3h", "4d". */
function sinceShort(iso: string, now: number): string {
  const rel = relativeTime(iso, now);
  return rel === "now" ? "0s" : rel.replace(/ ago$/, "");
}

/** The machine's presence at now; a worker's time offline comes from its last contact (lastSeenAt tracks it live). */
export function machinePresence(m: Pick<Machine, "kind" | "status" | "lastSeenAt" | "os">, now: number = Date.now()): MachinePresence {
  if (m.kind === "local" || m.status === "online") return { kind: "online", tone: "ok", chip: "online", since: null };
  if (m.status === "negotiating") return { kind: "negotiating", tone: "idle", chip: machineStatusLabel(m.status), since: null };
  if (m.status === "needs_update") return { kind: "needs_update", tone: "bad", chip: machineStatusLabel(m.status), since: null };
  if (m.lastSeenAt === null || m.os === null) return { kind: "never", tone: "need", chip: "not connected yet", since: null };
  const since = sinceShort(m.lastSeenAt, now);
  const stale = now - Date.parse(m.lastSeenAt) >= STALE_AFTER_MS;
  return { kind: stale ? "stale" : "away", tone: stale ? "need" : "idle", chip: `offline · ${since}`, since };
}

/** Whole days since iso: "4 days" (a stale machine is offline at least three). */
function daysSince(iso: string, now: number): string {
  const n = Math.max(0, Math.floor((now - Date.parse(iso)) / 86_400_000));
  return `${n} day${n === 1 ? "" : "s"}`;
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

/**
 * Why an expired pairing link can't be used. `gone`: the server no longer knows the code in this team (revoked,
 * pruned, or created in another team: Teams v1 codes are team-bound, docs/api.md "Worker registrations"). Without an
 * active team (personal) the copy names no team.
 */
export function pairingEndedText(gone: boolean, team: string | null): string {
  if (!gone) return "The link was not used in time. Create a new link to try again.";
  if (team === null) return "This link no longer works: it was revoked or expired. Create a new link to try again.";
  return `This link no longer works in ${team}: it was revoked, expired, or created in another team. Create a new link to try again.`;
}

/** Teams v1: where a pairing puts the machine, and how one computer serves two teams (docs/runtime.md). */
export function pairingTeamHint(team: string): string {
  return `It joins ${team} as yours, private until you share it. A computer already paired with another team joins again as a separate machine: run each team's worker under its own OS account.`;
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

/** Linux distributions with an icon of their own, by os-release ID. */
const DISTRO_LABEL = new Map([["arch", "Arch Linux"], ["debian", "Debian"], ["ubuntu", "Ubuntu"]]);

/** A machine's OS as text: "macOS", "Arch Linux", "Linux", "Other OS", or "OS unknown" (an older worker reports none). */
export const osLabel = (os: MachineOS | "" | null, distro: string | null = null): string => {
  if (os === null || os === "") return "OS unknown";
  return (os === "linux" && distro !== null ? DISTRO_LABEL.get(distro) : undefined) ?? OS_LABEL[os];
};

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

/** Why a machine's harness setup cannot be driven (Machines); null when it can. */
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

/** How to bring an offline worker back, run on that machine (Machines). */
export interface OfflineGuide {
  kind: "away" | "stale" | "never";
  lead: string;
  /** Starts the worker service: the usual fix. */
  start: string;
  /** The start command sits under the disclosure with the checks, introduced by startLead (away: likely just off). */
  folded: boolean;
  /** Introduces a folded start command. */
  startLead: string;
  /** The disclosure's label. */
  toggle: string;
  /** Checks and alternatives under the disclosure. */
  more: WorkerCommand[];
  /** Why a running worker can stay offline. */
  reach: string;
  /** Says the CLI name is a guess; null when the worker reported it. */
  caveat: string | null;
  /** The disclosure starts open: its worker likely never connected (joined, service never started). */
  open: boolean;
  /** Offer Remove beside the checks: silent long enough that it may be retired. */
  offerRemove: boolean;
}

/** The offline guide of a remote machine that is offline; null otherwise. Its tone follows machinePresence. */
export function offlineGuide(m: Pick<Machine, "kind" | "status" | "label" | "cli" | "cliInferred" | "os" | "lastSeenAt">, now: number = Date.now()): OfflineGuide | null {
  if (m.kind !== "remote" || m.status !== "offline") return null;
  const presence = machinePresence(m, now);
  const cli = m.cli;
  const more: WorkerCommand[] = [
    { label: "check", command: `${cli} worker service status` },
    { label: "logs", command: `${cli} worker service logs` },
    { label: "foreground", command: `${cli} worker run` },
  ];
  // Lingering is a systemd user manager setting: Linux, or an OS the worker never reported.
  if (m.os === null || m.os === "linux") more.push({ label: "after logout", command: `${cli} worker service linger on` });
  const base = {
    start: `${cli} worker service start`,
    startLead: `If its worker stopped, start it on ${m.label}:`,
    more,
    reach: `If it runs but stays offline, ${m.label} can't reach the main machine. It reconnects on its own.`,
    caveat: m.cliInferred ? `Assumes Stage's CLI is ${cli} on ${m.label}. If you installed it under another name, use that.` : null,
  };
  if (presence.kind === "away") {
    return { ...base, kind: "away", lead: `New work for ${m.label} waits in the backlog and starts when it is back.`, folded: true, toggle: "Not coming back?", open: false, offerRemove: false };
  }
  if (presence.kind === "stale" && m.lastSeenAt !== null) {
    return { ...base, kind: "stale", lead: `${m.label} hasn't connected in ${daysSince(m.lastSeenAt, now)}. If it should be on, start its worker there:`, folded: false, toggle: "Still offline?", open: false, offerRemove: true };
  }
  return { ...base, kind: "never", lead: `${m.label} joined but its worker never connected. Start it on ${m.label}:`, folded: false, toggle: "Still offline?", open: true, offerRemove: false };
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

/** What each policy does, under its switch. */
export const UPDATE_POLICY_HINT: Record<MachineUpdatePolicy, string> = {
  off: "Stage doesn't check or ask.",
  notify: "Stage shows when an update is ready. You start it.",
  auto: "Installs new versions on its own. Running sessions keep going.",
};

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** An update Stage tries again on its own: when, and which try that is. */
export interface UpdateRetry {
  /** "Trying again in 4 minutes." */
  when: string;
  /** "Try 2 of 6. devbox keeps running its version until then." */
  detail: string;
  /** "retrying update in 4m", for a row. */
  short: string;
}

/** Stage's own next try of m's update; null when none is planned. */
export function updateRetry(m: Pick<Machine, "update" | "status" | "label">, now: number = Date.now()): UpdateRetry | null {
  const retry = m.update?.retry;
  if (m.status !== "online" || retry === undefined || m.update?.problem === undefined) return null;
  const minutes = Math.ceil((Date.parse(retry.at) - now) / 60_000);
  const soon = Number.isNaN(minutes) || minutes <= 0;
  return {
    when: soon ? "Trying again now." : `Trying again in ${count(minutes, "minute")}.`,
    detail: `Try ${retry.attempt} of ${retry.attempts}. ${m.label} keeps running its version until then.`,
    short: soon ? "retrying update" : `retrying update in ${minutes}m`,
  };
}

/** What stops m's update and Stage will not retry; null when nothing does, while it retries, or away. */
export function updateProblem(m: Pick<Machine, "update" | "status">): MachineUpdateProblem | null {
  const u = m.update;
  return m.status === "online" && u?.problem !== undefined && u.retry === undefined && u.last?.state !== "running" ? u.problem : null;
}

/** updateProblem when the user expects the update: the policy is Auto, or it was tried and failed. */
export function updateNeedsUser(m: Pick<Machine, "update" | "status">): MachineUpdateProblem | null {
  return m.update?.policy === "auto" || updateFailed(m) ? updateProblem(m) : null;
}

/** A problem as its alert reads. The fix ends in a colon when a command follows. */
export function problemText(p: MachineUpdateProblem): { title: string; message: string; fix: string | null } {
  const fix = p.fix === undefined ? null : capital(p.fix).replace(/[.:]$/, "") + (p.command === undefined ? "." : ":");
  return { title: capital(p.summary), message: p.message, fix };
}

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

/** True when the last run toward the current target failed or rolled back, so the machine is still behind. */
export function updateFailed(m: Pick<Machine, "update">): boolean {
  const u = m.update;
  return u !== null && u.status === "behind" && u.last !== null && (u.last.state === "failed" || u.last.state === "rolled_back") && u.last.target === u.target;
}

/** True when Auto cannot do its job: the machine is behind and its worker cannot update itself. */
export function autoUpdateStuck(m: Pick<Machine, "update" | "build">): boolean {
  return m.update?.policy === "auto" && m.update.status === "behind" && m.update.last?.state !== "running" && m.build?.updatable === false;
}

/**
 * The update action on a machine's own row: Update when it is behind, Retry after that update failed, Fix (its
 * settings say how) when it needs the user. null: nothing to do, Stage retries by itself, or the policy is Off.
 */
export function rowUpdateAction(m: Pick<Machine, "update" | "build" | "status" | "label">): "update" | "retry" | "fix" | null {
  if (m.status !== "online" || m.update === null || m.update.policy === "off") return null;
  if (updateNeedsUser(m) !== null || autoUpdateStuck(m)) return "fix";
  if (updateRetry(m) !== null) return null;
  if (updateView(m)?.canUpdate !== true) return null;
  return updateFailed(m) ? "retry" : "update";
}

/** The update line, tone and actions of machine m (null for the local machine). */
export function updateView(m: Pick<Machine, "update" | "build" | "status" | "label">, now: number = Date.now()): UpdateView | null {
  const u = m.update;
  if (u === null) return null;
  const last = u.last;
  const running = last?.state === "running";
  const updatable = m.build?.updatable === true;
  const view: UpdateView = { line: "", tone: "idle", running, canUpdate: false, canPick: updatable && !running };
  if (running) return { ...view, line: `Updating to ${shortRef(last.target)}…`, tone: "run" };
  // The header already says it is offline; the update check simply waits for it.
  if (m.status === "offline") return { ...view, line: `Checks when ${m.label} is back.` };
  switch (u.status) {
    case "up_to_date":
      return { ...view, line: "Up to date with the main machine", tone: "ok" };
    case "behind": {
      const retry = updateRetry(m, now);
      if (retry !== null) return { ...view, line: `${capital(u.problem?.summary ?? "")}. ${retry.when}`, canUpdate: updatable };
      const target = u.target === null ? "" : ` (${shortRef(u.target)})`;
      let line = `Behind the main machine${target}`;
      if (last !== null && updateFailed(m)) line += `. Last update ${last.state === "rolled_back" ? "rolled back" : "failed"}${last.message ? `: ${last.message}` : ""}`;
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
