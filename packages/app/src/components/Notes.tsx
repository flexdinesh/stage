// Notes (ADR 0043): rows on the Notes and project pages, one note's text with tickable steps, its editor, and the open
// steps on a task and the Dashboard.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Suspense, lazy, useCallback, useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { Link, useBlocker, useNavigate } from "react-router";
import { ApiError } from "../api/client.ts";
import { keys, useNote, useNoteWrite, useProjects, useTasks, useTickNote } from "../api/queries.ts";
import type { Note, NoteSummary, Visibility } from "../api/types.ts";
import { allTicked, continueList, firstLine, makeChecklistItem, newSteps, nextStep, noteMarkdown, noteProgress, parseStepsFold, toggleStepsFold, type TextEdit } from "../lib/notes.ts";
import { paletteHits } from "../lib/palette.ts";
import { PRIVATE_TITLE, VISIBILITY_LABELS, createVisibility, privateWord, visibilityHint } from "../lib/visibility.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { IconArchive, IconCheck, IconCopy, IconMore, IconPencil, IconPin, IconPlay, IconPlus, IconTrash } from "./icons.tsx";
import { ProjectLabel } from "./ProjectLabel.tsx";
import { ProjectCombobox } from "./ProjectSelect.tsx";
import { CopyLinkItem, subjectLinks } from "./StageLinks.tsx";
import { TaskFormModal } from "./TaskForm.tsx";
import { GroupPanel } from "./TaskGroups.tsx";
import {
  Alert, Button, Checkbox, Chip, Combobox, ConfirmDialog, DisclosureButton, EmptyState, ErrorText, Field, FieldGroup, IconButton, Input, Menu, MenuItem, MenuSeparator, Panel,
  PhoneActionBar, PhoneMenuItem, PhonePageMenu, RelTime, RowList, Segmented, Skeleton, SkeletonBar, TextLink, Textarea, activeRowClass, copyStatusText, cx,
  rowHoverClass, rowLiftClass, rowRuleClass, rowTargetClass, useCopy, useMenu, type ComboboxOption,
} from "./ui.tsx";

const markdown = () => import("./ReplyMarkdown.tsx");
const NoteMarkdown = lazy(async () => ({ default: (await markdown()).NoteMarkdown }));
const InlineMarkdown = lazy(async () => ({ default: (await markdown()).InlineMarkdown }));

const usePrivateWord = (n: NoteSummary): string | null => privateWord(n, useActiveTeam() !== null);

const dot = <span aria-hidden>·</span>;

// ---- Rows ----

/** One note in a list: its title, then the project, what is left and when it changed. `search` keeps the list's filter. */
function NoteRow({ note, selected, showProject, search }: { note: NoteSummary; selected: boolean; showProject: boolean; search: string }) {
  const word = usePrivateWord(note);
  const facts = [
    showProject && note.projectId !== null && note.projectTitle !== null
      ? <span key="project" className="min-w-0"><ProjectLabel projects={[{ id: note.projectId, title: note.projectTitle }]} link={false} /></span> : null,
    noteProgress(note) === null ? null : <span key="left" className="shrink-0">{noteProgress(note)}</span>,
    word === null ? null : <span key="private" title={PRIVATE_TITLE} className="shrink-0">{word}</span>,
  ].filter((fact) => fact !== null);
  return (
    <li className={rowRuleClass}>
      <Link
        to={{ pathname: `/notes/${note.id}`, search }}
        aria-current={selected ? "page" : undefined}
        className={cx("block w-full px-3 py-row transition-colors duration-150 focus-visible:-outline-offset-2", selected ? activeRowClass : "hover:bg-row-hover active:bg-row-hover")}
      >
        <span className="flex items-start gap-2">
          <span className="min-w-0 flex-1 text-body font-medium wrap-anywhere">{note.title}</span>
          {note.pinned ? <span className="mt-1 shrink-0 text-muted"><IconPin size={12} label="Pinned" /></span> : null}
        </span>
        <span className="mt-0.5 flex min-w-0 items-center gap-x-1.5 font-mono text-meta text-muted tabular">
          {facts.flatMap((fact, i) => (i === 0 ? [fact] : [<span key={`dot-${i}`}>{dot}</span>, fact]))}
          <RelTime at={note.updatedAt} className="ml-auto shrink-0 pl-1.5" />
        </span>
      </Link>
    </li>
  );
}

