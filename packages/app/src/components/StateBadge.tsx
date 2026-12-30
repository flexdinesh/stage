import type { NotificationEvent, TaskState } from "../api/types.ts";
import { notificationEventLabel, notificationEventTone, type NotificationSubject } from "../lib/notification-events.ts";
import { REVIEW_MEANING, isLiveState, statusTagTitle, type StatusChip } from "../lib/tasks.ts";
import { Chip, cx, type ChipTone } from "./ui.tsx";

const TASK_TONES: Record<TaskState, ChipTone> = {
  backlog: "idle",
  launching: "run",
  running: "run",
  needs_input: "need",
  done: "done",
  failed: "bad",
  interrupted: "bad",
  cancelled: "idle",
};

const TASK_LABELS: Record<TaskState, string> = {
  backlog: "backlog",
  launching: "Launch unconfirmed",
  running: "running",
  needs_input: "needs input",
  done: "run finished",
  failed: "failed",
  interrupted: "interrupted",
  cancelled: "cancelled",
};

export const taskStateLabel = (s: TaskState) => TASK_LABELS[s];
export const taskStateTone = (s: TaskState) => TASK_TONES[s];

const STATUS_VIEW: Record<StatusChip, { label: string; tone: ChipTone }> = {
  backlog: { label: "backlog", tone: "idle" },
  running: { label: "running", tone: "run" },
  needs_input: { label: "needs input", tone: "need" },
  to_review: { label: "to review", tone: "review" },
  failed: { label: "failed", tone: "bad" },
  paused: { label: "paused", tone: "idle" },
  completed: { label: "completed", tone: "ok" },
  closed: { label: "closed", tone: "idle" },
};

/** Label and tone of a status chip (see `statusChip`): eight chips, color only on states (ADR 0031). */
export const statusChipView = (c: StatusChip): { label: string; tone: ChipTone } => STATUS_VIEW[c];

/**
 * The detail beside a status chip (`statusTag`): Ink mono text, no box and no hue, so the chip keeps the state's
 * color. Renders nothing without a tag.
 */
export const StatusTag = ({ tag, className }: { tag: string | null; className?: string | undefined }) =>
  tag === null ? null : (
    <span title={statusTagTitle(tag)} className={cx("font-mono text-meta text-fg", className)}>
      {tag}
    </span>
  );

/** Who finished it (`outcomeProvenance`): muted mono meta. Renders nothing while open. */
export const OutcomeProvenance = ({ line, className }: { line: string | null; className?: string | undefined }) =>
  line === null ? null : <span className={cx("font-mono text-meta break-words text-muted", className)}>{line}</span>;

/** A notification event's chip (lib/notification-events.ts): `subject` tells a session's done from an older task's. */
export const NotificationEventBadge = ({ event, subject }: { event: NotificationEvent; subject?: NotificationSubject }) => (
  <Chip tone={notificationEventTone(event)} dot>
    {notificationEventLabel(event, subject)}
  </Chip>
);

/**
 * Beside a "to review" chip when the review policy held the run for a person (see `heldForReview`): Ink mono text, no
 * box and no hue, so the chip keeps the state's color.
 */
export const ReviewRequiredMark = ({ className }: { className?: string | undefined }) => (
  <span title={`Review required. ${REVIEW_MEANING.required}`} className={cx("font-mono text-meta text-fg", className)}>
    review required
  </span>
);

/** An execution state's chip. `current`: the state it has now (a past one, in a timeline, never moves). */
export const TaskStateBadge = ({ state, current = false, className }: { state: TaskState; current?: boolean; className?: string | undefined }) => (
  <Chip tone={TASK_TONES[state]} dot live={current && isLiveState(state)} className={className}>
    {TASK_LABELS[state]}
  </Chip>
);
