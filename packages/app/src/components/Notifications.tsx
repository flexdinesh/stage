import { hashKey, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { useApi, usePlatform } from "../platform/context.tsx";
import {
  keys,
  latestNotificationsKey,
  useNotificationHistory,
  useNotificationInbox,
  useNotifications,
  useConnectionCapabilities,
  useHarnesses,
  useSessionRequests,
  useTask,
} from "../api/queries.ts";
import { configChosen, runSummary, runTitle } from "../lib/capabilities.ts";
import { HarnessLabel, HarnessMark } from "./HarnessMark.tsx";
import type { MachineRef } from "../lib/projectGroups.ts";
import { MachineName, MachinesLabel, useConnectionMachines } from "./MachineLabel.tsx";
import { MachineText } from "./MachineText.tsx";
import { ProjectLabel } from "./ProjectLabel.tsx";
import { useCatalogProject } from "./Scope.tsx";
import type { Badge, Harness, Notification, NotificationEvent, NotificationGroup, NotificationPage, WaitingSession } from "../api/types.ts";
import { folderName, sessionRowTitle, type SessionAction } from "../lib/harnesses.ts";
import { pushFooterNote } from "../lib/push.ts";
import { newToastEvents, reconcileToasts } from "../lib/notification-toasts.ts";
import { presenceReporter } from "../lib/presence.ts";
import { INBOX_PATH, isReview, notificationEventLabel, notificationEventTone, notificationPath, notificationSubject, type NotificationSubject } from "../lib/notification-events.ts";
import { IconBell, IconClose } from "./icons.tsx";
import { NotificationEventBadge, taskStateLabel, taskStateTone } from "./StateBadge.tsx";
import { StateLead } from "./trees/TreeNode.tsx";
import { CompactWorkRow, slotClass } from "./WorkRow.tsx";
import {
  Button,
  Chip,
  CornerBadge,
  DisclosureButton,
  DisclosureChevron,
  Drawer,
  EmptyState,
  ErrorText,
  Hint,
  IconButton,
  InlineError,
  Marker,
  Meta,
  PanelHeader,
  QueryState,
  RelTime,
  Row,
  RowList,
  Segmented,
  TextLink,
  buttonClass,
  cx,
  errorText,
  panelFrameClass,
  rowLiftClass,
  rowTargetClass,
  rowTipClass,
  toneClass,
  type ChipTone,
} from "./ui.tsx";
import { useSessionAction } from "../lib/hostState.ts";
import { AnswerElsewhere, ResumeCommand, SessionActionButton, useAnswerPlace } from "./SessionAction.tsx";
import { RowRequestControls, RowRequestLine, useRowRequest } from "./Requests.tsx";
import { BlockedReason, useStartTask } from "./LaunchGate.tsx";
import { DesktopOpenCard } from "./DesktopOpen.tsx";
import { ServerSwitchedCard } from "./LinkNotice.tsx";
import { NotifyAskCard } from "./NotifyAsk.tsx";
import { UpdateReadyCard } from "./UpdateReady.tsx";
import { launchProblem } from "../lib/launch.ts";
import { canStart, isLiveState } from "../lib/tasks.ts";
import { age, dateTime } from "../lib/format.ts";
import { inboxRows, mergeInboxPages, notificationRequestsTask, silentSessions, type InboxFilter, type InboxRow } from "../lib/notification-inbox.ts";
import { useActiveTeam } from "./access/SessionContext.ts";

const TOAST_MS = 8000;
const MAX_TOASTS = 3;

/** A needs-input notification whose task/session is still waiting. */
const stillWaiting = (n: Notification) => n.reviewPending || n.event === "needs_input" && n.currentState === "needs_input";

/** A ready notification whose task still waits in backlog: it can be started from here. */
const startable = (n: Notification): n is Notification & { taskId: number } =>
  n.event === "ready" && n.currentState === "backlog" && n.taskId !== null;

/** Start for a ready notification (POST start); `taskId` null for a row that offers none. `reason`: why it is off. */
function useNotificationStart(taskId: number | null, onStarted?: () => void) {
  const task = useTask(taskId ?? 0, taskId !== null);
  const { start, begin, block } = useStartTask(task.data, onStarted);
  const reason = task.error?.message ?? block?.reason ?? (task.data !== undefined && !canStart(task.data) ? "This task cannot start yet." : undefined);
  return {
    begin,
    busy: start.isPending,
    error: errorText(start.error),
    reason,
    machine: reason === block?.reason ? block?.machine : undefined,
    /** The reason needs saying in words, not only in the tooltip (it is not a check still running). */
    explain: reason !== undefined && (reason !== block?.reason || launchProblem(block) !== null),
  };
}

function StartButton({ taskId, start, explain = false, className }: { taskId: number; start: ReturnType<typeof useNotificationStart>; explain?: boolean; className?: string }) {
  return (
    <BlockedReason reason={start.reason} machine={start.machine} showOnPhone={explain && start.explain}>
      <Button small variant="primary" disabled={start.reason !== undefined} busy={start.busy} onClick={start.begin} title={`Start task #${taskId}`} className={className}>
        Start
      </Button>
    </BlockedReason>
  );
}

const projectOf = (n: Notification) => n.projectTitle ?? (notificationSubject(n) === "session" ? "external session" : "");

/**
 * A row's project with its icon, linked. A known project reads by its name now, so the name always matches the icon
 * (the row's own title is a snapshot); without one the title keeps the folder.
 */
function RowProject({ id = null, title, linkClassName, onNavigate, className }: {
  id?: number | null | undefined;
  title: string;
  linkClassName?: string;
  onNavigate?: () => void;
  className?: string;
}) {
  const group = useCatalogProject(id ?? 0);
  return <ProjectLabel projects={[{ id, title: group?.title ?? title }]} linkClassName={linkClassName} onNavigate={onNavigate} className={className} />;
}

/** A notification's project (RowProject); an external session's stays plain words. */
function NotificationProject({ n }: { n: Notification }) {
  const project = projectOf(n);
  if (n.projectTitle !== null) return <RowProject id={n.projectId} title={n.projectTitle} className="min-w-0" />;
  return project === "" ? null : <span className="min-w-0 truncate">{project}</span>;
}

/** Where a notification's session runs: its connection's harness and machine, and whether that connection was replaced. */
type Where = { harness: Harness; name: string; machine: MachineRef; retired: boolean };

/** The connection's harness and machine; null for an unknown connection (tree and schedule rows) or until connections and machines load. */
function useWhere(connectionId: number): Where | null {
  const harnesses = useHarnesses();
  const connection = harnesses.connection(connectionId);
  const [machine] = useConnectionMachines()([connectionId]);
  if (connection === undefined || machine === undefined) return null;
  return { harness: connection.harness, name: harnesses.kindName(connection.harness), machine, retired: harnesses.retired(connectionId) };
}

/**
 * Where a notification's session runs (DESIGN.md "Notifications drawer"), after a separator when `separated`: the
 * machine icon and name, then the harness mark; a replaced connection adds an idle `replaced` chip. The tooltip names
 * harness and machine. Hovering a task's segment reads the task, so the tooltip gains its run config in the harness's
 * labels ("T3 Code · Model: Opus 5.5 on studio"); the read stops when the pointer leaves, the cached task stays.
 */
function NotificationWhere({ where, taskId, separated }: { where: Where; taskId: number | null; separated: boolean }) {
  const [hovered, setHovered] = useState(false);
  const task = useTask(taskId ?? 0, hovered && taskId !== null);
  const config = task.data?.executionConfig;
  const caps = useConnectionCapabilities(task.data?.connectionId ?? null, configChosen(config));
  const detail = task.data === undefined ? "" : runSummary(config, caps.data).detail;
  return (
    <span className="flex min-w-0 items-center gap-2">
      {separated ? <MetaDot /> : null}
      <span
        title={runTitle({ harness: where.name, detail, machine: where.machine.label })}
        onPointerEnter={() => setHovered(true)}
        onPointerLeave={() => setHovered(false)}
        className="inline-flex min-w-0 items-center gap-[5px]"
      >
        <MachinesLabel machines={[where.machine]} title={false} />
        <MetaDot />
        <HarnessMark kind={where.harness} label={false} />
        <span className="sr-only">{where.name}</span>
      </span>
      {where.retired ? (
        <Chip tone="idle" title={`Ran on ${where.name}, which was replaced.`}>
          replaced
        </Chip>
      ) : null}
    </span>
  );
}

/** What an agent told the user: its plain text, never markdown or a link. */
function MessageText({ text, className }: { text: string | null | undefined; className?: string }) {
  return text == null ? null : <p className={cx("text-small break-words text-fg", className)}>{text}</p>;
}

/** A task notification's number before its title: unlinked mono Slate `#850`, as on task rows. */
function TaskNumber({ taskId }: { taskId: number | null }) {
  return taskId === null ? null : <span className="shrink-0 font-mono text-meta text-muted tabular">#{taskId}</span>;
}

// ---- Delivered notification → app ----

/** On every notification delivered to this device: refetch at once instead of waiting for the poll. */
export function usePushRefresh() {
  const { notifications } = usePlatform();
  const qc = useQueryClient();
  useEffect(
    () =>
      notifications?.onDelivered(() => {
        for (const queryKey of [keys.notifications, keys.badge, keys.tasks, keys.task, keys.trees, keys.tree]) {
          void qc.invalidateQueries({ queryKey });
        }
      }),
    [notifications, qc],
  );
}

/**
 * Presence (docs/api.md "Presence"): while this client is visible and focused, the server holds or skips pushes to the
 * account's other devices, and keeps them away from this one, whose toasts already show the events.
 */
export function usePresence() {
  const api = useApi();
  const { notifications } = usePlatform();
  useEffect(() => {
    // Random per page load; not a credential. Math.random: randomUUID needs a secure context, and Stage may run on http.
    const clientId = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`;
    const reporter = presenceReporter({
      report(active) {
        void (async () => {
          const endpoint = active ? ((await notifications?.endpoint?.()) ?? null) : null;
          await api.reportPresence(endpoint === null ? { clientId, active } : { clientId, active, endpoint });
        })().catch(() => undefined);
      },
      isActive: () => document.visibilityState === "visible" && document.hasFocus(),
      every(fn, ms) {
        const id = window.setInterval(fn, ms);
        return () => window.clearInterval(id);
      },
    });
    const update = () => reporter.update();
    const stop = () => reporter.stop();
    document.addEventListener("visibilitychange", update);
    window.addEventListener("focus", update);
    window.addEventListener("blur", update);
    window.addEventListener("pagehide", stop);
    reporter.update();
    return () => {
      document.removeEventListener("visibilitychange", update);
      window.removeEventListener("focus", update);
      window.removeEventListener("blur", update);
      window.removeEventListener("pagehide", stop);
      reporter.stop();
    };
  }, [api, notifications]);
}

/**
 * Cross-device clear: closes system notifications for groups viewed on any
 * device, on load, when the app becomes visible, and on every push.
 */
export function useSystemNotificationSync() {
  const { notifications } = usePlatform();
  useEffect(() => {
    if (notifications === undefined) return;
    const delivery = notifications;
    void delivery.syncShown();
    function onVisible() {
      if (document.visibilityState === "visible") void delivery.syncShown();
    }
    document.addEventListener("visibilitychange", onVisible);
    const unsubscribe = delivery.onDelivered(() => void delivery.syncShown());
    return () => {
      document.removeEventListener("visibilitychange", onVisible);
      unsubscribe();
    };
  }, [notifications]);
}

function invalidateNotificationReads(qc: QueryClient) {
  return Promise.all([
    qc.invalidateQueries({ queryKey: keys.notifications }),
    qc.invalidateQueries({ queryKey: keys.badge }),
  ]);
}

/** Marks notification groups read (viewed here); other devices close their system notifications on their next sync. */
export function useMarkNotificationGroupsRead() {
  const api = useApi();
  const qc = useQueryClient();
  return useCallback(
    (groups: string[]) => {
      api
        .markNotificationGroupsRead(groups)
        .then(() => invalidateNotificationReads(qc))
        .catch(() => undefined);
    },
    [api, qc],
  );
}

// ---- Bell ----

export function NotificationsBell({ onOpen, variant = "secondary" }: { onOpen: () => void; variant?: "secondary" | "ghost" }) {
  const data = useNotifications().data;
  const unread = data?.unread ?? 0;
  const urgent = data?.notifications.some((n) => n.readAt === null && stillWaiting(n)) ?? false;
  const unboxed = variant === "ghost";
  const label = unread === 0 ? "Notifications" : `Notifications, ${unread} ${unread === 1 ? "task" : "tasks"} with updates`;
  return (
    <Button
      variant={variant}
      onClick={onOpen}
      title={label}
      aria-label={label}
      // The badge's ring follows an unboxed button's hover fill, which it sits on.
      className={cx("hit-xy relative w-control px-0", unboxed && "hover:[--bg:var(--panel)]")}
    >
      <IconBell size={16} />
      {unread === 0 ? null : <CornerBadge count={unread} tone={urgent ? "need" : "plain"} anchor={unboxed ? "icon" : "box"} />}
    </Button>
  );
}

// ---- Toasts ----

/**
 * Toasts notifications that arrive while the page is visible. The first load,
 * anything fetched while hidden, and the first fetch after returning only move
 * the baseline (the bell's unread count covers missed events). Unmounted while
 * the drawer is open (the list shows them there).
 */
export function NotificationToasts({ onOpenInbox }: { onOpenInbox: () => void }) {
  const qc = useQueryClient();
  useNotifications(); // keeps the polled query active
  const [toasts, setToasts] = useState<Notification[]>([]);

  useEffect(() => {
    const maxId = (items: Notification[]) => items.reduce((m, n) => Math.max(m, n.id), 0);
    const cached = qc.getQueryData<NotificationPage>(latestNotificationsKey);
    let baseline: number | null = cached === undefined ? null : maxId(cached.notifications);
    let skipNext = false;

    function onVisibility() {
      if (document.visibilityState === "hidden") skipNext = true;
    }
    document.addEventListener("visibilitychange", onVisibility);

    // Every successful fetch, even when the data is unchanged.
    const unsubscribe = qc.getQueryCache().subscribe((event) => {
      if (event.type !== "updated" || event.action.type !== "success") return;
      if (event.query.queryHash !== hashKey(latestNotificationsKey)) return;
      const items = qc.getQueryData<NotificationPage>(latestNotificationsKey)?.notifications;
      if (items === undefined) return;
      // Live state changes even when no new notification was sent.
      setToasts((t) => reconcileToasts(t, items));
      const prev = baseline;
      baseline = Math.max(prev ?? 0, maxId(items));
      const visible = document.visibilityState === "visible";
      if (prev === null || !visible || skipNext) {
        if (visible) skipNext = false;
        return;
      }
      const badge = qc.getQueryData<Badge>(keys.badge);
      const fresh = newToastEvents(items, prev, badge !== undefined && badge.unread === undefined);
      if (fresh.length > 0) setToasts((t) => [...t, ...reconcileToasts(fresh, items)]);
    });
    return () => {
      unsubscribe();
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [qc]);

  const dismiss = (id: number) => setToasts((t) => t.filter((n) => n.id !== id));
  // Newest at the bottom, nearest the corner; older overflow collapses into "+n more".
  const shown = toasts.slice(-MAX_TOASTS);
  const hidden = toasts.length - shown.length;

  return (
    <div
      role="region"
      aria-label="New notifications"
      aria-live="polite"
      className="pointer-events-none fixed inset-x-3 bottom-[calc(max(var(--phone-foot),env(safe-area-inset-bottom))+0.5rem)] z-[45] flex flex-col gap-2 md:inset-x-auto md:right-6 md:w-[360px] lg:bottom-6"
    >
      {hidden > 0 ? (
        <button
          type="button"
          onClick={() => {
            setToasts([]);
            onOpenInbox();
          }}
          className="toast-in pointer-events-auto rounded-control border border-line-strong bg-surface px-3 py-2 text-left font-mono text-meta text-muted transition-colors duration-150 hover:bg-panel hover:text-fg"
        >
          +{hidden} more · open notifications
        </button>
      ) : null}
      {shown.map((n) => (
        <Toast key={n.id} n={n} onDismiss={() => dismiss(n.id)} />
      ))}
      <ServerSwitchedCard />
      <DesktopOpenCard />
      <NotifyAskCard />
      <UpdateReadyCard />
    </div>
  );
}

/** A notification's or waiting session's action: Open in its harness, else its resume command; none once its connection was replaced. */
function useNotificationAction() {
  const action = useSessionAction();
  const harnesses = useHarnesses();
  return (n: Pick<Notification, "connectionId" | "links">): SessionAction | null => (harnesses.retired(n.connectionId) ? null : action(n));
}

type RowSession = { action: SessionAction | null; waiting: boolean; answered?: boolean; agentRun?: boolean };

/**
 * The resume command a row or toast shows under its meta: only while the session waits on the user there (`waiting`,
 * Stage can't answer it on the row, not an agent-run task). Task detail keeps it otherwise.
 */
const rowResume = ({ action, waiting, answered = false, agentRun = false }: RowSession): string | null =>
  action?.kind === "resume" && waiting && !answered && !agentRun ? action.command : null;

/**
 * Open in <harness>, primary while waiting unless Stage answers it on the row (`answered`); a resume command is a line
 * of its own (rowResume). A waiting session with neither is answered where it runs: say so instead of offering
 * nothing. Nothing for an agent-run task (`agentRun`): Stage follows no session for it, and its question is answered on
 * the task.
 */
function RowSessionButton({ action, harness, waiting, answered = false, checking = false, agentRun = false, connectionId }: RowSession & {
  harness: string;
  connectionId: number;
  /** Whether Stage can answer it is not known here (yet): claim nothing about where to answer. */
  checking?: boolean;
}) {
  if (agentRun || action?.kind === "resume") return null;
  if (action === null) return waiting && !answered && !checking ? <AnswerElsewhere connectionId={connectionId} /> : null;
  return <SessionActionButton action={action} name={harness} small variant={waiting && !answered ? "primary" : "secondary"} connectionId={connectionId} />;
}

function Toast({ n, onDismiss }: { n: Notification; onDismiss: () => void }) {
  const action = useNotificationAction()(n);
  const resume = isReview(n) ? null : rowResume({ action, waiting: stillWaiting(n), agentRun: n.agentRun });
  const { name } = useHarnesses();
  const sticky = n.event === "needs_input";
  const [paused, setPaused] = useState(false);
  const remaining = useRef(TOAST_MS);
  const onDismissRef = useRef(onDismiss);
  useEffect(() => {
    onDismissRef.current = onDismiss;
  });

  useEffect(() => {
    if (sticky || paused) return;
    const started = Date.now();
    const timer = window.setTimeout(() => onDismissRef.current(), remaining.current);
    return () => {
      window.clearTimeout(timer);
      remaining.current = Math.max(1000, remaining.current - (Date.now() - started));
    };
  }, [sticky, paused]);

  const project = projectOf(n);
  const where = useWhere(n.connectionId);
  const start = useNotificationStart(startable(n) ? n.taskId : null, onDismiss);
  return (
    <div
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
      className="toast-in pointer-events-auto flex flex-col overflow-clip rounded-panel border border-line-strong bg-surface"
    >
      {sticky ? (
        // The Needs Input Mark Rule: a sticky toast is named by its band, not a chip, so it reads as a different kind.
        <div className="flex items-center justify-between gap-2 border-b border-need/45 bg-need/14 px-3 py-1.5 font-mono text-meta-sm text-need-fg">
          <span className="flex items-center gap-2 uppercase tracking-[0.1em]">
            <Marker tone="need" />
            {notificationEventLabel(n.event, notificationSubject(n))}
          </span>
          <RelTime at={n.createdAt} className="tabular" />
        </div>
      ) : null}
      <div className="flex flex-col gap-1 px-3 py-2">
        <div className="flex items-center justify-between gap-2">
          <span className="flex min-w-0 items-baseline gap-1.5">
            <TaskNumber taskId={n.taskId} />
            <TextLink to={notificationPath(n)} onClick={onDismiss} title={n.title} className="min-w-0 truncate text-body font-medium">
              {n.title}
            </TextLink>
          </span>
          <IconButton variant="ghost" small onClick={onDismiss} label="Dismiss notification" icon={IconClose} className="-my-1 -mr-1.5" />
        </div>
        <MessageText text={n.text} className="line-clamp-4" />
        <div className="flex flex-wrap items-center justify-between gap-x-2.5 gap-y-1.5">
          <div className="flex min-w-0 items-center gap-2">
            {sticky ? null : <NotificationEventBadge event={n.event} subject={notificationSubject(n)} />}
            <Meta className="flex min-w-0 flex-wrap items-center gap-x-2">
              <NotificationProject n={n} />
              {where === null ? null : <NotificationWhere where={where} taskId={n.taskId} separated={project !== ""} />}
              {sticky ? null : (
                <span className="flex shrink-0 items-center gap-2">
                  {project === "" && where === null ? null : <MetaDot />}
                  <RelTime at={n.createdAt} className="tabular" />
                </span>
              )}
            </Meta>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-1.5">
            {start.error === null ? null : (
              <InlineError truncate className="min-w-0 basis-full text-right">
                {start.error}
              </InlineError>
            )}
            {startable(n) ? <StartButton taskId={n.taskId} start={start} explain /> : null}
            <ToastView n={n} onDismiss={onDismiss} />
            {/* A toast reads no requests: View opens the task, which answers it or says where to. */}
            {isReview(n) ? null : <RowSessionButton action={action} harness={name(n.connectionId)} waiting={stillWaiting(n)} checking={n.taskId !== null} agentRun={n.agentRun} connectionId={n.connectionId} />}
          </div>
        </div>
        {resume === null ? null : <ResumeCommand command={resume} connectionId={n.connectionId} />}
      </div>
    </div>
  );
}

function ToastView({ n, onDismiss }: { n: Notification; onDismiss: () => void }) {
  const navigate = useNavigate();
  return (
    <Button
      small
      onClick={() => {
        onDismiss();
        void navigate(notificationPath(n));
      }}
    >
      {isReview(n) ? "Review" : n.event === "update_blocked" ? "See the fix" : "View"}
    </Button>
  );
}

// ---- Drawer ----

/** `waits`: the Needs input group, framed in need (The Needs Input Mark Rule). */
type Group = { label: string; waits: boolean; items: InboxRow[] };

function groupByDay(rows: InboxRow[], now: Date = new Date()): Group[] {
  const today = new Date(now);
  today.setHours(0, 0, 0, 0);
  const yesterday = new Date(today);
  yesterday.setDate(yesterday.getDate() - 1);
  const groups: Group[] = [
    { label: "Needs input", waits: true, items: [] },
    { label: "Today", waits: false, items: [] },
    { label: "Yesterday", waits: false, items: [] },
    { label: "Earlier", waits: false, items: [] },
  ];
  for (const row of rows) {
    const n = row.group;
    const t = new Date(n.createdAt).getTime();
    const index = n.reviewPending || n.currentState === "needs_input" ? 0 : t >= today.getTime() ? 1 : t >= yesterday.getTime() ? 2 : 3;
    const g = groups[index];
    g?.items.push(row);
  }
  return groups.filter((g) => g.items.length > 0);
}

const INBOX_TABS: readonly InboxFilter[] = ["unread", "all"];

/**
 * Opening the drawer reads nothing: a group is read when its row is opened or acted on, or by Mark all read. Every open starts on Unread.
 */
export function NotificationsDrawer({ onClose }: { onClose: () => void }) {
  const api = useApi();
  const { notifications } = usePlatform();
  const qc = useQueryClient();
  const [tab, setTab] = useState<InboxFilter>("unread");
  const inbox = useNotificationInbox(tab);
  const push = useQuery({
    queryKey: keys.device.push,
    queryFn: () => notifications?.state() ?? Promise.resolve(undefined),
    refetchInterval: false,
    enabled: notifications !== undefined,
  });
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  // Unread tab: groups shown this visit stay (read) after they leave the unread list, so rows never jump.
  const [kept, setKept] = useState<ReadonlyMap<string, NotificationGroup>>(new Map());
  // Groups read here (newest event id then) whose refetch has not landed yet.
  const [readNow, setReadNow] = useState<ReadonlyMap<string, number>>(new Map());
  const markGroupsRead = useMarkNotificationGroupsRead();
  const readAll = useMutation({
    mutationFn: api.markNotificationsRead,
    onSettled: () => invalidateNotificationReads(qc),
  });

  // Opening the inbox clears all system notifications.
  useEffect(() => {
    void notifications?.closeShown();
  }, [notifications]);

  const items = mergeInboxPages(inbox.data?.pages ?? []);
  if (tab === "unread" && items.some((n) => kept.get(n.key) !== n)) {
    setKept((previous) => new Map([...previous, ...items.map((n): [string, NotificationGroup] => [n.key, n])]));
  }
  const rows = inboxRows(items, tab === "unread" ? kept : new Map(), readNow);
  const firstPage = inbox.data?.pages[0];
  const silent = silentSessions(tab, firstPage);
  const unreadCount = firstPage?.unread ?? 0;

  const switchTab = (next: InboxFilter) => {
    setTab(next);
    setKept(new Map());
  };
  const readGroup = (group: NotificationGroup) => {
    if (!rows.some((row) => row.unread && row.group.key === group.key)) return;
    setReadNow((previous) => new Map([...previous, [group.key, group.id]]));
    markGroupsRead([group.key]);
  };
  const markAllRead = () => {
    if (firstPage === undefined || firstPage.latestId < 1) return;
    setReadNow((previous) => new Map([...previous, ...rows.map((row): [string, number] => [row.group.key, row.group.id])]));
    readAll.mutate(firstPage.latestId);
  };

  const toggleHistory = (key: string) =>
    setExpanded((previous) => {
      const next = new Set(previous);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });

  const note = pushFooterNote(push.isError ? undefined : push.data, notifications?.channel);
  const footer =
    note === null ? null : (
      <Hint>
        {note} ·{" "}
        <TextLink to="/settings/notifications" onClick={onClose} variant="rest" className="text-fg">
          Settings
        </TextLink>
      </Hint>
    );

  return (
    <Drawer title="Notifications" onClose={onClose} footer={footer ?? undefined}>
      <div className="mb-3 flex items-center justify-between gap-2">
        <Segmented
          label="Show notifications"
          small
          value={tab}
          onChange={switchTab}
          options={INBOX_TABS.map((value) => ({
            value,
            label: value === "all" ? "All" : "Unread",
          }))}
        />
        <Button small variant="ghost" disabled={unreadCount === 0} busy={readAll.isPending} onClick={markAllRead}>
          Mark all read
        </Button>
      </div>
      <QueryState isPending={inbox.isPending} error={inbox.error} hasData={rows.length > 0 || silent.length > 0}>
        {rows.length === 0 && silent.length === 0 ? (
          tab === "unread" ? (
            <EmptyState
              action={
                <Button small variant="ghost" onClick={() => switchTab("all")}>
                  Show all
                </Button>
              }
            >
              All caught up.
            </EmptyState>
          ) : (
            <EmptyState>No notifications in the last 30 days. Needs input, failed, ready and done events land here.</EmptyState>
          )
        ) : (
          <div className="flex flex-col gap-2">
            {groupByDay(rows).map((g) => (
              <section key={g.label} className={cx("overflow-clip rounded-panel border", panelFrameClass(g.waits ? "need" : undefined))}>
                <PanelHeader as="h3" tone={g.waits ? "need" : undefined} title={g.label} meta={<span className="tabular">{g.items.length}</span>} />
                <RowList>
                  {g.items.map(({ group: n, unread }) => (
                    <Row bare key={n.key}>
                      <NotificationRow
                        n={n}
                        unread={unread}
                        expanded={expanded.has(n.key)}
                        onToggle={() => toggleHistory(n.key)}
                        onRead={() => readGroup(n)}
                        onNavigate={onClose}
                      />
                    </Row>
                  ))}
                </RowList>
              </section>
            ))}
            {inbox.hasNextPage ? (
              <Button className="self-start" busy={inbox.isFetchingNextPage} onClick={() => void inbox.fetchNextPage()}>
                {inbox.isFetchNextPageError ? "Try loading more again" : "Load more"}
              </Button>
            ) : null}
            {silent.length === 0 ? null : <WaitingOutside sessions={silent} onNavigate={onClose} />}
          </div>
        )}
      </QueryState>
      {inbox.error === null ? null : (
        <div className="mt-3 flex flex-col items-start gap-2">
          {items.length === 0 ? null : <ErrorText error={inbox.error} />}
          <Button small busy={inbox.isFetching} onClick={() => void inbox.refetch()}>
            Retry notifications
          </Button>
        </div>
      )}
      {readAll.error === null ? null : <ErrorText error={readAll.error} />}
    </Drawer>
  );
}

/** A row's state in words, its tone, and whether that work runs now. */
const notificationState = (n: NotificationGroup, live: boolean): { label: string; tone: ChipTone; running: boolean } => {
  // A ready task still in backlog reads "ready", and a completed task whose run stays done reads "completed": that is
  // its current state.
  if (!live || startable(n) || (n.event === "completed" && n.currentState === "done")) {
    return { label: notificationEventLabel(n.event, notificationSubject(n)), tone: notificationEventTone(n.event), running: false };
  }
  if (n.currentState === null) return { label: "unavailable", tone: "idle", running: false };
  return { label: taskStateLabel(n.currentState), tone: taskStateTone(n.currentState), running: isLiveState(n.currentState) };
};

/** A waiting row's state: `needs input`, or, when nothing on this device answers it (`elsewhere`), where to: `answer in T3 on travelbook`. */
function WaitingState({ connectionId, elsewhere }: { connectionId: number; elsewhere: boolean }) {
  const place = useAnswerPlace(connectionId);
  return (
    <StateLead tone="need" hollow={false} live={false}>
      {!elsewhere || place === null ? taskStateLabel("needs_input") : (
        <>
          answer in <HarnessLabel kind={place.harness} className="align-bottom" />
          {place.machine === undefined ? null : <> on <MachineName name={place.machine.label} look={place.machine} className="align-bottom text-fg" /></>}
        </>
      )}
    </StateLead>
  );
}

/**
 * A notification as a compact work row (DESIGN.md "Notifications drawer"). Unread is the title alone: semibold ink,
 * against a muted regular one once read. Opening the row, or using its action, reads it.
 */
function NotificationRow({ n, unread, expanded, onToggle, onRead, onNavigate }: {
  n: NotificationGroup;
  unread: boolean;
  expanded: boolean;
  onToggle: () => void;
  onRead: () => void;
  onNavigate: () => void;
}) {
  const historyId = useId();
  const action = useNotificationAction()(n);
  const { name } = useHarnesses();
  const subject = notificationSubject(n);
  // Tasks and sessions have a live state; a tree or schedule row reads as its event.
  const live = subject === "task" || subject === "session";
  const waiting = live && (n.reviewPending === true || n.currentState === "needs_input");
  // The task's requests Stage can answer: one approval on the row, else Answer on the task.
  // Teams v1 (#903, #908): a row whose session details the server left out is someone else's run: no request read.
  const teams = useActiveTeam() !== null;
  const { requests, ready: checked } = useSessionRequests({ taskId: notificationRequestsTask(n, teams), connectionId: n.connectionId, needsInput: waiting, agentRun: n.agentRun });
  const answer = useRowRequest(n.taskId, requests);
  const resume = rowResume({ action, waiting, answered: answer.action !== null, agentRun: n.agentRun });
  const start = useNotificationStart(startable(n) ? n.taskId : null);
  const state = notificationState(n, live);
  const path = notificationPath(n);
  // Cut on the title itself, so its ellipsis takes its color.
  const titleClass = cx("block max-w-full truncate text-small", unread ? "font-semibold" : "font-normal text-muted");
  const title = (
    <>
      {unread ? <span className="sr-only">Unread: </span> : null}
      {n.title}
    </>
  );
  // One action at most. A task's page has Open once nothing waits; a session no task owns has no other way there.
  const main = n.reviewPending && isReview(n) ? (
    <Link to={path} onClick={onNavigate} className={cx(buttonClass("primary", true), slotClass)}>Review</Link>
  ) : startable(n) ? (
    <StartButton taskId={n.taskId} start={start} className={slotClass} />
  ) : answer.action !== null && n.taskId !== null ? (
    <RowRequestControls action={answer.action} taskId={n.taskId} busy={answer.busy} onRespond={answer.onRespond} onNavigate={onNavigate} slotClass={slotClass} />
  ) : action?.kind === "open" && !n.agentRun && (waiting || subject === "session") ? (
    <SessionActionButton action={action} name={name(n.connectionId)} small brief variant={waiting ? "primary" : "secondary"} connectionId={n.connectionId} className={slotClass} />
  ) : null;
  return (
    <CompactWorkRow
      kind={subject}
      id={n.taskId ?? undefined}
      need={waiting}
      place={[n.projectTitle === null ? null : { key: "project", node: <RowProject id={n.projectId} title={n.projectTitle} linkClassName={rowLiftClass} onNavigate={onNavigate} /> }]}
      age={age(n.createdAt)}
      ageTitle={dateTime(n.createdAt)}
      title={path === INBOX_PATH ? (
        // No page to open: pressing it only reads it.
        <button type="button" data-row-target="" aria-disabled={!unread} onClick={onRead} title={n.title} className={cx(rowTargetClass, titleClass)}>
          {title}
        </button>
      ) : (
        <TextLink
          to={path}
          variant="row"
          onClick={() => {
            onRead();
            onNavigate();
          }}
          title={n.title}
          className={titleClass}
        >
          {title}
        </TextLink>
      )}
      note={(
        <>
          <RowRequestLine action={answer.action} className={cx(rowTipClass, "text-meta-sm! leading-4 [word-spacing:-2px]")} />
          <MessageText text={n.text} />
        </>
      )}
      status={waiting ? (
        <WaitingState connectionId={n.connectionId} elsewhere={!n.reviewPending && action === null && answer.action === null && checked && !n.agentRun} />
      ) : (
        <StateLead tone={state.tone} hollow={false} live={state.running} ink={state.label === "ready"}>{state.label}</StateLead>
      )}
      fold={n.eventCount < 2 ? null : (
        <button
          type="button"
          onClick={onToggle}
          aria-expanded={expanded}
          aria-controls={historyId}
          aria-label={`${n.eventCount} updates to ${n.title}`}
          // The hit area reaches past the text without growing the row.
          className={cx(rowLiftClass, "inline-flex items-center gap-0.5 align-bottom hover:text-fg before:absolute before:-inset-x-2 before:-inset-y-2.5")}
        >
          {n.eventCount} updates
          <DisclosureChevron open={expanded} size={12} />
        </button>
      )}
      action={main === null ? null : (
        // Acting on the row reads it.
        <div
          className="flex items-center gap-1"
          onClickCapture={(event) => {
            if (event.target instanceof Element && event.target.closest("a,button") !== null) onRead();
          }}
        >
          {main}
        </div>
      )}
    >
      {resume === null ? null : <ResumeCommand command={resume} connectionId={n.connectionId} className={rowLiftClass} />}
      {start.explain && start.reason !== undefined ? <Hint className={rowTipClass}><MachineText text={start.reason} machine={start.machine} /></Hint> : null}
      {start.error === null ? null : (
        <InlineError truncate className={rowTipClass}>
          {start.error}
        </InlineError>
      )}
      {answer.error === null ? null : (
        <div className={rowLiftClass}>
          <ErrorText error={answer.error} />
        </div>
      )}
      {n.eventCount < 2 ? null : (
        <div id={historyId} hidden={!expanded} className={rowLiftClass}>
          {expanded ? <NotificationHistory groupKey={n.key} /> : null}
        </div>
      )}
    </CompactWorkRow>
  );
}

function MetaDot({ className }: { className?: string }) {
  return <span aria-hidden="true" className={className}>·</span>;
}

function NotificationEventLabel({ event, subject }: { event: NotificationEvent; subject: NotificationSubject }) {
  return (
    <span className={cx(toneClass(notificationEventTone(event)), "font-mono text-meta-sm text-[var(--cf)]")}>
      {notificationEventLabel(event, subject)}
    </span>
  );
}

function NotificationHistory({ groupKey }: { groupKey: string }) {
  const history = useNotificationHistory(groupKey);
  const events = history.data?.pages.flatMap((page) => page.notifications) ?? [];
  const unique = [...new Map(events.map((event) => [event.id, event])).values()];
  return (
    <div className="mt-2 flex flex-col gap-2">
      <QueryState isPending={history.isPending} error={history.error} hasData={unique.length > 0}>
        {unique.length === 0 ? <EmptyState>No notifications in the last 30 days.</EmptyState> : (
          <ol aria-label="Notification history, newest first" className="ml-[3px] w-[calc(100%-3px)] border-l border-line-strong pl-4">
            {unique.map((event) => (
              <li
                key={event.id}
                className={cx(toneClass(notificationEventTone(event.event)), "relative py-1")}
              >
                <Marker tone={notificationEventTone(event.event)} className="absolute top-2.5 -left-[19.5px] outline-3 outline-surface" />
                <div className="flex items-baseline justify-between gap-3">
                  <NotificationEventLabel event={event.event} subject={notificationSubject(event)} />
                  <RelTime at={event.createdAt} className="shrink-0 font-mono text-meta-sm tabular text-muted" />
                </div>
                <MessageText text={event.text} />
              </li>
            ))}
          </ol>
        )}
      </QueryState>
      {history.hasNextPage ? (
        <Button small className="self-start" busy={history.isFetchingNextPage} onClick={() => void history.fetchNextPage()}>
          Older updates
        </Button>
      ) : null}
      {history.error === null ? null : (
        <>
          {unique.length === 0 ? null : <ErrorText error={history.error} />}
          <Button small className="self-start" busy={history.isFetching} onClick={() => void history.refetch()}>
            Retry history
          </Button>
        </>
      )}
    </div>
  );
}

/**
 * Sessions waiting outside Stage (it never launched them; they never notify): last under All, folded to a header
 * with their count until opened. Not remembered: each opening of the inbox starts folded.
 */
function WaitingOutside({ sessions, onNavigate }: { sessions: WaitingSession[]; onNavigate: () => void }) {
  const [open, setOpen] = useState(false);
  const bodyId = useId();
  const harnesses = useHarnesses();
  const names = new Set(sessions.map((session) => harnesses.name(session.connectionId)));
  const [only] = names;
  const title = names.size === 1 && only !== undefined ? `Waiting in ${only}` : "Waiting outside Stage";
  return (
    <section className={cx("overflow-clip rounded-panel border", panelFrameClass("need"))}>
      <PanelHeader
        as="h3"
        tone="need"
        ruled={open}
        title={
          <DisclosureButton open={open} onClick={() => setOpen((o) => !o)} aria-controls={bodyId} className="label-caps text-inherit after:absolute after:inset-0">
            {title}
          </DisclosureButton>
        }
        meta={<span className="tabular">{sessions.length} {sessions.length === 1 ? "session" : "sessions"}</span>}
      />
      <div id={bodyId} hidden={!open}>
        {open ? (
          <RowList>
            {sessions.map((session) => (
              <Row bare key={`${session.connectionId}:${session.externalSessionId}`}>
                <SilentWaitingRow session={session} onNavigate={onNavigate} />
              </Row>
            ))}
          </RowList>
        ) : null}
      </div>
    </section>
  );
}

/**
 * Current attention only. No event timestamp, history, unread marker or read mutation. A session Stage discovered
 * is not a task: the row only opens or resumes it in its harness. Its title falls back to where it runs when it has
 * none of its own (sessionRowTitle); the place repeats beneath only when it adds something.
 */
function SilentWaitingRow({ session, onNavigate }: { session: WaitingSession; onNavigate: () => void }) {
  const action = useNotificationAction()(session);
  const resume = rowResume({ action, waiting: true });
  const { name } = useHarnesses();
  const harness = name(session.connectionId);
  const title = sessionRowTitle(session, harness);
  const place = session.projectTitle ?? folderName(session.directory) ?? harness;
  return (
    <CompactWorkRow
      kind="session"
      need
      place={[place === title ? null : { key: "place", node: session.projectTitle === null
        ? <span title={session.directory ?? place} className={cx(rowTipClass, "text-fg")}>{place}</span>
        : <RowProject id={session.projectId} title={session.projectTitle} linkClassName={rowLiftClass} onNavigate={onNavigate} /> }]}
      age={null}
      title={<span title={session.directory ?? title} className="text-small font-medium">{title}</span>}
      status={<WaitingState connectionId={session.connectionId} elsewhere={action === null} />}
      action={action?.kind === "open" ? <SessionActionButton action={action} name={harness} small brief variant="primary" connectionId={session.connectionId} className={slotClass} /> : null}
    >
      {resume === null ? null : <ResumeCommand command={resume} connectionId={session.connectionId} />}
    </CompactWorkRow>
  );
}
