import type { TreeCounts } from "../../api/types.ts";
import { nextActionText, rollupLabel, type Rollup } from "../../lib/trees.ts";
import { Marker, SkeletonBar, cx, toneClass } from "../ui.tsx";

const metrics = [
  { key: "total", label: "Total tasks", color: "text-fg" },
  { key: "completed", label: "Completed", color: "text-ok" },
  { key: "running", label: "Running", color: "text-run" },
  { key: "backlog", label: "Pending", color: "text-fg" },
] satisfies { key: keyof TreeCounts; label: string; color: string }[];

/** The running count's live mark, inline before it; none at zero. */
function RunningMark({ count, className }: { count: number; className: string }) {
  return count > 0 ? <Marker tone="run" live className={cx("inline-grid align-[1px]", className)} /> : null;
}

/** Compact copy for the pinned header. */
export function CompactTreeCounts({ counts }: { counts: TreeCounts }) {
  return (
    <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 font-mono text-meta text-muted tabular">
      {metrics.map(({ key, label, color }) => {
        const unit = key === "total" ? (counts.total === 1 ? "task" : "tasks") : label.toLowerCase();
        return (
          <span key={key} className="whitespace-nowrap">
            {key === "running" ? <RunningMark count={counts.running} className="mr-1" /> : null}
            <strong className={cx("font-semibold", counts[key] > 0 ? color : "text-muted")}>{counts[key]}</strong> {unit}
          </span>
        );
      })}
      {counts.toReview > 0 ? (
        <strong className="font-semibold whitespace-nowrap text-review">{nextActionText({ kind: "complete", count: counts.toReview })}</strong>
      ) : null}
    </div>
  );
}

export function TreeCountStrip({ counts }: { counts?: TreeCounts }) {
  return (
    <dl aria-label="Tree task counts" className="grid grid-cols-2 gap-y-2 border-y border-line py-3 min-[24rem]:grid-cols-4">
      {metrics.map(({ key, label, color }) => (
        <div key={key} className="flex min-w-0 flex-col-reverse gap-1 border-s border-line ps-2 first:border-0 first:ps-0 max-[24rem]:odd:border-0 max-[24rem]:odd:ps-0 md:ps-4">
          <dt className="font-mono text-meta text-muted">
            {key === "running" && counts !== undefined ? <RunningMark count={counts.running} className="mr-1.5" /> : null}
            {label}
          </dt>
          <dd className={cx("text-[1.625rem] leading-none font-semibold tabular md:text-3xl", counts?.[key] === 0 ? "text-muted" : color)}>
            {counts === undefined ? <SkeletonBar className="h-[1em] w-8" /> : counts[key]}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Above this many members the bar draws one stretch per state instead of one cell per task. */
const CELL_LIMIT = 30;
const COMPACT_CELL_LIMIT = 12;

/**
 * Segmented state progress bar: one square cell per member in its state tone, finished work first. Not-started
 * members (blocked, backlog) are hollow; closed ones a faded grey. The whole bar carries one accessible label with the counts. `compact`
 * draws a short 6px bar inside a row's status line, not-started cells a Hairline fill (an outline is too heavy at that size).
 */
export function TreeStateBar({ rollup, compact = false, className }: { rollup: Rollup; compact?: boolean; className?: string }) {
  const label = rollupLabel(rollup);
  const perTask = rollup.counts.total <= (compact ? COMPACT_CELL_LIMIT : CELL_LIMIT);
  const cells = rollup.segments.flatMap((s) =>
    perTask ? Array.from({ length: s.count }, (_, i) => ({ key: `${s.key}-${i}`, s, grow: 1 })) : [{ key: s.key, s, grow: s.count }],
  );
  return (
    <span role="img" aria-label={label} title={label} className={cx("gap-px", compact ? "inline-flex h-1.5 w-14 md:w-18" : "flex h-2 w-full", className)}>
      {cells.map(({ key, s, grow }) => (
        <span
          key={key}
          style={{ flexGrow: grow }}
          className={cx(
            "min-w-0 basis-0",
            toneClass(s.tone),
            s.hollow
              ? compact ? "bg-line" : "border border-line-strong"
              : s.key === "closed"
                ? "bg-[color-mix(in_srgb,var(--c)_45%,transparent)]"
                : "bg-[var(--c)]",
          )}
        />
      ))}
    </span>
  );
}
