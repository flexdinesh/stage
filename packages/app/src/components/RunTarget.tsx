// Run target boxes (DESIGN.md "Run target boxes"): a backlog task's run line as four independent compact boxes
// (machine, harness, model, effort) plus a workspace box when the connection needs one, and the same boxes for a whole
// tree's unstarted members. Changing a box keeps the others the new target accepts and clears the rest (lib/runTarget.ts);
// a target with a cleared box is a draft, held here until the user fills it, that blocks Start through the launch gate.
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Fragment, useEffect, useMemo, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { connectionCapabilityOptions, keys, useHarnesses, useInvalidateWork, useMachines } from "../api/queries.ts";
import type { Capabilities, Harness, Task, TreeTargetRequest, TreeTargetSkip, UpdateTaskRequest, WorkspaceInventory } from "../api/types.ts";
import { LINGER_MS } from "../lib/dashboard.ts";
import { machineLive } from "../lib/connectionRows.ts";
import { machinePresence } from "../lib/machines.ts";
import { loadChip } from "../lib/machineLoad.ts";
import { optionLabel, optionUnavailable, optionValueLabel } from "../lib/options.ts";
import {
  AUTO_MACHINE,
  changeTarget,
  currentTarget,
  fitTarget,
  effortOption,
  findModel,
  missingReason,
  offersAuto,
  resolveWorkspace,
  sameTarget,
  sharedValue,
  targetConnection,
  targetUpdate,
  type RunTarget,
  type TargetConnection,
  type TargetField,
  type TargetWorld,
} from "../lib/runTarget.ts";
import { availableTaskWorkspaces, blockedTaskWorkspaces, matchingTaskWorkspace, suggestedTaskWorkspace, workspaceIdentity } from "../lib/taskForm.ts";
import { NO_HARNESS, isRetired } from "../lib/harnesses.ts";
import { useApi } from "../platform/context.tsx";
import { HarnessMark } from "./HarnessMark.tsx";
import { IconAutoMachine } from "./icons.tsx";
import { AUTO_DETAIL, AutoMachineName, MachineIcon, MachineName } from "./MachineLabel.tsx";
import { useConnectionAvailability } from "./LaunchGate.tsx";
import { TaskRunLine, iconlessLeadClass } from "./TaskRunLine.tsx";
import { useRunDrafts } from "./RunDrafts.tsx";
import { Button, Combobox, Drawer, Field, InlineError, TextButton, cx, errorText, rowLiftClass, type ComboboxOption } from "./ui.tsx";

// ---- The world the boxes read ----

/** Usable connections (runnable or offline) with their capabilities, every connection, and the machines. */
function useTargetWorld() {
  const api = useApi();
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const { choices } = useConnectionAvailability();
  const connections: TargetConnection[] = useMemo(() => choices.map((c) => ({ id: c.id, machineId: c.machineId, harness: c.harness })), [choices]);
  const reads = useQueries({
    queries: connections.map((c) => {
      const machine = machines.find((m) => m.id === c.machineId);
      return { ...connectionCapabilityOptions(api, c.id), enabled: machine !== undefined && machineLive(machine) };
    }),
  });
  const capsById = new Map<number, Capabilities | undefined>(connections.map((c, i) => [c.id, reads[i]?.data]));
  const world: TargetWorld = { connections, caps: (id) => capsById.get(id) };
  const all: TargetConnection[] = harnesses.list.map((c) => ({ id: c.id, machineId: c.machineId, harness: c.harness }));
  return { world, all, machines, harnesses };
}

type World = ReturnType<typeof useTargetWorld>;

const unique = <T,>(values: readonly T[]): T[] => [...new Set(values)];

// ---- Options ----

