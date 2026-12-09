import { Link } from "react-router";
import { useTree } from "../../api/queries.ts";
import type { TreeSummary } from "../../api/types.ts";
import { dateTime, relativeTime, shortDate } from "../../lib/format.ts";
import { nextActionText, rollupLabel, treeClosed, treeMetaParts, treeOutcomeChip, treeProjectLabel, treeRollup, treeShortProject, type Rollup } from "../../lib/trees.ts";
import { harnessSet } from "../../lib/harnessSets.ts";
import { HarnessMarks, useHarnessOrder } from "../HarnessMark.tsx";
import { RowCopyLink } from "../StageLinks.tsx";
import { BlockedReason, useStartReadyTasks } from "../LaunchGate.tsx";
import { Button, Chip, DisclosureButton, Hint, InlineError, MetaLine, Row, RowList, Skeleton, SkeletonBar, TextLink, buttonClass, cx, errorText, toneClass } from "../ui.tsx";

/** Above this many members the bar draws one stretch per state instead of one cell per task. */
const CELL_LIMIT = 30;

/**
 * Segmented state progress bar: one square cell per member in its state tone, finished work first. Not-started
 * members (blocked, backlog) are hollow; closed ones a faded grey. The whole bar carries one accessible label with the counts. `thinOnPhone`
 * draws a 4px strip below 768px, not-started cells a Hairline fill (an outline needs more than 4px to read).
 */
export function TreeStateBar({ rollup, thinOnPhone = false, className }: { rollup: Rollup; thinOnPhone?: boolean; className?: string }) {
  const label = rollupLabel(rollup);
  const perTask = rollup.counts.total <= CELL_LIMIT;
  const cells = rollup.segments.flatMap((s) =>
    perTask ? Array.from({ length: s.count }, (_, i) => ({ key: `${s.key}-${i}`, s, grow: 1 })) : [{ key: s.key, s, grow: s.count }],
  );
  return (
    <div role="img" aria-label={label} title={label} className={cx("flex h-2 w-full gap-px", thinOnPhone && "max-md:h-1", className)}>
      {cells.map(({ key, s, grow }) => (
        <span
          key={key}
          style={{ flexGrow: grow }}
          className={cx(
            "min-w-0 basis-0",
            toneClass(s.tone),
            s.hollow
              ? cx("border border-line-strong", thinOnPhone && "max-md:border-0 max-md:bg-line")
              : s.key === "closed"
                ? "bg-[color-mix(in_srgb,var(--c)_45%,transparent)]"
                : "bg-[var(--c)]",
          )}
        />
      ))}
    </div>
  );
}

/** Last activity (relative) and creation (date anchor), exact times on hover. */
function TreeWhen({ tree, inline = false }: { tree: TreeSummary; inline?: boolean }) {
  const active = (
    <span title={`Last activity ${dateTime(tree.lastActivityAt)}`} className="text-fg">
      active {relativeTime(tree.lastActivityAt)}
    </span>
  );
  const created = <span title={`Created ${dateTime(tree.createdAt)}`}>created {shortDate(tree.createdAt)}</span>;
  if (inline)
    return (
      <MetaLine className="tabular max-md:hidden lg:hidden">
        {active}
        {created}
      </MetaLine>
    );
  return (
    <p className="flex flex-col items-end font-mono text-meta whitespace-nowrap text-muted tabular max-lg:hidden">
      {active}
      {created}
    </p>
  );
}

/**
 * Tree row grid: title block, times (laptop), state bar, action. Shared with its skeleton. Phone: title and meta beside
 * the action, the bar a thin strip under both.
 */
const TREE_ROW_GRID =
  "relative grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 px-3 py-row max-md:gap-y-1.5 max-md:py-2 md:grid-cols-[minmax(0,1fr)_240px_128px] md:gap-x-5 lg:grid-cols-[minmax(0,1fr)_auto_240px_128px]";

const TREE_TITLE_WIDTHS = ["w-48", "w-36", "w-56"];

