import { useMutation } from "@tanstack/react-query";
import { Activity, useEffect, useMemo, useState, type FormEvent, type KeyboardEvent } from "react";
import { useApi, usePlatform } from "../platform/context.tsx";
import { useConnectionCapabilities, usePreferences, useInvalidateWork, useProjects, useSchedulePreview } from "../api/queries.ts";
import {
  type ExecutionConfig,
  type Review,
  type RunBy,
  type Schedule,
  type Task,
  type Visibility,
} from "../api/types.ts";
import {
  DEFAULT_REPEAT,
  REPEAT_PRESETS,
  WEEKDAYS,
  browserTimeZone,
  buildCron,
  parseCron,
  parsePreviewKey,
  previewKey,
  repeatSummary,
  timeZones,
  validTimeZone,
  wallTime,
  type RepeatPreset,
  type RepeatSpec,
} from "../lib/schedules.ts";
import { REVIEW_LABELS, isFullyEditable } from "../lib/tasks.ts";
import { sameValue } from "../lib/changes.ts";
import {
  LAST_DESTINATION_KEY,
  blockedStartModes,
  editedProject,
  parseLastDestination,
  planningMode,
  rememberDestination,
  reviewChoice,
  scheduleBody,
  scheduleUpdateBody,
  taskCreateBody,
  taskUpdateBody,
  taskWorkspaceLocation,
  workspaceIdentity,
  type ReviewChoice,
  type TaskTemplate,
} from "../lib/taskForm.ts";
import { operationReason, startError } from "../lib/launch.ts";
import { VISIBILITY_LABELS, createVisibility, visibilityHint, visibilityLine } from "../lib/visibility.ts";
import { useActiveTeam } from "./access/SessionContext.ts";
import { HarnessLabel } from "./HarnessMark.tsx";
import { LaunchBlockAlert, useAccessRefresh, useAskBusy, useOperationGate } from "./LaunchGate.tsx";
import { AutoMachineName } from "./MachineLabel.tsx";
import { useArmNotifyAsk } from "./NotifyAsk.tsx";
import { ImageDropzone, ImageStrip, useImageSet, type ImageSet } from "./Images.tsx";
import { TaskDraftActions } from "./TaskDraftActions.tsx";
import { ProjectCombobox } from "./ProjectSelect.tsx";
import { HarnessFields, harnessDefaults, incompatibleSettings } from "./HarnessFields.tsx";
import { offeredDefaults, prefillConfig } from "../lib/capabilities.ts";
import { useDebounced } from "../lib/debounced.ts";
import { SnippetTextarea } from "./SnippetPicker.tsx";
import { NodeChip } from "./trees/TreeNode.tsx";
import { TaskDestinationFields, useTaskDestination } from "./TaskDestination.tsx";
import {
  Alert,
  Button,
  Drawer,
  ErrorText,
  Field,
  FieldGroup,
  Hint,
  InlineError,
  Input,
  Meta,
  Segmented,
  Skeleton,
  SkeletonBar,
  SkeletonLine,
  Textarea,
  errorText,
  Combobox,
} from "./ui.tsx";

/** How a saved task starts: right away, parked, or as a recurring schedule. */
export const START_MODES = ["now", "backlog", "repeat"] as const;
export type StartMode = (typeof START_MODES)[number];

const START_OPTIONS: Record<StartMode, { value: StartMode; label: string; short: string }> = {
  now: { value: "now", label: "Now", short: "Now" },
  backlog: { value: "backlog", label: "Backlog", short: "Backlog" },
  repeat: { value: "repeat", label: "Repeat", short: "Repeat" },
};

const VISIBILITY_OPTIONS: readonly { value: Visibility; label: string }[] = [
  { value: "team", label: VISIBILITY_LABELS.team },
  { value: "private", label: VISIBILITY_LABELS.private },
];

const PRESET_LABELS: Record<RepeatPreset, string> = { hourly: "Hourly", daily: "Daily", weekdays: "Weekdays", weekly: "Weekly", cron: "Cron" };

// Phone cells are a fifth of 343px; "Weekdays" would clip, so it shortens.
const PRESET_OPTIONS: readonly { value: RepeatPreset; label: string; short?: string }[] = REPEAT_PRESETS.map((p) =>
  p === "weekdays" ? { value: p, label: PRESET_LABELS[p], short: "Mon-Fri" } : { value: p, label: PRESET_LABELS[p] },
);

/** Weekday picker order: Monday first. */
const WEEKDAY_ORDER = [1, 2, 3, 4, 5, 6, 0];

interface FormState {
  projectId: string;
  title: string;
  prompt: string;
  notes: string;
  mode: StartMode;
  /** A standalone task's run by (a tree member follows its tree), or a schedule's (who runs the tasks it spawns). */
  runBy: RunBy;
  /** The task's own review policy; inherit follows the tree (optional outside one). */
  review: ReviewChoice;
  repeat: RepeatSpec;
  /** IANA zone for the repeat. */
  tz: string;
  /** Teams v1: a new standalone task's or schedule's visibility (others inherit or keep theirs). */
  visibility: Visibility;
}

/** What the drawer saved: a task, or (Repeat) a schedule. */
export type Saved = { kind: "task"; task: Task } | { kind: "schedule"; schedule: Schedule };

