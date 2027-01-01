export const reviewIdPattern = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/;
export const REVIEW_PREFIX = "#review-";
export const reviewPath = (id: number, marker: string) => `${taskSessionPath(id)}${REVIEW_PREFIX}${marker}`;

export const REQUESTS_ANCHOR = "requests";

export const taskPath = (taskId: number) => `/tasks/${taskId}`;

export function taskSessionPath(taskId: number, attempt?: number | null): string {
  const path = `${taskPath(taskId)}/session`;
  return attempt == null ? path : `${path}/${attempt}`;
}

export const requestsPath = (taskId: number) => `${taskSessionPath(taskId)}#${REQUESTS_ANCHOR}`;

/** Attempt zero is a session Stage tracked without launching it. Undefined selects the current session. */
export function parseAttempt(value: string | undefined): number | undefined | null {
  if (value === undefined) return undefined;
  const attempt = Number(value);
  return /^\d+$/.test(value) && Number.isSafeInteger(attempt) ? attempt : null;
}
