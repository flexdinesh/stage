import type { Capabilities, ExecutionConfig, HarnessConnection, OperationId } from "../api/types.ts";
import { modelName } from "./format.ts";
import { incompatibleSettings, optionLabel, optionValueLabel, optionsFor, placementIds } from "./options.ts";

export { optionsFor } from "./options.ts";

/** New-task prefill from a connection's Stage defaults: model and options only (mode and permission start at the harness default). */
export function prefillConfig(connection: Pick<HarnessConnection, "newTaskConfig"> | undefined): ExecutionConfig | undefined {
  const c = connection?.newTaskConfig;
  if (c === null || c === undefined) return undefined;
  return { model: c.model, options: c.options ?? [], permission: "", mode: "" };
}

/** The Stage defaults a destination offers: none once its capabilities show it lacks them, so the harness default applies (as the server does on create). */
export function offeredDefaults(defaults: ExecutionConfig | undefined, caps: Capabilities | undefined): ExecutionConfig | undefined {
  return defaults === undefined || incompatibleSettings(defaults, caps).length > 0 ? undefined : defaults;
}

/** What each declared operation lets a user do, in Stage's words (one map for every harness; never by harness). */
export const OPERATION_LABELS: Record<OperationId, string> = {
  launch: "Start tasks",
  stop: "Stop from Stage",
  reply: "Show the final reply",
  attention: "Waiting sessions in the inbox",
  images: "Prompt images",
  respond: "Answer approvals and questions in Stage",
  send: "Send follow-ups",
  steer: "Steer running sessions",
  queue: "Queue messages",
  queueManage: "Manage queued messages",
  queueEdit: "Edit queued messages",
  queueReorder: "Reorder queued messages",
  activity: "Recent activity",
  sessionRename: "Rename sessions with the task title",
  workspaceAdd: "Add workspaces from Stage",
  directoryBrowse: "Browse folders for paths",
  sessionList: "List sessions started outside Stage",
};

const OPERATIONS: readonly OperationId[] = ["launch", "stop", "images", "respond", "send", "steer", "queue", "queueManage", "queueEdit", "queueReorder", "activity", "sessionRename", "sessionList"];

/** One line of a connection's capability list. */
export interface CapabilityLine {
  op: OperationId;
  label: string;
  available: boolean;
  /** The harness's reason when unavailable; null when it gave none. */
  reason: string | null;
}

/** The operations a connection declares, in Stage's fixed order with their labels; undeclared ones are left out. */
export function capabilityLines(operations: Capabilities["operations"]): CapabilityLine[] {
  return OPERATIONS.flatMap((op) => {
    const o = operations[op];
    if (o === undefined) return [];
    const reason = o.available || o.reason === undefined || o.reason === "" ? null : o.reason;
    return [{ op, label: OPERATION_LABELS[op], available: o.available, reason }];
  });
}

/** One part of a task's launch line: what was chosen, in the harness's words. */
export interface LaunchPart {
  label: string;
  value: string;
}

/**
 * A task's chosen launch options in the harness's own labels and the form's order (HarnessFields): the model (its
 * label, else the saved id), then explicit boolean overrides and other non-default options (undeclared ones by id),
 * permission and mode when set, then launch placement (a worktree). Nothing for a config with no overrides.
 */
export function launchParts(config: ExecutionConfig | null | undefined, caps: LaunchCaps | undefined): LaunchPart[] {
  return launchEntries(config, caps).map(({ label, value }) => ({ label, value }));
}

/** launchParts with each part's ID: `model`, `permission`, `mode` or the option's, the IDs session facts use. */
export function launchChoices(config: ExecutionConfig | null | undefined, caps: LaunchCaps | undefined): (LaunchPart & { id: string })[] {
  return launchEntries(config, caps).map(({ id, label, value }) => ({ id, label, value }));
}

export type LaunchCaps = Pick<Capabilities, "models" | "options" | "permissions" | "modes" | "modeLabel">;

/** The saved model and effort (or model variant) for a compact task card. */
export function modelEffortSummary(config: ExecutionConfig | null | undefined, caps: LaunchCaps | undefined) {
  const modelId = config?.model ?? "";
  const model = caps?.models?.find((m) => m.id === modelId);
  const modelLabel = model?.label || modelName(modelId);
  const pick = config?.options?.find((o) => (o.id === "effort" || o.id === "variant") && typeof o.value === "string" && o.value !== "");
  const effort = optionsFor(caps, model).find((o) => pick === undefined ? o.id === "effort" || o.id === "variant" : o.id === pick.id);
  const label = effort === undefined ? (pick?.id === "variant" ? "Variant" : "Effort") : optionLabel(effort);
  const effortLabel = pick === undefined ? null : optionValueLabel(effort, pick.value);
  const inherited = typeof effort?.default === "string" ? `${optionValueLabel(effort, effort.default)} (default)` : "Harness default";
  return {
    model: modelLabel,
    effort: effortLabel,
    detail: `Model: ${modelLabel ?? "Harness default"} · ${label}: ${effortLabel ?? inherited}`,
  };
}