/** The task-shaped config shared by tasks and schedules. */
type Template = Pick<
  Task,
  | "projectId"
  | "title"
  | "prompt"
>;

function fromTemplate(t: Template): Omit<FormState, "mode" | "runBy" | "review" | "repeat" | "tz" | "visibility"> {
  return {
    projectId: String(t.projectId),
    title: t.title,
    prompt: t.prompt,
    notes: "",
  };
}

/** New task joining a tree (tree view Add task): the tree and the members it needs. */
export interface TreePrefill {
  treeId: number;
  treeTitle: string;
  needs: number[];
  /** The tree's run by; the new task follows it. */
  runBy?: RunBy;
  /** The tree's review policy (names what Inherit means). */
  review?: Review;
  /** Teams v1: the tree's visibility, which the new task takes (shown read-only, never sent). */
  visibility?: Visibility;
}

const REVIEW_CAPTIONS: Record<Review, string> = {
  optional: `${REVIEW_LABELS.optional}: done completes the task`,
  required: `${REVIEW_LABELS.required}: you complete it once done`,
};

/**
 * Review select options. Unlike run by, a member may override its tree's review: in a tree Inherit names the tree's
 * policy when known; outside one inherit is optional, so it reads Agent may complete.
 */
function reviewOptions(inTree: boolean, inherited: Review | null): { value: ReviewChoice; label: string }[] {
  if (!inTree) return [{ value: "inherit", label: REVIEW_CAPTIONS.optional }, { value: "required", label: REVIEW_CAPTIONS.required }];
  return [
    { value: "inherit", label: inherited === null ? "Inherit from tree" : `Inherit (tree: ${REVIEW_LABELS[inherited].toLowerCase()})` },
    { value: "optional", label: REVIEW_CAPTIONS.optional },
    { value: "required", label: REVIEW_CAPTIONS.required },
  ];
}


/** Start options for a new task: a task with needs waits in backlog; tree tasks never repeat (schedules take no tree). */
function newModes(tree: TreePrefill | undefined): readonly StartMode[] {
  if (tree === undefined) return START_MODES;
  return tree.needs.length > 0 ? ["backlog"] : ["now", "backlog"];
}

function initialState(
  task: Task | undefined,
  schedule: Schedule | undefined,
  defaultProjectId: number | undefined,
  defaultMode: StartMode | undefined,
  tree: TreePrefill | undefined,
): FormState {
  const tz = browserTimeZone();
  const runBy: RunBy = task?.runBy ?? "stage";
  const review = task === undefined ? "inherit" : reviewChoice(task.review, task.treeId !== null);
  const timing = { runBy, review, repeat: DEFAULT_REPEAT, tz, visibility: "team" as const };
  if (schedule !== undefined) {
    return { ...fromTemplate(schedule), notes: schedule.notes, ...timing, runBy: schedule.runBy, mode: "repeat", repeat: parseCron(schedule.cron), tz: schedule.tz };
  }
  if (task !== undefined) {
    // An edit keeps "backlog" so the mode never drives the label or validation.
    return { ...fromTemplate(task), ...timing, mode: "backlog" };
  }
  return {
    ...timing,
    projectId: defaultProjectId === undefined ? "" : String(defaultProjectId),
    title: "",
    prompt: "",
    notes: "",
    mode: defaultMode ?? newModes(tree)[0] ?? "now",
  };
}


interface TaskFormProps {
  /** Only the standalone New task and New schedule drawers can resume after dismissal. */
  recovery?: {
    hidden: boolean;
    restored: boolean;
    undo: boolean;
    onAction: () => void;
    onEdit: () => void;
    onKeep: () => void;
  };
  /** Edit this task. */
  task?: Task;
  /** Start a new backlog draft from this task. */
  duplicate?: Task;
  /** Edit this schedule (Repeat only). */
  schedule?: Schedule;
  defaultProjectId?: number;
  /** New task: preselected Start option (e.g. "repeat" for New schedule). */
  defaultMode?: StartMode;
  /** New task: join this tree, needing these members. */
  defaultTree?: TreePrefill;
  /** New task: its starting title and prompt (a note's). */
  defaultText?: { title: string; prompt: string };
  onClose: () => void;
  onSaved?: (saved: Saved) => void;
}

/** The form before its defaults: its fields' labels in place, bars for their controls. */
const controlBar = () => <SkeletonBar className="h-control w-full" />;
function TaskFormSkeleton({ repeat }: { repeat: boolean }) {
  return (
    <Skeleton label="Loading defaults" className="flex flex-col gap-3.5">
      <div className="grid min-w-0 grid-cols-2 gap-3">
        <Field label="Machine">{controlBar}</Field>
        <Field label="Harness">{controlBar}</Field>
        <Field label="Workspace" className="col-span-2" hint={<SkeletonBar className="h-3 w-48" />}>{controlBar}</Field>
      </div>
      <Field label="Title">{controlBar}</Field>
      <Field label="Prompt">{() => <SkeletonBar className="h-44 w-full" />}</Field>
      {repeat ? null : <Field label="Start">{() => <SkeletonBar className="h-control w-64 max-w-full" />}</Field>}
    </Skeleton>
  );
}

