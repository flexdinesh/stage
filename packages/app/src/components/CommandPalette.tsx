import { groupWorkspaceSummary } from "../lib/projectGroups.ts";
import { useMutation } from "@tanstack/react-query";
import { useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { useApi, usePlatform } from "../platform/context.tsx";
import { useSessionDestination } from "../lib/hostState.ts";
import { useHarnesses, useInvalidateWork, useNotes, useProjectGroups, useSchedules, useTasks, useTrees } from "../api/queries.ts";
import type { TreeSummary } from "../api/types.ts";
import { groupHarnesses } from "../lib/harnessSets.ts";
import { HarnessMark, HarnessMarks, useHarnessOrder } from "./HarnessMark.tsx";
import { MACHINES_PATH } from "../lib/machinePages.ts";
import { NEW_NOTE_PATH, noteProgress } from "../lib/notes.ts";
import { THEMES, useTheme } from "../lib/theme.ts";
import { useLinkHome } from "../lib/linkServer.ts";
import { paletteHint, paletteHits } from "../lib/palette.ts";
import { inLinkTeam, parsePastedLink, refName, refPath } from "../lib/refs.ts";
import { splitTeamPath } from "../lib/teamScope.ts";
import { taskClosedLabel, treeMeta, treeOutcomeChip } from "../lib/trees.ts";
import { IconSearch } from "./icons.tsx";
import { KindMark } from "./KindMark.tsx";
import { ProjectIcon } from "./ProjectIcon.tsx";
import { useActiveTeam, useSharedAccount } from "./access/SessionContext.ts";
import { AGENT_SETUP_PATH } from "../lib/instructions.ts";
import { canReadLive } from "../lib/liveAccess.ts";
import { subjectLinks, type LinkSubject } from "./StageLinks.tsx";
import { NodeChip } from "./trees/TreeNode.tsx";
import { Button, Chip, EmptyState, Highlight, KeyHints, ModalLayer, SheetGrip, activeRowClass, bottomSheetClass, cx, rovingIndex, sheetHandle, useCopy } from "./ui.tsx";

/** A finished item's plain chip (archived, tree completed, tree closed, paused) beside its other badge. */
function ClosedBadge({ label, children }: { label: string | null; children?: ReactNode }) {
  if (label === null) return children ?? null;
  return (
    <span className="flex shrink-0 items-center gap-1.5">
      <Chip>{label}</Chip>
      {children}
    </span>
  );
}

/** A tree's outcome chip (completed green, closed grey), else "archived" when hidden; nothing while open. */
function TreeBadge({ tree }: { tree: Pick<TreeSummary, "status" | "archivedAt"> }) {
  const chip = treeOutcomeChip(tree);
  if (chip === null) return <ClosedBadge label={tree.archivedAt === null ? null : "archived"} />;
  return (
    <Chip tone={chip.tone} dot>
      {chip.label}
    </Chip>
  );
}

interface Item {
  key: string;
  group: string;
  label: string;
  /** A task, tree, schedule or note's #id before the label; `matched` when the query named it. */
  idTag?: { id: number; matched: boolean };
  /** A task or tree result leads with its kind mark (The Kind Mark Rule), before its badge. */
  kind?: "task" | "tree";
  hint?: string;
  /** Why it matched (e.g. "branch", "you said"); stays visible when the hint truncates. */
  /** The project the hint starts with: its icon leads the hint. */
  project?: { id: number; title: string };
  tag?: string | null;
  /** Second line: message snippet. */
  detail?: string | null;
  badge?: ReactNode;
  /** Harness marks after the label: a task's harness, a project's harnesses. */
  marks?: ReactNode;
  run: () => void;
  /** Ctrl+Enter target. */
  sessionUrl?: string | null;
  /** Alt+C copies a link to it. */
  link?: LinkSubject;
}

const PAGES: [string, string][] = [
  ["Dashboard", "/"],
  ["Tasks", "/tasks"],
  ["Trees", "/trees"],
  ["Schedules", "/schedules"],
  ["Machines", MACHINES_PATH],
  ["Agent setup", AGENT_SETUP_PATH],
  ["Snippets", "/snippets"],
  ["Notes", "/notes"],
  ["Stats", "/stats"],
  ["Projects", "/projects"],
  ["Settings", "/settings"],
  ["Notifications", "/settings/notifications"],
  ["Vault", "/settings/vault"],
];

const has = (text: string, q: string) => text.toLowerCase().includes(q);

/** The first case-insensitive occurrence of `q` in `text`, for `Highlight`. */
function matchOf(text: string, q: string): { start: number; end: number } | null {
  const i = q === "" ? -1 : text.toLowerCase().indexOf(q);
  return i < 0 ? null : { start: i, end: i + q.length };
}

export function CommandPalette({ onClose, onNewTask }: { onClose: () => void; onNewTask: () => void }) {
  const account = useSharedAccount()?.account;
  const api = useApi();
  const { links } = usePlatform();
  const destination = useSessionDestination();
  const teams = useActiveTeam() !== null;
  const [query, setQuery] = useState("");
  /** Highlighted item by key, so late results never move the highlight; null = first. */
  const [activeKey, setActiveKey] = useState<string | null>(null);
  const navigate = useNavigate();
  const { setTheme } = useTheme();
  const invalidate = useInvalidateWork();
  const sync = useMutation({ mutationFn: api.sync, onSettled: invalidate });
  const [copyStatus, copy] = useCopy();
  const [copiedName, setCopiedName] = useState("");

  const q = query.trim().toLowerCase();
  const pasted = useMemo(() => parsePastedLink(query), [query]);
  const pastedHome = useLinkHome(pasted);
  const teamId = useActiveTeam()?.team.id ?? null;
  const tasks = useTasks({ finished: "all" }, { live: false });
  const projects = useProjectGroups();
  const trees = useTrees({ status: "all" }, { live: false });
  const schedules = useSchedules();
  const notes = useNotes({ status: "all" });
  const { active: connectionActive, harness: connectionHarness } = useHarnesses();
  const order = useHarnessOrder();
  const items = useMemo<Item[]>(() => {
    const harnessOf = (id: number) => (connectionActive(id) ? connectionHarness(id) : null);
    const go = (to: string) => () => {
      onClose();
      void navigate(to);
    };
    const out: Item[] = [];
    const pastedPath = pasted === null ? null : refPath(pasted.ref);
    if (pasted !== null && pastedPath !== null) {
      const { ref, href } = pasted;
      const inTeam = inLinkTeam(ref, teamId);
      out.push({
        key: "link",
        group: "Link",
        label: `Open ${refName(ref)}`,
        ...(pastedHome.here ? {} : { hint: pastedHome.name === null ? "on another server" : `on ${pastedHome.name}` }),
        run: () => {
          onClose();
          if (pastedHome.here && inTeam) {
            void navigate(splitTeamPath(pastedPath).rest);
            return;
          }
          // Another server or team: the host finds it.
          const url = pastedHome.here ? links.stageLink(pastedPath) : href;
          if (/^https?:/i.test(url)) links.openExternal(url);
          else links.openApp(url);
        },
      });
    } else if (q !== "") {
      for (const { item: t, byId } of paletteHits(tasks.data?.tasks ?? [], q, 6))
        out.push({
          key: `task-${t.id}`,
          group: "Tasks",
          kind: "task",
          label: t.title,
          idTag: { id: t.id, matched: byId },
          hint: paletteHint(t.projectTitle, t, teams),
          project: { id: t.projectId, title: t.projectTitle },
          badge: <ClosedBadge label={taskClosedLabel(t)}><NodeChip task={t} /></ClosedBadge>,
          marks: <HarnessMark kind={t.harness} />,
          run: go(`/tasks/${t.id}`),
          // Teams v1 (#908): Ctrl+Enter opens a run's session only for its initiator.
          sessionUrl: canReadLive(t, teams) ? destination(t) : null,
          link: { kind: "task", id: t.id },
        });
      for (const { item: tr, byId } of paletteHits(trees.data?.trees ?? [], q, 4))
        out.push({
          key: `tree-${tr.id}`,
          group: "Trees",
          kind: "tree",
          label: tr.title,
          idTag: { id: tr.id, matched: byId },
          hint: treeMeta(tr, teams),
          badge: <TreeBadge tree={tr} />,
          run: go(`/trees/${tr.id}`),
          link: { kind: "tree", id: tr.id },
        });
      for (const { item: sc, byId } of paletteHits(schedules.data?.schedules ?? [], q, 4))
        out.push({
          key: `schedule-${sc.id}`,
          group: "Schedules",
          label: sc.title,
          idTag: { id: sc.id, matched: byId },
          hint: paletteHint(sc.projectTitle, sc, teams),
          project: { id: sc.projectId, title: sc.projectTitle },
          badge: <ClosedBadge label={sc.paused || sc.automation?.state === "paused" ? "paused" : null} />,
          run: go(`/schedules/${sc.id}`),
          link: { kind: "schedule", id: sc.id },
        });
      for (const { item: n, byId } of paletteHits(notes.data?.notes ?? [], q, 4))
        out.push({
          key: `note-${n.id}`,
          group: "Notes",
          label: n.title,
          idTag: { id: n.id, matched: byId },
          hint: paletteHint([n.projectTitle, noteProgress(n)].filter((s) => s !== null).join(" · "), n, teams),
          ...(n.projectId === null || n.projectTitle === null ? {} : { project: { id: n.projectId, title: n.projectTitle } }),
          badge: <ClosedBadge label={n.archivedAt === null ? null : "archived"} />,
          run: go(`/notes/${n.id}`),
          link: { kind: "note", id: n.id },
        });
      for (const p of (projects.data?.groups ?? []).filter((proj) => proj.archivedAt === null && has(proj.title, q)).slice(0, 4))
        out.push({
          key: `project-${p.id}`,
          group: "Projects",
          badge: <ProjectIcon id={p.id} title={p.title} />,
          label: p.title,
          hint: groupWorkspaceSummary(p),
          marks: <HarnessMarks kinds={groupHarnesses(p.members, harnessOf, order)} />,
          run: go(`/projects/${p.id}`),
          link: { kind: "project", id: p.id },
        });
    }
    const actions: Item[] = [
      { key: "new", group: "Actions", label: "New task", hint: "N", run: () => {
          onClose();
          onNewTask();
        },
      },
      { key: "new-note", group: "Actions", label: "New note", run: go(NEW_NOTE_PATH) },
      { key: "sync", group: "Actions", label: "Sync now", hint: "projects and task sessions", run: () => {
          sync.mutate();
          onClose();
        },
      },
      ...PAGES.map(([label, to]): Item => ({ key: `go-${to}`, group: "Go to", label, run: go(to) })),
      ...(account === undefined ? [] : [{ key: "go-account", group: "Go to", label: "Account", run: go("/settings/account") }]),
      ...(account?.role === "admin" ? [{ key: "go-admin", group: "Go to", label: "Admin", run: go("/admin") }] : []),
      ...THEMES.map((t): Item => ({ key: `theme-${t}`, group: "Theme", label: `Theme: ${t}`, run: () => setTheme(t) })),
    ];
    out.push(...(q === "" ? actions : actions.filter((a) => has(a.label, q))));
    return out;
  }, [q, tasks.data, trees.data, schedules.data, notes.data, projects.data, navigate, onClose, onNewTask, setTheme, sync, destination, teams, account, connectionActive, connectionHarness, order, pasted, pastedHome, teamId, links]);

  const found = items.findIndex((item) => item.key === activeKey);
  const active = found < 0 ? 0 : found;

  function onKey(e: KeyboardEvent) {
    const step = e.key === "ArrowDown" || e.key === "ArrowUp" ? rovingIndex(e.key, active, items.length) : null;
    if (step !== null) {
      e.preventDefault();
      const next = items[step];
      if (next !== undefined) setActiveKey(next.key);
    } else if (e.altKey && e.code === "KeyC") {
      // e.code: Option+C on macOS types "ç" in e.key.
      e.preventDefault();
      const link = items[active]?.link;
      if (link === undefined) return;
      const { url, name } = subjectLinks(link, (path) => links.stageLink(path));
      setCopiedName(name);
      copy(url);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const item = items[active];
      if (item === undefined) return;
      if ((e.ctrlKey || e.metaKey) && typeof item.sessionUrl === "string") {
        if (/^https?:\/\//i.test(item.sessionUrl)) links.openExternal(item.sessionUrl);
        else links.openApp(item.sessionUrl);
        onClose();
      } else item.run();
    }
  }

  let lastGroup = "";
  return (
    <ModalLayer
      label="Command palette"
      onClose={onClose}
      className={cx(
        "flex flex-col bg-surface max-lg:top-[calc(var(--inset-top)+0.5rem)] max-lg:pb-[env(safe-area-inset-bottom)] lg:top-[72px] lg:left-1/2 lg:max-h-[70vh] lg:w-[660px] lg:-translate-x-1/2 lg:overflow-clip lg:rounded-panel lg:border lg:border-line-strong lg:shadow-[0_16px_48px_rgba(0,0,0,0.28)]",
        bottomSheetClass,
      )}
    >
      <div className="flex min-h-0 flex-1 flex-col" onKeyDown={onKey}>
        <div {...sheetHandle} className="relative flex h-14 shrink-0 items-center gap-3 border-b border-line px-4 max-lg:pt-2 lg:h-12">
          <SheetGrip />
          <span className="text-muted">
            <IconSearch size={14} />
          </span>
          <input
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveKey(null);
            }}
            autoFocus
            data-autofocus
            placeholder="Search tasks, trees, schedules, notes, projects, #id"
            aria-label="Search"
            role="combobox"
            aria-expanded="true"
            aria-controls="palette-list"
            aria-activedescendant={items[active]?.key}
            className="min-w-0 flex-1 bg-transparent text-input outline-none"
          />
          <Button variant="ghost" onClick={onClose} className="-mr-2 lg:hidden">
            Cancel
          </Button>
        </div>
        <div id="palette-list" role="listbox" className="min-h-0 flex-1 overflow-y-auto py-1">
          {items.length === 0 ? (
            <EmptyState className="px-4 py-6">{`Nothing matches "${query.trim()}".`}</EmptyState>
          ) : (
            items.map((item, i) => {
              const header = item.group !== lastGroup ? item.group : null;
              lastGroup = item.group;
              const hint = item.hint === undefined || item.hint === "" ? null : item.hint;
              const tag = item.tag ?? null;
              return (
                <div key={item.key}>
                  {header === null ? null : <div className="label-caps px-4 pt-2.5 pb-1">{header}</div>}
                  <div
                    id={item.key}
                    role="option"
                    aria-selected={i === active}
                    data-active={i === active}
                    ref={i === active ? (el) => el?.scrollIntoView({ block: "nearest" }) : undefined}
                    onMouseMove={() => setActiveKey(item.key)}
                    onClick={() => item.run()}
                    className={cx(
                      "cursor-pointer px-4 py-2 text-ui",
                      i === active && activeRowClass,
                    )}
                  >
                    <div className="flex items-center gap-2.5">
                      {item.kind === undefined ? null : <KindMark kind={item.kind} />}
                      {item.badge}
                      {item.idTag === undefined ? null : (
                        <span className="-mr-1 shrink-0 font-mono text-meta whitespace-nowrap text-muted tabular">
                          <Highlight text={`#${item.idTag.id}`} range={item.idTag.matched ? { start: 0, end: `#${item.idTag.id}`.length } : null} />
                        </span>
                      )}
                      <span className="min-w-0 truncate text-fg/90">
                        <Highlight text={item.label} range={matchOf(item.label, q)} />
                      </span>
                      {item.marks}
                      {hint === null && tag === null ? null : (
                        <span className="ml-auto flex max-w-[40%] min-w-0 shrink-0 pl-3 items-center font-mono text-meta whitespace-nowrap text-muted md:max-w-none">
                          {item.project === undefined ? null : <span className="mr-1.5 flex shrink-0"><ProjectIcon {...item.project} /></span>}
                          {hint === null ? null : <span className="truncate">{hint}</span>}
                          {tag === null ? null : <span className="shrink-0">{hint === null ? tag : `\u00a0· ${tag}`}</span>}
                        </span>
                      )}
                    </div>
                    {typeof item.detail !== "string" ? null : (
                      <div className="mt-0.5 truncate font-mono text-meta text-muted">
                        <Highlight text={item.detail} range={matchOf(item.detail, q)} />
                      </div>
                    )}
                  </div>
                </div>
              );
            })
          )}
        </div>
        <KeyHints
          hints={[
            ["↑↓", "move"],
            ["↵", "open"],
            ["Ctrl ↵", "open session"],
            ["Alt C", "copy link"],
            ["Esc", "close"],
          ]}
        >
          <span aria-live="polite">
            {copyStatus === "copied" ? <span className="text-fg">Copied {copiedName}</span> : copyStatus === "failed" ? <span className="text-bad">Copy failed</span> : null}
          </span>
        </KeyHints>
      </div>
    </ModalLayer>
  );
}
