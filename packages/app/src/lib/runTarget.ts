// Where a backlog task runs, as four independent boxes on its run line (machine, harness, model, effort) plus the
// workspace the connection needs. A connection is a harness on a machine, so machine and harness are two views of one
// choice. Changing one box keeps every other box the new target still accepts and clears (null) the rest; a target
// with a cleared box is a draft the user finishes before it saves. Effort is the model's first declared choice option
// (Effort, Reasoning effort, Variant: the harness's own label), never found by harness name or option id.
import type { Capabilities, ExecutionConfig, Harness, HarnessModel, HarnessOption, ModelOption, UpdateTaskRequest } from "../api/types.ts";
import { optionAccepts, optionKind, optionsFor } from "./options.ts";

/** A connection a run target can pick: its id, machine and harness. */
export interface TargetConnection {
  id: number;
  machineId: number;
  harness: Harness;
}

/**
 * A run target. Null marks a box that needs the user's input. `model` and `effort` "" are the harness default (an
 * explicit choice); `effort` is "" too when the model declares no effort. `workspace` "auto" resolves to the project's
 * one eligible workspace once the connection's inventory loads, else null.
 */
export interface RunTarget {
  /** Stage picks the machine at start; `machineId` is then where the harness, model and workspace are read. */
  auto?: boolean;
  machineId: number | null;
  harness: Harness | null;
  workspace: string | null | "auto";
  model: string | null;
  effort: string | null;
}

/** What the boxes can read: usable connections, and a connection's capabilities (undefined: unknown, e.g. offline). */
export interface TargetWorld {
  connections: readonly TargetConnection[];
  caps: (connectionId: number) => Capabilities | undefined;
}

/** The machine box's Auto choice. */
export const AUTO_MACHINE = "auto";

/** Whether Auto has a choice to make: two or more machines run the harness ("mixed": any one harness). */
export function offersAuto(harness: Harness | null | "mixed", connections: readonly Pick<TargetConnection, "machineId" | "harness">[]): boolean {
  const kinds = harness === "mixed" ? connections.map((c) => c.harness) : harness === null ? [] : [harness];
  return kinds.some((kind) => new Set(connections.filter((c) => c.harness === kind).map((c) => c.machineId)).size > 1);
}

export type TargetField = "machine" | "harness" | "workspace" | "model" | "effort";

/** The connection a target names: the one for its machine and harness. */
export function targetConnection(t: Pick<RunTarget, "machineId" | "harness">, connections: readonly TargetConnection[]): TargetConnection | undefined {
  if (t.machineId === null || t.harness === null) return undefined;
  return connections.find((c) => c.machineId === t.machineId && c.harness === t.harness);
}

/** The model a config names in the capabilities (undefined for the harness default or an unlisted model). */
export function findModel(caps: Capabilities | undefined, model: string | null): HarnessModel | undefined {
  if (model === null || model === "") return undefined;
  return caps?.models?.find((m) => m.id === model);
}

/** The model's effort: its first declared choice option with no dependency. */
export function effortOption(caps: Capabilities | undefined, model: string | null): HarnessOption | undefined {
  if (caps === undefined) return undefined;
  return optionsFor(caps, findModel(caps, model)).find((o) => optionKind(o) === "choice" && o.dependsOn === undefined);
}

/** Whether a connection with these capabilities takes the model (unknown capabilities or no model list keep it). */
export function modelAccepted(caps: Capabilities | undefined, model: string): boolean {
  if (model === "" || caps === undefined || caps.models === null) return true;
  return caps.models.some((m) => m.id === model && m.available);
}

/** Whether the model's effort takes the value; "" (harness default) always fits, any value fits unknown capabilities. */
export function effortAccepted(caps: Capabilities | undefined, model: string, effort: string): boolean {
  if (effort === "" || caps === undefined) return true;
  const option = effortOption(caps, model);
  return option !== undefined && optionAccepts(option, effort);
}

