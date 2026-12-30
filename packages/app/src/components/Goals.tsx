// Goals (ADR 0037): rows with their checklist, on the Goals page, a project's page and a goal's own page.
import { useId, useState, type FormEvent, type ReactNode } from "react";
import { useGoalWrite, useProjects } from "../api/queries.ts";
import type { DoneBy, Goal, GoalItem, Visibility } from "../api/types.ts";
import { goalProgress, itemLines, readyToFinish } from "../lib/goals.ts";
import { PRIVATE_TITLE, VISIBILITY_LABELS, createVisibility, privateWord, visibilityHint, visibilityLine } from "../lib/visibility.ts";
import { usePlatform } from "../platform/context.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { IconMore, IconPlus, IconTrash } from "./icons.tsx";
import { ProjectLabel } from "./ProjectLabel.tsx";
import { ProjectCombobox } from "./ProjectSelect.tsx";
import { RefText, subjectLinks } from "./StageLinks.tsx";
import { Button, Checkbox, ConfirmDialog, Drawer, EmptyState, ErrorText, Field, FieldGroup, IconButton, Input, Menu, MenuItem, RelTime, Row, RowList, Segmented, TextLink, Textarea, copyStatusText, cx, useCopy, useMenu } from "./ui.tsx";

/** Who ticked it, when that was an agent: a person's tick needs no note. */
const byAgent = (by: DoneBy | null) => (by === "agent" ? "by agent" : null);

/** A tick box that shows the state it is moving to while it saves. */
function Tick({ done, label, busy, disabled = false, onTick }: { done: boolean; label: string; busy: boolean; disabled?: boolean; onTick: (done: boolean) => void }) {
  return (
    <label className="hit-xy relative mt-0.5 flex">
      <Checkbox aria-label={label} checked={busy ? !done : done} disabled={busy || disabled} onChange={(e) => onTick(e.target.checked)} />
    </label>
  );
}

function ItemRow({ goal, item }: { goal: Goal; item: GoalItem }) {
  const tick = useGoalWrite();
  const change = useGoalWrite();
  const menu = useMenu();
  const [title, setTitle] = useState<string | null>(null);
  const done = item.doneAt !== null;
  const locked = goal.doneAt !== null;
  const rename = (e: FormEvent) => {
    e.preventDefault();
    const next = title?.trim() ?? "";
    if (next === "" || next === item.title) setTitle(null);
    else change.mutate((api) => api.updateGoalItem(goal.id, item.id, { title: next }), { onSuccess: () => setTitle(null) });
  };
  return (
    <li>
      <div className="flex min-h-8 items-start gap-2.5 py-1">
        <Tick done={done} label={item.title} busy={tick.isPending} disabled={locked} onTick={(next) => tick.mutate((api) => api.updateGoalItem(goal.id, item.id, { done: next }))} />
        {title === null ? (
          <span className={cx("min-w-0 flex-1 text-small wrap-anywhere", done && "text-muted line-through")}><RefText text={item.title} /></span>
        ) : (
          <form onSubmit={rename} className="flex min-w-0 flex-1 gap-2">
            <Input small autoFocus aria-label="Item title" value={title} onChange={(e) => setTitle(e.target.value)} onKeyDown={(e) => {
              if (e.key === "Escape") setTitle(null);
            }} />
            <Button small type="submit" busy={change.isPending}>Save</Button>
          </form>
        )}
        {byAgent(item.doneBy) === null ? null : <span className="shrink-0 font-mono text-meta leading-5 text-muted">{byAgent(item.doneBy)}</span>}
        {locked || title !== null ? null : (
          <>
            <IconButton small icon={IconMore} label={`Actions for ${item.title}`} title="" {...menu.triggerProps} />
            <Menu menu={menu} label="Item actions" align="right" className="w-36">
              <MenuItem onSelect={() => setTitle(item.title)}>Rename</MenuItem>
              <MenuItem danger onSelect={() => change.mutate((api) => api.deleteGoalItem(goal.id, item.id))}>Delete</MenuItem>
            </Menu>
          </>
        )}
      </div>
      <ErrorText error={tick.error ?? change.error} />
    </li>
  );
}

