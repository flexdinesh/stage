// Published results in the app (#901, #908, docs/api.md "Published results"). Stage publishes a finished run's
// shareable result to everyone who sees the task: Team work every member, private work its owner; in personal mode
// (its implicit team) the one person. Not team UX, so it shows the same with or without an active team. The app
// shows only what the server returned (the summary here, its references in Work) and never fills a gap from a reply.
// Published is not accepted: review and acceptance stay where they were. Pure: no React, no platform.
import type { PublishedResult, TaskStatus } from "../api/types.ts";

/** How the result reached Stage, as the panel's meta words. */
export const RESULT_SOURCE: Record<PublishedResult["source"], string> = {
  report: "reported",
  observation: "from the harness",
  snapshot: "from its acceptance",
};

/** What the Result panel says with no result: only once the run finished (a running task has nothing to publish yet). */
export const NO_RESULT = "No result published.";

/** A published result with only references, which Work shows. */
export const NO_SUMMARY = "Published with no summary.";

/**
 * Whether a task shows its Result panel: `result` when one was published, `none` once its run finished without one,
 * null otherwise.
 */
export function resultPanel(task: { result?: PublishedResult | undefined; status: TaskStatus; acceptanceId: number | null }): "result" | "none" | null {
  if (task.result !== undefined) return "result";
  return task.status === "to_review" || task.status === "completed" || task.acceptanceId !== null ? "none" : null;
}

/** A pull request URL's short name: `owner/repo#9` on GitHub and GitLab paths, else its host and path. */
export function prLabel(url: string): string {
  try {
    const u = new URL(url);
    const gh = /^\/([^/]+)\/([^/]+)\/(?:pull|pulls|-\/merge_requests)\/(\d+)/.exec(u.pathname);
    if (gh !== null) return `${gh[1]}/${gh[2]}#${gh[3]}`;
    return `${u.host}${u.pathname === "/" ? "" : u.pathname}`;
  } catch {
    return url;
  }
}

/**
 * A Markdown summary as one plain paragraph for a clamped preview (the tree side panel): emphasis, code and link
 * marks, headings, quotes and list markers dropped, lines joined with spaces.
 */
export function plainSummary(markdown: string): string {
  return markdown
    .split("\n")
    .map((line) => line.replace(/^\s{0,3}(?:#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)/, "").trim())
    .filter((line) => line !== "" && !/^(?:```|~~~)/.test(line))
    .join(" ")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/(\*\*|__|\*|_|`)(\S(?:.*?\S)?)\1/g, "$2");
}
