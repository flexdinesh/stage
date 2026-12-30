import { Link } from "react-router";
import { useTree } from "../../api/queries.ts";
import type { TreeSummary } from "../../api/types.ts";
import { age, dateTime } from "../../lib/format.ts";
import { nextActionText, treeClosed, treeOutcomeChip, treePaused, treeProjectRefs, treeRollup, type NextAction } from "../../lib/trees.ts";
import { ProjectLabel } from "../ProjectLabel.tsx";
import { harnessSet } from "../../lib/harnessSets.ts";
import { HarnessLabel, HarnessMarks, useHarnessOrder } from "../HarnessMark.tsx";
import { MachinesLabel, useConnectionMachines } from "../MachineLabel.tsx";
import { RowCopyLink } from "../StageLinks.tsx";
import { PRIVATE_TITLE, privateWord } from "../../lib/visibility.ts";
import { useActiveTeam } from "../access/SessionContext.ts";
import { BlockedReason, useStartReadyTasks } from "../LaunchGate.tsx";
import { MachineText } from "../MachineText.tsx";
import { ReviewRequiredMark } from "../StateBadge.tsx";
import { Button, DisclosureButton, Hint, InlineError, TextLink, buttonClass, cx, errorText, rowLiftClass, rowTipClass, type ChipTone } from "../ui.tsx";
import { ResumeTreeButton } from "../Pause.tsx";
import { WorkRow, WorkRowsSkeleton, slotClass, type RowItem } from "../WorkRow.tsx";
import { TreeStateBar } from "./TreeCounts.tsx";
import { StateLead } from "./TreeNode.tsx";
import { TreeRunTarget, treeHasTargets } from "../RunTarget.tsx";

const NO_MEMBER_PROJECTS = "No member projects";

/** The state a tree row leads with: its next step, in that step's tone. */
const NEXT_TONE: Record<NextAction["kind"], ChipTone> = {
  answer: "need",
  start: "idle",
  retry: "bad",
  complete: "review",
  running: "run",
  resume: "idle",
  paused: "idle",
  waiting: "idle",
  done: "ok",
};

/** Loading tree list rows. */
export function TreeRowsSkeleton({ count = 3 }: { count?: number }) {
  return <WorkRowsSkeleton count={count} label="Loading trees" />;
}

/**
 * A tree in a list, on the shared work row: its next step leads the status line, then how many members are completed
 * and the state bar. A completed or closed tree leads with its outcome. With `tasks`, the count and bar fold the
 * members in place (the `controls` element holds them).
 */
