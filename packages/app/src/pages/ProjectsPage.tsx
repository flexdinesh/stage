import { useMutation } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { useApi, usePlatform } from "../platform/context.tsx";
import type { PreferenceStorage } from "../platform/index.ts";
import { useHarnesses, useInvalidateProjects, useProjectGroups, useTasks } from "../api/queries.ts";
import { groupHarnesses } from "../lib/harnessSets.ts";
import { HarnessMarks, useHarnessOrder } from "../components/HarnessMark.tsx";
import type { AddedWorkspace, Harness, ProjectGroup, Task } from "../api/types.ts";
import { AddWorkspaceDrawer } from "../components/AddWorkspace.tsx";
import { GroupMembershipDrawer, type MembershipAction } from "../components/GroupMembershipDrawer.tsx";
import { HarnessFacts } from "../components/HarnessPresentation.tsx";
import { IconPencil, IconPlus } from "../components/icons.tsx";
import { ProjectIcon } from "../components/ProjectIcon.tsx";
import { ProjectTitleField, useFocusOnClose } from "../components/ProjectTitleField.tsx";
import { GroupSummary } from "../components/GroupWorkspaceDisplay.tsx";
import { useWorkspaceConnections, type WorkspaceConnections } from "../components/WorkspaceDisplay.tsx";
import {
  Button,
  Drawer,
  ErrorText,
  Field,
  Hint,
  IconButton,
  Input,
  Meta,
  Muted,
  PageHeader,
  Panel,
  QueryState,
  Row,
  RowList,
  Segmented,
  Skeleton,
  SkeletonBar,
  TextLink,
  cx,
  rowHoverClass,
  rowLiftClass,
  rowTipClass,
} from "../components/ui.tsx";
import { dateTime, relativeTime } from "../lib/format.ts";
import { MACHINES_PATH } from "../lib/machinePages.ts";
import { useSearchParam } from "../lib/params.ts";
import { duplicateHints, duplicateHintText, groupDuplicateFacts, isCurrentGroup, type DuplicateHint } from "../lib/projectGroups.ts";

const FORM_ID = "new-project-form";

function CreateProjectDrawer({ onClose }: { onClose: () => void }) {
  const api = useApi();
  const refresh = useInvalidateProjects();
  const navigate = useNavigate();
  const [title, setTitle] = useState("");
  const create = useMutation({
    mutationFn: () => api.createProject({ title: title.trim() }),
    onSuccess: refresh,
  });
  const valid = title.trim() !== "";
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (valid && !create.isPending) create.mutate(undefined, {
      onSuccess: (project) => {
        onClose();
        void navigate(`/projects/${project.id}`);
      },
    });
  };

  return (
    <Drawer
      title="New project"
      onClose={onClose}
      footer={
        <>
          <Button type="submit" form={FORM_ID} variant="primary" busy={create.isPending} disabled={!valid}>
            Create project
          </Button>
          <Button onClick={onClose}>Cancel</Button>
        </>
      }
    >
      <form id={FORM_ID} onSubmit={submit} className="flex flex-col gap-3">
        <Field label="Title">
          {(id) => <Input id={id} data-autofocus value={title} onChange={(e) => setTitle(e.target.value)} />}
        </Field>
        <Muted>Create a project to plan work or group workspaces.</Muted>
        <ErrorText error={create.error} />
      </form>
    </Drawer>
  );
}