function harnessOptions(w: World, machineId: number | null | "mixed"): ComboboxOption[] {
  const machine = typeof machineId === "number" ? w.machines.find((m) => m.id === machineId) : undefined;
  const order = w.harnesses.descriptors.map((d) => d.kind);
  const kinds = unique(w.world.connections.map((c) => c.harness)).toSorted((a, b) => order.indexOf(a) - order.indexOf(b));
  return kinds.map((kind) => {
    const away = machine !== undefined && !w.world.connections.some((c) => c.machineId === machine.id && c.harness === kind);
    return { value: kind, label: w.harnesses.kindName(kind), icon: <HarnessMark kind={kind} size={14} label={false} />, ...(away ? { aside: `not on ${machine.label}` } : {}) };
  });
}

/** The machine box's Auto: Stage picks when the task starts. */
const AUTO_OPTION: ComboboxOption = { value: AUTO_MACHINE, label: "Auto", icon: <span className="machine-icon"><IconAutoMachine /></span>, detail: AUTO_DETAIL };

function machineOptions(w: World, harness: Harness | null | "mixed", auto: boolean): ComboboxOption[] {
  const ids = unique(w.world.connections.map((c) => c.machineId));
  const machines = w.machines.filter((m) => ids.includes(m.id)).map((m) => {
    const presence = machinePresence(m);
    const lacks = harness !== null && harness !== "mixed" && !w.world.connections.some((c) => c.machineId === m.id && c.harness === harness);
    return {
      value: String(m.id), label: m.label, icon: <MachineIcon look={m} />,
      ...(presence.kind === "online" ? loadChip(m) : { chip: presence.chip, chipTone: presence.tone === "need" ? "need" : "idle" }),
      ...(lacks && harness !== null && harness !== "mixed" ? { aside: `no ${w.harnesses.kindName(harness)}` } : {}),
    } satisfies ComboboxOption;
  });
  return auto || offersAuto(harness, w.world.connections) ? [AUTO_OPTION, ...machines] : machines;
}

const DEFAULT = "Harness default";

function modelOptions(caps: Capabilities | undefined): ComboboxOption[] {
  const listed = (caps?.models ?? []).filter((m) => m.available).map((m) => ({ value: m.id, label: m.label || m.id, ...(m.group === "" ? {} : { tag: m.group }) }));
  return [{ value: "", label: DEFAULT }, ...listed];
}

function effortOptions(caps: Capabilities | undefined, model: string): ComboboxOption[] {
  const option = effortOption(caps, model);
  if (option === undefined) return [];
  const fallback = typeof option.default === "string" ? optionValueLabel(option, option.default) : undefined;
  return [
    { value: "", label: DEFAULT, ...(fallback === undefined ? {} : { aside: fallback }) },
    ...option.values.filter((v): v is string => typeof v === "string").map((v) => {
      const reason = optionUnavailable(option, v);
      return { value: v, label: optionValueLabel(option, v), ...(reason === undefined ? {} : { disabled: true, note: reason }) };
    }),
  ];
}

function workspaceRow(w: { workspaceId: string; title: string; workspace: string; externalId: string }): ComboboxOption {
  const detail = w.workspace || w.externalId;
  return { value: w.workspaceId, label: w.title || detail, ...(detail === (w.title || detail) ? {} : { detail }) };
}

function workspaceOptions(inventory: WorkspaceInventory | undefined, connectionId: number, projectId: number): ComboboxOption[] {
  const row = workspaceRow;
  return [
    ...availableTaskWorkspaces(inventory, connectionId, projectId).map(row),
    ...blockedTaskWorkspaces(inventory, connectionId, projectId).map((w) => ({ ...row(w), disabled: true, note: w.blockedReason })),
  ];
}

const inventoryQuery = (api: ReturnType<typeof useApi>, connectionId: number) => ({
  queryKey: [...keys.workspaces, connectionId, "task-form"],
  queryFn: ({ signal }: { signal: AbortSignal }) => api.workspaces(connectionId, false, signal),
  staleTime: 30_000,
  retry: false,
});

// ---- Boxes ----

/** One box's view: its value ("mixed" for a tree whose members differ), list, and how it reads at rest. */
interface BoxView {
  field: TargetField;
  label: string;
  value: string;
  options: ComboboxOption[];
  display: ReactNode;
  need: boolean;
  disabled?: boolean;
  title: string;
}