/** launchParts, each with its ID and whether it is a boolean option (its value alone, On or Off, names nothing). */
function launchEntries(config: ExecutionConfig | null | undefined, caps: LaunchCaps | undefined): (LaunchPart & { id: string; flag: boolean })[] {
  if (config === null || config === undefined) return [];
  const model = caps?.models?.find((m) => m.id === config.model);
  const declared = optionsFor(caps, model);
  const options = config.options ?? [];
  const parts: (LaunchPart & { id: string; flag: boolean })[] = [];
  if (config.model !== "") parts.push({ id: "model", label: "Model", value: model?.label || (modelName(config.model) ?? config.model), flag: false });
  const placed = placementIds(declared);
  const placement: typeof parts = [];
  const ordered = [...declared.flatMap((o) => options.filter((v) => v.id === o.id)), ...options.filter((v) => !declared.some((o) => o.id === v.id))];
  for (const v of ordered) {
    const o = declared.find((d) => d.id === v.id);
    if (typeof v.value !== "boolean" && o?.default === v.value) continue;
    (placed.has(v.id) ? placement : parts).push({ id: v.id, label: o === undefined ? v.id : optionLabel(o), value: optionValueLabel(o, v.value), flag: typeof v.value === "boolean" });
  }
  const permission = (model?.permissions ?? caps?.permissions)?.find((p) => p.id === config.permission);
  if (config.permission !== "") parts.push({ id: "permission", label: "Permission", value: permission?.label || config.permission, flag: false });
  const mode = caps?.modes?.find((m) => m.id === config.mode);
  if (config.mode !== "") parts.push({ id: "mode", label: caps?.modeLabel || "Interaction mode", value: mode?.label || config.mode, flag: false });
  return [...parts, ...placement];
}

/** A task's launch config as a list row's run line: short values, and the whole config for hover. */
export interface RunSummary {
  /** The model, then each non-default choice, in launch order. */
  values: string[];
  /** No model was chosen: the line leads with a muted "default model" (Stage does not know which model that is). */
  defaultModel: boolean;
  /** "Model: Opus 5.5 · Reasoning effort: high · Permission: Full access", in the harness's labels. */
  detail: string;
}

/**
 * The run line's content: launchParts as bare values (a boolean option keeps its label, "Worktree on"), led by the
 * default model when none was chosen.
 */
export function runSummary(config: ExecutionConfig | null | undefined, caps: LaunchCaps | undefined): RunSummary {
  const entries = launchEntries(config, caps);
  const defaultModel = config == null || config.model === "";
  const values = entries.map((e) => (e.flag ? `${e.label} ${e.value.toLowerCase()}` : e.value));
  const detail = [...(defaultModel ? ["Model: Harness default"] : []), ...entries.map((e) => `${e.label}: ${e.value}`)].join(" · ");
  return { values, defaultModel, detail };
}

/** A config with a choice to label (a model, an option, a permission or a mode): its labels need the capabilities. */
export function configChosen(config: ExecutionConfig | null | undefined): boolean {
  return config != null && (config.model !== "" || (config.options ?? []).length > 0 || config.permission !== "" || config.mode !== "");
}

/**
 * A run line's tooltip: the harness (with its connection label when given), the run summary's detail, then
 * " on <machine>". "Claude Code · Model: Opus 5.5 on studio".
 */
export function runTitle({ harness, connection = null, detail = "", machine = null }: {
  harness: string;
  connection?: string | null;
  detail?: string;
  machine?: string | null;
}): string {
  const lead = [connection === null ? harness : `${harness} '${connection}'`, detail].filter((s) => s !== "").join(" · ");
  return machine === null ? lead : `${lead} on ${machine}`;
}

/** A task's launch config for its Config pane: launchParts, led by "Harness default" when no model was chosen. */
export function configParts(config: ExecutionConfig | null | undefined, caps: LaunchCaps | undefined): LaunchPart[] {
  const parts = launchParts(config, caps);
  return config == null || config.model === "" ? [{ label: "Model", value: "Harness default" }, ...parts] : parts;
}
