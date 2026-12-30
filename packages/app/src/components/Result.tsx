// Teams v1 published result (#901, #908; DESIGN.md "Result"): the ruled panel on the Task tab and its compact section
// in the tree side panel. Only the summary the server returned, never filled from a reply; its pull request, commit and
// links show in Work (WorkDetails.tsx). Review, acceptance and progress stay where they were. Logic: lib/result.ts.
import { lazy, Suspense } from "react";
import type { PublishedResult } from "../api/types.ts";
import { NO_RESULT, NO_SUMMARY, plainSummary, RESULT_SOURCE } from "../lib/result.ts";
import { Button, EmptyState, ErrorText, Panel, RelTime } from "./ui.tsx";

const ReplyMarkdown = lazy(() => import("./ReplyMarkdown.tsx"));

/** The read state a caller hands in: a failed read of the work offers Retry, never a stale "No result published". */
interface ReadState {
  error?: unknown;
  onRetry?: (() => void) | undefined;
}

/** The mono meta of a published result: when, and how it reached Stage. */
function ResultMeta({ result }: { result: PublishedResult }) {
  return (
    <span className="font-mono text-meta text-muted">
      <RelTime at={result.publishedAt} prefix="published" /> · {RESULT_SOURCE[result.source]}
    </span>
  );
}

function Summary({ text, compact }: { text: string; compact: boolean }) {
  if (compact) {
    const plain = plainSummary(text);
    return <p className="line-clamp-4 break-words text-small" title={plain}>{plain}</p>;
  }
  return (
    <Suspense fallback={<p className="whitespace-pre-wrap break-words">{text}</p>}>
      <ReplyMarkdown text={text} />
    </Suspense>
  );
}

function ResultBody({ result, compact }: { result: PublishedResult; compact: boolean }) {
  const summary = result.summary?.trim() ?? "";
  return summary === "" ? <EmptyState>{NO_SUMMARY}</EmptyState> : <Summary text={summary} compact={compact} />;
}

function RetryRead({ error, onRetry }: ReadState) {
  return (
    <div className="flex flex-col gap-2">
      <ErrorText error={error} />
      {onRetry === undefined ? null : <div><Button small onClick={onRetry} className="max-md:h-11">Retry</Button></div>}
    </div>
  );
}

/**
 * The Task tab's Result panel: the published result, or "No result published." once the run finished without one.
 * A failed read of the task shows its error and Retry instead of claiming there is nothing.
 */
export function ResultPanel({ result, error, onRetry }: { result: PublishedResult | undefined } & ReadState) {
  const failed = error !== undefined && error !== null;
  return (
    <Panel title="Result" meta={result === undefined ? undefined : <ResultMeta result={result} />}>
      {result !== undefined ? <ResultBody result={result} compact={false} />
        : failed ? <RetryRead error={error} onRetry={onRetry} />
        : <EmptyState>{NO_RESULT}</EmptyState>}
    </Panel>
  );
}

/** The tree side panel's compact result: summary clamped to four lines. */
export function ResultSection({ result, error, onRetry }: { result: PublishedResult | undefined } & ReadState) {
  const failed = error !== undefined && error !== null;
  return result !== undefined ? (
    <div className="flex min-w-0 flex-col gap-2">
      <ResultMeta result={result} />
      <ResultBody result={result} compact />
    </div>
  ) : failed ? <RetryRead error={error} onRetry={onRetry} /> : <EmptyState>{NO_RESULT}</EmptyState>;
}