/** Adds items one after another: Enter saves and keeps the field for the next. */
function AddItem({ goal }: { goal: Goal }) {
  const [title, setTitle] = useState<string | null>(null);
  const add = useGoalWrite();
  if (title === null) {
    return (
      <button type="button" onClick={() => setTitle("")} className="flex min-h-8 items-center gap-2.5 text-small text-muted transition-colors duration-150 hover:text-fg">
        <IconPlus /> Add item
      </button>
    );
  }
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const next = title.trim();
    if (next !== "" && !add.isPending) add.mutate((api) => api.addGoalItems(goal.id, [next]), { onSuccess: () => setTitle((now) => (now === title ? "" : now)) });
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-1 py-1">
      <div className="flex gap-2">
        <Input small autoFocus aria-label="New item" placeholder="New item" value={title} onChange={(e) => setTitle(e.target.value)} onKeyDown={(e) => {
          if (e.key === "Escape") setTitle(null);
        }} />
        <Button small type="submit" busy={add.isPending} disabled={title.trim() === ""}>Add</Button>
        <Button small variant="ghost" onClick={() => setTitle(null)}>Close</Button>
      </div>
      <ErrorText error={add.error} />
    </form>
  );
}

/** A goal's checklist, with the offer to finish the goal once everything on it is ticked (a goal's own page has the button already). */
export function GoalItems({ goal, offerFinish = true }: { goal: Goal; offerFinish?: boolean }) {
  const finish = useGoalWrite();
  return (
    <>
      {goal.items.length === 0 ? null : <ul aria-label={`Items of ${goal.title}`}>{goal.items.map((item) => <ItemRow key={item.id} goal={goal} item={item} />)}</ul>}
      {offerFinish && readyToFinish(goal) ? (
        <div className="my-1 flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <span className="text-small text-muted">Every item is done.</span>
          <Button small busy={finish.isPending} onClick={() => finish.mutate((api) => api.updateGoal(goal.id, { done: true }))}>Finish goal</Button>
        </div>
      ) : null}
      <ErrorText error={finish.error} />
      {goal.doneAt === null ? <AddItem goal={goal} /> : null}
    </>
  );
}

/** Edit and Delete for one goal: the actions and the drawer or dialog they open. */
export function useGoalDialogs(goal: Goal, onDeleted?: () => void): { edit: () => void; remove: () => void; dialogs: ReactNode } {
  const [open, setOpen] = useState<"edit" | "delete" | null>(null);
  const remove = useGoalWrite();
  const close = () => setOpen(null);
  return {
    edit: () => setOpen("edit"),
    remove: () => {
      remove.reset();
      setOpen("delete");
    },
    dialogs: open === "edit" ? <GoalFormDrawer goal={goal} onClose={close} /> : open === "delete" ? (
      <ConfirmDialog
        title="Delete this goal?"
        subject={<span className="line-clamp-2 min-w-0 font-medium">{goal.title}</span>}
        confirmLabel="Delete goal"
        confirmIcon={IconTrash}
        busy={remove.isPending}
        error={remove.error}
        onConfirm={() => remove.mutate(async (api) => {
          await api.deleteGoal(goal.id);
          // Leave the goal's own page before the refresh finds it gone.
          onDeleted?.();
        }, { onSuccess: close })}
        onCancel={close}
      >
        <p>{goal.items.length === 0 ? "" : "Its items go with it. "}This can&apos;t be undone.</p>
      </ConfirmDialog>
    ) : null,
  };
}

/** The mono facts after a goal's title: progress, private, who finished it and when. */
export function GoalMeta({ goal }: { goal: Goal }) {
  const teams = useActiveTeam() !== null;
  const word = privateWord(goal, teams);
  const by = byAgent(goal.doneBy);
  if (word === null && goal.doneAt === null && goal.items.length === 0) return null;
  return (
    <span className="flex shrink-0 flex-wrap items-center gap-x-2 font-mono text-meta leading-5 text-muted tabular">
      {word === null ? null : <span title={PRIVATE_TITLE}>{word}</span>}
      {goal.doneAt === null ? null : <span>done {by === null ? "" : `${by} `}<RelTime at={goal.doneAt} /></span>}
      {goalProgress(goal)}
    </span>
  );
}

