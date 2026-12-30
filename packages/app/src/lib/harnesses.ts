// Harness connections: one per harness instance, at most one active per harness kind. Ids are not fixed: name and
// branch by `harness`, never by id. Names, closure copy and availability come from the server's harness descriptors
// (GET /harnesses), never from a list here. Retired connections keep their tasks and bindings as read-only history.
import type { ExecutionLinks } from "../platform/index.ts";
import type { Harness, HarnessConnection, HarnessDescriptor, Task } from "../api/types.ts";
import { LOCAL_MACHINE_ID } from "./machines.ts";

/** Lookups over GET /connections (every row, active first) and GET /harnesses (descriptors). */
export interface Harnesses {
  list: readonly HarnessConnection[];
  /** Active connections only, connected or not. */
  activeList: readonly HarnessConnection[];
  /** Active, set-up connections: the ones new work and project workspaces pick from. */
  connectedList: readonly HarnessConnection[];
  /** Every harness kind the server knows, in its order. */
  descriptors: readonly HarnessDescriptor[];
  /** Undefined for null (a task with no harness yet). */
  descriptor: (kind: Harness | null) => HarnessDescriptor | undefined;
  /** A kind's display name ("T3"); the kind itself while descriptors load; "Harness" for null (no harness yet). */
  kindName: (kind: Harness | null) => string;
  /** Id lookups take null (no harness yet) and answer as for an unknown id. */
  connection: (id: number | null) => HarnessConnection | undefined;
  /** The connection's harness name; "Harness" for an id not (yet) loaded. */
  name: (id: number | null) => string;
  harness: (id: number | null) => Harness | null;
  /** False for retired and unknown ids. */
  active: (id: number | null) => boolean;
  /** True only for a loaded connection that was replaced (unknown ids are not retired). */
  retired: (id: number | null) => boolean;
  /** True for a loaded active connection that is not set up (disconnected, or never connected). */
  unconfigured: (id: number | null) => boolean;
  label: (id: number | null) => string;
  /** The active connection of a harness, or null when none. */
  activeId: (harness: Harness) => number | null;
  activeConnection: (harness: Harness) => HarnessConnection | undefined;
}

export function harnessLookup(list: readonly HarnessConnection[], descriptors: readonly HarnessDescriptor[] = []): Harnesses {
  const ids = new Map(list.map((c) => [c.id, c]));
  const byId = { get: (id: number | null) => (id === null ? undefined : ids.get(id)) };
  const byKind = new Map(descriptors.map((d) => [d.kind, d]));
  const activeConnection = (h: Harness) => list.find((c) => c.harness === h && c.active);
  const kindName = (kind: Harness | null) => (kind === null ? "Harness" : (byKind.get(kind)?.name ?? kind));
  return {
    list,
    activeList: list.filter((c) => c.active),
    connectedList: list.filter((c) => c.active && c.configured),
    descriptors,
    descriptor: (kind) => (kind === null ? undefined : byKind.get(kind)),
    kindName,
    connection: (id) => byId.get(id),
    name: (id) => {
      const c = byId.get(id);
      return c === undefined ? "Harness" : kindName(c.harness);
    },
    harness: (id) => byId.get(id)?.harness ?? null,
    active: (id) => byId.get(id)?.active ?? false,
    retired: (id) => byId.get(id)?.active === false,
    unconfigured: (id) => {
      const c = byId.get(id);
      return c !== undefined && c.active && !c.configured;
    },
    label: (id) => byId.get(id)?.label ?? "",
    activeId: (h) => activeConnection(h)?.id ?? null,
    activeConnection,
  };
}

/**
 * Disconnected: active but not set up, after being set up once (a label names its instance) or holding tasks or
 * bindings. One never set up holds nothing and is a planned placeholder, not disconnected.
 */
export const isDisconnected = (c: Pick<HarnessConnection, "active" | "configured" | "label" | "tasks" | "bindings">): boolean =>
  c.active && !c.configured && (c.label !== "" || c.tasks > 0 || c.bindings > 0);

/** Where a task or schedule with no connection names its harness: Stage cannot launch it yet. */
export const NO_HARNESS = "No harness yet";

/**
 * The task ran on a connection another instance replaced: read-only history. A task with no harness yet (connection
 * or harness null) also reads connectionActive false, but has nothing to retire.
 */
export const isRetired = (t: { connectionActive?: boolean; connectionId?: number | null; harness?: Harness | null }) =>
  t.connectionActive === false && t.connectionId !== null && t.harness !== null;

const quoted = (label: string) => (label === "" ? "" : ` '${label}'`);
const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

/** Where "Open in <harness>" may go: none for a task on a replaced connection (Stage no longer follows it). */
export function sessionLinks(links: { links?: { native?: string; web?: string; command?: string }; connectionActive?: boolean }): ExecutionLinks | null {
  if (isRetired(links)) return null;
  return { native: links.links?.native ?? null, web: links.links?.web ?? null, command: links.links?.command ?? null };
}

/**
 * This device is the machine `connection`'s harness runs on: the Stage server's own machine (`onServerMachine`,
 * platform Links) with a connection there. Stage can't tell which worker a device is, so a worker's never is; nor is an
 * unknown connection.
 */
export const onHarnessMachine = (connection: Pick<HarnessConnection, "machineId"> | undefined, onServerMachine: boolean): boolean =>
  onServerMachine && connection?.machineId === LOCAL_MACHINE_ID;

