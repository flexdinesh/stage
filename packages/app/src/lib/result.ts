// Published results in the app (#901, #908, docs/api.md "Published results"). Stage publishes a finished run's
// shareable result to everyone who sees the task: Team work every member, private work its owner; in personal mode
// (its implicit team) the one person. Not team UX, so it shows the same with or without an active team. The app
// shows only what the server returned (summary, links, pull request, commit) and never fills a gap from a reply.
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

/**
 * Whether a task shows its Result panel: `result` when one was published, `none` once its run finished without one,
 * null otherwise.
 */
export function resultPanel(task: { result?: PublishedResult | undefined; status: TaskStatus; acceptanceId: number | null }): "result" | "none" | null {
  if (task.result !== undefined) return "result";
  return task.status === "to_review" || task.status === "completed" || task.acceptanceId !== null ? "none" : null;
}

const http = (value: string | undefined): string | null => (value !== undefined && /^https?:\/\//i.test(value) ? value : null);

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

export interface ResultFields {
  summary: string | null;
  pr: { href: string; label: string } | null;
  commit: { full: string; short: string } | null;
  links: { label: string; href: string }[];
}

/** The fields a Result panel renders: each omitted when absent, links without an http(s) address dropped. */
export function resultFields(r: PublishedResult): ResultFields {
  const summary = r.summary?.trim() ?? "";
  const prHref = http(r.prUrl);
  const links: ResultFields["links"] = [];
  for (const link of r.links ?? []) {
    const href = http(link.url);
    if (href === null) continue;
    const label = link.label.trim();
    links.push({ href, label: label === "" ? prLabel(href) : label });
  }
  return {
    summary: summary === "" ? null : summary,
    pr: prHref === null ? null : { href: prHref, label: prLabel(prHref) },
    commit: r.commit === undefined || r.commit === "" ? null : { full: r.commit, short: r.commit.slice(0, 7) },
    links,
  };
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

/** Whether `fields` has anything to show beyond the summary. */
export const hasDetails = (f: ResultFields): boolean => f.pr !== null || f.commit !== null || f.links.length > 0;
