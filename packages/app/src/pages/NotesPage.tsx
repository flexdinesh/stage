import { useState } from "react";
import { useLocation, useMatch, useNavigate, useParams, useSearchParams } from "react-router";
import { isNotFound, useNote, useNotes } from "../api/queries.ts";
import type { Note, NoteStatus } from "../api/types.ts";
import { IconPlus, IconSearch } from "../components/icons.tsx";
import { NoteEditor, NoteRows, NoteView, QuickAddNote } from "../components/Notes.tsx";
import { useScope } from "../components/Scope.tsx";
import { Button, Input, PageHeader, Panel, QueryState, Segmented, SkeletonLine, cx } from "../components/ui.tsx";
import { useDebounced } from "../lib/debounced.ts";
import { NEW_NOTE_PATH } from "../lib/notes.ts";
import { useIdParam, useSearchParam } from "../lib/params.ts";
import { NotFoundPage, RecordNotFound } from "./NotFoundPage.tsx";

const VIEWS: { value: Exclude<NoteStatus, "all">; label: string }[] = [
  { value: "open", label: "Open" },
  { value: "archived", label: "Archived" },
];

const onLaptop = () => window.matchMedia("(min-width: 1024px)").matches;

/** A positive integer search param, else null. */
function idParam(params: URLSearchParams, key: string): number | null {
  const n = Number(params.get(key));
  return Number.isInteger(n) && n > 0 ? n : null;
}

/** The notes list beside the open note; on the phone each is a page of its own. Serves /notes, /notes/new and /notes/:id. */
export function NotesPage() {
  const id = useIdParam();
  const { id: named } = useParams();
  return named !== undefined && id === null ? <NotFoundPage /> : <Notes id={id} />;
}

function Notes({ id }: { id: number | null }) {
  const scope = useScope();
  const navigate = useNavigate();
  const { key } = useLocation();
  const creating = useMatch(NEW_NOTE_PATH) !== null;
  const [params] = useSearchParams();
  const [status, setStatus] = useSearchParam("status", ["open", "archived"], "open");
  const [query, setQuery] = useState("");
  const q = useDebounced(query.trim(), 200);
  const notes = useNotes({ status, ...scope.query, ...(q === "" ? {} : { q }) });
  const note = useNote(id);
  const list = notes.data?.notes ?? [];
  const count = notes.data === undefined ? undefined : list.length;
  // The list's own filter; a new note's project and task stay behind.
  const listSearch = status === "open" ? "" : `?status=${status}`;
  const open = (saved: Note, replace: boolean) => void navigate({ pathname: `/notes/${saved.id}`, search: listSearch }, { replace });
  const where = scope.project === null ? "" : " in this project";
  const empty = q !== "" ? `No notes match${where}.`
    : status === "archived" ? `Nothing archived${where}.`
    : scope.project !== null ? "No notes in this project." : "No notes yet. Keep ideas for later here. Agents add the steps only you can do.";
  const detail = id !== null || creating;

  if (id !== null && isNotFound(note.error)) {
    return <RecordNotFound title="Note not found" meta={`note ${id}`} text="This note was deleted, or you can't see it." back={{ to: "/notes", label: "Back to notes" }} />;
  }
  return (
    <>
      <PageHeader
        title="Notes"
        projectTitle={scope.project?.title}
        tabRoot
        {...(creating ? { name: "New note" } : note.data === undefined ? {} : { name: note.data.title })}
        meta={count === undefined ? <SkeletonLine /> : `${count} ${status === "archived" ? "archived " : ""}note${count === 1 ? "" : "s"}`}
        actions={<Button variant="primary" onClick={() => void navigate({ pathname: NEW_NOTE_PATH, search: listSearch })}><IconPlus /> New note</Button>}
      />
      <div className="grid items-start gap-3.5 lg:grid-cols-[minmax(0,17rem)_minmax(0,1fr)] xl:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <div className={cx("min-w-0 lg:sticky lg:top-[calc(var(--edge-band)+1.5rem)]", detail && "max-lg:hidden")}>
          <Panel
            flush
            title="Notes"
            {...(count === undefined ? {} : { meta: <span className="tabular">{count}</span> })}
            actions={<Segmented label="Show notes" small options={VIEWS} value={status} onChange={setStatus} />}
          >
            <label className="relative block border-b border-line px-3 py-2">
              <span className="pointer-events-none absolute inset-y-0 left-5.5 flex items-center text-muted"><IconSearch size={14} /></span>
              <Input type="search" aria-label="Search notes" placeholder="Search notes" value={query} onChange={(e) => setQuery(e.target.value)} className="pl-8!" />
            </label>
            {status === "open" ? <QuickAddNote projectId={scope.projectId} onAdded={(saved) => { if (onLaptop()) open(saved, detail); }} /> : null}
            <div className="lg:max-h-[calc(100dvh-var(--edge-band)-16rem)] lg:overflow-y-auto">
              <QueryState isPending={notes.isPending} error={notes.error} hasData={notes.data !== undefined} stale={notes.isPlaceholderData}>
                <NoteRows notes={list} emptyText={empty} selected={id} showProject={scope.project === null} search={listSearch} />
              </QueryState>
            </div>
          </Panel>
        </div>
        {creating ? (
          // Keyed by visit: New note pressed again starts an empty one.
          <NoteEditor
            key={key}
            start={{ projectId: idParam(params, "projectId") ?? scope.projectId, taskId: idParam(params, "taskId") }}
            onDone={(saved) => (saved === undefined ? void navigate({ pathname: "/notes", search: listSearch }, { replace: true }) : open(saved, true))}
          />
        ) : id === null ? (
          <p className="p-6 text-center text-small text-muted max-lg:hidden">Pick a note, or add one.</p>
        ) : (
          <div className="min-w-0">
            <QueryState isPending={note.isPending} error={note.error} hasData={note.data !== undefined}>
              {note.data === undefined ? null : <NoteView key={id} note={note.data} />}
            </QueryState>
          </div>
        )}
      </div>
    </>
  );
}
