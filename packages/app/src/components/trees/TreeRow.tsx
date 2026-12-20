import { Link } from "react-router";
import { useTree } from "../../api/queries.ts";
import type { TreeSummary } from "../../api/types.ts";
import { dateTime, relativeTime, shortDate } from "../../lib/format.ts";
import { nextActionText, treeClosed, treeOutcomeChip, treeProjectRefs, treeRollup, treeRowMetaParts } from "../../lib/trees.ts";
import { ProjectLabel } from "../ProjectLabel.tsx";
import { harnessSet } from "../../lib/harnessSets.ts";
import { HarnessMarks, useHarnessOrder } from "../HarnessMark.tsx";
import { MachinesLabel, useConnectionMachines } from "../MachineLabel.tsx";
import { RowCopyLink } from "../StageLinks.tsx";
import { PRIVATE_TITLE, privateWord } from "../../lib/visibility.ts";
import { useActiveTeam } from "../access/SessionContext.ts";
import { BlockedReason, useStartReadyTasks } from "../LaunchGate.tsx";
import { MachineText } from "../MachineText.tsx";
import { Button, Chip, DisclosureButton, Hint, InlineError, MetaLine, Row, RowList, Skeleton, SkeletonBar, TextLink, buttonClass, cx, errorText, needEdgeClass, rowHoverClass, rowLiftClass, rowTipClass } from "../ui.tsx";
import { KindTitleLine, underKindClass } from "../KindMark.tsx";
import { ROW_STATE_COLUMNS } from "../rowGrid.ts";
import { CompactTreeCounts, TreeStateBar } from "./TreeCounts.tsx";
import { TreeRunTarget, treeHasTargets } from "../RunTarget.tsx";

const NO_MEMBER_PROJECTS = "No member projects";

/**
 * Line three on laptop: last activity (relative, the list's sort key) and creation (date anchor), exact times on
 * hover, then the rest of the tree meta and the private mark, the way a task row's line three opens with its time.
 */
function TreeWhenLine({ tree, meta, privateMark }: { tree: TreeSummary; meta: string[]; privateMark: string | null }) {
  return (
    <MetaLine className={cx(underKindClass, "mt-0.5 tabular max-md:hidden")}>
      <span title={`Last activity ${dateTime(tree.lastActivityAt)}`} className={cx(rowTipClass, "text-fg")}>
        active {relativeTime(tree.lastActivityAt)}
      </span>
      <span title={`Created ${dateTime(tree.createdAt)}`} className={rowTipClass}>created {shortDate(tree.createdAt)}</span>
      {meta}
      {privateMark === null ? "" : <span className={rowTipClass} title={PRIVATE_TITLE}>{privateMark}</span>}
    </MetaLine>
  );
}

/**
 * Tree row grid, shared with its skeleton. Laptop takes the shared row columns (`ROW_STATE_COLUMNS`): title block from
 * the row edge, the state bar with counts, the action; the transparent 2px edge keeps titles on the task rows' axis.
 * Phone: title and meta beside the action, followed by the thin state bar and wrapping counts. Every line under the
 * title starts past the kind mark (`underKindClass`), the phone's bar and counts too.
 */