function Boxes({ boxes, inline, onChange }: { boxes: BoxView[]; inline: "hover" | "boxed"; onChange: (field: TargetField, value: string) => void }) {
  return (
    // Plain inline, not one atomic inline-flex: a truncating line then cuts only the boxes past its end. Hover boxes sit
    // 1px up, on the line's own baseline, and add nothing to its height.
    <span className={cx(inline === "hover" && "-ml-1")}>
      {boxes.map((b, i) => (
        <Fragment key={b.field}>
          <span title={b.title} className={cx(rowLiftClass, "inline-flex align-middle last:mr-0", inline === "hover" && "relative -top-px -my-px", inline === "hover" && b.field === "harness" ? "-mr-0.5" : "mr-0.5")}>
            <Combobox
              inline={inline}
              need={b.need}
              value={b.value}
              options={b.options}
              display={b.display}
              listLabel={b.label}
              aria-label={b.title}
              disabled={b.disabled === true}
              onChange={(v) => onChange(b.field, v)}
            />
          </span>
          {/* The run line's dots; the harness mark leads its model, so none stands between them. */}
          {inline === "hover" && b.field !== "harness" && i < boxes.length - 1 ? <span aria-hidden className="mr-0.5 text-muted">·</span> : null}
        </Fragment>
      ))}
    </span>
  );
}

/** The phone's stacked boxes: a drawer with one field per box. */
function BoxesDrawer({ title, boxes, onChange, onClose }: { title: string; boxes: BoxView[]; onChange: (field: TargetField, value: string) => void; onClose: () => void }) {
  return (
    <Drawer title={title} onClose={onClose} footer={<Button variant="primary" onClick={onClose}>Done</Button>}>
      <div className="flex flex-col gap-3">
        {boxes.map((b) => (
          <Field key={b.field} label={b.label} hint={b.need ? <span className="text-need-fg">{b.title}</span> : undefined}>
            {(id) => (
              <Combobox id={id} value={b.value} options={b.options} listLabel={b.label}
                placeholder={b.need ? b.title : "mixed"} disabled={b.disabled === true} onChange={(v) => onChange(b.field, v)} />
            )}
          </Field>
        ))}
      </div>
    </Drawer>
  );
}

const muted = (text: string) => <span className="text-muted">{text}</span>;

/**
 * The boxes for a target (a task's, or a tree's shared values) in run-line order. Only a draft's cleared boxes (and a
 * saved task's missing workspace) take the need look; a task with no harness yet reads one muted "No harness yet" box.
 */
