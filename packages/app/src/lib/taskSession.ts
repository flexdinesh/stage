export const reviewIdPattern = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/;
export const REVIEW_PREFIX = "#review-";

/** Opens the elevated command that waits for the viewer. */
export const COMMAND_PREFIX = "#command-";

export const REQUESTS_ANCHOR = "requests";

export const taskPath = (taskId: number) => `/tasks/${taskId}`;

export function taskSessionPath(taskId: number, attempt?: number | null): string {
  const path = `${taskPath(taskId)}/session`;
  return attempt == null ? path : `${path}/${attempt}`;
}

/** What waits for the viewer on a task's session outside its harness: a private request, else an elevated command. */
export function reviewLink(task: { id: number; reviewId?: string; commandId?: string }): string | undefined {
  const mark = task.reviewId !== undefined ? REVIEW_PREFIX + task.reviewId : task.commandId !== undefined ? COMMAND_PREFIX + task.commandId : undefined;
  return mark === undefined ? undefined : taskSessionPath(task.id) + mark;
}

export const requestsPath = (taskId: number) => `${taskSessionPath(taskId)}#${REQUESTS_ANCHOR}`;

/** Attempt zero is a session Stage tracked without launching it. Undefined selects the current session. */
export function parseAttempt(value: string | undefined): number | undefined | null {
  if (value === undefined) return undefined;
  const attempt = Number(value);
  return /^\d+$/.test(value) && Number.isSafeInteger(attempt) ? attempt : null;
}