/** The task's current target, read from its connection and saved config. */
export function currentTarget(
  task: { autoMachine?: boolean | undefined; connectionId: number | null; workspaceId?: string | undefined; executionConfig?: ExecutionConfig | null | undefined },
  world: TargetWorld,
  all: readonly TargetConnection[] = world.connections,
): RunTarget {
  const connection = task.connectionId === null ? undefined : all.find((c) => c.id === task.connectionId);
  const model = task.executionConfig?.model ?? "";
  const caps = connection === undefined ? undefined : world.caps(connection.id);
  const option = effortOption(caps, model);
  const picked = option === undefined ? undefined : task.executionConfig?.options.find((o) => o.id === option.id);
  return {
    ...(task.autoMachine === true ? { auto: true } : {}),
    machineId: connection?.machineId ?? null,
    harness: connection?.harness ?? null,
    workspace: task.workspaceId ?? null,
    model,
    effort: typeof picked?.value === "string" ? picked.value : "",
  };
}

/** Keeps the model and effort the new connection accepts, clears the rest; a connection not resolved yet keeps both. */
export function fitTarget(next: RunTarget, world: TargetWorld): RunTarget {
  const connection = targetConnection(next, world.connections);
  if (connection === undefined) return next;
  const caps = world.caps(connection.id);
  const model = next.model !== null && modelAccepted(caps, next.model) ? next.model : null;
  return { ...next, model, effort: fitEffort(caps, model, next.effort) };
}

/** Effort under a model: kept when it fits, "" when the model declares none, else cleared. Unknown model: kept. */
function fitEffort(caps: Capabilities | undefined, model: string | null, effort: string | null): string | null {
  if (model === null || caps === undefined) return effort;
  if (effortOption(caps, model) === undefined) return "";
  return effort !== null && effortAccepted(caps, model, effort) ? effort : null;
}

/** A new connection resolves its workspace again; the same connection keeps it. */
function withWorkspace(prev: RunTarget, next: RunTarget, world: TargetWorld): RunTarget {
  const before = targetConnection(prev, world.connections);
  const after = targetConnection(next, world.connections);
  return after !== undefined && before?.id === after.id ? next : { ...next, workspace: "auto" };
}

const sole = <T,>(items: readonly T[]): T | undefined => (items.length === 1 ? items[0] : undefined);

/**
 * The target after one box changes: the other boxes stay while the new target accepts them, and clear when it does
 * not. A machine without the harness clears the harness (and the reverse); a model the connection lacks clears the
 * model; an effort the model does not take clears the effort. Auto keeps the rest and stays until a machine is picked.
 */
export function changeTarget(prev: RunTarget, field: TargetField, value: string | number, world: TargetWorld): RunTarget {
  const has = (machineId: number | null, harness: Harness | null) => targetConnection({ machineId, harness }, world.connections) !== undefined;
  switch (field) {
    case "machine": {
      const running = world.connections.find((c) => c.harness === prev.harness)?.machineId ?? null;
      if (value === AUTO_MACHINE) {
        const home = has(prev.machineId, prev.harness) ? prev.machineId : running;
        return fitTarget(withWorkspace(prev, { ...prev, auto: true, machineId: home }, world), world);
      }
      const { auto: _, ...pinned } = prev;
      const machineId = Number(value);
      // Nothing to keep (no harness yet): the machine's only harness, when it runs one.
      const only = sole(world.connections.filter((c) => c.machineId === machineId))?.harness ?? null;
      const harness = prev.harness === null ? only : has(machineId, prev.harness) ? prev.harness : null;
      return fitTarget(withWorkspace(prev, { ...pinned, machineId, harness }, world), world);
    }
    case "harness": {
      const harness = String(value);
      // Nothing to keep (no machine yet): the only machine that runs the harness.
      const running = world.connections.filter((c) => c.harness === harness);
      const only = sole(running)?.machineId ?? null;
      const machineId = prev.auto === true ? (has(prev.machineId, harness) ? prev.machineId : running[0]?.machineId ?? null)
        : prev.machineId === null ? only : has(prev.machineId, harness) ? prev.machineId : null;
      return fitTarget(withWorkspace(prev, { ...prev, machineId, harness }, world), world);
    }
    case "workspace":
      return { ...prev, workspace: String(value) };
    case "model": {
      const connection = targetConnection(prev, world.connections);
      const caps = connection === undefined ? undefined : world.caps(connection.id);
      const model = String(value);
      return { ...prev, model, effort: fitEffort(caps, model, prev.effort) };
    }
    case "effort":
      return { ...prev, effort: String(value) };
  }
}