/** Create (no `task`/`schedule`) or edit form in a drawer. A new one waits for preferences (usually cached) to start on the default connection. */
export function TaskFormModal(props: TaskFormProps) {
  const prefs = usePreferences();
  // Uploads and blob URLs must outlive Activity's effect cleanup while hidden.
  const images = useImageSet((props.task ?? props.schedule ?? props.duplicate)?.attachments);
  if (props.task !== undefined || props.schedule !== undefined || props.duplicate !== undefined) {
    return <TaskFormDrawer {...props} images={images} defaultConnection={null} />;
  }
  if (prefs.isPending) {
    return (
      <Drawer title={props.defaultMode === "repeat" ? "New schedule" : "New task"} onClose={props.onClose} wide>
        <TaskFormSkeleton repeat={props.defaultMode === "repeat"} />
      </Drawer>
    );
  }
  const form = <TaskFormDrawer {...props} images={images} defaultConnection={prefs.data?.defaultConnectionId ?? null} />;
  // Suspend subscriptions and polling between openings, keeping the form's local state.
  return props.recovery === undefined ? form : <Activity mode={props.recovery.hidden ? "hidden" : "visible"}>{form}</Activity>;
}

function TaskFormDrawer({
  recovery,
  images,
  task,
  schedule,
  duplicate,
  defaultProjectId,
  defaultMode,
  defaultTree,
  defaultText,
  onClose,
  onSaved,
  defaultConnection,
}: TaskFormProps & { defaultConnection: number | null; images: ImageSet }) {
  const api = useApi();
  const { storage } = usePlatform();
  const [copySource] = useState(duplicate);
  const [s, setS] = useState(() => copySource === undefined
    ? { ...initialState(task, schedule, defaultProjectId, defaultMode, defaultTree), ...defaultText }
    : { ...initialState(undefined, undefined, copySource.projectId, "backlog", undefined), ...fromTemplate(copySource) });
  // The task and form state as the form opened: a save sends only what differs from them.
  const [opened] = useState(() => (task === undefined ? null : { task, state: s }));
  const [openedSchedule] = useState(schedule);
  const set = (patch: Partial<FormState>) => setS((prev) => ({ ...prev, ...patch }));
  const invalidate = useInvalidateWork();
  const refreshAccess = useAccessRefresh();
  const armNotifyAsk = useArmNotifyAsk();
  const existing = opened?.task ?? openedSchedule;
  const full = task === undefined || isFullyEditable(task);
  const source = existing ?? copySource;
  const savedId = source?.workspaceId || null;
  const savedWorkspace = opened?.task.workspace ?? copySource?.workspace;
  // A new form opens where the last new work on this device went; every form knows each machine's last harness.
  const [lastUsed] = useState(() => parseLastDestination(storage.get(LAST_DESTINATION_KEY)));
  const destination = useTaskDestination({
    initialConnection: source?.connectionId ?? defaultConnection,
    initialWorkspace: savedId === null ? null : {
      id: savedId, label: "Saved workspace", detail: savedWorkspace == null ? "" : taskWorkspaceLocation(savedWorkspace),
    },
    initialAuto: (opened?.task ?? copySource)?.autoMachine === true,
    allowAuto: s.mode !== "repeat",
    lastUsed,
    allowPrefill: source === undefined,
    projectId: defaultProjectId,
    enabled: full,
  });
  const { connection, workspaceId, selected, connectionName } = destination;
  const bound = selected !== undefined;
  const destinationChanged = source === undefined || source.connectionId !== connection || savedId !== workspaceId;
  const [keepOriginalConfig, setKeepOriginalConfig] = useState(true);
  const [draftConfig, setConfig] = useState<ExecutionConfig | null>(null);
  const caps = useConnectionCapabilities(connection, full && bound && !destination.offline, selected === undefined ? undefined : { workspaceId: selected.workspaceId });
  // The connection's Stage defaults, left out when this workspace does not offer them: the harness default applies.
  const savedDefaults = prefillConfig(destination.picked);
  const stageDefaults = offeredDefaults(savedDefaults, caps.data);
  const prefilled = (source === undefined || !keepOriginalConfig) && draftConfig === null ? stageDefaults : undefined;
  const original = keepOriginalConfig && source !== undefined ? source.executionConfig : prefilled;
  const effectiveConfig = draftConfig ?? (original == null ? harnessDefaults : { ...original, options: original.options ?? [] });
  // Whether this form still sits on the Stage defaults: shown only where prefill applies (a new form, or after the
  // destination changed), never on an edit keeping a saved task's own config.
  const atStageDefaults =
    stageDefaults !== undefined &&
    sameValue(
      { model: effectiveConfig.model, options: effectiveConfig.options ?? [] },
      { model: stageDefaults.model, options: stageDefaults.options ?? [] },
    );
  const takesDefaults = bound && (source === undefined || !keepOriginalConfig);
  const showStageDefaults = takesDefaults && stageDefaults !== undefined;
  const defaultsUnavailable = takesDefaults && draftConfig === null && savedDefaults !== undefined && stageDefaults === undefined;
  const configEdited = destinationChanged || draftConfig !== null;
  const issues = bound && !destination.offline && (configEdited || copySource !== undefined) ? incompatibleSettings(effectiveConfig, caps.data) : [];
  const imageBlock = destination.offline
    ? "Reconnect to attach images."
    : caps.data === undefined || caps.data.operations.images?.available === true
      ? undefined
      : caps.data.operations.images?.reason || "This harness cannot receive images.";
  const isNew = existing === undefined;
  // The API verifies images when the destination changes or when a draft adds an image.
  const checksImages =
    existing === undefined ||
    destinationChanged ||
    images.ids.some((id) => !existing.attachments?.some((attachment) => attachment.id === id));
  // Start options: a new task only (an edit, a duplicate or a schedule has none).
  const modes: readonly StartMode[] = copySource !== undefined || defaultMode === "repeat" || !isNew ? []
    : newModes(defaultTree);
  const askBusy = useAskBusy();
  const operationGate = useOperationGate();
  const block = bound && full ? operationGate(connection, "launch") : null;
  const scopedBlock = bound && full ? operationReason("launch", caps.data, caps.error) : null;
  const launchable = bound && block === null && scopedBlock === null;
  // Still reading the chosen workspace's launch support: the Workspace line says so, so the form does not move. Only
  // a final answer (unsupported or an error) takes a Hint row of its own.
  const checkingLaunch = block === null && scopedBlock !== null && caps.data === undefined && caps.error === null;
  // An offline machine's connection plans work: it saves to backlog and is started once the machine is back.
  const mode = planningMode(s.mode, destination.offline);
  if (mode !== s.mode) set({ mode });
  // Automatic prefills (including an offline machine's Backlog mode) aren't edits.
  // An explicit connection or workspace choice calls resetConfig, even if no model was picked.
  const [defaults] = useState(s);
  const changed = recovery !== undefined && (
    !keepOriginalConfig || destination.touched || draftConfig !== null || images.items.length > 0 ||
    !sameValue(s, { ...defaults, mode: planningMode(defaults.mode, destination.offline) })
  );
  const undo = recovery?.undo === true && !recovery.hidden;
  useEffect(() => {
    if (undo && changed) recovery.onEdit();
  }, [undo, changed, recovery]);
  // A schedule run by agent launches nothing: its harness and workspace are optional, but a harness needs its workspace.
  const agentRepeat = mode === "repeat" && s.runBy === "agent";
  const requiresLaunch = mode === "now" || (mode === "repeat" && !destination.offline && !agentRepeat && connection !== null && (isNew || destinationChanged));
  // With no harness yet, Repeat stays open: the schedule saves paused (run by Stage) or waits for agents.
  const offModes = blockedStartModes(modes, !launchable, mode).filter((m) => m !== "repeat" || (!destination.offline && connection !== null && s.runBy === "stage"));
  const planning = full && !bound && (mode === "backlog" || (mode === "repeat" && connection === null));
  const chosenProject = s.projectId === "" ? undefined : Number(s.projectId);
  const workspaceProject = selected?.groupProjectId ?? undefined;
  const projectId = existing?.projectId ?? (planning || (copySource !== undefined && !destinationChanged) ? chosenProject
    : workspaceProject);
  const showPlanningProject = isNew && planning;
  // An edit onto another workspace can move the work to that workspace's project: the server decides on save, the form
  // previews it from the projects this viewer can see.
  const previewsMove = existing !== undefined && destinationChanged && bound;
  const projects = useProjects("false", { enabled: showPlanningProject });
  // Archived projects included: the server can move work to one.
  const visibleProjects = useProjects("all", { enabled: previewsMove }).data?.projects ?? [];
  const movedTo = existing === undefined ? undefined
    : editedProject(existing.projectId, previewsMove, selected, (id) => visibleProjects.some((p) => p.id === id));
  const movedTitle = visibleProjects.find((p) => p.id === movedTo)?.title;
  const snippetProject = movedTo ?? projectId ?? null;
  const projectMove = existing === undefined || movedTo === existing.projectId || movedTitle === undefined ? null : (
    <>
      Saving moves this {openedSchedule === undefined ? "task" : "schedule"} from <span className="text-fg">{existing.projectTitle}</span>
      {" to "}<span className="text-fg">{movedTitle}</span>.
    </>
  );
  // Who runs it is not on the form: a standalone task keeps its own (set on its page), a tree member follows its tree.
  const standalone = copySource === undefined && mode !== "repeat" &&
    (isNew ? defaultTree === undefined : task !== undefined && task.treeId === null && full);
  // Review is editable in any state (not a launch setting); schedules and duplicates leave it at its default.
  const editsReview = copySource === undefined && schedule === undefined && mode !== "repeat";
  const reviewInTree = isNew ? defaultTree !== undefined : task !== undefined && task.treeId !== null;
  const inheritedReview = isNew ? (defaultTree?.review ?? null) : task !== undefined && task.review === null ? task.effectiveReview : null;
  const reviewChoices = reviewOptions(reviewInTree, inheritedReview);
  const { tzValid, cron, previewInput, preview, previewStale, previewError } = useRepeatTiming({ ...s, mode });
  // Teams v1: new standalone work and schedules choose their visibility (default Team); an edit keeps it (set at
  // creation only), a duplicate copies its source's and a new tree member takes its tree's, shown read-only.
  const activeTeam = useActiveTeam();
  const teams = activeTeam !== null;
  const teamName = activeTeam?.team.name;
  const choosesVisibility = teams && isNew && copySource === undefined && defaultTree === undefined;
  // Outside a team (personal) the line reads nothing: visibilityLine needs the team's name.
  const lineTeam = teamName ?? null;
  const fixedVisibility = choosesVisibility ? null
    : copySource !== undefined ? visibilityLine(copySource, { kind: "copy", sourceId: copySource.id }, lineTeam)
    : defaultTree !== undefined ? visibilityLine(defaultTree, { kind: "tree", title: defaultTree.treeTitle }, lineTeam)
    : task !== undefined && task.treeId !== null && task.treeTitle !== null ? visibilityLine(task, { kind: "tree", title: task.treeTitle }, lineTeam)
    : existing === undefined ? null : visibilityLine(existing, { kind: "own" }, lineTeam);
  const chosenVisibility = createVisibility(teams, s.visibility, !choosesVisibility);

  function resetConfig() {
    setKeepOriginalConfig(false);
    setConfig(null);
  }

  // Only a task can be Auto, and only with a workspace to take its harness and project from.
  const auto = destination.auto;

  function template(): TaskTemplate {
    if (connection === null) {
      // No harness yet: no workspace and no config; an existing task or schedule clears its workspace.
      return {
        ...(projectId === undefined ? {} : { projectId }),
        title: s.title.trim(),
        prompt: s.prompt,
        connectionId: null,
        ...(isNew || !destinationChanged ? {} : { workspaceId: null }),
      };
    }
    return {
      ...(projectId === undefined ? {} : { projectId }),
      title: s.title.trim(),
      prompt: s.prompt,
      connectionId: connection,
      ...(bound ? { workspaceId: selected.workspaceId } : isNew || destinationChanged ? { workspaceId: null } : {}),
      ...(isNew || existing.executionConfig != null || configEdited
        ? { executionConfig: !bound && (isNew || destinationChanged) ? harnessDefaults : effectiveConfig } : {}),
      ...(auto && bound ? { autoMachine: true } : {}),
    };
  }

  const save = useMutation({
    mutationFn: async (): Promise<Saved> => {
      if (copySource !== undefined) {
        const body = { ...template(), workspaceId: selected?.workspaceId ?? null, attachmentIds: images.ids };
        return { kind: "task", task: await api.duplicateTask(copySource.id, body) };
      }
      if (mode === "repeat") {
        const body = scheduleBody(template(), { notes: s.notes, attachmentIds: images.ids, cron, tz: s.tz, runBy: s.runBy });
        if (openedSchedule === undefined) return { kind: "schedule", schedule: await api.createSchedule({ ...body, ...chosenVisibility }) };
        const patch = scheduleUpdateBody(openedSchedule, body);
        const saved = Object.keys(patch).length === 0 ? openedSchedule : await api.updateSchedule(openedSchedule.id, patch);
        return { kind: "schedule", schedule: saved };
      }
      if (task !== undefined) {
        const body = taskUpdateBody({
          before: opened?.task ?? task,
          full,
          template: template(),
          attachmentIds: images.ids,
          runBy: standalone ? s.runBy : null,
          review: editsReview ? s.review : null,
        });
        // Nothing changed: no request, so nothing on the server is touched.
        if (Object.keys(body).length === 0) return { kind: "task", task };
        return { kind: "task", task: await api.updateTask(task.id, body) };
      }
      const body = taskCreateBody(template(), {
        notes: s.notes,
        attachmentIds: images.ids,
        startNow: mode === "now",
        tree: defaultTree,
        runBy: standalone ? s.runBy : "stage",
        review: s.review,
        ...chosenVisibility,
      });
      try {
        return { kind: "task", task: await api.createTask(body) };
      } catch (error) {
        // Save & start refused for access writes nothing: the draft stays open, access refreshes, nothing retries.
        throw startError(error);
      }
    },
    // A per-call callback is detached when the user closes during a save.
    // Clear the retained form on success even in that case.
    onSuccess: () => {
      void invalidate();
      if (recovery !== undefined) onClose();
    },
    onError: refreshAccess,
  });

  const missing = ([
    showPlanningProject && projectId === undefined && (mode === "repeat" ? "project" : "project for backlog"),
    s.title.trim() === "" && "title",
    // A blank prompt is fine: Stage sends the title when it launches the task.
    full && (isNew || destinationChanged) && connection !== null && !destination.canPlan && "available harness",
    full && requiresLaunch && !bound && (connection === null ? "machine" : "workspace"),
    full && mode === "repeat" && !requiresLaunch && connection !== null && !bound && (isNew || destinationChanged) && "workspace",
    full && auto && !requiresLaunch && !bound && "workspace",
    full && requiresLaunch && bound && !launchable && "available harness",
    full && bound && (isNew || destinationChanged) && Boolean(caps.data?.replacementExternalId) && "current workspace",
    full && !bound && workspaceId !== null && (isNew || destinationChanged) && "choose or clear workspace",
    full && issues.length > 0 && `resolve ${issues.join(", ")}`,
    full && checksImages && imageBlock !== undefined && images.items.length > 0 && "remove images",
    images.uploading && "images still uploading",
    images.failed && "remove failed images",
    mode === "repeat" && !tzValid && "time zone",
    mode === "repeat" && cron === "" && "cron",
    previewError !== null && "a valid schedule",
  ] satisfies (string | false)[]).filter((m) => m !== false);

  const blocked = missing.length > 0 || save.isPending;
  const submit = (e?: FormEvent) => {
    e?.preventDefault();
    if (blocked) return;
    const send = () => save.mutate(undefined, { onSuccess: (saved) => {
      // Decide later leaves the last destination, so the next form still opens on a machine.
      if (source === undefined && destination.picked !== undefined) {
        storage.set(LAST_DESTINATION_KEY, JSON.stringify(rememberDestination(parseLastDestination(storage.get(LAST_DESTINATION_KEY)), {
          connection: destination.picked, auto, workspace: selected === undefined ? null : workspaceIdentity(selected),
        })));
      }
      // A new task created to start now is a launch from this device.
      if (saved.kind === "task" && mode === "now" && task === undefined && copySource === undefined) armNotifyAsk();
      onSaved?.(saved);
      if (recovery === undefined) onClose();
    } });
    if (mode !== "now" || task !== undefined || copySource !== undefined || destination.picked === undefined || projectId === undefined) send();
    else askBusy([{ state: "backlog", connectionId: connection, harness: destination.picked.harness, projectId, launchBlock: null, autoMachine: auto }], send);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key !== "Enter" || !(e.ctrlKey || e.metaKey)) return;
    e.preventDefault();
    submit();
  };

  const title = copySource !== undefined ? `Duplicate task #${copySource.id}` : schedule !== undefined ? "Edit schedule"
    : task !== undefined ? `Edit task #${task.id}` : mode === "repeat" ? "New schedule" : "New task";
  const primaryLabel =
    mode === "repeat"
      ? "Save schedule"
      : task !== undefined
        ? "Save"
        : mode === "backlog"
          ? "Save to backlog"
          : "Save & start";

  const footer = (
    <>
      <Meta small className="min-w-0 flex-1 max-md:basis-full empty:hidden md:text-right">
        {missing.length > 0 ? `required: ${missing.join(", ")}` : null}
      </Meta>
      <Button variant="primary" busy={save.isPending} disabled={blocked} onClick={() => submit()} className="ml-auto">
        {primaryLabel}
        <kbd className="hidden rounded-mark border border-current/40 px-1 font-mono text-label leading-4 md:inline">Ctrl ↵</kbd>
      </Button>
    </>
  );

  if (recovery?.hidden) return null;
  const dismiss = recovery !== undefined && changed ? recovery.onKeep : onClose;
  const headerActions = recovery !== undefined && (undo || (recovery.restored && changed))
    ? <TaskDraftActions undo={undo} onAction={recovery.onAction} disabled={save.isPending} />
    : null;
  return (
    <Drawer title={title} onClose={dismiss} wide footer={footer} headerActions={headerActions}>
      <form onSubmit={submit} onKeyDown={onKeyDown} className="flex flex-col gap-3.5">
        {task === undefined || full ? null : (
          <Alert tone="plain">
            <NodeChip task={task} tag /> Only the title and review can change. Record more in the task journal.
          </Alert>
        )}
        {!isNew || defaultTree === undefined ? null : (
          <Alert tone="plain">
            Joins tree <span className="font-medium">{defaultTree.treeTitle}</span>
            {defaultTree.needs.length === 0 ? (
              " as a parallel root: it waits on nothing. To run it after a task, add it from that task."
            ) : (
              <>
                , running after <span className="font-mono tabular">{defaultTree.needs.map((id) => `#${id}`).join(" ")}</span>. It waits
                in backlog until {defaultTree.needs.length === 1 ? "it is completed" : "they are completed"}.
              </>
            )}
          </Alert>
        )}
        {schedule === undefined ? null : (
          <Alert tone="plain">Changes apply to future runs. Tasks this schedule already started keep their config.</Alert>
        )}
        <TaskDestinationFields
          destination={destination}
          onClose={dismiss}
          readOnly={!full}
          canClear={mode === "backlog"}
          checkingLaunch={checkingLaunch}
          backlogNeedsWorkspace={planning && workspaceId === null}
          repeat={mode === "repeat" ? s.runBy : undefined}
          projectMove={projectMove}
          onDestination={(choice) => {
            destination.chooseConnection(choice);
            // The same connection keeps its models, so turning Auto on keeps the settings.
            if (choice.connection !== connection) resetConfig();
            // Nothing can start yet, so the task waits in the backlog.
            if (choice.connection === null && mode === "now") set({ mode: "backlog" });
          }}
          onWorkspace={(id) => {
            destination.chooseWorkspace(id);
            resetConfig();
          }}
          onAdded={(result) => {
            destination.selectAdded(result);
            resetConfig();
          }}
        />
        {showPlanningProject ? (
          <Field label="Project">
            {(id) => <ProjectCombobox id={id} value={s.projectId} projects={projects.data?.projects ?? []}
              onChange={(pickedId) => set({ projectId: pickedId })} placeholder="Choose a project…" />}
          </Field>
        ) : null}
        {showPlanningProject ? <ErrorText error={projects.error} /> : null}
        {block === null ? null : <LaunchBlockAlert block={block} />}
        {bound && block === null && scopedBlock !== null && !checkingLaunch ? <Hint>{scopedBlock}</Hint> : null}
        <Field label="Title">
          {(id) => <Input id={id} data-autofocus={full ? undefined : true} value={s.title} onChange={(e) => set({ title: e.target.value })} />}
        </Field>
        <Field label="Prompt" hint={full ? "Optional. Left blank, Stage sends the title. Type / to insert a snippet." : undefined}>
          {(id) =>
            full ? (
              <div className="flex min-w-0 flex-col gap-2">
                <ImageDropzone set={images} label="Prompt images" disabledReason={imageBlock}>
                  <SnippetTextarea
                    id={id}
                    rows={8}
                    value={s.prompt}
                    onValueChange={(prompt) => set({ prompt })}
                    projectId={snippetProject}
                  />
                </ImageDropzone>
                {checksImages && imageBlock !== undefined && images.items.length > 0 ? (
                  <Alert>
                    <span className="break-words">
                      {imageBlock} Remove the images or change the destination.
                    </span>
                  </Alert>
                ) : null}
              </div>
            ) : (
              <div className="flex flex-col gap-2">
                <Textarea id={id} rows={8} disabled value={s.prompt} />
                <ImageStrip attachments={task?.attachments ?? []} label="Prompt images" />
              </div>
            )
          }
        </Field>
        {full && bound && !destination.offline ? (
          <HarnessFields
            title={<>Harness · {auto && destination.picked !== undefined ? <><HarnessLabel kind={destination.picked.harness} /> · <AutoMachineName /></> : connectionName}</>}
            config={effectiveConfig}
            caps={caps.data}
            onChange={setConfig}
            disabled={!full}
            allowReset={full}
            loading={caps.live && caps.data === undefined && (caps.isPending || caps.isFetching)}
            refreshing={caps.isFetching}
            error={caps.isFetching ? null : caps.error}
            onRetry={() => void caps.refetch()}
            stageDefault={showStageDefaults ? stageDefaults : undefined}
          />
        ) : null}
        {defaultsUnavailable ? (
          <Hint className="-mt-1.5">This workspace doesn't offer this harness's Stage defaults, so the harness default applies.</Hint>
        ) : null}
        {!showStageDefaults ? null : atStageDefaults ? (
          <Hint className="-mt-1.5">Stage defaults for this harness: model and options start here.</Hint>
        ) : (
          <div className="-mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1.5">
            <Hint>Custom for this task.</Hint>
            <Button
              small
              variant="ghost"
              onClick={() => {
                if (stageDefaults !== undefined)
                  setConfig({ ...effectiveConfig, model: stageDefaults.model, options: stageDefaults.options ?? [] });
              }}
            >
              Restore Stage defaults
            </Button>
          </div>
        )}
        {modes.length > 0 || choosesVisibility ? (
          <div className="grid gap-3.5 md:grid-cols-[auto_minmax(0,1fr)] md:gap-x-6">
            {modes.length > 0 ? (
              <FieldGroup label="Start">
                <div className="md:self-start">
                  <Segmented
                    label="Start"
                    fill
                    options={modes.map((m) => ({ ...START_OPTIONS[m], disabled: offModes.includes(m) }))}
                    value={mode}
                    onChange={(m) => set({ mode: m })}
                  />
                </div>
              </FieldGroup>
            ) : null}
            {choosesVisibility ? (
              <FieldGroup label="Visibility" hint={<span role="status">{visibilityHint(s.visibility, teamName)}</span>}>
                <div className="md:self-start">
                  <Segmented
                    label="Visibility"
                    fill
                    options={VISIBILITY_OPTIONS}
                    value={s.visibility}
                    onChange={(visibility) => set({ visibility })}
                  />
                </div>
              </FieldGroup>
            ) : null}
          </div>
        ) : null}
        {fixedVisibility === null ? null : (
          <FieldGroup label="Visibility">
            <p className="text-small break-words">{fixedVisibility}</p>
          </FieldGroup>
        )}
        {editsReview ? (
          <div className="grid gap-3.5 md:grid-cols-2">
            <Field label="Review">
              {(id) => (
                <Combobox
                  id={id}
                  value={s.review}
                  onChange={(next) => {
                    const picked = reviewChoices.find((o) => o.value === next);
                    if (picked !== undefined) set({ review: picked.value });
                  }}
                  listLabel="Review policies"
                  className="w-full"
                  options={reviewChoices}
                />
              )}
            </Field>
          </div>
        ) : null}
        {mode === "repeat" ? (
          <RepeatFields
            s={s}
            set={set}
            cron={cron}
            next={previewStale ? null : (preview.data?.next ?? null)}
            loading={preview.isFetching || (previewStale && previewInput !== null)}
            error={previewError}
          />
        ) : null}
        {task === undefined && copySource === undefined ? (
          <Field
            label={mode === "repeat" ? "Journal entry template" : "First journal entry"}
            hint={mode === "repeat" ? "Starts each spawned task's journal." : "Optional. Appended once to the new task's journal."}
          >
            {(id) => (
              <SnippetTextarea id={id} rows={3} value={s.notes} onValueChange={(notes) => set({ notes })} projectId={snippetProject} />
            )}
          </Field>
        ) : null}
        <ErrorText error={save.error} />
      </form>
    </Drawer>
  );
}

