import type { Capabilities, ExecutionConfig, HarnessChoice, HarnessModel, HarnessOption, HarnessOptionKind, ModelOption } from "../api/types.ts";
import type { ComboboxOption } from "./combobox.ts";

/** The model picker's "Stage default" entry value: never a model id, intercepted by the fields before it is stored. */
export const STAGE_DEFAULT_CHOICE = "__stage_default__";

/**
 * Undeclared choices stay hidden. An empty catalog can still explain itself and offer a retry. A connection's Stage
 * defaults (when it has any) lead the list as a named entry beside "Harness default", so restoring them is a pick.
 */
export function choiceField(list: HarnessChoice[], current: string, emptyReason?: string, stageDefault?: { label: string; tag?: string }) {
  const empty = list.length === 0 ? emptyReason : undefined;
  if (!list.length && !current && !empty && stageDefault === undefined) return null;
  const selected = list.find((c) => c.id === current);
  const options: ComboboxOption[] = [
    ...(stageDefault === undefined ? [] : [{ value: STAGE_DEFAULT_CHOICE, label: stageDefault.label, tag: stageDefault.tag }]),
    { value: "", label: "Harness default" },
  ];
  if (current && !selected?.available) {
    options.push({ value: current, label: `${current} (unavailable)`, disabled: true });
  }
  for (const c of list) {
    if (!c.available) continue;
    options.push({
      value: c.id,
      label: c.label || c.id,
      ...("group" in c && typeof c.group === "string" ? { tag: c.group } : {}),
    });
  }
  return { options, retryable: Boolean(empty), hint: empty ?? (selected?.available ? undefined : selected?.reason) };
}

/** What a config may set: the harness-wide options, then the model's own. */
export function optionsFor(caps: Pick<Capabilities, "options"> | undefined, model: Pick<HarnessModel, "options"> | undefined): HarnessOption[] {
  return [...(caps?.options ?? []), ...(model?.options ?? [])];
}

/** The option's kind; one declared without (an older harness) is boolean when every value is boolean, else choice. */
export function optionKind(o: Pick<HarnessOption, "kind" | "values">): HarnessOptionKind {
  if (o.kind !== undefined) return o.kind;
  return o.values.length > 0 && o.values.every((v) => typeof v === "boolean") ? "boolean" : "choice";
}

/** The option's name in the harness's words, else its id. */
export function optionLabel(o: Pick<HarnessOption, "id" | "label">): string {
  return o.label || o.id;
}

/** A choice's display label, with the wire value as the fallback. Boolean labels describe explicit overrides. */
export function optionValueLabel(option: Pick<HarnessOption, "valueLabels"> | undefined, value: string | boolean): string {
  if (typeof value === "boolean") return value ? "On" : "Off";
  const label = option?.valueLabels?.[value];
  return typeof label === "string" && label !== "" ? label : value;
}

/** The value a config gives the option: its selection, else the option's default (undefined: neither). */
export function optionValue(o: HarnessOption, selection: readonly ModelOption[]): string | boolean | undefined {
  const picked = selection.find((v) => v.id === o.id);
  if (picked !== undefined) return picked.value;
  return o.default ?? undefined;
}

/**
 * Whether the option applies under a selection: no dependency, or its dependency (one of `all`) has the value it
 * needs, selected or by default. A dependency the harness does not declare never applies.
 */
export function optionApplies(o: HarnessOption, selection: readonly ModelOption[], all: readonly HarnessOption[]): boolean {
  if (o.dependsOn === undefined) return true;
  const { option, value } = o.dependsOn;
  const dep = all.find((d) => d.id === option);
  return dep !== undefined && optionValue(dep, selection) === value;
}

/** Whether a selected value fits the option: one of a choice's values, a boolean, or a non-empty text. */
export function optionAccepts(o: HarnessOption, value: string | boolean): boolean {
  switch (optionKind(o)) {
    case "boolean":
      return typeof value === "boolean" && (o.values.length === 0 || o.values.includes(value));
    case "text":
      return typeof value === "string" && value.trim() !== "";
    case "choice":
      return o.values.includes(value) && optionUnavailable(o, value) === undefined;
  }
}

/** Why the option can't take a listed value now (undefined: it can). */
export function optionUnavailable(o: Pick<HarnessOption, "unavailableValues">, value: string | boolean): string | undefined {
  if (typeof value !== "string") return undefined;
  const reason = o.unavailableValues?.[value];
  return typeof reason === "string" ? reason : undefined;
}

/** The value a form shows as chosen: the selection, else a fixed option's default (undefined: "Harness default"). */
export function optionShown(o: HarnessOption, selection: readonly ModelOption[]): string | boolean | undefined {
  const picked = selection.find((v) => v.id === o.id);
  if (picked !== undefined) return picked.value;
  return o.fixed === true ? (o.default ?? undefined) : undefined;
}

/** The harness's note on the value a form shows, if it declares one. */
export function optionNote(o: HarnessOption, selection: readonly ModelOption[]): string | undefined {
  const shown = optionShown(o, selection);
  if (typeof shown !== "string") return undefined;
  const note = o.valueNotes?.[shown];
  return typeof note === "string" && note !== "" ? note : undefined;
}

