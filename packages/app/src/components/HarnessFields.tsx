import type { ReactNode } from "react";
import type { Capabilities, ExecutionConfig, HarnessChoice, HarnessOption } from "../api/types.ts";
import {
  STAGE_DEFAULT_CHOICE,
  anyDeclaration,
  choiceField,
  fitToModel,
  groupOptions,
  hasOverrides,
  optionAccepts,
  optionApplies,
  optionKind,
  optionLabel,
  optionNote,
  optionPick,
  optionShown,
  optionUnavailable,
  optionValueLabel,
  optionsFor,
  setOption as withOption,
} from "../lib/options.ts";
import { Alert, Button, Field, FieldGroup, Combobox, Input, Segmented, Skeleton, SkeletonBar, errorText } from "./ui.tsx";

export { incompatibleSettings } from "../lib/options.ts";

export const harnessDefaults: ExecutionConfig = {
  model: "",
  options: [],
  mode: "",
  permission: "",
};

export function HarnessFields({
  config,
  caps,
  onChange,
  disabled,
  modelOnly = false,
  title,
  loading = false,
  refreshing = false,
  error,
  onRetry,
  allowReset = false,
  stageDefault,
}: {
  config: ExecutionConfig;
  caps: Capabilities | undefined;
  onChange: (next: ExecutionConfig) => void;
  disabled: boolean;
  /** Model and its options only (a connection's Stage defaults: mode and permission start at the harness default). */
  modelOnly?: boolean;
  /** The connection's Stage defaults, offered in the model picker: picking the entry restores its model and options (permission and mode stay as they are). */
  stageDefault?: ExecutionConfig | undefined;
  /** Wraps the fields and load state in a ruled group under this label ("Harness · T3"). */
  title?: ReactNode;
  loading?: boolean;
  refreshing?: boolean;
  error?: unknown;
  onRetry?: () => void;
  /** Offers to clear all overrides in the task or schedule form. */
  allowReset?: boolean;
}) {
  const model = caps?.models?.find((m) => m.id === config.model);
  const options = optionsFor(caps, model);
  const emptyReason = caps?.models?.length ? undefined : caps?.modelListEmptyReason;
  const choices = (
    label: string,
    field: "model" | "permission" | "mode",
    list: HarnessChoice[],
  ) => {
    const current = config[field];
    const stage =
      field === "model" && stageDefault !== undefined && stageDefault.model !== ""
        ? { label: "Stage default", tag: list.find((c) => c.id === stageDefault.model)?.label || stageDefault.model }
        : undefined;
    const choice = choiceField(list, current, field === "model" ? emptyReason : undefined, stage);
    if (!choice) return null;
    const hint = choice.retryable ? <span role="status">{refreshing ? "Checking for models…" : choice.hint}</span> : choice.hint;
    return (
      <Field key={`choice:${field}`} label={label} hint={hint}>
        {(id) => {
          const picker = (
            <Combobox
              id={id}
              className={choice.retryable ? "flex-1" : undefined}
              disabled={disabled}
              value={current}
              onChange={(next) => {
                if (field === "model" && next === STAGE_DEFAULT_CHOICE && stageDefault !== undefined) {
                  onChange({ ...config, model: stageDefault.model, options: stageDefault.options ?? [] });
                  return;
                }
                onChange(field === "model" ? fitToModel({ ...config, model: next }, caps) : { ...config, [field]: next });
              }}
              listLabel={label}
              options={choice.options}
            />
          );
          if (!choice.retryable) return picker;
          return (
            <div className="flex min-w-0 gap-2">
              {current ? picker : <Input id={id} className="min-w-0 flex-1" value="Harness default" readOnly />}
              {onRetry === undefined ? null : (
                <Button aria-label="Retry loading models" busy={refreshing} disabled={disabled} onClick={onRetry}>Retry</Button>
              )}
            </div>
          );
        }}
      </Field>
    );
  };
  const setOption = (key: string, value: string | boolean | undefined) =>
    onChange({ ...config, options: withOption(config.options, options, key, value) });
  // Model, the session's options (each by kind, shown when its dependsOn holds), permission, mode, then launch placement.
  const { session, placement } = groupOptions(options, config.options);
  const optionField = (o: HarnessOption) => (
    <OptionField key={`option:${o.id}`} option={o} config={config} disabled={disabled} onChange={(v) => setOption(o.id, v)} />
  );
  const stray = config.options.filter((o) => !options.some((v) => v.id === o.id && optionApplies(v, config.options, options)));
  const failure = errorText(error);
  const fields = loading || (caps === undefined && failure !== null) ? [] : [
    choices("Model", "model", caps?.models ?? []),
    ...session.map(optionField),
    modelOnly ? null : choices("Permission", "permission", model?.permissions ?? caps?.permissions ?? []),
    modelOnly ? null : choices(caps?.modeLabel || "Interaction mode", "mode", caps?.modes ?? []),
    // On its own row, so a worktree stays beside its base ref.
    placement.length === 0 ? null : (
      <div key="placement" className="col-span-full grid min-w-0 grid-cols-subgrid gap-3">{placement.map(optionField)}</div>
    ),
    // Saved options the model does not offer (its harness changed what it declares): named once, removed together.
    stray.length === 0 ? null : (
      <Alert
        key="stray"
        className="col-span-full"
        actions={
          <Button small disabled={disabled} onClick={() => onChange({ ...config, options: config.options.filter((o) => !stray.includes(o)) })}>
            Remove
          </Button>
        }
      >
        <span className="break-words">
          Not offered by {model?.label || config.model || "the harness default model"}:{" "}
          {stray.map((o, i) => {
            const declared = anyDeclaration(caps, o.id);
            return (
              <span key={o.id}>
                {i > 0 ? ", " : null}
                {declared === undefined ? o.id : optionLabel(declared)} <span className="font-medium">{optionValueLabel(declared, o.value)}</span>
              </span>
            );
          })}
          .
        </span>
      </Alert>
    ),
  ].filter((f) => f !== null);
  const grid = "grid min-w-0 grid-cols-1 gap-3 md:grid-cols-2";
  if (title === undefined) return <div className={grid}>{fields}</div>;
  const overridden = hasOverrides(config);
  if (fields.length === 0 && !loading && failure === null && !(allowReset && overridden)) return null;
  return (
    <section className="border-t border-line pt-3">
      <FieldGroup label={title}>
        {failure === null ? null : (
          <Alert tone="bad" actions={onRetry === undefined || emptyReason ? undefined : <Button small onClick={onRetry}>Retry</Button>}>
            <span className="break-words">Could not load harness settings. {failure}</span>
          </Alert>
        )}
        {loading ? (
          <Skeleton label="Loading harness settings" className={grid}>
            <div aria-hidden className="flex flex-col gap-1.5">
              <SkeletonBar className="h-3 w-16" />
              <SkeletonBar className="h-control w-full" />
            </div>
            <div aria-hidden className="flex flex-col gap-1.5">
              <SkeletonBar className="h-3 w-24" />
              <SkeletonBar className="h-control w-full" />
            </div>
          </Skeleton>
        ) : fields.length > 0 ? <div className={grid}>{fields}</div> : null}
        {allowReset && (overridden || fields.length > 0) ? (
          <Button small variant="ghost" className="-ml-2 self-start" disabled={disabled || !overridden} onClick={() => onChange(harnessDefaults)}>
            Reset to harness defaults
          </Button>
        ) : null}
      </FieldGroup>
    </section>
  );
}