/** The add drawer's success view: what the harness added and where Stage grouped it, then Move to project or Done. */
function AddedWorkspaceView({ result, connectionName }: { result: AddedWorkspace; connectionName: ReactNode }) {
  const line = useRef<HTMLParagraphElement>(null);
  useEffect(() => { line.current?.focus(); }, []);
  const { workspace, group } = result;
  const name = <strong className="font-medium">{workspace.title || workspace.path || workspace.workspaceId}</strong>;
  const where = <TextLink to={`/projects/${group.id}`} variant="rest">{group.title}</TextLink>;
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <p ref={line} tabIndex={-1} role="status" className="text-body wrap-anywhere">
        {result.existing
          ? <>{name} was already listed on {connectionName}. It is in {where}.</>
          : <>Added {name} on {connectionName} in {where}.</>}
      </p>
      {workspace.path ? <code className="wrap-anywhere text-meta">{workspace.path}</code> : null}
      {result.message ? <Hint className="wrap-anywhere">{result.message}</Hint> : null}
      <HarnessFacts facts={result.facts} />
    </div>
  );
}

type Counts = { total: number; active: number };

function countByProject(tasks: Task[]): Map<number, Counts> {
  const out = new Map<number, Counts>();
  for (const t of tasks) {
    const c = out.get(t.projectId) ?? { total: 0, active: 0 };
    c.total += 1;
    if (t.state === "launching" || t.state === "running" || t.state === "needs_input") c.active += 1;
    out.set(t.projectId, c);
  }
  return out;
}

const SORT_OPTIONS = [
  { value: "name", label: "name" },
  { value: "recent", label: "recent" },
] as const;
type Sort = (typeof SORT_OPTIONS)[number]["value"];

const SORT_KEY = "stage-projects-sort";

function readSort(storage: PreferenceStorage): Sort {
  const v = storage.get(SORT_KEY);
  return SORT_OPTIONS.find((o) => o.value === v)?.value ?? "name";
}

const activityMs = (p: ProjectGroup) => (p.lastActivityAt === null ? 0 : new Date(p.lastActivityAt).getTime());

/** Most recent activity first; projects without activity last, by name (server order, stable sort). */
const byRecent = (projects: ProjectGroup[]) => projects.toSorted((a, b) => activityMs(b) - activityMs(a));

const FILTERS = ["active", "history", "all"] as const;
type Filter = (typeof FILTERS)[number];

const FILTER_OPTIONS: { value: Filter; label: string }[] = [
  { value: "active", label: "Current" },
  { value: "history", label: "History" },
  { value: "all", label: "All" },
];

// Phone: title and rename on the first line, counts under the title. Laptop: title, counts, rename.
const PROJECT_ROW = "grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 md:grid-cols-[minmax(0,1fr)_128px_auto]";
const ROW_COUNTS = "col-start-1 row-start-2 md:col-start-2 md:row-start-1";

const NAME_WIDTHS = ["w-24", "w-16", "w-28", "w-20", "w-32"];

function ProjectRowsSkeleton({ title }: { title: string }) {
  return (
    <Panel flush title={title}>
      <Skeleton label="Loading projects">
        <RowList>
          {NAME_WIDTHS.map((w, i) => (
            <Row key={i} className={PROJECT_ROW}>
              <div className="flex min-w-0 flex-col gap-1.5 py-0.5">
                <SkeletonBar className={cx("h-4", w)} />
                <SkeletonBar className="h-3 w-56 max-w-full" />
              </div>
              <div className={cx(ROW_COUNTS, "flex flex-col gap-1.5 py-0.5")}>
                <SkeletonBar className="h-3 w-14" />
                <SkeletonBar className="h-3 w-20" />
              </div>
            </Row>
          ))}
        </RowList>
      </Skeleton>
    </Panel>
  );
}