export function NoteRows({ notes, emptyText, selected = null, showProject = false, search = "" }: { notes: readonly NoteSummary[]; emptyText: string; selected?: number | null; showProject?: boolean; search?: string }) {
  if (notes.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return <RowList label="Notes">{notes.map((n) => <NoteRow key={n.id} note={n} selected={n.id === selected} showProject={showProject} search={search} />)}</RowList>;
}

/** The first row of the open list: a title and Enter make a note, one after another. */
export function QuickAddNote({ projectId, onAdded }: { projectId: number | null; onAdded: (note: Note) => void }) {
  const api = useApi();
  const qc = useQueryClient();
  const [title, setTitle] = useState("");
  const add = useMutation({
    mutationFn: (text: string) => api.createNote({ title: text, projectId }),
    onSuccess: (note, text) => {
      setTitle((now) => (now.trim() === text ? "" : now));
      void qc.invalidateQueries({ queryKey: keys.notes });
      onAdded(note);
    },
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (title.trim() !== "" && !add.isPending) add.mutate(title.trim());
  };
  return (
    <form onSubmit={submit} className="border-b border-line px-3 focus-within:bg-row-hover">
      <label className="flex items-center gap-2 text-muted focus-within:text-fg">
        <IconPlus size={14} />
        <input
          aria-label="New note"
          placeholder="Add a note, press Enter"
          value={title}
          maxLength={500}
          enterKeyHint="done"
          onChange={(e) => setTitle(e.target.value)}
          className="h-10 min-w-0 flex-1 bg-transparent text-input text-fg outline-none placeholder:text-muted"
        />
      </label>
      {add.error === null ? null : <div className="pb-2"><ErrorText error={add.error} /></div>}
    </form>
  );
}

// ---- One note ----

/** Why a tick did not save. The text reloads with it, so the next tick goes to the right line. */
function TickError({ error }: { error: unknown }) {
  if (error instanceof ApiError && error.code === "note_changed") return <Alert tone="plain" className="mt-3">This note changed just now, so that tick was not saved. Check it and tick again.</Alert>;
  return <ErrorText error={error} />;
}

/** The note's text; its boxes tick in place. */
export function NoteText({ note }: { note: Note }) {
  const tick = useTickNote(note.id);
  return (
    <>
      <Suspense fallback={<p className="text-body whitespace-pre-wrap wrap-anywhere">{note.body}</p>}>
        <NoteMarkdown body={note.body} items={note.items} onTick={(n, done) => tick.mutate({ n, done, revision: note.revision })} />
      </Suspense>
      <TickError error={tick.error} />
    </>
  );
}

const TaskTag = ({ id, title }: { id: number; title: string | null }) => (
  <Link to={`/tasks/${id}`} className="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-mark border border-line px-1.5 text-fg transition-colors duration-150 hover:bg-panel">
    <span className="text-muted">#{id}</span>
    {title === null ? null : <span className="truncate font-sans">{title}</span>}
  </Link>
);

function NoteFacts({ note }: { note: Note }) {
  const word = usePrivateWord(note);
  return (
    <div className="mt-1.5 flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 font-mono text-meta text-muted tabular">
      {note.projectId === null || note.projectTitle === null ? <span>no project</span> : <span className="min-w-0"><ProjectLabel projects={[{ id: note.projectId, title: note.projectTitle }]} /></span>}
      {note.taskId === null ? null : <TaskTag id={note.taskId} title={note.taskTitle} />}
      {noteProgress(note) === null ? null : <>{dot}<span>{noteProgress(note)}</span></>}
      {word === null ? null : <>{dot}<span title={PRIVATE_TITLE}>{word}</span></>}
      {dot}
      <span>edited {note.updatedBy === "agent" ? "by agent " : ""}<RelTime at={note.updatedAt} /></span>
      {note.archivedAt === null ? null : <Chip tone="idle">archived</Chip>}
    </div>
  );
}

/** A note's page body: on laptop the pane beside the list, on the phone a page of its own. */
export function NoteView({ note }: { note: Note }) {
  const { links } = usePlatform();
  const navigate = useNavigate();
  const write = useNoteWrite();
  const remove = useNoteWrite();
  const menu = useMenu();
  const [editing, setEditing] = useState(false);
  const [open, setOpen] = useState<"task" | "delete" | null>(null);
  const [copied, copy] = useCopy();
  const archived = note.archivedAt !== null;
  const update = (body: { pinned?: boolean; archived?: boolean }) => write.mutate((api) => api.updateNote(note.id, body));
  const askDelete = () => {
    remove.reset();
    setOpen("delete");
  };
  if (editing) return <NoteEditor note={note} onDone={() => setEditing(false)} />;
  return (
    <section aria-label={note.title} className="page-panel min-w-0 overflow-clip rounded-panel border border-line bg-surface max-lg:border-y-0 max-lg:bg-transparent">
      <div className="flex items-start gap-2 px-4 pt-4 max-lg:px-3 max-lg:pt-0">
        <div className="min-w-0 flex-1">
          <h2 className="text-headline leading-tight font-bold tracking-[-0.02em] text-balance wrap-anywhere lg:text-[20px]">{note.title}</h2>
          <NoteFacts note={note} />
        </div>
        <div className="flex shrink-0 items-center gap-1.5 max-lg:hidden">
          <span className="font-mono text-meta text-muted" aria-live="polite">{copied === "idle" ? "" : copyStatusText(copied, "")}</span>
          <Button onClick={() => setEditing(true)}><IconPencil size={14} /> Edit</Button>
          <IconButton icon={IconMore} label="Note actions" {...menu.triggerProps} />
          <Menu menu={menu} label="Note actions" align="right" className="w-48">
            <MenuItem onSelect={() => update({ pinned: !note.pinned })}>{note.pinned ? "Unpin" : "Pin"}</MenuItem>
            <MenuItem onSelect={() => setOpen("task")}>Create task…</MenuItem>
            <MenuItem onSelect={() => copy(subjectLinks({ kind: "note", id: note.id }, (path) => links.stageLink(path)).url)}>Copy link</MenuItem>
            <MenuItem onSelect={() => copy(noteMarkdown(note))}>Copy markdown</MenuItem>
            <MenuSeparator />
            <MenuItem onSelect={() => update({ archived: !archived })}>{archived ? "Restore" : "Archive"}</MenuItem>
            <MenuItem danger onSelect={askDelete}>Delete…</MenuItem>
          </Menu>
        </div>
      </div>
      <PhonePageMenu label="Note actions">
        {(close) => (
          <>
            <PhoneMenuItem icon={IconPin} close={close} onSelect={() => update({ pinned: !note.pinned })}>{note.pinned ? "Unpin" : "Pin"}</PhoneMenuItem>
            <CopyLinkItem subject={{ kind: "note", id: note.id }} />
            <PhoneMenuItem icon={copied === "copied" ? IconCheck : IconCopy} onSelect={() => copy(noteMarkdown(note))}>
              <span aria-live="polite">{copyStatusText(copied, "Copy markdown")}</span>
            </PhoneMenuItem>
            <PhoneMenuItem icon={IconArchive} close={close} onSelect={() => update({ archived: !archived })}>{archived ? "Restore" : "Archive"}</PhoneMenuItem>
            <PhoneMenuItem icon={IconTrash} danger close={close} onSelect={askDelete}>Delete</PhoneMenuItem>
          </>
        )}
      </PhonePageMenu>
      <div className="px-4 pt-4 pb-5 max-lg:px-3">
        {note.body === "" ? (
          <button type="button" onClick={() => setEditing(true)} className="min-h-8 text-small text-muted transition-colors duration-150 hover:text-fg">Add details or a checklist</button>
        ) : <NoteText note={note} />}
        {allTicked(note) && !archived ? (
          <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-line pt-3">
            <span className="text-small text-muted">Everything is ticked.</span>
            <Button small busy={write.isPending} onClick={() => update({ archived: true })}>Archive note</Button>
          </div>
        ) : null}
        <ErrorText error={write.error} />
      </div>
      <div className="contents lg:hidden">
        <PhoneActionBar className="lg:hidden">
          <Button onClick={() => setOpen("task")}><IconPlay size={14} /> Create task</Button>
          <Button variant="primary" onClick={() => setEditing(true)}><IconPencil size={14} /> Edit</Button>
        </PhoneActionBar>
      </div>
      {open === "task" ? (
        <TaskFormModal
          {...(note.projectId === null ? {} : { defaultProjectId: note.projectId })}
          defaultText={{ title: note.title, prompt: note.body }}
          onClose={() => setOpen(null)}
          onSaved={(saved) => void navigate(saved.kind === "task" ? `/tasks/${saved.task.id}` : `/schedules/${saved.schedule.id}`)}
        />
      ) : open === "delete" ? (
        <ConfirmDialog
          title="Delete this note?"
          subject={<span className="line-clamp-2 min-w-0 font-medium">{note.title}</span>}
          confirmLabel="Delete note"
          confirmIcon={IconTrash}
          busy={remove.isPending}
          error={remove.error}
          onConfirm={() => remove.mutate(async (api) => {
            await api.deleteNote(note.id);
            // Leave the note's own page before the refresh finds it gone.
            await navigate("/notes", { replace: true });
          })}
          onCancel={() => setOpen(null)}
        >
          <p>This can&apos;t be undone. Archive it to keep its text.</p>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}

// ---- Editor ----

/** Type-to-filter task picker; `current` stays listed when the task list lacks it. */
function TaskCombobox({ id, value, current, onChange }: { id: string; value: string; current: { id: number; title: string } | null; onChange: (value: string) => void }) {
  const { data } = useTasks({ finished: "all" }, { live: false });
  const tasks = data?.tasks;
  const options = useCallback((query: string): ComboboxOption[] => {
    const all: { id: number; title: string }[] = [...(tasks ?? [])];
    if (current !== null && !all.some((t) => t.id === current.id)) all.unshift(current);
    const hits = query.trim() === "" ? all.slice(0, 50) : paletteHits(all, query, 50).map((hit) => hit.item);
    // The chosen task names the closed control, so it is always an option.
    const chosen = all.find((t) => String(t.id) === value);
    if (query.trim() === "" && chosen !== undefined && !hits.includes(chosen)) hits.unshift(chosen);
    return hits.map((t) => ({ value: String(t.id), label: t.title, tag: `#${t.id}` }));
  }, [tasks, current, value]);
  return <Combobox id={id} value={value} onChange={onChange} options={options} pinned={[{ value: "", label: "No linked task" }]} searchable showTag listLabel="Tasks" emptyText="No matching tasks" />;
}

const VISIBILITY_OPTIONS = [
  { value: "team", label: VISIBILITY_LABELS.team },
  { value: "private", label: VISIBILITY_LABELS.private },
] as const;

interface Draft {
  title: string;
  body: string;
  project: string;
  task: string;
}

const idText = (id: number | null) => (id === null ? "" : String(id));
const idOf = (text: string) => (text === "" ? null : Number(text));
const draftOf = (n: Pick<Note, "title" | "body" | "projectId" | "taskId">): Draft => ({ title: n.title, body: n.body, project: idText(n.projectId), task: idText(n.taskId) });
const sameDraft = (a: Draft, b: Draft) => a.title === b.title && a.body === b.body && a.project === b.project && a.task === b.task;

/** The editor: plain markdown, saved only by Save. Without `note` it makes one, starting from `start`. */
export function NoteEditor({ note, start, onDone }: { note?: Note; start?: { projectId: number | null; taskId: number | null }; onDone: (saved?: Note) => void }) {
  const api = useApi();
  const qc = useQueryClient();
  const team = useActiveTeam()?.team ?? null;
  const projects = useProjects("all").data?.projects ?? [];
  // The note as it was opened (or last reloaded): a save names its revision, whatever a refresh brings meanwhile.
  const [base, setBase] = useState(note);
  const [initial, setInitial] = useState<Draft>(() => draftOf(note ?? { title: "", body: "", projectId: start?.projectId ?? null, taskId: start?.taskId ?? null }));
  const [draft, setDraft] = useState(initial);
  const [visibility, setVisibility] = useState<Visibility>("team");
  const [asking, setAsking] = useState(false);
  const area = useRef<HTMLTextAreaElement>(null);
  // Set once saved or discarded: the page may change without asking.
  const settled = useRef(false);
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }));
  const dirty = !sameDraft(draft, initial);
  const ready = draft.title.trim() !== "";
  const done = (saved?: Note) => {
    settled.current = true;
    onDone(saved);
  };
  const save = useMutation({
    mutationFn: async ({ over }: { over: boolean }) => {
      const fields = { title: draft.title.trim(), body: draft.body, projectId: idOf(draft.project), taskId: idOf(draft.task) };
      if (base === undefined) return api.createNote({ ...fields, ...createVisibility(team !== null, visibility, false) });
      const { revision } = over ? await api.note(base.id) : base;
      return api.updateNote(base.id, { ...fields, revision });
    },
    onSuccess: (saved) => {
      qc.setQueryData([...keys.notes, saved.id], saved);
      void qc.invalidateQueries({ queryKey: keys.notes });
      done(saved);
    },
  });
  const reload = useMutation({
    mutationFn: (id: number) => api.note(id),
    onSuccess: (latest) => {
      setBase(latest);
      setInitial(draftOf(latest));
      setDraft(draftOf(latest));
      save.reset();
    },
  });
  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && !settled.current && currentLocation.pathname !== nextLocation.pathname);
  const conflict = save.error instanceof ApiError && save.error.code === "note_changed";
  const submit = () => {
    if (ready && !save.isPending) save.mutate({ over: false });
  };
  const edit = (next: TextEdit) => {
    flushSync(() => set({ body: next.text }));
    area.current?.focus();
    area.current?.setSelectionRange(next.caret, next.caret);
  };
  const onTextKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const { selectionStart, selectionEnd } = e.currentTarget;
    if (e.key !== "Enter" || e.shiftKey || e.ctrlKey || e.metaKey || e.nativeEvent.isComposing || selectionStart !== selectionEnd) return;
    const next = continueList(draft.body, selectionStart);
    if (next === null) return;
    e.preventDefault();
    edit(next);
  };
  const discard = () => {
    settled.current = true;
    if (blocker.state === "blocked") blocker.proceed();
    else onDone();
  };
  return (
    <form
      aria-label={note === undefined ? "New note" : "Edit note"}
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
          e.preventDefault();
          submit();
        }
      }}
      className="page-panel min-w-0 rounded-panel border border-line bg-surface max-lg:border-y-0 max-lg:bg-transparent"
    >
      <div className="flex flex-col gap-3.5 p-4 max-lg:px-3 max-lg:pt-0">
        <Field label="Title">{(id) => <Input id={id} value={draft.title} maxLength={500} autoFocus={note === undefined} onChange={(e) => set({ title: e.target.value })} className="font-semibold" />}</Field>
        <div className="grid gap-3.5 md:grid-cols-2">
          <Field label="Project">{(id) => <ProjectCombobox id={id} projects={projects.filter((p) => p.archivedAt === null || String(p.id) === draft.project)} value={draft.project} onChange={(project) => set({ project })} pinned="No project" />}</Field>
          <Field label="Linked task">
            {(id) => <TaskCombobox id={id} value={draft.task} current={base?.taskId == null ? null : { id: base.taskId, title: base.taskTitle ?? "" }} onChange={(task) => set({ task })} />}
          </Field>
        </div>
        <Field label="Note" hint={<>Markdown. A line like <code className="font-mono">- [ ] step</code> is a box to tick.<span className="max-lg:hidden"> Ctrl Enter saves.</span></>}>
          {(id) => <Textarea id={id} ref={area} rows={12} value={draft.body} onChange={(e) => set({ body: e.target.value })} onKeyDown={onTextKey} />}
        </Field>
        {note === undefined && team !== null ? (
          <FieldGroup label="Visibility" hint={<span role="status">{visibilityHint(visibility, team.name)}</span>}>
            <div className="md:self-start"><Segmented label="Visibility" fill options={VISIBILITY_OPTIONS} value={visibility} onChange={setVisibility} /></div>
          </FieldGroup>
        ) : null}
        {conflict && base !== undefined ? (
          <Alert
            tone="need"
            stackActionsOnPhone
            actions={
              <>
                <Button small busy={reload.isPending} onClick={() => reload.mutate(base.id)}>Discard mine</Button>
                <Button small variant="primary" busy={save.isPending} onClick={() => save.mutate({ over: true })}>Save mine</Button>
              </>
            }
          >
            This note changed while you edited it. Saving yours replaces that change.
          </Alert>
        ) : <ErrorText error={save.error} />}
        <ErrorText error={reload.error} />
        <div className="flex flex-wrap items-center gap-2">
          <Button small onClick={() => edit(makeChecklistItem(draft.body, area.current?.selectionStart ?? draft.body.length))}><IconCheck size={12} /> Checklist item</Button>
          <PhoneActionBar>
            <Button className="lg:ml-auto" onClick={() => (dirty ? setAsking(true) : done())}>Cancel</Button>
            <Button type="submit" variant="primary" busy={save.isPending} disabled={!ready}>{note === undefined ? "Create note" : "Save"}</Button>
          </PhoneActionBar>
        </div>
      </div>
      {asking || blocker.state === "blocked" ? (
        <ConfirmDialog
          title="Discard your changes?"
          confirmLabel="Discard"
          cancelLabel="Keep editing"
          onConfirm={discard}
          onCancel={() => {
            setAsking(false);
            if (blocker.state === "blocked") blocker.reset();
          }}
        >
          <p>What you wrote in this note is not saved.</p>
        </ConfirmDialog>
      ) : null}
    </form>
  );
}