/** Loading tree list rows: the tree row grid in bars. */
export function TreeRowsSkeleton({ count = 3 }: { count?: number }) {
  return (
    <Skeleton label="Loading trees">
      <RowList>
        {Array.from({ length: count }, (_, i) => (
          <Row key={i} bare>
            <div className={TREE_ROW_GRID}>
              <div className="flex min-w-0 flex-col gap-1.5 py-0.5">
                <SkeletonBar className={cx("h-4 max-w-full", TREE_TITLE_WIDTHS[i % TREE_TITLE_WIDTHS.length])} />
                <SkeletonBar className="h-3 w-28 max-md:w-56 max-md:max-w-full" />
                <SkeletonBar className="h-3 w-44 max-w-full max-md:hidden" />
              </div>
              <div className="flex flex-col items-end gap-1.5 max-lg:hidden">
                <SkeletonBar className="h-3 w-24" />
                <SkeletonBar className="h-3 w-32" />
              </div>
              <div className="order-3 col-span-2 flex min-w-0 flex-col gap-1.5 md:order-none md:col-span-1">
                <SkeletonBar className="h-2 w-full max-md:h-1" />
                <div className="flex justify-between gap-2 max-md:hidden">
                  <SkeletonBar className="h-3 w-20" />
                  <SkeletonBar className="h-3 w-16" />
                </div>
              </div>
              <div className="flex justify-end">
                <SkeletonBar className="h-control-sm w-14" />
              </div>
            </div>
          </Row>
        ))}
      </RowList>
    </Skeleton>
  );
}

/**
 * A tree in a ruled list: title and mono meta, its times, the state bar with its next step, and one action. A
 * completed or closed tree carries its chip (and an archived tag when archived) and only offers Open. With `tasks`, the task count folds the members in place (the
 * `controls` element holds them).
 */
