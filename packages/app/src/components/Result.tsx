// Teams v1 published result (#901, #908; DESIGN.md "Result"): the ruled panel on the Task tab and its compact section
// in the tree side panel. Only what the server returned: summary, pull request, commit, links; each left out when
// absent, never filled from a reply. Review, acceptance and progress stay where they were. Logic: lib/result.ts.
import { lazy, Suspense } from "react";
import type { PublishedResult } from "../api/types.ts";
import { hasDetails, NO_RESULT, plainSummary, RESULT_SOURCE, resultFields, type ResultFields } from "../lib/result.ts";
import { Button, CopyButton, Detail, Details, EmptyState, ErrorText, ExternalLink, Panel, RelTime, cx } from "./ui.tsx";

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

function ResultDetails({ fields }: { fields: ResultFields }) {
  return (
    <Details>
      {fields.pr === null ? null : (
        <Detail label="Pull request">
          <ExternalLink href={fields.pr.href} title={fields.pr.href}>{fields.pr.label}</ExternalLink>
        </Detail>
      )}
      {fields.commit === null ? null : (
        <Detail label="Commit">
          {/* The 44px phone Copy keeps the row's height: its margin is taken back so the hash stays on the label's line. */}
          <span className="inline-flex flex-wrap items-center gap-2 max-md:-my-3">
            <span title={fields.commit.full} className="tabular">{fields.commit.short}</span>
            <CopyButton small variant="ghost" text={fields.commit.full} label="Copy" accessibleLabel="Copy commit" className="max-md:h-11" />
          </span>
        </Detail>
      )}
      {fields.links.length === 0 ? null : (
        <Detail label={fields.links.length === 1 ? "Link" : "Links"}>
          <ul aria-label="Result links" className="flex flex-col gap-1">
            {fields.links.map((link, i) => (
              <li key={`${i}:${link.href}`} className="break-words">
                <ExternalLink href={link.href} title={link.href}>{link.label}</ExternalLink>
              </li>
            ))}
          </ul>
        </Detail>
      )}
    </Details>
  );
}

function ResultBody({ result, compact }: { result: PublishedResult; compact: boolean }) {
  const fields = resultFields(result);
  const details = hasDetails(fields);
  if (fields.summary === null && !details) return <EmptyState>Published with no summary or links.</EmptyState>;
  return (
    <div className="flex min-w-0 flex-col gap-3">
      {fields.summary === null ? null : <Summary text={fields.summary} compact={compact} />}
      {details ? <div className={cx(fields.summary !== null && "border-t border-line pt-3")}><ResultDetails fields={fields} /></div> : null}
    </div>
  );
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

/** The tree side panel's compact result: summary clamped to four lines, then the same details. */
export function ResultSection({ result, error, onRetry }: { result: PublishedResult | undefined } & ReadState) {
  const failed = error !== undefined && error !== null;
  return result !== undefined ? (
    <div className="flex min-w-0 flex-col gap-2">
      <ResultMeta result={result} />
      <ResultBody result={result} compact />
    </div>
  ) : failed ? <RetryRead error={error} onRetry={onRetry} /> : <EmptyState>{NO_RESULT}</EmptyState>;
}