/**
 * Where Open in <harness> goes: the session's app link, else its web link, and only on the harness's own machine
 * (`here`, onHarnessMachine). Elsewhere the app, the session or its local address is likely missing, so none.
 */
export function sessionDestination(links: Parameters<typeof sessionLinks>[0], here: boolean): string | null {
  const target = here ? sessionLinks(links) : null;
  return target === null ? null : target.native ?? target.web;
}

/** The copyable resume command, offered when there is no destination to open; none on a replaced connection. */
export const resumeCommand = (links: Parameters<typeof sessionLinks>[0]): string | null => sessionLinks(links)?.command ?? null;

/**
 * What a session's rows, toasts and alerts offer: open its destination, else copy the command that resumes it. Null:
 * neither (the session is answered where it runs, e.g. a Claude Code terminal), or a replaced connection.
 */
export type SessionAction = { kind: "open"; href: string } | { kind: "resume"; command: string };

/** `href`: the session's destination on this device (useSessionDestination); the resume command only without one. */
export function sessionAction(href: string | null, links: Parameters<typeof sessionLinks>[0]): SessionAction | null {
  if (href !== null && href !== "") return { kind: "open", href };
  const command = resumeCommand(links);
  return command === null || command === "" ? null : { kind: "resume", command };
}

/** A task row's session action (sessionAction), primary while the task needs input. */
export type RowSessionAction = SessionAction & { primary: boolean };

/**
 * The task row's session action: its destination on this device (`destination`) when it has one, primary while the task needs
 * input. The resume command only while the task needs input there (`needsInput`: false when Stage answers it on the
 * row): a terminal handoff is the next step only then, and task detail keeps it otherwise. Null when there is neither,
 * or while `hidden` (the row is confirming a completion or was just completed).
 */
export function rowSessionAction(
  destination: string | null,
  task: Parameters<typeof sessionLinks>[0],
  { needsInput, hidden }: { needsInput: boolean; hidden: boolean },
): RowSessionAction | null {
  const action = hidden ? null : sessionAction(destination, task);
  if (action === null || (action.kind === "resume" && !needsInput)) return null;
  return { ...action, primary: needsInput };
}

/**
 * A waiting session row's title: its own title, else (none, or only a prefix of its id, as a harness's short id is)
 * where it runs: its project, its folder, else the harness name. The resume command already carries the id.
 */
export function sessionRowTitle(session: {
  title: string;
  externalSessionId: string;
  projectTitle: string | null;
  directory: string | null;
}, harness: string): string {
  const title = session.title.trim();
  if (title !== "" && !session.externalSessionId.startsWith(title)) return title;
  return session.projectTitle ?? folderName(session.directory) ?? harness;
}

/** The last segment of a folder path ("/src/app/" is "app"); null for none. */
export function folderName(directory: string | null | undefined): string | null {
  const name = directory?.split("/").filter((part) => part !== "").at(-1);
  return name === undefined || name === "" ? null : name;
}

/** Task detail Alert for a task on a retired (replaced or forgotten) connection; `name` is its harness's name. */
export function retiredNotice(t: Pick<Task, "connectionLabel">, name: string): string {
  return `Ran on ${name}${quoted(t.connectionLabel)}, which Stage no longer uses. Its history and result stay here.`;
}

/** Hint on Start / Retry / Stop for a task on a retired (replaced or forgotten) connection; `name` is its harness's name. */
export function retiredHint(name: string): string {
  return `Stage no longer uses its ${name} connection. Duplicate it to run again.`;
}

const RESERVED_LINK_SCHEMES = new Set([
  "http", "https", "ftp", "ftps", "mailto", "tel", "javascript", "data", "vbscript", "file", "blob", "about", "stage",
]);

/** Every descriptor's link schemes: lower case, valid, deduplicated, sorted. */
export function linkSchemes(descriptors: readonly Pick<HarnessDescriptor, "linkSchemes">[]): string[] {
  const schemes = new Set<string>();
  for (const descriptor of descriptors) {
    if (!Array.isArray(descriptor.linkSchemes)) continue;
    for (const scheme of descriptor.linkSchemes) {
      if (typeof scheme === "string" && /^[a-z][a-z0-9+.-]*$/.test(scheme) && !RESERVED_LINK_SCHEMES.has(scheme) && !scheme.startsWith("stage-")) {
        schemes.add(scheme);
      }
    }
  }
  return [...schemes].toSorted();
}

/** The harness's active connection on a machine. */
export const activeOn = (list: readonly HarnessConnection[], h: Harness, machineId: number): HarnessConnection | undefined =>
  list.find((c) => c.harness === h && c.active && c.machineId === machineId);

export const usageText = (c: Pick<HarnessConnection, "tasks" | "bindings">) =>
  `${count(c.tasks, "task")} · ${count(c.bindings, "binding")}`;

export function removeConnectionPrompt(c: Pick<HarnessConnection, "label" | "tasks" | "bindings">): string {
  const lines = [`Remove ${c.label || "this connection"} from Stage?`];
  if (c.bindings > 0) lines.push(`Stage will remove ${count(c.bindings, "workspace binding")}.`);
  if (c.tasks > 0) lines.push(`History for ${count(c.tasks, "task")} will stay read-only.`);
  lines.push("Pairing again creates a new connection.");
  return lines.join(" ");
}
