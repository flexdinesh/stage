import { Link } from "react-router";
import { useTree } from "../../api/queries.ts";
import type { TreeSummary } from "../../api/types.ts";
import { dateTime, relativeTime, shortDate } from "../../lib/format.ts";
import { nextActionText, treeClosed, treeMetaParts, treeOutcomeChip, treeProjectLabel, treeRollup, treeShortProject } from "../../lib/trees.ts";
import { harnessSet } from "../../lib/harnessSets.ts";
import { HarnessMarks, useHarnessOrder } from "../HarnessMark.tsx";
import { MachinesLabel, useConnectionMachines } from "../MachineLabel.tsx";
import { RowCopyLink } from "../StageLinks.tsx";
import { BlockedReason, useStartReadyTasks } from "../LaunchGate.tsx";
import { MachineText } from "../MachineText.tsx";
import { Button, Chip, DisclosureButton, Hint, InlineError, MetaLine, Row, RowList, Skeleton, SkeletonBar, TextLink, buttonClass, cx, errorText } from "../ui.tsx";
import { CompactTreeCounts, TreeStateBar } from "./TreeCounts.tsx";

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
 * the action, followed by the thin state bar and wrapping counts across the row.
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
                <SkeletonBar className="h-3 w-56 max-w-full" />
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
  const { start, count, reason: startBlock, machine: startBlockMachine } = useStartReadyTasks(detail.data?.tasks, detail.error);
  // An open tree whose every member is completed or closed still reads completed.
  const outcome = treeOutcomeChip(tree, tree.completedAt !== null);
  const outcomeAt = tree.finishedAt ?? tree.completedAt;
  const to = `/trees/${tree.id}`;
  const failures = start.data?.errors ?? [];
  const error = errorText(start.error) ?? (failures[0] === undefined ? null : `#${failures[0].taskId}: ${failures[0].error}`);
  const [memberCount, ...meta] = treeMetaParts(tree);
  const order = useHarnessOrder();
  const marks = harnessSet(tree.harnesses, order);
  const machines = useConnectionMachines()(tree.connectionIds ?? []);
  // Phone keeps Start ready and View tasks; the row itself opens the tree, so Open drops.
  const phoneAction = !closed && (next.kind === "answer" || next.kind === "start");
  const nextTone = cx(next.kind === "answer" && "text-need-fg", next.kind === "retry" && "text-bad");
  // Running and finished work are already represented in the counts.
  const nextStep = next.kind === "running" || next.kind === "done" ? null : <span className={nextTone}>{nextActionText(next)}</span>;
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
        <MetaLine className="text-fg tabular [overflow-wrap:anywhere] md:hidden">
          <span>
            {treeShortProject(tree)}
            {marks.length === 0 ? null : (
              <>
                {" "}
                <HarnessMarks kinds={marks} className="align-[-1px]" />
              </>
            )}
            {machines.length === 0 ? null : (
              <>
                {" "}
                <MachinesLabel machines={machines} className="align-[-1px]" />
              </>
            )}
          </span>
          {outcome !== null ? (
            <span {...(outcomeAt === null ? {} : { title: dateTime(outcomeAt) })}>
              {outcome.label}
              {outcomeAt === null ? null : ` ${relativeTime(outcomeAt)}`}
              {tree.archivedAt === null ? null : " · archived"}
            </span>
          ) : nextStep}
        </MetaLine>
        <p className="mt-0.5 flex min-w-0 items-center gap-2 font-mono text-meta text-fg [overflow-wrap:anywhere] max-md:hidden">
          <span className="min-w-0">{treeProjectLabel(tree)}</span>
          <HarnessMarks kinds={marks} />
          <MachinesLabel machines={machines} className="text-meta-sm" />
        </p>
        <MetaLine className="mt-0.5 tabular max-md:hidden">{meta}</MetaLine>
        <TreeWhen tree={tree} inline />
      </div>

      <TreeWhen tree={tree} />

      <div className="order-3 col-span-2 flex min-w-0 flex-col gap-1.5 md:order-none md:col-span-1">
        <TreeStateBar rollup={rollup} thinOnPhone />
        <CompactTreeCounts counts={tree.counts} total={countToggle} />
        {nextStep !== null || tree.counts.closed > 0 ? (
          <MetaLine className="text-meta-sm tabular max-md:hidden">
            {nextStep}
            {tree.counts.closed > 0 ? `${tree.counts.closed} closed` : null}
          </MetaLine>
        ) : null}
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
          <BlockedReason reason={startBlock ?? undefined} machine={startBlockMachine}>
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
      {!closed && next.kind === "start" && startBlock !== null ? <Hint className="order-4 col-span-2 md:hidden"><MachineText text={startBlock} machine={startBlockMachine} /></Hint> : null}

      {error === null ? null : (
        <InlineError truncate className="order-4 col-span-2 md:col-span-3">
          {error}
        </InlineError>
      )}
    </div>
  );
}