/** A repeat's timing: its zone's validity, cron and debounced preview. */
function useRepeatTiming(s: FormState) {
  const mode = s.mode;
  const tzValid = validTimeZone(s.tz);
  const cron = buildCron(s.repeat);
  const previewInput = parsePreviewKey(useDebounced(mode === "repeat" && cron !== "" && tzValid ? previewKey(cron, s.tz) : null, 300));
  const preview = useSchedulePreview(previewInput);
  const previewStale = previewInput === null || previewInput.cron !== cron || previewInput.tz !== s.tz;
  const previewError = mode === "repeat" && !previewStale && preview.isError ? errorText(preview.error) : null;
  return { tzValid, cron, previewInput, preview, previewStale, previewError };
}

type FieldsProps = { s: FormState; set: (patch: Partial<FormState>) => void };

function ZoneField({ s, set }: FieldsProps) {
  const zones = useMemo(() => timeZones(s.tz), [s.tz]);
  return (
    <Field label="Time zone">
      {(id) => (
        <Combobox
          id={id}
          value={s.tz}
          onChange={(tz) => set({ tz })}
          listLabel="Time zones"
          className="w-full font-mono"
          options={zones.map((z) => ({ value: z, label: z }))}
        />
      )}
    </Field>
  );
}

const clampInt = (text: string, max: number): number => {
  const n = Number.parseInt(text, 10);
  return Number.isNaN(n) ? 0 : Math.min(max, Math.max(0, n));
};

