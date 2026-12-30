import type { PullRequestState } from "../api/types.ts";
import { IconPullRequest, IconPullRequestClosed, IconPullRequestDraft, IconPullRequestMerged } from "./icons.tsx";

const ICON: Record<PullRequestState, typeof IconPullRequest> = {
  draft: IconPullRequestDraft,
  open: IconPullRequest,
  merged: IconPullRequestMerged,
  closed: IconPullRequestClosed,
};

/** A pull request's icon in its state; the plain one with none recorded. */
export function PullRequestIcon({ state }: { state: PullRequestState | null | undefined }) {
  const Icon = state === undefined || state === null ? IconPullRequest : ICON[state];
  return <Icon size={14} />;
}