export function TreeRow({ tree, tasks }: { tree: TreeSummary; tasks?: { open: boolean; onToggle: () => void; controls: string } }) {
  const rollup = treeRollup(tree.counts);
  const next = rollup.next;
  const closed = treeClosed(tree);
  const detail = useTree(tree.id, !closed && next.kind === "start");
  const { start, count, reason: startBlock } = useStartReadyTasks(detail.data?.tasks, detail.error);
  // An open tree whose every member is completed or closed still reads completed.
  const outcome = treeOutcomeChip(tree, tree.completedAt !== null);
  const outcomeAt = tree.finishedAt ?? tree.completedAt;
  const to = `/trees/${tree.id}`;
  const failures = start.data?.errors ?? [];
  const error = errorText(start.error) ?? (failures[0] === undefined ? null : `#${failures[0].taskId}: ${failures[0].error}`);
  const [memberCount, ...meta] = treeMetaParts(tree);
  const order = useHarnessOrder();
  const marks = harnessSet(tree.harnesses, order);
  // Phone keeps Start ready and View tasks; the row itself opens the tree, so Open drops.
  const phoneAction = !closed && (next.kind === "answer" || next.kind === "start");
  const nextTone = cx(next.kind === "answer" && "text-need-fg", next.kind === "retry" && "text-bad");
  const countToggle =
    tasks === undefined ? (
      memberCount
    ) : (
      <DisclosureButton
        open={tasks.open}
        onClick={tasks.onToggle}
        aria-controls={tasks.controls}
        // Starts with the visible text (label in name); aria-expanded says shown or hidden.
        aria-label={`${memberCount} in ${tree.title}`}
        // Inline in the meta line; the hit area reaches past the text without growing the row.
        className="relative z-[2] align-bottom transition-colors duration-150 hover:text-fg before:absolute before:-inset-x-1 before:-inset-y-2"
      >
        {memberCount}
      </DisclosureButton>
    );

  return (
    <div className={cx("group/row", TREE_ROW_GRID)}>
      <div className={cx("min-w-0", !phoneAction && "max-md:col-span-2")}>
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <TextLink to={to} className="min-w-0 text-body font-medium break-words max-md:truncate max-md:after:absolute max-md:after:inset-0">
            {tree.title}
          </TextLink>
          {outcome === null ? null : (
            <Chip tone={outcome.tone} dot {...(outcomeAt === null ? {} : { title: dateTime(outcomeAt) })} className="max-md:hidden">
              {outcome.label}
              {outcomeAt === null ? null : ` ${relativeTime(outcomeAt)}`}
            </Chip>
          )}
          {tree.archivedAt === null ? null : (
            <span title={`Archived ${dateTime(tree.archivedAt)}`} className="font-mono text-meta text-muted max-md:hidden">
              archived
            </span>
          )}
        </div>
        {/* Phone: one line, cut at the end: project and harnesses · task count · next step (or its outcome) · completed count. */}
        <p className="truncate font-mono text-meta text-muted tabular md:hidden">
          <span className="text-fg">{treeShortProject(tree)}</span>
          {marks.length === 0 ? null : (
            <>
              {" "}
              <HarnessMarks kinds={marks} className="align-[-1px]" />
            </>
          )}
          {" · "}
          {countToggle}
          {" · "}
          {outcome !== null ? (
            <span {...(outcomeAt === null ? {} : { title: dateTime(outcomeAt) })} className="text-fg">
              {outcome.label}
              {outcomeAt === null ? null : ` ${relativeTime(outcomeAt)}`}
              {tree.archivedAt === null ? null : " · archived"}
            </span>
          ) : (
            <span className={cx("text-fg", nextTone)}>{nextActionText(next)}</span>
          )}
          {" · "}
          {tree.counts.completed}/{tree.counts.total}
        </p>
        <p className="mt-0.5 flex min-w-0 items-center gap-2 font-mono text-meta text-fg [overflow-wrap:anywhere] max-md:hidden">
          <span className="min-w-0">{treeProjectLabel(tree)}</span>
          <HarnessMarks kinds={marks} />
        </p>
        <MetaLine className="mt-0.5 tabular max-md:hidden">
          {countToggle}
          {meta}
        </MetaLine>
        <TreeWhen tree={tree} inline />
      </div>

      <TreeWhen tree={tree} />

      <div className="order-3 col-span-2 flex min-w-0 flex-col gap-1.5 md:order-none md:col-span-1">
        <TreeStateBar rollup={rollup} thinOnPhone />
        <div className="flex justify-between gap-2 font-mono text-meta-sm text-muted tabular max-md:hidden">
          <span className={cx("truncate", nextTone)}>{nextActionText(next)}</span>
          <span className="shrink-0">
            {tree.counts.completed}/{tree.counts.total} completed
            {tree.counts.closed === 0 ? null : ` · ${tree.counts.closed} closed`}
          </span>
        </div>
      </div>

      <div className={cx("relative z-[2] flex items-center justify-end gap-1.5", !phoneAction && "max-md:hidden")}>
        {closed ? (
          <Link to={to} className={buttonClass("secondary", true)}>
            Open
          </Link>
        ) : next.kind === "answer" ? (
          <Link to={to} className={buttonClass("primary", true)}>
            View tasks
          </Link>
        ) : next.kind === "start" ? (
          <BlockedReason reason={startBlock ?? undefined}>
            <Button small variant="primary" disabled={startBlock !== null} busy={start.isPending} onClick={() => start.mutate()}>
              Start ready <span className="font-mono tabular">{detail.data === undefined ? next.count : count}</span>
            </Button>
          </BlockedReason>
        ) : (
          <Link to={to} className={buttonClass("secondary", true)}>
            Open
          </Link>
        )}
        <RowCopyLink subject={{ kind: "tree", id: tree.id }} />
      </div>

      {/* Phone: why Start ready is disabled, under the bar so the reason never squeezes the title. */}
      {!closed && next.kind === "start" && startBlock !== null ? <Hint className="order-4 col-span-2 md:hidden">{startBlock}</Hint> : null}

      {error === null ? null : (
        <InlineError truncate className="order-4 col-span-2 md:col-span-3">
          {error}
        </InlineError>
      )}
    </div>
  );
}