/** A form's pick to store: picking a fixed option's default clears it, so an omitted option follows the harness's default. */
export function optionPick(o: HarnessOption, value: string | boolean | undefined): string | boolean | undefined {
  return o.fixed === true && value === o.default ? undefined : value;
}

/**
 * Sets one option (undefined clears it; a text is trimmed and empty clears it), then drops every selection whose
 * dependency no longer holds, so turning worktree off also clears its base ref and branch.
 */
export function setOption(
  selection: readonly ModelOption[],
  all: readonly HarnessOption[],
  id: string,
  value: string | boolean | undefined,
): ModelOption[] {
  const v = typeof value === "string" ? value.trim() : value;
  let next = [...selection.filter((o) => o.id !== id), ...(v === undefined || v === "" ? [] : [{ id, value: v }])];
  for (;;) {
    const kept = next.filter((s) => {
      const o = all.find((d) => d.id === s.id);
      return o === undefined || optionApplies(o, next, all);
    });
    if (kept.length === next.length) return kept;
    next = kept;
  }
}

/** The options a form shows under a selection, in declared order: those whose dependency holds. */
export function shownOptions(all: readonly HarnessOption[], selection: readonly ModelOption[]): HarnessOption[] {
  return all.filter((o) => optionApplies(o, selection, all));
}

/** The ids of launch placement (where the adapter starts a session, such as a worktree): each fixed option and whatever depends on one. */
export function placementIds(all: readonly HarnessOption[]): ReadonlySet<string> {
  const placed = new Set(all.filter((o) => o.fixed === true).map((o) => o.id));
  for (let size = -1; size !== placed.size; ) {
    size = placed.size;
    for (const o of all) if (o.dependsOn !== undefined && placed.has(o.dependsOn.option)) placed.add(o.id);
  }
  return placed;
}

/** The shown options in a form's two places: the session's settings (effort, variant), then launch placement. Each keeps the declared order. */
export function groupOptions(all: readonly HarnessOption[], selection: readonly ModelOption[]): { session: HarnessOption[]; placement: HarnessOption[] } {
  const placed = placementIds(all);
  const shown = shownOptions(all, selection);
  return { session: shown.filter((o) => !placed.has(o.id)), placement: shown.filter((o) => placed.has(o.id)) };
}

/** Whether this config explicitly overrides the harness's defaults. */
export function hasOverrides(config: ExecutionConfig): boolean {
  return config.model !== "" || config.mode !== "" || config.permission !== "" || config.options.length > 0;
}

/**
 * A config after a model pick: keeps each option the model's declarations take (its value, its dependency) and a
 * permission the model offers, clears the rest. Options are per model on some harnesses (T3), so a Claude model's
 * effort never rides along to a GPT model. Unknown capabilities keep everything; mode is harness-wide and stays.
 */
export function fitToModel(config: ExecutionConfig, caps: Capabilities | undefined): ExecutionConfig {
  if (caps === undefined) return config;
  const model = caps.models?.find((m) => m.id === config.model && m.available);
  const allowed = optionsFor(caps, model);
  const declared = (s: ModelOption) => allowed.find((o) => o.id === s.id);
  let options = config.options.filter((s) => {
    const o = declared(s);
    return o !== undefined && optionAccepts(o, s.value);
  });
  for (;;) {
    const kept = options.filter((s) => {
      const o = declared(s);
      return o !== undefined && optionApplies(o, options, allowed);
    });
    if (kept.length === options.length) break;
    options = kept;
  }
  const permissions = model?.permissions ?? caps.permissions;
  const offered = config.permission === "" || permissions?.some((p) => p.id === config.permission && p.available) === true;
  return { ...config, options, permission: offered ? config.permission : "" };
}

/** The option's declaration anywhere in the capabilities (harness-wide, else any model's), for naming a leftover. */
export function anyDeclaration(caps: Capabilities | undefined, id: string): HarnessOption | undefined {
  return caps?.options?.find((o) => o.id === id) ?? caps?.models?.flatMap((m) => m.options ?? []).find((o) => o.id === id);
}

/**
 * The saved choices the harness no longer offers: the model, mode or permission ids, and each option that is
 * undeclared, does not take its value, or whose dependency does not hold.
 */
export function incompatibleSettings(config: ExecutionConfig, caps: Capabilities | undefined): string[] {
  if (!caps) return [];
  const model = caps.models?.find((m) => m.id === config.model && m.available);
  const issues: string[] = [];
  if (config.model && !model) issues.push("model");
  if (config.mode && !caps.modes?.some((m) => m.id === config.mode && m.available)) issues.push("mode");
  if (config.permission && !(model?.permissions ?? caps.permissions)?.some((p) => p.id === config.permission && p.available))
    issues.push("permission");
  const allowed = optionsFor(caps, model);
  for (const o of config.options) {
    const option = allowed.find((v) => v.id === o.id);
    if (option === undefined || !optionAccepts(option, o.value) || !optionApplies(option, config.options, allowed)) issues.push(o.id);
  }
  return issues;
}