export function TreeRow({ tree, tasks }: { tree: TreeSummary; tasks?: { open: boolean; onToggle: () => void; controls: string } }) {
  const rollup = treeRollup(tree.counts, treePaused(tree));
  const next = rollup.next;
  const closed = treeClosed(tree);
  // Unstarted members load the details: Start counts them and the run-target boxes read their targets.
  const unstarted = !closed && tree.counts.backlog > 0;
  const detail = useTree(tree.id, (!closed && next.kind === "start") || unstarted);
  const targets = unstarted && detail.data !== undefined && treeHasTargets(detail.data.tasks) ? detail.data.tasks : null;
  const { start, begin, count, reason: startBlock, machine: startBlockMachine, checking } = useStartReadyTasks(tree.id, detail.data?.tasks, detail.error);
  // An open tree whose every member is completed or closed still reads completed.
  const outcome = treeOutcomeChip(tree, tree.completedAt !== null);
  const at = (outcome === null ? null : (tree.finishedAt ?? tree.completedAt)) ?? tree.lastActivityAt;
  const failures = start.data?.errors ?? [];
  const error = errorText(start.error) ?? (failures[0] === undefined ? null : `#${failures[0].taskId}: ${failures[0].error}`);
  const privateMark = privateWord(tree, useActiveTeam() !== null);
  const projects = treeProjectRefs(tree);
  const order = useHarnessOrder();
  const marks = harnessSet(tree.harnesses, order);
  const [onlyHarness] = marks;
  const machines = useConnectionMachines()(tree.connectionIds ?? [], tree.recentConnectionIds);
  const needsInput = !closed && next.kind === "answer";
  const ready = detail.data === undefined ? (next.kind === "start" ? next.count : 0) : count;

  const progress = (
    <>
      {tree.counts.completed}/{tree.counts.total}
      <TreeStateBar rollup={rollup} compact className="align-[1px]" />
    </>
  );
  const place: RowItem[] = [
    privateMark === null ? null : { key: "private", node: <span title={PRIVATE_TITLE} className={rowTipClass}>{privateMark}</span> },
    { key: "projects", node: projects.length === 0 ? NO_MEMBER_PROJECTS : <ProjectLabel projects={projects} compact linkClassName={rowLiftClass} /> },
  ];
  const details: RowItem[] = [
    tree.counts.total === 0 ? null : {
      key: "progress",
      node: tasks === undefined ? (
        <span className={cx(rowTipClass, "inline-flex items-center gap-1.5 text-fg")}>{progress}</span>
      ) : (
        <DisclosureButton
          open={tasks.open}
          onClick={tasks.onToggle}
          aria-controls={tasks.controls}
          // Starts with the visible text (label in name); aria-expanded says shown or hidden.
          aria-label={`${tree.counts.completed}/${tree.counts.total} tasks completed in ${tree.title}`}
          // Inline in the status line; the hit area reaches past the text without growing the row.
          className={cx(rowLiftClass, "gap-1.5! align-bottom text-fg before:absolute before:-inset-x-1 before:-inset-y-2")}
        >
          {progress}
        </DisclosureButton>
      ),
    },
    !closed && next.kind === "resume" && next.count > 0 ? { key: "finishing", node: <span title="Running tasks finish; nothing new starts" className={rowTipClass}>{next.count} finishing</span> } : null,
    tree.archivedAt === null ? null : { key: "archived", node: <span title={`Archived ${dateTime(tree.archivedAt)}`} className={rowTipClass}>archived</span> },
    tree.runBy === "agent" && !closed ? { key: "runBy", wide: true, node: <span title="Run by agent: Stage never starts its tasks on its own" className={rowTipClass}>run by agent</span> } : null,
    tree.review === "required" && !closed ? { key: "review", wide: true, node: <ReviewRequiredMark className={rowTipClass} /> } : null,
  ];

  const machineNames = machines.length === 0 ? null : <MachinesLabel machines={machines} ink className={cx(rowTipClass, "align-bottom")} />;
  const harnesses = onlyHarness === undefined ? null : marks.length === 1 ? <HarnessLabel kind={onlyHarness} className="align-bottom text-fg" /> : <HarnessMarks kinds={marks} className={cx(rowTipClass, "align-bottom")} />;
  const runsOn = machineNames === null && harnesses === null ? null : (
    <>
      {machineNames}
      {machineNames === null || harnesses === null ? null : <span aria-hidden>{" · "}</span>}
      {harnesses}
    </>
  );

  return (
    <WorkRow
      kind="tree"
      need={needsInput}
      place={place}
      age={age(at)}
      ageTitle={`${outcome === null ? "Last activity" : `${outcome.label === "closed" ? "Closed" : "Completed"}`} ${dateTime(at)}. Created ${dateTime(tree.createdAt)}`}
      title={
        <TextLink to={`/trees/${tree.id}`} variant="row" className="text-body font-medium break-words">
          {tree.title}
        </TextLink>
      }
      status={outcome === null ? (
        <StateLead tone={NEXT_TONE[next.kind]} hollow={next.kind === "waiting"} live={next.kind === "running"} halted={next.kind === "resume" || next.kind === "paused"} ink={next.kind === "start"}>{nextActionText(next)}</StateLead>
      ) : (
        <StateLead tone={outcome.tone} hollow={false} live={false}>{outcome.label}</StateLead>
      )}
      details={details}
      run={targets === null ? runsOn : (
        <>
          <span className="md:hidden">{runsOn}</span>
          <TreeRunTarget treeId={tree.id} tasks={targets} inline="hover" className="flex-nowrap! align-bottom max-md:hidden" />
        </>
      )}
      phoneAction={needsInput || (!closed && (next.kind === "start" || next.kind === "resume"))}
      secondary={<RowCopyLink subject={{ kind: "tree", id: tree.id }} />}
      main={closed ? null : next.kind === "answer" ? (
        <Link to={`/trees/${tree.id}`} title="View the tasks that need input" className={cx(buttonClass("primary", true), slotClass)}>
          View
        </Link>
      ) : next.kind === "resume" ? (
        <ResumeTreeButton tree={tree} small className={slotClass} />
      ) : next.kind === "start" ? (
        <BlockedReason reason={startBlock ?? undefined} machine={startBlockMachine}>
          <Button small variant="primary" disabled={startBlock !== null} busy={start.isPending} onClick={begin} title={`Start ${ready} ready task${ready === 1 ? "" : "s"}`} className={slotClass}>
            Start <span className="tabular">{ready}</span>
          </Button>
        </BlockedReason>
      ) : null}
    >
      {!closed && next.kind === "start" && startBlock !== null && !checking ? <Hint className={rowTipClass}><MachineText text={startBlock} machine={startBlockMachine} /></Hint> : null}
      {error === null ? null : (
        <InlineError truncate className={rowTipClass}>
          {error}
        </InlineError>
      )}
    </WorkRow>
  );
}