function boxViews(w: World, t: {
  draft: boolean;
  auto: boolean | "mixed";
  machineId: number | null | "mixed";
  harness: Harness | null | "mixed";
  model: string | null | "mixed";
  effort: string | null | "mixed";
  workspace?: { value: string | null; options: ComboboxOption[] } | undefined;
}, caps: Capabilities | undefined): BoxView[] {
  const mixed = muted("mixed");
  if (!t.draft && t.harness === null) {
    return [{ field: "harness", label: "Harness", value: "", options: harnessOptions(w, null), need: false, title: `${NO_HARNESS}: choose one to let Stage run it`, display: muted(NO_HARNESS) }];
  }
  const boxes: BoxView[] = [];
  const machine = typeof t.machineId === "number" ? w.machines.find((m) => m.id === t.machineId) : undefined;
  if (t.auto === true) boxes.push({
    field: "machine", label: "Machine", value: AUTO_MACHINE, options: machineOptions(w, t.harness, true), need: false,
    title: "Machine: Auto. Stage picks one that isn't busy when it starts",
    display: <AutoMachineName srPrefix="on" />,
  });
  else boxes.push({
    field: "machine", label: "Machine", value: typeof t.machineId === "number" ? String(t.machineId) : "\u0000", options: machineOptions(w, t.harness, false), need: t.machineId === null,
    title: t.machineId === null ? "Choose a machine" : t.machineId === "mixed" ? "Machine: mixed" : `Machine: ${machine?.label ?? t.machineId}`,
    display: t.machineId === null ? "machine" : t.machineId === "mixed" ? (
      <><MachineIcon /><span className="sr-only">on </span>{mixed}</>
    ) : <MachineName name={machine?.label ?? `#${t.machineId}`} look={machine} srPrefix="on" />,
  });
  const kind = t.harness === null || t.harness === "mixed" ? null : t.harness;
  boxes.push({
    field: "harness", label: "Harness", value: kind ?? "", options: harnessOptions(w, t.auto === true ? null : t.machineId), need: t.harness === null,
    title: t.harness === null ? "Choose a harness" : kind === null ? "Harness: mixed" : `Harness: ${w.harnesses.kindName(kind)}`,
    display: t.harness === null ? "harness" : kind === null ? mixed : (
      <><HarnessMark kind={kind} label={false} /><span className="sr-only">{w.harnesses.kindName(kind)}</span></>
    ),
  });
  const modelLabel = (id: string) => findModel(caps, id)?.label || id;
  boxes.push({
    field: "model", label: "Model", value: t.model === null || t.model === "mixed" ? "\u0000" : t.model, options: modelOptions(caps), need: t.model === null,
    disabled: caps === undefined || t.harness === "mixed" || t.harness === null,
    title: t.model === null ? "Choose a model" : t.model === "mixed" ? "Model: mixed" : `Model: ${t.model === "" ? DEFAULT : modelLabel(t.model)}`,
    display: t.model === null ? "model" : t.model === "mixed" ? mixed : t.model === "" ? muted("default model") : modelLabel(t.model),
  });
  const effort = t.model === null || t.model === "mixed" ? undefined : effortOption(caps, t.model);
  if (effort !== undefined || t.effort === null) {
    const name = effort === undefined ? "effort" : optionLabel(effort);
    boxes.push({
      field: "effort", label: name, value: t.effort === null || t.effort === "mixed" ? "\u0000" : t.effort,
      options: t.model === null || t.model === "mixed" ? [] : effortOptions(caps, t.model), need: t.effort === null,
      disabled: effort === undefined,
      title: t.effort === null ? `Choose ${name.toLowerCase()}` : t.effort === "mixed" ? `${name}: mixed` : `${name}: ${t.effort === "" ? DEFAULT : optionValueLabel(effort, t.effort)}`,
      display: t.effort === null ? name.toLowerCase() : t.effort === "mixed" ? mixed : t.effort === "" ? muted(name.toLowerCase()) : optionValueLabel(effort, t.effort),
    });
  }
  if (t.workspace !== undefined) {
    const ws = t.workspace;
    boxes.push({
      field: "workspace", label: "Workspace", value: ws.value ?? "\u0000", options: ws.options, need: ws.value === null,
      title: ws.value === null ? "Choose a workspace" : "Workspace", display: ws.value === null ? "workspace" : (ws.options.find((o) => o.value === ws.value)?.label ?? ws.value),
    });
  }
  return t.draft ? boxes : boxes.map((b) => (b.field === "workspace" ? b : { ...b, need: false }));
}

/** Whether the row offers the boxes: unstarted, open, on a live connection (or none yet), in an open tree. */
export function targetEditable(task: Task): boolean {
  return task.state === "backlog" && task.closedAt === null && !isRetired(task) && (task.treeStatus === null || task.treeStatus === "open") && task.agentRun?.active !== true;
}

// ---- A task's boxes ----

/**
 * A row's run line: the boxes for a backlog task (laptop), a tap target that opens them in a drawer (phone); the plain
 * run line otherwise. A complete change saves at once, with Undo for a moment; a draft waits for its cleared box.
 * `lead`: it starts a phone row's line (see TaskRunLine).
 */
export function TaskRunTarget({ task, lead = false, className }: { task: Task; lead?: boolean; className?: string | undefined }) {
  if (!targetEditable(task)) return <TaskRunLine task={task} lead={lead} className={className} />;
  return <TaskTargetBoxes task={task} lead={lead} className={className} />;
}