/** A project row: its title links to the project; the pencil (on hover or focus, always on touch) renames it in place. */
function ProjectRow({ project: p, counts: c, kinds, hint, connections }: {
  project: ProjectGroup;
  counts: Counts | null;
  /** Its harnesses, as marks after the title. */
  kinds: readonly Harness[];
  /** What tells it from same-named projects. */
  hint: DuplicateHint | undefined;
  connections: WorkspaceConnections;
}) {
  const [renaming, setRenaming] = useState(false);
  const pencil = useRef<HTMLButtonElement>(null);
  useFocusOnClose(renaming, () => pencil.current);
  const { kindName } = useHarnesses();
  return (
    <Row className={cx(PROJECT_ROW, "group/project relative", !renaming && rowHoverClass)}>
      {/* Phone: the field takes the pencil's column too. */}
      <div className={cx("col-start-1 row-start-1 flex min-w-0 flex-col gap-1", renaming && "max-md:col-span-2")}>
        {renaming ? <ProjectTitleField project={p} size="row" onDone={() => setRenaming(false)} /> : (
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <TextLink to={`/projects/${p.id}`} variant="row" className="wrap-anywhere text-body font-medium"
              aria-label={hint === undefined ? undefined : `${p.title}, ${duplicateHintText(hint, kinds.map(kindName))}`}>
              <ProjectIcon id={p.id} title={p.title} size={24} /> {p.title}
            </TextLink>
            <HarnessMarks kinds={kinds} className={rowTipClass} />
          </div>
        )}
        {/* Its machines, harness labels and path tell same-named copies apart; only an id hint adds words. */}
        <GroupSummary group={p} connections={connections} disambiguate={hint !== undefined} hint={hint?.kind === "id" ? hint.text : null} />
      </div>
      <Meta className={cx(ROW_COUNTS, "flex flex-col tabular")}>
        <span>
          {c === null ? null : (
            <>
              {c.total} {c.total === 1 ? "task" : "tasks"}
              {c.active === 0 ? null : <span className="text-fg"> · {c.active} active</span>}
            </>
          )}
        </span>
        {p.lastActivityAt === null ? null : (
          <span title={`Last activity ${dateTime(p.lastActivityAt)}`} className={rowTipClass}>active {relativeTime(p.lastActivityAt)}</span>
        )}
      </Meta>
      <div className={cx(rowLiftClass, "col-start-2 row-start-1 flex size-control-sm md:col-start-3", renaming && "max-md:hidden")}>
        {renaming ? null : (
          <IconButton ref={pencil} small icon={IconPencil} label={`Rename ${p.title}`} title="Rename" onClick={() => setRenaming(true)}
            className="opacity-0 group-hover/project:opacity-100 focus-visible:opacity-100 pointer-coarse:opacity-100" />
        )}
      </div>
    </Row>
  );
}

