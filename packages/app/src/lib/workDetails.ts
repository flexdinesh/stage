// Work details in the app (ADR 0039, DESIGN.md "Work"): the pull requests, branch, commit, worktree and links a task's
// agent or a person recorded. Stage shows them as recorded and checks none with a forge. Pure: no React, no platform.
import type { PullRequest, PullRequestState, ReportLink, Task, WorkDetails, WorkDetailsRequest } from "../api/types.ts";
import { prLabel } from "./result.ts";

/** What the Work panel says once the task has run and nothing was recorded. */
export const NO_WORK = "No pull request, branch or links reported.";

export const PULL_REQUEST_STATES: readonly PullRequestState[] = ["draft", "open", "merged", "closed"];

export const isPullRequestState = (value: string): value is PullRequestState => PULL_REQUEST_STATES.some((s) => s === value);

/** Whether a task shows its Work panel: anything recorded, or it has run (so there may be something to add). */
export function showsWork(task: Pick<Task, "work" | "state" | "launchAttempt">): boolean {
  return task.work !== undefined || task.state !== "backlog" || task.launchAttempt > 0;
}

const isHttp = (url: string): boolean => /^https?:\/\//i.test(url);

/** What the panel lists: entries without an http(s) address dropped, null when nothing is left to show. */
export function workView(work: WorkDetails | undefined): WorkDetails | null {
  if (work === undefined) return null;
  const view = { ...work, pullRequests: work.pullRequests.filter((p) => isHttp(p.url)), links: work.links.filter((l) => isHttp(l.url)) };
  const rows = [view.branch, view.commit, view.worktree].some((v) => v !== undefined) || view.links.length > 0;
  return rows || view.pullRequests.length > 0 ? view : null;
}

/** The edit form's fields; `key` keeps a row's identity while its text changes. */
export interface WorkDraft {
  pullRequests: { key: number; url: string; state: PullRequestState | "" }[];
  branch: string;
  commit: string;
  links: { key: number; label: string; url: string }[];
}

export function workDraft(work: WorkDetails | undefined): WorkDraft {
  return {
    pullRequests: (work?.pullRequests ?? []).map((p, key) => ({ key, url: p.url, state: p.state ?? "" })),
    branch: work?.branch ?? "",
    commit: work?.commit ?? "",
    links: (work?.links ?? []).map((l, key) => ({ key, label: l.label, url: l.url })),
  };
}

const same = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);

const pullRequestsOf = (d: WorkDraft): PullRequest[] =>
  d.pullRequests.flatMap(({ url, state }) => (url.trim() === "" ? [] : [{ url: url.trim(), ...(state === "" ? {} : { state }) }]));

/** Blank rows are dropped; a link without a label takes its address's short name. */
const linksOf = (d: WorkDraft): ReportLink[] =>
  d.links.flatMap(({ label, url }) => {
    if (url.trim() === "" && label.trim() === "") return [];
    return [{ label: label.trim() === "" ? prLabel(url.trim()) : label.trim(), url: url.trim() }];
  });

/**
 * The save: only the fields the form changed, so an agent's update made meanwhile to another field stays. A changed
 * list is sent whole (`replace`). Null when nothing changed.
 */
export function workRequest(work: WorkDetails | undefined, draft: WorkDraft): WorkDetailsRequest | null {
  const before = workDraft(work);
  const pullRequests = pullRequestsOf(draft);
  const links = linksOf(draft);
  const branch = draft.branch.trim();
  const commit = draft.commit.trim();
  const changes = {
    ...(same(pullRequests, pullRequestsOf(before)) ? {} : { pullRequests }),
    ...(same(links, linksOf(before)) ? {} : { links }),
    ...(branch === before.branch ? {} : { branch }),
    ...(commit === before.commit ? {} : { commit }),
  };
  return Object.keys(changes).length === 0 ? null : { ...changes, replace: true };
}