// ---- On a task and the Dashboard ----

/** Which of a panel's notes are open. Every note starts folded, and folds again once the page is left. */
function useNoteFolds(notes: readonly NoteSummary[]) {
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set());
  const allOpen = notes.every((n) => open.has(n.id));
  return {
    isOpen: (id: number) => open.has(id),
    toggle: (id: number) => setOpen((was) => {
      const next = new Set(was);
      if (!next.delete(id)) next.add(id);
      return next;
    }),
    close: () => setOpen(new Set()),
    foldAll: notes.length < 2 ? null : (
      <Button variant="ghost" small onClick={() => setOpen(new Set(allOpen ? [] : notes.map((n) => n.id)))}>{allOpen ? "Collapse all" : "Expand all"}</Button>
    ),
  };
}

/** Steps added since the Dashboard's section was folded. */
const NewSteps = ({ count }: { count: number }) => <span className="text-fg">{count} new</span>;

/**
 * A note that opens in place. Folded: its title, what is left (after `place`, where the row has room) and `preview` under
 * it. The body stays mounted, so a tick on its way survives a fold.
 */
function NoteFold({ note, fresh = 0, open, onToggle, place = null, preview, children }: { note: NoteSummary; fresh?: number; open: boolean; onToggle: () => void; place?: ReactNode; preview: ReactNode; children: ReactNode }) {
  const bodyId = useId();
  return (
    <li className={rowRuleClass}>
      <div className={cx("relative px-3 py-row text-body", rowHoverClass)}>
        <div className="flex items-start gap-3">
          <h3 className="min-w-0 flex-1 font-medium">
            <DisclosureButton
              open={open}
              aria-controls={bodyId}
              onClick={onToggle}
              data-row-target=""
              className={cx(rowTargetClass, "max-w-full items-start! text-left *:first:h-lh *:first:items-center")}
            >
              <span className="min-w-0 wrap-anywhere">{note.title}</span>
            </DisclosureButton>
          </h3>
          {noteProgress(note) === null ? null : <span className="flex h-lh shrink-0 items-center font-mono text-muted tabular">{open || place === null ? null : <span className="text-meta whitespace-pre max-md:hidden">{place} · </span>}<span className="text-meta">{fresh === 0 ? null : <><NewSteps count={fresh} /> · </>}{noteProgress(note)}</span></span>}
        </div>
        {open || preview === null ? null : <div className="min-w-0 pl-4.5 text-small text-muted">{preview}</div>}
      </div>
      <div id={bodyId} hidden={!open} className="pr-3 pb-2.5 pl-7.5">
        {children}
        <TextLink to={`/notes/${note.id}`} variant="rest" className="hit-y mt-1 inline-block text-small text-muted hover:text-fg">Open note</TextLink>
      </div>
    </li>
  );
}

