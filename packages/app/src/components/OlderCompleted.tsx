import type { ReactNode } from "react";
import { shortDate } from "../lib/format.ts";
import { ErrorText, ListDivider, LoadMoreRow } from "./ui.tsx";

/**
 * The tail of a Completed group: work completed or closed before the window `since`, read a page at a time on request. Before
 * the first page it is only the Load older control; after, a "Before <date>" divider, the rows (`children`) and the
 * control while more remain. The control keeps its place in the tree across both, so keyboard focus stays on it.
 */
export function OlderCompleted({
  since,
  loaded,
  count,
  total,
  more,
  pending,
  failed,
  error,
  onLoad,
  children,
}: {
  since: string;
  /** The first older page has arrived. */
  loaded: boolean;
  count: number;
  total: number;
  more: boolean;
  pending: boolean;
  failed: boolean;
  error: unknown;
  onLoad: () => void;
  children: ReactNode;
}) {
  const date = shortDate(since);
  return (
    <>
      {loaded ? <ListDivider>{count === 0 ? `Nothing finished before ${date}` : `Before ${date}`}</ListDivider> : null}
      {loaded && count > 0 ? children : null}
      {!loaded && failed ? (
        <div className="border-t border-line px-3 py-2">
          <ErrorText error={error} />
        </div>
      ) : null}
      {!loaded || more ? (
        <LoadMoreRow
          {...(loaded ? { loaded: count, total } : {})}
          label="Load older"
          pending={pending}
          failed={failed}
          onLoad={onLoad}
        />
      ) : null}
    </>
  );
}