/**
 * One launch option, by kind: a choice in a combobox, a boolean as a Segmented, or a text input. Only an option the
 * harness has a setting for offers "Harness default"; a fixed one shows its default selected. A choice's unavailable
 * values stay listed, disabled with the reason, and the harness's note on the shown value reads under the field.
 */
function OptionField({
  option: o,
  config,
  disabled,
  onChange,
}: {
  option: HarnessOption;
  config: ExecutionConfig;
  disabled: boolean;
  onChange: (value: string | boolean | undefined) => void;
}) {
  const label = optionLabel(o);
  const current = config.options.find((v) => v.id === o.id);
  const shown = optionShown(o, config.options);
  const fixed = o.fixed === true;
  const pick = (value: string | boolean | undefined) => onChange(optionPick(o, value));
  switch (optionKind(o)) {
    case "boolean": {
      const selected = shown === undefined ? "default" : shown === true ? "on" : shown === false ? "off" : "unavailable";
      return (
        <FieldGroup label={label} start className="[&>legend]:text-label">
          <Segmented
            label={label}
            value={selected}
            onChange={(next) => pick(next === "default" ? undefined : next === "on")}
            options={[
              ...(fixed ? [] : [{ value: "default", label: "Harness default", disabled }]),
              { value: "on", label: optionValueLabel(o, true), disabled: disabled || !optionAccepts(o, true) },
              { value: "off", label: optionValueLabel(o, false), disabled: disabled || !optionAccepts(o, false) },
            ]}
          />
        </FieldGroup>
      );
    }
    case "text":
      return (
        <Field label={label}>
          {(id) => (
            <Input
              id={id}
              disabled={disabled}
              value={typeof current?.value === "string" ? current.value : ""}
              placeholder={typeof o.default === "string" ? o.default : "Harness default"}
              onChange={(e) => onChange(e.target.value)}
            />
          )}
        </Field>
      );
    case "choice": {
      const idx = shown === undefined ? -1 : o.values.findIndex((v) => v === shown);
      const unlisted = current !== undefined && idx < 0;
      const blocked = shown === undefined ? undefined : optionUnavailable(o, shown);
      const hint = blocked ?? optionNote(o, config.options);
      return (
        <Field label={label} {...(hint === undefined ? {} : { hint })}>
          {(id) => (
            <Combobox
              id={id}
              disabled={disabled}
              value={unlisted ? "unavailable" : String(idx)}
              onChange={(next) => pick(o.values[Number(next)])}
              listLabel={label}
              options={[
                ...(fixed ? [] : [{ value: "-1", label: "Harness default" }]),
                ...(current && unlisted
                  ? [{ value: "unavailable", label: `${optionValueLabel(o, current.value)} (unavailable)`, disabled: true }]
                  : []),
                ...o.values.map((v, i) => {
                  const reason = optionUnavailable(o, v);
                  return { value: String(i), label: optionValueLabel(o, v), ...(reason === undefined ? {} : { disabled: true, detail: reason }) };
                }),
              ]}
            />
          )}
        </Field>
      );
    }
  }
}
