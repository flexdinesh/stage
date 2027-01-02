// Machines: each machine's connection rows and what Add harness offers there. Rows are a machine's
// active connections that are set up, and disconnected ones (set up once or holding history) to reconnect or remove;
// one never set up (configured false, nothing on it) is not a row.
import type { Harness, HarnessConnection, HarnessDescriptor, Machine } from "../api/types.ts";
import { isDisconnected } from "./harnesses.ts";
import { machineSetupAlert, machineSetupState } from "./machines.ts";

export interface ConnectionRowModel {
  id: number;
  harness: Harness;
  label: string;
  /** Disconnected: it offers Reconnect and Remove connection instead of Manage and Disconnect. */
  disconnected: boolean;
}

/** The machine Stage runs on is `main`; every other machine is a `worker` connected to it. */
export const machineRole = (m: Pick<Machine, "kind">): "main" | "worker" => (m.kind === "local" ? "main" : "worker");

/** True when the machine's harness setup can run now (local, or a remote whose worker is online and compatible). */
export const machineLive = (m: Pick<Machine, "kind" | "status">): boolean => machineSetupState(m) === "ready";

type RowLookup = (id: number) => Pick<HarnessConnection, "active" | "configured" | "label" | "tasks" | "bindings"> | undefined;

/**
 * A machine's connection rows, from its active connections. `lookup` (GET /connections) knows `configured` for the
 * connections this server can reach; an unknown one counts as set up, since the machine lists it as active.
 */
export function connectionRows(m: Pick<Machine, "connections">, lookup: RowLookup): ConnectionRowModel[] {
  return m.connections.flatMap((c) => {
    const known = lookup(c.id);
    const disconnected = known !== undefined && isDisconnected(known);
    if (known?.configured === false && !disconnected) return [];
    return [{ id: c.id, harness: c.harness, label: c.label, disconnected }];
  });
}

/** Rows that run tasks now (Settings' connection count). */
export const connectedRows = (rows: readonly ConnectionRowModel[]) => rows.filter((r) => !r.disconnected);

/** Other machines with this harness configured. A disconnected row only records history. */
export function connectedElsewhere(machines: readonly Machine[], here: number, lookup: RowLookup, kind: Harness): string[] {
  return machines.filter((m) => m.id !== here && connectionRows(m, lookup).some((r) => r.harness === kind && !r.disconnected)).map((m) => m.label);
}

export interface AddConnectionOption {
  kind: Harness;
  name: string;
  /** Why it can't be added (already connected, unavailable here), short; null when it can. */
  reason: string | null;
  /** The full reason behind `reason` or `note` (the server's, or where else it runs); null when none. */
  detail: string | null;
  /** Addable, with a caveat: what its package needs first, the other machines it is already connected on, or how to set it up manually. */
  note: string | null;
  /** Its one-click local setup can't run here: the server's reason. Its Connect shortcut shows disabled with it. */
  localReason: string | null;
}

/** "a", "a and b", "a, b and c" (`and` or `or`). */
export function listNames(names: readonly string[], join: "and" | "or" = "and"): string {
  if (names.length <= 1) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} ${join} ${names[names.length - 1]}`;
}

type AddDescriptor = Pick<HarnessDescriptor, "kind" | "name" | "connectable" | "localProcesses" | "available" | "reason" | "localSetup">;

/**
 * Connectable harnesses and harnesses that require local processes. Disabled options explain why the machine cannot
 * run or set up the harness, or why its existing row needs to be used. An addable one notes the other machines it is
 * already connected on and any limits on automatic setup. `needs`: what its package needs here first (null: nothing known,
 * undefined: being read). Its steps come before the local setup, so that one's reason says nothing yet.
 */
export function addConnectionOptions(
  descriptors: readonly AddDescriptor[],
  rows: readonly (Pick<ConnectionRowModel, "harness"> & Partial<Pick<ConnectionRowModel, "disconnected">>)[],
  elsewhere: (kind: Harness) => readonly string[] = () => [],
  container = false,
  needs: (kind: Harness) => string | null | undefined = () => null,
): AddConnectionOption[] {
  const option = (d: AddDescriptor): AddConnectionOption => {
    const blocked = (reason: string, detail: string | null = null): AddConnectionOption => ({ kind: d.kind, name: d.name, reason, detail, note: null, localReason: null });
    if (!d.available) return blocked("unavailable here", d.reason === undefined || d.reason === "" ? `${d.name} can't run on this machine.` : d.reason);
    if (!d.connectable) return blocked("no connection setup here");
    const row = rows.find((r) => r.harness === d.kind);
    if (row !== undefined) return blocked(row.disconnected === true ? "disconnected; reconnect it" : "already connected");
    const first = needs(d.kind);
    const localReason = first === null && d.localSetup?.available === false ? d.localSetup.reason?.trim() || `${d.name} can't connect automatically on this machine.` : null;
    const where = listNames(elsewhere(d.kind));
    const method = first ? first : localReason === null ? null : container ? "remote only" : "manual setup";
    const note = [method, where && `on ${where}`].filter(Boolean).join(" · ") || null;
    const detail = [localReason, where && `${d.name} is already connected on ${where}.`].filter(Boolean).join(" ") || null;
    return { kind: d.kind, name: d.name, reason: null, detail, note, localReason };
  };
  return descriptors.filter((d) => d.connectable || d.localProcesses).map(option);
}

/** A failed setup check may mean missing credentials or software. Show the specific reasons alongside the shortcuts. */
export function emptyConnectionsHint(m: Pick<Machine, "kind" | "label">, container = false, workers: readonly string[] = [], blocked: readonly string[] = []): string {
  if (container) {
    const where = workers.length === 0 ? "Add a worker" : `Use ${listNames(workers, "or")}`;
    return `Local setup is unavailable in this container. ${where}, or pair a remote service from Add harness.`;
  }
  if (blocked.length > 0) return `Automatic setup for ${listNames(blocked)} is unavailable on ${m.label}. Use Add harness to pair manually.`;
  return m.kind === "local" ? "No connections. Connect a harness to run tasks here." : `Set up connections here. Harnesses run and sign in on ${m.label}.`;
}

/** The empty machine's shortcuts: a Connect button per harness it can add now, disabled with its reason when its local setup can't run. */
export function connectShortcuts(options: readonly AddConnectionOption[] | null): { kind: Harness; name: string; label: string; reason: string | null }[] {
  return (options ?? []).filter((o) => o.reason === null).map((o) => ({ kind: o.kind, name: o.name, label: `Connect ${o.name}`, reason: o.localReason }));
}

/** Row reasons: the harness already has a connection row on the machine. */
const ROW_REASONS: readonly (string | null)[] = ["already connected", "disconnected; reconnect it"];

/**
 * Why Add harness is disabled; null when enabled.
 * It stays enabled while a harness is listed as unavailable (`detail`), so its reason can be read in the menu.
 */
export function addConnectionReason(m: Pick<Machine, "kind" | "status" | "label" | "statusReason">, options: readonly AddConnectionOption[] | null): string | null {
  switch (machineSetupState(m)) {
    case "offline":
      return `${m.label} is offline`;
    case "negotiating":
    case "needs_update":
      return machineSetupAlert(m);
    case "ready":
      break;
  }
  if (options === null) return "checking harnesses";
  if (options.length === 0) return "no harness to connect";
  if (options.some((o) => o.reason === null || o.detail !== null)) return null;
  return options.every((o) => ROW_REASONS.includes(o.reason)) ? "every harness is connected" : "no harness to connect";
}