function GoalRow({ goal, showProject }: { goal: Goal; showProject: boolean }) {
  const { links } = usePlatform();
  const tick = useGoalWrite();
  const menu = useMenu();
  const { edit, remove, dialogs } = useGoalDialogs(goal);
  const [copied, copy] = useCopy();
  const done = goal.doneAt !== null;
  return (
    <Row>
      <div className="flex items-start gap-2.5">
        <Tick done={done} label={goal.title} busy={tick.isPending} onTick={(next) => tick.mutate((api) => api.updateGoal(goal.id, { done: next }))} />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-start gap-x-3">
            <span className={cx("min-w-0 flex-[1_1_12rem] text-body font-medium wrap-anywhere", done && "text-muted line-through")}>
              <TextLink to={`/goals/${goal.id}`}>{goal.title}</TextLink>
            </span>
            {showProject && goal.projectId !== null && goal.projectTitle !== null ? (
              <span className="min-w-0 max-w-48 text-small"><ProjectLabel projects={[{ id: goal.projectId, title: goal.projectTitle }]} /></span>
            ) : null}
            <GoalMeta goal={goal} />
          </div>
          {goal.note === "" ? null : <p className="mt-0.5 text-small wrap-anywhere whitespace-pre-wrap text-muted"><RefText text={goal.note} /></p>}
        </div>
        <span className="sr-only" aria-live="polite">{copied === "idle" ? "" : copyStatusText(copied, "")}</span>
        <IconButton small icon={IconMore} label={`Actions for ${goal.title}`} title="" {...menu.triggerProps} />
        <Menu menu={menu} label="Goal actions" align="right" className="w-40">
          {done ? null : <MenuItem onSelect={edit}>Edit</MenuItem>}
          <MenuItem onSelect={() => copy(subjectLinks({ kind: "goal", id: goal.id }, (path) => links.stageLink(path)).url)}>Copy link</MenuItem>
          <MenuItem danger onSelect={remove}>Delete</MenuItem>
        </Menu>
      </div>
      <div className="mt-1 pl-6.5">
        <GoalItems goal={goal} />
        <ErrorText error={tick.error} />
      </div>
      {dialogs}
    </Row>
  );
}

export function GoalRows({ goals, emptyText, showProject = false }: { goals: readonly Goal[]; emptyText: string; showProject?: boolean }) {
  if (goals.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return <RowList label="Goals">{goals.map((g) => <GoalRow key={g.id} goal={g} showProject={showProject} />)}</RowList>;
}

const VISIBILITY_OPTIONS = [
  { value: "team", label: VISIBILITY_LABELS.team },
  { value: "private", label: VISIBILITY_LABELS.private },
] as const;

/** Create (`projectId` prefills the project) or edit a goal. */
export function GoalFormDrawer({ goal, projectId, onClose }: { goal?: Goal; projectId?: number | null; onClose: () => void }) {
  const formId = useId();
  const team = useActiveTeam()?.team ?? null;
  const projects = useProjects("all").data?.projects ?? [];
  const [title, setTitle] = useState(goal?.title ?? "");
  const [note, setNote] = useState(goal?.note ?? "");
  const [items, setItems] = useState("");
  const [visibility, setVisibility] = useState<Visibility>("team");
  const initial = goal === undefined ? (projectId ?? null) : goal.projectId;
  const [project, setProject] = useState(initial === null ? "" : String(initial));
  // Archived projects are hidden unless the goal is already in one.
  const options = projects.filter((p) => p.archivedAt === null || String(p.id) === project);
  const save = useGoalWrite();
  const ready = title.trim() !== "";
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    const fields = { title: title.trim(), note: note.trim(), projectId: project === "" ? null : Number(project) };
    save.mutate((api) => goal === undefined
      ? api.createGoal({ ...fields, items: itemLines(items), ...createVisibility(team !== null, visibility, false) })
      : api.updateGoal(goal.id, fields), { onSuccess: onClose });
  };
  const fixed = goal === undefined ? null : visibilityLine(goal, { kind: "own" }, team?.name ?? null);
  return (
    <Drawer
      title={goal === undefined ? "New goal" : "Edit goal"}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose} className="ml-auto">Cancel</Button>
          <Button type="submit" form={formId} variant="primary" busy={save.isPending} disabled={!ready}>{goal === undefined ? "Create goal" : "Save"}</Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="flex flex-col gap-4">
        <Field label="Title">{(id) => <Input id={id} value={title} maxLength={500} onChange={(e) => setTitle(e.target.value)} placeholder="What should be true when it is done" data-autofocus />}</Field>
        <Field label="Project">{(id) => <ProjectCombobox id={id} projects={options} value={project} onChange={setProject} pinned="No project" />}</Field>
        <Field label="Note" hint="Optional.">{(id) => <Textarea id={id} rows={3} value={note} onChange={(e) => setNote(e.target.value)} />}</Field>
        {goal === undefined ? (
          <Field label="Items" hint="Optional. One per line.">{(id) => <Textarea id={id} rows={4} value={items} onChange={(e) => setItems(e.target.value)} />}</Field>
        ) : null}
        {goal === undefined && team !== null ? (
          <FieldGroup label="Visibility" hint={<span role="status">{visibilityHint(visibility, team.name)}</span>}>
            <div className="md:self-start"><Segmented label="Visibility" fill options={VISIBILITY_OPTIONS} value={visibility} onChange={setVisibility} /></div>
          </FieldGroup>
        ) : null}
        {fixed === null ? null : <FieldGroup label="Visibility"><p className="text-small break-words">{fixed}</p></FieldGroup>}
        <ErrorText error={save.error} />
      </form>
    </Drawer>
  );
}