function RepeatFields({
  s,
  set,
  cron,
  next,
  loading,
  error,
}: FieldsProps & { cron: string; next: string[] | null; loading: boolean; error: string | null }) {
  const r = s.repeat;
  const setRepeat = (patch: Partial<RepeatSpec>) => set({ repeat: { ...r, ...patch } });
  const time = `${String(r.hour).padStart(2, "0")}:${String(r.minute).padStart(2, "0")}`;
  const setTime = (value: string) => {
    const m = /^(\d{2}):(\d{2})/.exec(value);
    if (m !== null) setRepeat({ hour: clampInt(m[1] ?? "0", 23), minute: clampInt(m[2] ?? "0", 59) });
  };
  // Switching to Cron starts from the current preset's expression.
  const setPreset = (preset: RepeatPreset) => setRepeat(preset === "cron" && r.preset !== "cron" ? { preset, cron } : { preset });

  return (
    <div className="flex flex-col gap-3">
      <FieldGroup label="Repeat">
        <div className="md:self-start">
          <Segmented label="Repeat" fill options={PRESET_OPTIONS} value={r.preset} onChange={setPreset} />
        </div>
      </FieldGroup>
      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        {r.preset === "hourly" ? (
          <Field label="Minute past the hour">
            {(id) => (
              <Input
                id={id}
                type="number"
                inputMode="numeric"
                min={0}
                max={59}
                value={r.minute}
                onChange={(e) => setRepeat({ minute: clampInt(e.target.value, 59) })}
                className="font-mono"
              />
            )}
          </Field>
        ) : null}
        {r.preset === "weekly" ? (
          <Field label="Day">
            {(id) => (
              <Combobox
                id={id}
                value={String(r.weekday)}
                onChange={(day) => setRepeat({ weekday: clampInt(day, 6) })}
                listLabel="Weekdays"
                className="w-full"
                options={WEEKDAY_ORDER.flatMap((d) => {
                  const label = WEEKDAYS[d];
                  return label === undefined ? [] : [{ value: String(d), label }];
                })}
              />
            )}
          </Field>
        ) : null}
        {r.preset === "daily" || r.preset === "weekdays" || r.preset === "weekly" ? (
          <Field label="Time">
            {(id) => <Input id={id} type="time" value={time} onChange={(e) => setTime(e.target.value)} className="font-mono" />}
          </Field>
        ) : null}
        {r.preset === "cron" ? (
          <Field label="Cron" hint="minute hour day-of-month month day-of-week">
            {(id) => (
              <Input
                id={id}
                value={r.cron}
                onChange={(e) => setRepeat({ cron: e.target.value })}
                placeholder="0 */6 * * *"
                spellCheck={false}
                autoCapitalize="off"
                autoCorrect="off"
                className="font-mono"
              />
            )}
          </Field>
        ) : null}
        <ZoneField s={s} set={set} />
      </div>
      <div className="flex flex-col gap-0.5 rounded-control border border-line bg-panel px-2.5 py-1.5 font-mono text-meta" aria-live="polite">
        {error !== null ? (
          <InlineError>{error}</InlineError>
        ) : (
          <>
            <p className="text-fg">
              {repeatSummary(r)} <span className="text-muted">· {s.tz}</span>
            </p>
            <p className="text-muted">
              {next === null || next.length === 0
                ? loading
                  ? <>next: <SkeletonLine label="checking" className="w-32" /></>
                  : "next: -"
                : `next: ${next.map((iso) => wallTime(iso, s.tz)).join(" · ")}`}
            </p>
          </>
        )}
      </div>
    </div>
  );
}