/**
 * Settles a task's next target: back to the saved one drops the draft, an incomplete one becomes the draft (its "auto"
 * workspace resolved first), a complete one returns the update to save.
 */
function useSettleTarget(world: TargetWorld, all: readonly TargetConnection[]) {
  const api = useApi();
  const qc = useQueryClient();
  const { setDraft } = useRunDrafts();
  return async (task: Task, next: RunTarget): Promise<UpdateTaskRequest | null> => {
    let target = next;
    const connection = targetConnection(target, world.connections);
    if (target.workspace === "auto" && connection !== undefined) {
      // The same workspace on the new connection (as the task form keeps it), else the project's only one there.
      const read = (id: number) => qc.fetchQuery(inventoryQuery(api, id)).catch(() => undefined);
      const rows = availableTaskWorkspaces(await read(connection.id), connection.id, task.projectId);
      const was = task.connectionId === null || task.workspaceId === undefined ? undefined
        : (await read(task.connectionId))?.workspaces.find((row) => row.connectionId === task.connectionId && row.workspaceId === task.workspaceId);
      const same = was === undefined ? undefined : matchingTaskWorkspace(rows, workspaceIdentity(was));
      target = resolveWorkspace(target, (same ?? suggestedTaskWorkspace(rows, task.projectId))?.workspaceId);
    }
    if (sameTarget(target, currentTarget(task, world, all))) {
      setDraft(task.id, null);
      return null;
    }
    const body = targetUpdate(target, task.executionConfig, world);
    if (body === null) {
      const option = effortOption(connection === undefined ? undefined : world.caps(connection.id), target.model);
      setDraft(task.id, { target, reason: missingReason(target, option === undefined ? undefined : optionLabel(option)) ?? "Choose where it runs to start" });
    }
    return body;
  };
}

function TaskTargetBoxes({ task, lead, className }: { task: Task; lead: boolean; className?: string | undefined }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const w = useTargetWorld();
  const { drafts, setDraft } = useRunDrafts();
  const draft = drafts.get(task.id);
  const saved = currentTarget(task, w.world, w.all);
  const shown = draft?.target ?? saved;
  const connection = targetConnection(shown, w.world.connections);
  const caps = connection === undefined ? undefined : w.world.caps(connection.id);
  const [phone, setPhone] = useState(false);
  const [undo, setUndo] = useState<UpdateTaskRequest | null>(null);
  useEffect(() => {
    if (undo === null) return;
    const timer = setTimeout(() => setUndo(null), LINGER_MS);
    return () => clearTimeout(timer);
  }, [undo]);

  const save = useMutation({
    mutationFn: (body: UpdateTaskRequest) => api.updateTask(task.id, body),
    onSettled: invalidate,
  });
  const previous: UpdateTaskRequest = task.connectionId === null
    ? { connectionId: null }
    : { connectionId: task.connectionId, workspaceId: task.workspaceId ?? null, ...(task.autoMachine === true ? { autoMachine: true } : {}), ...(task.executionConfig == null ? {} : { executionConfig: task.executionConfig }) };

  const needsWorkspace = shown.workspace === null || (draft !== undefined && shown.workspace !== saved.workspace);
  const inventory = useQuery({
    ...inventoryQuery(api, connection?.id ?? 0),
    enabled: connection !== undefined && needsWorkspace,
  });

  const settle = useSettleTarget(w.world, w.all);
  const apply = async (next: RunTarget) => {
    const body = await settle(task, next);
    if (body === null) return;
    save.mutate(body, {
      onSuccess: () => {
        setDraft(task.id, null);
        setUndo(previous);
      },
    });
  };
  const onChange = (field: TargetField, value: string) => {
    if (value === "\u0000") return;
    void apply(changeTarget(shown, field, value, w.world));
  };

  const boxes = boxViews(w, {
    ...shown,
    auto: shown.auto === true,
    draft: draft !== undefined,
    workspace: needsWorkspace && connection !== undefined
      ? { value: shown.workspace === "auto" ? null : shown.workspace, options: workspaceOptions(inventory.data, connection.id, task.projectId) }
      : undefined,
  }, caps);
  const error = errorText(save.error);

  return (
    <span className={cx("min-w-0", lead && "max-md:flex max-md:gap-2", className)}>
      <span className="max-md:hidden">
        <Boxes boxes={boxes} inline="hover" onChange={onChange} />
      </span>
      <TextButton onClick={() => setPhone(true)} className={cx(rowLiftClass, "md:hidden", lead && "truncate")} aria-label={`Change where #${task.id} runs`}>
        {draft === undefined ? <TaskRunLine task={task} lead={lead} /> : <span className={cx("text-need-fg", lead && iconlessLeadClass)}>{draft.reason}</span>}
      </TextButton>
      {draft === undefined ? null : (
        <>
          {" "}
          <TextButton onClick={() => setDraft(task.id, null)} className={cx(rowLiftClass, "font-mono text-meta text-muted")}>revert</TextButton>
        </>
      )}
      {undo === null || draft !== undefined ? null : (
        <>
          {" "}
          <TextButton
            onClick={() => {
              save.mutate(undo);
              setUndo(null);
            }}
            className={cx(rowLiftClass, "font-mono text-meta text-fg")}
          >
            undo
          </TextButton>
        </>
      )}
      {error === null ? null : <> <InlineError inline>{error}</InlineError></>}
      {phone ? <BoxesDrawer title={`Where #${task.id} runs`} boxes={boxes} onChange={onChange} onClose={() => setPhone(false)} /> : null}
    </span>
  );
}