/** The one line a folded note shows: its next step, or the start of its text. */
function PreviewLine({ text, next = false }: { text: string; next?: boolean }) {
  return <span className="block truncate">{next ? "Next: " : null}<Suspense fallback={text}><InlineMarkdown text={text} links={false} /></Suspense></span>;
}

/** A task's note; opened, it shows in full. */
function TaskNote({ summary, open, onToggle }: { summary: NoteSummary; open: boolean; onToggle: () => void }) {
  const note = useNote(summary.id);
  const step = nextStep(summary);
  const line = summary.items.length > 0 || note.data === undefined ? null : firstLine(note.data.body);
  return (
    <NoteFold note={summary} open={open} onToggle={onToggle} preview={step !== null ? <PreviewLine next text={step} /> : line === null ? null : <PreviewLine text={line} />}>
      {note.data === undefined ? note.error === null ? <Skeleton label="Loading note"><SkeletonBar className="h-3 w-2/3" /></Skeleton> : <ErrorText error={note.error} /> : note.data.body === "" ? null : <NoteText note={note.data} />}
    </NoteFold>
  );
}

/** The open notes linked to a task. */
export function TaskNotesPanel({ notes, action }: { notes: readonly NoteSummary[]; action: ReactNode }) {
  const folds = useNoteFolds(notes);
  if (notes.length === 0) return null;
  return (
    <Panel title="Notes" meta={<span className="tabular">{notes.length}</span>} actions={<>{folds.foldAll}{action}</>} flush>
      <RowList label="Notes on this task">{notes.map((n) => <TaskNote key={n.id} summary={n} open={folds.isOpen(n.id)} onToggle={() => folds.toggle(n.id)} />)}</RowList>
    </Panel>
  );
}