const TREE_ROW_GRID = cx(
  "relative grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 px-3 py-row max-md:gap-y-1.5 max-md:py-2",
  ROW_STATE_COLUMNS,
  needEdgeClass(false),
);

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
                <SkeletonBar className="ml-5.5 h-3 w-28 max-md:w-56 max-md:max-w-[calc(100%-1.375rem)]" />
                <SkeletonBar className="ml-5.5 h-3 w-64 max-w-[calc(100%-1.375rem)] max-md:hidden" />
              </div>
              <div className="order-3 col-span-2 flex min-w-0 flex-col gap-1.5 max-md:pl-5.5 md:order-none md:col-span-1">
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
  // Unstarted members load the details: Start ready counts them and the run-target boxes read their targets.
  const unstarted = !closed && tree.counts.backlog > 0;
  const detail = useTree(tree.id, (!closed && next.kind === "start") || unstarted);
  const targets = unstarted && detail.data !== undefined && treeHasTargets(detail.data.tasks) ? detail.data.tasks : null;
  const { start, count, reason: startBlock, machine: startBlockMachine, checking } = useStartReadyTasks(detail.data?.tasks, detail.error);
  // An open tree whose every member is completed or closed still reads completed.
  const outcome = treeOutcomeChip(tree, tree.completedAt !== null);
  const outcomeAt = tree.finishedAt ?? tree.completedAt;
  const to = `/trees/${tree.id}`;
  const failures = start.data?.errors ?? [];
  const error = errorText(start.error) ?? (failures[0] === undefined ? null : `#${failures[0].taskId}: ${failures[0].error}`);
  const [memberCount, ...meta] = treeRowMetaParts(tree);
  const privateMark = privateWord(tree, useActiveTeam() !== null);
  const projects = treeProjectRefs(tree);
  const order = useHarnessOrder();
  const marks = harnessSet(tree.harnesses, order);
  const machines = useConnectionMachines()(tree.connectionIds ?? [], tree.recentConnectionIds);
  // Phone keeps Start ready and View tasks; the row itself opens the tree, so Open drops.
  const phoneAction = !closed && (next.kind === "answer" || next.kind === "start");
  const nextTone = cx(next.kind === "answer" && "text-need-fg", next.kind === "retry" && "text-bad");
  // Running, review and finished work are already represented in the counts.
  const nextStep = next.kind === "running" || next.kind === "complete" || next.kind === "done" ? null : <span className={nextTone}>{nextActionText(next)}</span>;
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
        className={cx(rowLiftClass, "align-bottom max-md:gap-1 transition-colors duration-150 hover:text-fg before:absolute before:-inset-x-1 before:-inset-y-2")}
      >
        {memberCount}
      </DisclosureButton>
    );

  return (
    <div className={cx("group/row", TREE_ROW_GRID, rowHoverClass)}>
      <div className={cx("min-w-0", !phoneAction && "max-md:col-span-2")}>
        <KindTitleLine kind="tree" className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="min-w-0 max-md:truncate">
            <TextLink to={to} variant="row" className="text-body font-medium break-words">
              {tree.title}
            </TextLink>
          </span>
          {outcome === null ? null : (
            <Chip tone={outcome.tone} dot {...(outcomeAt === null ? {} : { title: dateTime(outcomeAt) })} className={cx(rowTipClass, "max-md:hidden")}>
              {outcome.label}
              {outcomeAt === null ? null : ` ${relativeTime(outcomeAt)}`}
            </Chip>
          )}
          {tree.archivedAt === null ? null : (
            <span title={`Archived ${dateTime(tree.archivedAt)}`} className={cx(rowTipClass, "font-mono text-meta text-muted max-md:hidden")}>
              archived
            </span>
          )}
        </KindTitleLine>
        <MetaLine className={cx(underKindClass, "text-fg tabular [overflow-wrap:anywhere] md:hidden")}>
          <span>
            {/* Private leads the project, as on a phone task row: the project is what gives way. */}
            {privateMark === null ? null : (
              <>
                <span title={PRIVATE_TITLE} className="text-muted">{privateMark}</span>
                <span aria-hidden className="text-muted">{" · "}</span>
              </>
            )}
            {projects.length === 0 ? NO_MEMBER_PROJECTS : <ProjectLabel projects={projects} compact linkClassName={rowLiftClass} />}
            {marks.length === 0 && machines.length === 0 ? null : <span aria-hidden className="text-muted">{" · "}</span>}
            {machines.length === 0 ? null : (
              <>
                <MachinesLabel machines={machines} ink />
                {marks.length === 0 ? null : <span aria-hidden className="text-muted">{" · "}</span>}
              </>
            )}
            {marks.length === 0 ? null : <HarnessMarks kinds={marks} />}
          </span>
          {outcome !== null ? (
            <span {...(outcomeAt === null ? {} : { title: dateTime(outcomeAt) })}>
              {outcome.label}
              {outcomeAt === null ? null : ` ${relativeTime(outcomeAt)}`}
              {tree.archivedAt === null ? null : " · archived"}
            </span>
          ) : nextStep}
        </MetaLine>
        <p className={cx(underKindClass, "mt-0.5 flex min-w-0 items-center font-mono text-meta text-fg [overflow-wrap:anywhere] max-md:hidden")}>
          {projects.length === 0 ? <span className="min-w-0">{NO_MEMBER_PROJECTS}</span> : <ProjectLabel projects={projects} wrap linkClassName={rowLiftClass} className="min-w-0" />}
          {targets === null && marks.length === 0 && machines.length === 0 ? null : <span aria-hidden className="shrink-0 whitespace-pre text-muted">{" · "}</span>}
          {targets === null ? (
            <span className="flex shrink-0 items-center">
              <MachinesLabel machines={machines} ink className={rowTipClass} />
              {marks.length === 0 || machines.length === 0 ? null : <span aria-hidden className="whitespace-pre text-muted">{" · "}</span>}
              <HarnessMarks kinds={marks} className={rowTipClass} />
            </span>
          ) : (
            <TreeRunTarget treeId={tree.id} tasks={targets} inline="hover" />
          )}
        </p>
        <TreeWhenLine tree={tree} meta={meta} privateMark={privateMark} />
      </div>

      <div className="order-3 col-span-2 flex min-w-0 flex-col gap-1.5 max-md:pl-5.5 md:order-none md:col-span-1">
        <TreeStateBar rollup={rollup} thinOnPhone className={rowTipClass} />
        <CompactTreeCounts counts={tree.counts} total={countToggle} />
        {nextStep !== null || tree.counts.closed > 0 ? (
          <MetaLine className="text-meta-sm tabular max-md:hidden">
            {nextStep}
            {tree.counts.closed > 0 ? `${tree.counts.closed} closed` : null}
          </MetaLine>
        ) : null}
      </div>

      <div className={cx(rowLiftClass, "flex items-center justify-end gap-1.5", !phoneAction && "max-md:hidden")}>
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
      {!closed && next.kind === "start" && startBlock !== null && !checking ? <Hint className={cx(underKindClass, "order-4 col-span-2 md:hidden")}><MachineText text={startBlock} machine={startBlockMachine} /></Hint> : null}

      {error === null ? null : (
        <InlineError truncate className={cx(rowTipClass, underKindClass, "order-4 col-span-2 md:col-span-3")}>
          {error}
        </InlineError>
      )}
    </div>
  );
}