export function ProjectsPage() {
  // In the address, so Back keeps the filter.
  const [filter, setFilter] = useSearchParam("archived", FILTERS, "active");
  const { storage } = usePlatform();
  const [sort, setSort] = useState<Sort>(() => readSort(storage));
  const [creating, setCreating] = useState(false);
  const [adding, setAdding] = useState(false);
  const [moving, setMoving] = useState<{ action: MembershipAction; group: ProjectGroup } | null>(null);
  const [moved, setMoved] = useState<Pick<ProjectGroup, "id" | "title"> | null>(null);
  const movedLine = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (moved !== null) movedLine.current?.focus(); }, [moved]);
  const closeMove = useCallback(() => setMoving(null), []);
  const [added, setAdded] = useState<{ result: AddedWorkspace; connectionName: ReactNode } | null>(null);
  const closeAdd = () => {
    setAdding(false);
    setAdded(null);
  };
  const projects = useProjectGroups();
  const tasks = useTasks({ finished: "all" });
  const groups = projects.data?.groups ?? [];
  const fetched = groups.filter((group) => filter === "all" || isCurrentGroup(group) === (filter === "active"));
  const list = sort === "recent" ? byRecent(fetched) : fetched;
  const harnesses = useHarnesses();
  const order = useHarnessOrder();
  const harnessOf = (id: number) => (harnesses.active(id) ? harnesses.harness(id) : null);
  const kinds = new Map(list.map((g) => [g.id, groupHarnesses(g.members, harnessOf, order)]));
  const connections = useWorkspaceConnections();
  const hints = duplicateHints(list.map((g) => groupDuplicateFacts(g, harnesses, kinds.get(g.id) ?? [], connections.machines.machines)));
  const title = filter === "history" ? "Project history" : filter === "all" ? "All projects" : "Current projects";
  const empty = filter === "active" ? <>No projects with current workspaces. <TextLink to="/projects?archived=history">View project history</TextLink> or <TextLink to={MACHINES_PATH}>connect a harness</TextLink>.</>
    : filter === "history" ? "No empty, retired or archived projects." : "No projects yet.";
  const changeSort = (next: Sort) => {
    setSort(next);
    // Storage unavailable (private mode): sort still applies for this page view.
    storage.set(SORT_KEY, next);
  };
  const counts = tasks.data === undefined ? null : countByProject(tasks.data.tasks);
  // The added row in the refreshed groups, for Move to project.
  const addedGroup = added === null ? undefined : groups.find((g) => g.id === added.result.group.id);
  const addedWorkspace = added === null ? undefined : addedGroup?.members.find((m) =>
    m.connectionId === added.result.workspace.connectionId && m.workspaceId === added.result.workspace.workspaceId);
  const addedMember = addedGroup === undefined || addedWorkspace === undefined
    ? null : { action: { workspace: addedWorkspace, separate: false }, group: addedGroup };

  const filters = (
    <>
      <Segmented label="Projects filter" options={FILTER_OPTIONS} value={filter} onChange={setFilter} />
      <Segmented label="Sort projects" options={SORT_OPTIONS} value={sort} onChange={changeSort} />
    </>
  );

  return (
    <>
      <PageHeader
        title="Projects"
        actions={
          <>
            <div className="flex flex-wrap items-center gap-2 max-lg:hidden">{filters}</div>
            <Button onClick={() => { setMoved(null); setAdding(true); }}>
              <IconPlus /> Add workspace
            </Button>
            <Button variant="primary" onClick={() => setCreating(true)}>
              <IconPlus /> New project
            </Button>
          </>
        }
      />
      <div className="mb-3.5 flex flex-wrap items-center gap-2 lg:hidden">{filters}</div>
      {moved === null ? null : (
        <p ref={movedLine} tabIndex={-1} role="status" className="mb-3 text-small wrap-anywhere">
          Workspace moved to <TextLink to={`/projects/${moved.id}`}>{moved.title}</TextLink>.
        </p>
      )}
      <QueryState
        isPending={projects.isPending}
        error={projects.error}
        hasData={projects.data !== undefined}
        skeleton={<ProjectRowsSkeleton title={title} />}
      >
        <Panel flush title={title} meta={list.length}>
          {list.length === 0 ? <div className="p-3"><Muted>{empty}</Muted></div> : <RowList>
            {list.map((p) => (
              <ProjectRow key={p.id} project={p} counts={counts === null ? null : counts.get(p.id) ?? { total: 0, active: 0 }}
                kinds={kinds.get(p.id) ?? []} hint={hints.get(p.id)} connections={connections} />
            ))}
          </RowList>}
        </Panel>
      </QueryState>
      {creating ? <CreateProjectDrawer onClose={() => setCreating(false)} /> : null}
      {adding ? <AddWorkspaceDrawer onClose={closeAdd} onAdded={(result, connectionName) => setAdded({ result, connectionName })}
        done={added === null ? null : {
          body: <AddedWorkspaceView {...added} />,
          footer: <>
            <Button variant="primary" onClick={closeAdd}>Done</Button>
            <Button disabled={addedMember === null} onClick={() => {
              if (addedMember === null) return;
              closeAdd();
              setMoving(addedMember);
            }}>Move to project</Button>
          </>,
        }} /> : null}
      {moving === null ? null : <GroupMembershipDrawer action={moving.action} group={moving.group} connections={connections}
        onClose={closeMove} onApplied={(target) => { setMoved(target); closeMove(); }} />}
    </>
  );
}