const stepKey = (note: NoteSummary, text: string) => `${note.id}:${text}`;

/** How long a step ticked on a folded note stays before the next one takes its line. */
const TICKED_MS = 3000;

/**
 * A folded note's step, ticked in place: the one just ticked while it lingers (its box, or Undo, unticks it), else the
 * first open one. The last step of a note stays. Phone: Undo sits at the end of the `lineAbove` (the project's), so a
 * tick never rewraps the step.
 */
function NextStep({ note, lineAbove, onTick }: { note: NoteSummary; lineAbove: boolean; onTick: (n: number, text: string, done: boolean) => void }) {
  const [last, setLast] = useState<string | null>(null);
  const open = note.items.find((it) => !it.done);
  const step = note.items.find((it) => it.done && it.text === last) ?? open;
  const moves = step?.done === true && open !== undefined;
  useEffect(() => {
    if (!moves) return;
    const timer = setTimeout(() => setLast(null), TICKED_MS);
    return () => clearTimeout(timer);
  }, [moves]);
  if (step === undefined) return null;
  return (
    // Phone: the label's ::after makes the line a 44px target without spacing the rows apart.
    <label className={cx("inline-flex max-w-full cursor-pointer items-start gap-2 py-0.5 max-md:after:absolute max-md:after:inset-x-0 max-md:after:-inset-y-2.5", lineAbove && step.done && "max-md:w-full", rowLiftClass)}>
      <span className="flex h-lh shrink-0 items-center">
        <Checkbox
          checked={step.done}
          onChange={(e) => {
            setLast(e.target.checked ? step.text : null);
            onTick(step.n, step.text, e.target.checked);
          }}
        />
      </span>
      <span className={cx("line-clamp-2 min-w-0 wrap-anywhere", step.done ? "text-muted" : "text-fg")}>
        <Suspense fallback={step.text}><InlineMarkdown text={step.text} links={false} /></Suspense>
      </span>
      {step.done ? <span aria-hidden className={cx("shrink-0 font-medium text-fg underline underline-offset-2", lineAbove && "max-md:absolute max-md:right-0 max-md:bottom-full")}>Undo</span> : null}
    </label>
  );
}

