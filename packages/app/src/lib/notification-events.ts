// Notification events by subject (docs/api.md "Notification rules"): what each event is called, where its row
// opens, and the account filter's groups. Each label names its subject; "done" never stands alone.
import type { Notification, NotificationEvent } from "../api/types.ts";
import type { ChipTone } from "../components/ui/tone.tsx";
import { COMMAND_PREFIX, REVIEW_PREFIX, reviewIdPattern, taskPath, taskSessionPath } from "./taskSession.ts";

/** What a notification is about. An identity-less row reads as a session's. */
export type NotificationSubject = "task" | "tree" | "schedule" | "machine" | "session";

const TASK_URL = /^\/tasks\/\d+(?:\/session)?$/;
const SUBJECT_URL = /^\/(?:(?:trees|schedules)\/\d+|machines\/\d+\/settings)$/;

export function notificationSubject(n: Pick<Notification, "event" | "taskId" | "url">): NotificationSubject {
  if (n.event === "tree_completed") return "tree";
  if (n.event === "schedule_started" || n.event === "schedule_skipped") return "schedule";
  if (n.event === "update_blocked") return "machine";
  // A deleted task's rows keep its URL.
  return n.taskId !== null || TASK_URL.test(n.url) ? "task" : "session";
}

const LABELS: Record<NotificationEvent, string> = {
  needs_input: "needs input",
  failed: "failed",
  ready: "ready",
  completed: "completed",
  agent_message: "message",
  tree_completed: "tree completed",
  schedule_started: "schedule started",
  schedule_skipped: "schedule skipped",
  done: "session finished",
  update_blocked: "update needs you",
};

const TONES: Record<NotificationEvent, ChipTone> = {
  needs_input: "need",
  failed: "bad",
  ready: "idle",
  completed: "ok",
  agent_message: "idle",
  tree_completed: "ok",
  schedule_started: "run",
  schedule_skipped: "idle",
  done: "done",
  update_blocked: "need",
};

/** The event's chip copy. `done` is a session's finished run; on an older task row, the task's ("run finished"). */
export const notificationEventLabel = (event: NotificationEvent, subject: NotificationSubject = "session") =>
  event === "done" && subject === "task" ? "run finished" : LABELS[event];

export const notificationEventTone = (event: NotificationEvent): ChipTone => TONES[event];

/** Where a row with no page of its own (a session no task owns, a deleted task) leads: the inbox itself. */
export const INBOX_PATH = "/?inbox";

export function isReview(n: Pick<Notification, "taskId" | "event" | "url">) {
  if (n.taskId === null || n.event !== "needs_input") return false;
  const session = taskSessionPath(n.taskId);
  return [REVIEW_PREFIX, COMMAND_PREFIX].some((mark) => n.url?.startsWith(session + mark) && reviewIdPattern.test(n.url.slice((session + mark).length)));
}

/** Where a row opens: its task, tree or schedule (a deleted tree or schedule keeps its stored page), its machine's settings, else the inbox. */
export function notificationPath(n: Pick<Notification, "event" | "taskId" | "treeId" | "scheduleId" | "url">): string {
  if (isReview(n)) return n.url;
  if (n.taskId !== null) return n.event === "needs_input" ? taskSessionPath(n.taskId) : taskPath(n.taskId);
  if (n.treeId !== null) return `/trees/${n.treeId}`;
  if (n.scheduleId !== null) return `/schedules/${n.scheduleId}`;
  return SUBJECT_URL.test(n.url) ? n.url : INBOX_PATH;
}

/** One event in the account filter: its label and a short hint naming the trigger (and who does not cause it). */
export interface NotificationEventChoice {
  event: NotificationEvent;
  label: string;
  hint: string;
}

/** The account filter, grouped by subject, in display order (the server's order). */
export const NOTIFICATION_EVENT_GROUPS: readonly { title: string; note?: string; events: readonly NotificationEventChoice[] }[] = [
  {
    title: "Tasks",
    note: "needs input and failed also cover untracked sessions",
    events: [
      { event: "needs_input", label: "Needs input", hint: "waits on you" },
      { event: "failed", label: "Failed", hint: "run failed" },
      { event: "ready", label: "Ready to start", hint: "needs completed, or an agent schedule ran" },
      { event: "completed", label: "Completed", hint: "by harness or agent, not you" },
      { event: "agent_message", label: "Agent message", hint: "an agent has something to tell you" },
    ],
  },
  {
    title: "Trees",
    events: [{ event: "tree_completed", label: "Tree completed", hint: "all tasks completed, not by you" }],
  },
  {
    title: "Schedules",
    events: [
      { event: "schedule_started", label: "Run started", hint: "a cron fire started a task" },
      { event: "schedule_skipped", label: "Run skipped", hint: "skipped or missed" },
    ],
  },
  {
    title: "Untracked sessions",
    events: [{ event: "done", label: "Session finished", hint: "run finished" }],
  },
  {
    title: "Machines",
    events: [{ event: "update_blocked", label: "Update needs you", hint: "a worker can't update on its own" }],
  },
];

/** Every event, in display order. */
export const NOTIFICATION_EVENTS: readonly NotificationEvent[] = NOTIFICATION_EVENT_GROUPS.flatMap((g) => g.events.map((e) => e.event));