// ---- A tree's boxes ----

/** A skipped member's draft, fitted to its connection: the server stops at the first missing box, so a later one may not fit. */
function skipDraft(skip: TreeTargetSkip, auto: boolean, world: TargetWorld): RunTarget | null {
  if (skip.field === "state") return null;
  const d = skip.draft;
  return fitTarget({
    ...(auto ? { auto } : {}),
    machineId: skip.field === "machine" ? null : d.machineId,
    harness: skip.field === "harness" ? null : d.harness,
    workspace: skip.field === "workspace" ? null : (d.workspaceId ?? "auto"),
    model: skip.field === "model" ? null : d.model,
    effort: skip.field === "effort" ? null : d.effort,
  }, world);
}

/**
 * The tree's boxes: one value per box across its unstarted members ("mixed" when they differ). A pick sets that box on
 * every unstarted member; the members it could not complete become drafts on their rows, counted here in need-fg.
 * `onPick` selects a member (the tree view), else the count links into the tree.
 */
export function TreeRunTarget({ treeId, tasks, inline, onPick, className }: {
  treeId: number;
  tasks: readonly Task[];
  inline: "hover" | "boxed";
  onPick?: ((taskId: number) => void) | undefined;
  className?: string | undefined;
}) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const w = useTargetWorld();
  const { drafts, setDraft } = useRunDrafts();
  const [phone, setPhone] = useState(false);
  const members = tasks.filter(targetEditable);
  // A member's draft is what its row shows, so the tree's boxes read it too.
  const targets = members.map((t) => drafts.get(t.id)?.target ?? currentTarget(t, w.world, w.all));
  const waiting = members.filter((t) => drafts.has(t.id));
  const auto = sharedValue(targets.map((t) => t.auto === true)) ?? false;
  const machineId = auto === "mixed" ? "mixed" : sharedValue(targets.map((t) => t.machineId));
  const harness = sharedValue(targets.map((t) => t.harness));
  const sameHarness = harness !== null && harness !== "mixed";
  const model = sameHarness ? sharedValue(targets.map((t) => t.model)) : "mixed";
  const effort = sameHarness && model !== "mixed" ? sharedValue(targets.map((t) => t.effort)) : "mixed";
  // Model and effort lists come from a member connection running the shared harness.
  const sample = sameHarness ? targets.map((t) => targetConnection(t, w.world.connections)).find((c) => c !== undefined) : undefined;
  const caps = sample === undefined ? undefined : w.world.caps(sample.id);
  const settle = useSettleTarget(w.world, w.all);
  // A drafted member settles here, from its draft (the server knows only saved targets); the rest go through the server.
  const saveMember = useMutation({
    mutationFn: ({ id, body }: { id: number; body: UpdateTaskRequest }) => api.updateTask(id, body),
    onSuccess: (_, { id }) => setDraft(id, null),
    onSettled: invalidate,
  });
  const change = useMutation({
    mutationFn: ({ body }: { field: TargetField; body: TreeTargetRequest; drafted: ReadonlySet<number> }) => api.setTreeTarget(treeId, body),
    onSuccess: (result, { field, drafted }) => {
      // The pick applies to every saved member: drafts of the ones it saved or found already set give way to it.
      for (const id of [...result.updated, ...result.unchanged]) if (!drafted.has(id)) setDraft(id, null);
      for (const skip of result.skipped) {
        if (drafted.has(skip.taskId)) continue;
        const target = skipDraft(skip, field !== "machine" && members.some((t) => t.id === skip.taskId && t.autoMachine === true), w.world);
        if (target !== null) setDraft(skip.taskId, { target, reason: missingReason(target) ?? skip.reason });
      }
    },
    onSettled: invalidate,
  });
  const onChange = (field: TargetField, value: string) => {
    if (value === "\u0000") return;
    const drafted = new Set<number>();
    for (const t of members) {
      const d = drafts.get(t.id);
      if (d === undefined) continue;
      drafted.add(t.id);
      void settle(t, changeTarget(d.target, field, value, w.world)).then((body) => {
        if (body !== null) saveMember.mutate({ id: t.id, body });
      });
    }
    if (drafted.size === members.length) return;
    if (field === "machine") change.mutate({ field, body: value === AUTO_MACHINE ? { autoMachine: true } : { machineId: Number(value) }, drafted });
    else if (field === "harness") change.mutate({ field, body: { harness: value }, drafted });
    else if (field === "model") change.mutate({ field, body: { model: value }, drafted });
    else if (field === "effort") change.mutate({ field, body: { effort: value }, drafted });
  };
  if (members.length === 0) return null;
  const boxes = boxViews(w, {
    auto,
    draft: waiting.length > 0,
    machineId,
    harness,
    model,
    effort,
  }, caps);
  const [first] = waiting;
  const error = errorText(change.error ?? saveMember.error);
  const count = `${waiting.length} need${waiting.length === 1 ? "s" : ""} input`;
  return (
    <span className={cx("inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1", className)}>
      <span className="max-md:hidden"><Boxes boxes={boxes} inline={inline} onChange={onChange} /></span>
      <span className="md:hidden">
        <Button small onClick={() => setPhone(true)} className={rowLiftClass}>Runs on…</Button>
      </span>
      {first === undefined ? null : onPick === undefined ? (
        <Link to={`/trees/${treeId}?task=${first.id}`} className={cx(rowLiftClass, "inline-flex items-center gap-1.5 font-mono text-meta text-need-fg hover:underline")}>
          <span aria-hidden="true" className="size-[7px] bg-need" />
          {count}
        </Link>
      ) : (
        <TextButton onClick={() => onPick(first.id)} className={cx(rowLiftClass, "inline-flex items-center gap-1.5 font-mono text-meta text-need-fg")}>
          <span aria-hidden="true" className="size-[7px] bg-need" />
          {count} · #{first.id}
        </TextButton>
      )}
      {error === null ? null : <InlineError inline>{error}</InlineError>}
      {phone ? <BoxesDrawer title="Where unstarted tasks run" boxes={boxes} onChange={onChange} onClose={() => setPhone(false)} /> : null}
    </span>
  );
}

/** Whether a tree's member list has an unstarted member the boxes can change. */
export const treeHasTargets = (tasks: readonly Task[]): boolean => tasks.some(targetEditable);

