/**
 * Start of the recently completed read (rows completed on the Dashboard or in Tasks linger before leaving, and the live
 * query drops completed tasks): an hour back, floored to the hour so the query key stays stable.
 */
export function recentlyCompletedStart(now: number = Date.now()): string {
  const d = new Date(now - 3600 * 1000);
  d.setMinutes(0, 0, 0);
  return d.toISOString();
}

/**
 * Tasks and Trees views (`?view=`): `open` has work left and is not archived, `completed` ended (completed or closed,
 * archived or not), `all` is everything, archived unfinished work included.
 */
export type WorkView = "open" | "completed" | "all";

export const WORK_VIEWS: readonly { value: WorkView; label: string }[] = [
  { value: "open", label: "Open" },
  { value: "completed", label: "Completed" },
  { value: "all", label: "All" },
];

export const parseWorkView = (v: string | null): WorkView => WORK_VIEWS.find((o) => o.value === v)?.value ?? "open";