/** Resolves an "auto" workspace: the project's one eligible workspace, else null (the user picks). */
export function resolveWorkspace(t: RunTarget, suggested: string | undefined): RunTarget {
  return t.workspace === "auto" ? { ...t, workspace: suggested ?? null } : t;
}

/** The first box that needs input, in line order; null when the target is complete. */
export function missingField(t: RunTarget): TargetField | null {
  if (t.harness === null) return "harness";
  if (t.machineId === null) return "machine";
  if (t.model === null) return "model";
  if (t.effort === null) return "effort";
  if (t.workspace === null || t.workspace === "auto") return "workspace";
  return null;
}

const MISSING: Record<TargetField, string> = {
  machine: "Choose a machine",
  harness: "Choose a harness",
  workspace: "Choose a workspace",
  model: "Choose a model",
  effort: "Choose an effort",
};

/** Start's reason while the target is a draft, e.g. "Choose a model to start". */
export function missingReason(t: RunTarget, effortLabel = "effort"): string | null {
  const field = missingField(t);
  if (field === null) return null;
  return field === "effort" ? `Choose ${effortLabel.toLowerCase()} to start` : `${MISSING[field]} to start`;
}

/** Whether two targets name the same thing to save. */
export function sameTarget(a: RunTarget, b: RunTarget): boolean {
  return (a.auto === true) === (b.auto === true) && a.machineId === b.machineId && a.harness === b.harness && a.workspace === b.workspace && a.model === b.model && a.effort === b.effort;
}

/**
 * The PATCH body for a complete target. A new connection keeps each other saved option, the permission and the mode
 * only while its capabilities accept them (all of them while its capabilities are unknown); the effort option is set
 * from the box ("" omits it). Null when the target is incomplete or names no connection.
 */
export function targetUpdate(t: RunTarget, saved: ExecutionConfig | null | undefined, world: TargetWorld): UpdateTaskRequest | null {
  const connection = targetConnection(t, world.connections);
  if (connection === undefined || missingField(t) !== null || t.model === null || t.effort === null || t.workspace === null || t.workspace === "auto") return null;
  const caps = world.caps(connection.id);
  const model = findModel(caps, t.model);
  const declared = optionsFor(caps, model);
  const effort = effortOption(caps, t.model);
  const base = saved ?? { model: "", options: [], permission: "", mode: "" };
  const keep = (o: ModelOption) => {
    if (o.id === effort?.id) return false;
    if (caps === undefined) return true;
    const option = declared.find((d) => d.id === o.id);
    return option !== undefined && optionAccepts(option, o.value);
  };
  const options: ModelOption[] = [...base.options.filter(keep), ...(effort === undefined || t.effort === "" ? [] : [{ id: effort.id, value: t.effort }])];
  const permissions = model?.permissions ?? caps?.permissions;
  const permission = caps === undefined || base.permission === "" || permissions?.some((p) => p.id === base.permission && p.available) === true ? base.permission : "";
  const mode = caps === undefined || base.mode === "" || caps.modes?.some((m) => m.id === base.mode && m.available) === true ? base.mode : "";
  return { connectionId: connection.id, workspaceId: t.workspace, executionConfig: { model: t.model, options, permission, mode }, ...(t.auto === true ? { autoMachine: true } : {}) };
}

/** One value across a tree's unstarted members: the shared value, "mixed", or null when none has one. */
export function sharedValue<T>(values: readonly T[]): T | "mixed" | null {
  const [first] = values;
  if (first === undefined) return null;
  return values.every((v) => v === first) ? first : "mixed";
}