function StepsRow({ note, fresh, open, onToggle, ticked, onTicked }: { note: NoteSummary; fresh: number; open: boolean; onToggle: () => void; ticked: ReadonlySet<string>; onTicked: (note: NoteSummary, text: string) => void }) {
  const tick = useTickNote(note.id);
  const steps = note.items.filter((it) => !it.done || ticked.has(stepKey(note, it.text)));
  const project = note.projectId === null || note.projectTitle === null ? null : [{ id: note.projectId, title: note.projectTitle }];
  const place = project === null ? null : <ProjectLabel projects={project} link={false} />;
  const onTick = (n: number, text: string, done: boolean) => {
    onTicked(note, text);
    tick.mutate({ n, done, revision: note.revision });
  };
  return (
    <NoteFold
      note={note}
      fresh={fresh}
      open={open}
      onToggle={onToggle}
      place={place}
      preview={
        <>
          {place === null ? null : <div className="font-mono text-meta md:hidden">{place}</div>}
          <NextStep note={note} lineAbove={place !== null} onTick={onTick} />
          <TickError error={tick.error} />
        </>
      }
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 font-mono text-meta text-muted">
        {project === null ? null : <span className="min-w-0"><ProjectLabel projects={project} /></span>}
        {note.taskId === null ? null : <TaskTag id={note.taskId} title={note.taskTitle} />}
      </div>
      <ul aria-label={`Steps of ${note.title}`} className="mt-0.5">
        {steps.map((it) => (
          <li key={it.n}>
            <label className="flex min-h-8 cursor-pointer items-start gap-2.5 py-1.5 max-md:min-h-11 max-md:py-3">
              <Checkbox
                className="mt-0.5"
                checked={it.done}
                onChange={(e) => onTick(it.n, it.text, e.target.checked)}
              />
              <span className={cx("min-w-0 text-small wrap-anywhere", it.done && "text-muted")}>
                <Suspense fallback={it.text}><InlineMarkdown text={it.text} /></Suspense>
              </span>
            </label>
          </li>
        ))}
      </ul>
      <TickError error={tick.error} />
    </NoteFold>
  );
}

const STEPS_FOLD_KEY = "stage-dashboard-steps";
const STEPS_GROUP = { title: "Steps for you", tone: "idle" } as const;

/**
 * Manual steps left on task notes, a Dashboard group that folds as the rest do. `all` is the same list before the project
 * scope. A step ticked here stays, muted, until the page is left, so a wrong tick is easy to undo.
 */
export function StepsForYou({ notes, all }: { notes: readonly NoteSummary[]; all: readonly NoteSummary[] }) {
  const { storage } = usePlatform();
  const [fold, setFold] = useState(() => parseStepsFold(storage.get(STEPS_FOLD_KEY)));
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());
  const [kept, setKept] = useState<readonly NoteSummary[]>([]);
  // A finished note leaves the unticked list; the last one seen here stands in for it.
  const finished = kept.filter((k) => !notes.some((n) => n.id === k.id));
  const latest = notes.filter((n) => kept.some((k) => k.id === n.id));
  if (latest.some((n) => kept.find((k) => k.id === n.id) !== n)) setKept(kept.map((k) => latest.find((n) => n.id === k.id) ?? k));
  // The list comes newest change first, and a tick is a change: rows hold their place, so the next tick lands where it was aimed.
  const [order, setOrder] = useState<readonly number[]>([]);
  const listed = [...notes, ...finished];
  const added = listed.filter((n) => !order.includes(n.id));
  if (added.length > 0) setOrder([...order, ...added.map((n) => n.id)]);
  const shown = [...listed.filter((n) => order.includes(n.id)).toSorted((a, b) => order.indexOf(a.id) - order.indexOf(b.id)), ...added];
  const folds = useNoteFolds(shown);
  if (shown.length === 0) return null;
  const left = notes.reduce((sum, n) => sum + n.unticked, 0);
  const gained = shown.reduce((sum, n) => sum + newSteps(fold, n), 0);
  const toggle = () => {
    const next = toggleStepsFold(fold, all);
    setFold(next);
    storage.set(STEPS_FOLD_KEY, JSON.stringify(next));
    if (next.folded) folds.close();
  };
  return (
    <GroupPanel
      info={STEPS_GROUP}
      count={left}
      unit={left === 1 ? "step" : "steps"}
      meta={fold.folded && gained > 0 ? <NewSteps count={gained} /> : undefined}
      collapsed={fold.folded}
      onToggle={toggle}
    >
      <RowList label="Steps for you">
        {shown.map((n) => (
          <StepsRow
            key={n.id}
            note={n}
            fresh={newSteps(fold, n)}
            open={folds.isOpen(n.id)}
            onToggle={() => folds.toggle(n.id)}
            ticked={ticked}
            onTicked={(note, text) => {
              setTicked((was) => new Set(was).add(stepKey(note, text)));
              setKept((was) => (was.some((k) => k.id === note.id) ? was : [...was, note]));
            }}
          />
        ))}
      </RowList>
    </GroupPanel>
  );
}
