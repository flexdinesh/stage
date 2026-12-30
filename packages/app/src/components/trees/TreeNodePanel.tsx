import { useMutation } from "@tanstack/react-query";
import { useId, useState, type ReactNode } from "react";
import { useInvalidateWork } from "../../api/queries.ts";
import { useNewTask } from "../NewTask.tsx";
import type { Review, Task, TreeDetail } from "../../api/types.ts";
import { AutomationPauseAlert } from "../AutomationPause.tsx";
import { useLaunchGate } from "../LaunchGate.tsx";
import { autoStartProblem } from "../../lib/launch.ts";
import { useApi } from "../../platform/context.tsx";
import { needCandidates, treeClosed } from "../../lib/trees.ts";
import { useActiveTeam } from "../access/SessionContext.ts";
import { treeSessionPath } from "../../lib/liveAccess.ts";
import { canHandToAgent } from "../../lib/agentRun.ts";
import { MemberWhoRuns } from "../WhoRuns.tsx";
import { REVIEW_LABELS, REVIEW_MEANING } from "../../lib/tasks.ts";
import { StateControl } from "../StateControl.tsx";
import { HarnessName } from "../HarnessName.tsx";
import { ProjectLabel } from "../ProjectLabel.tsx";
import { IconArrowRight, IconChainLink, IconClose, IconPlus } from "../icons.tsx";
import { AddExistingTaskDrawer } from "./AddExistingTaskDrawer.tsx";
import { Alert, Button, Combobox, ConfirmDialog, EmptyState, ErrorText, Hint, IconButton, IdTag, MetaLine, Panel, SubHeading, TextButton, TextLink, cx, rowClass } from "../ui.tsx";
import { NeedsPicker } from "./NeedsPicker.tsx";
import { NodeAction, NodeChip } from "./TreeNode.tsx";
import { ResultSection } from "../Result.tsx";
import { resultPanel } from "../../lib/result.ts";
import { showsWork } from "../../lib/workDetails.ts";
import { WorkSection } from "../WorkDetails.tsx";

/** Unlike run by, a member may override its tree's review; null inherits. */
type ReviewChoice = "inherit" | Review;

/** Review select options; Inherit names the tree's policy. */
const reviewOptions = (tree: Review): { value: ReviewChoice; label: string }[] => [
  { value: "inherit", label: `Inherit (tree: ${REVIEW_LABELS[tree].toLowerCase()})` },
  { value: "optional", label: REVIEW_LABELS.optional },
  { value: "required", label: REVIEW_LABELS.required },
];

function Section({ label, meta, children }: { label: string; meta?: ReactNode; children: ReactNode }) {
  return (
    <section className={cx(rowClass, "flex min-w-0 flex-col gap-2")}>
      <SubHeading title={label} {...(meta === undefined ? {} : { meta: <span className="tabular">{meta}</span> })} />
      {children}
    </section>
  );
}

/** A member line: `#id` and title (selects that node, else opens the task), with an optional trailing control. */
function MemberLine({ task, onSelect, trailing }: { task: Task; onSelect?: ((id: number) => void) | undefined; trailing?: ReactNode }) {
  const cls = "flex min-w-0 flex-1 items-baseline gap-1.5 text-small";
  const label = (
    <>
      <IdTag id={task.id} />
      <span className="min-w-0 truncate">{task.title}</span>
    </>
  );
  return (
    <li className="flex min-h-8 items-center gap-2">
      {onSelect === undefined ? (
        <TextLink to={`/tasks/${task.id}`} className={cx(cls, "text-left")}>
          {label}
        </TextLink>
      ) : (
        <TextButton onClick={() => onSelect(task.id)} className={cls}>
          {label}
        </TextButton>
      )}
      {trailing}
    </li>
  );
}

/**
 * lg+ side column for the selected node: Open (to the task page) in the header, the task, its State picker with its
 * one action (Start, Retry, Open in T3), then its tree controls. Edits apply at once. Under a capped height the header
 * stays and the body scrolls.
 */
export function TreeNodePanel({
  tree,
  task,
  onSelect,
  onClose,
  className,
  readError,
  onRetry,
}: {
  tree: TreeDetail;
  task: Task;
  onSelect: (id: number) => void;
  onClose: () => void;
  /** Caps the panel's height; its body scrolls under the header. */
  className?: string;
  /** The tree's last read failed (its result may be stale): the Result section offers Retry. */
  readError?: unknown;
  onRetry?: () => void;
}) {
  const api = useApi();
  const result = resultPanel(task);
  const teams = useActiveTeam() !== null;
  const autoStart = autoStartProblem(task, useLaunchGate()(task));
  const sessionPath = treeSessionPath(task, teams);
  return (
    <Panel
      title={`Task #${task.id}`}
      flush
      scroll
      className={className}
      actions={
        <>
          <TextLink
            to={`/tasks/${task.id}`}
            aria-label={`Open task #${task.id}`}
            className="inline-flex min-h-7 items-center gap-1 px-1.5 font-mono text-meta text-fg"
          >
            Open
            <IconArrowRight size={12} />
          </TextLink>
          <IconButton small label="Close task panel" icon={IconClose} onClick={onClose} />
        </>
      }
    >
      <div className={cx(rowClass, "flex min-w-0 flex-col gap-1.5")}>
        <p className="text-body font-medium break-words">{task.title}</p>
        <MetaLine>
          <ProjectLabel projects={[{ id: task.projectId, title: task.projectTitle }]} link={false} />
          <HarnessName task={task} className="align-bottom" />
          {sessionPath ? (
            <TextLink to={sessionPath} className="inline-flex items-center gap-1">
              Session <IconArrowRight size={12} />
            </TextLink>
          ) : null}
        </MetaLine>
      </div>
      <Section label="State">
        <StateControl small task={task} action={<NodeAction task={task} pending={[]} review={false} />} />
        {autoStart === null ? null : <Alert tone="plain"><span className="wrap-anywhere">{autoStart}</span></Alert>}
        <AutomationPauseAlert subject="task" automation={task.automation} resume={(revision) => api.resumeTaskAutomation(task.id, revision)} />
      </Section>
      {result === null ? null : (
        <Section label="Result">
          <ResultSection result={task.result} error={readError} onRetry={onRetry} />
        </Section>
      )}
      {showsWork(task) ? (
        <section className={cx(rowClass, "flex min-w-0 flex-col gap-2")}>
          <WorkSection task={task} />
        </section>
      ) : null}
      <TreeNodeEditor tree={tree} task={task} onSelect={onSelect} onRemoved={onClose} />
    </Panel>
  );
}

/**
 * A member's tree controls (tree view side panel, task detail Tree panel): needs (remove, cycle-safe add),
 * dependents (stacked New task and Existing task buttons, each captioned: a task added from here waits for this one),
 * who runs it (its tree's run by, with Copy for agent when an agent runs it), review (its own or the tree's), then Remove from tree. Edits apply
 * at once; needs change only in backlog, review in any state. A completed or closed tree is read-only (reopen it first). Member lines select
 * (`onSelect`) or open the task.
 */
export function TreeNodeEditor({
  tree,
  task,
  onSelect,
  onRemoved,
}: {
  tree: TreeDetail;
  task: Task;
  onSelect?: (id: number) => void;
  onRemoved?: () => void;
}) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const newHintId = useId();
  const existingHintId = useId();
  const newTask = useNewTask();
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [linking, setLinking] = useState(false);
  const closed = treeClosed(tree);
  const editable = task.state === "backlog" && !closed && task.closedAt === null;
  const byId = new Map(tree.tasks.map((t) => [t.id, t]));
  const needs = task.needs.flatMap((id) => byId.get(id) ?? []);
  const dependents = task.dependents.flatMap((id) => byId.get(id) ?? []);
  const candidates = needCandidates(tree.tasks, task.id);

  const setNeeds = useMutation({ mutationFn: (next: number[]) => api.setNeeds(task.id, next), onSettled: invalidate });
  const remove = useMutation({
    mutationFn: () => api.removeFromTree(tree.id, task.id),
    onSuccess: () => onRemoved?.(),
    onSettled: invalidate,
  });
  const setReview = useMutation({
    mutationFn: (next: Review | null) => api.updateTask(task.id, { review: next }),
    onSettled: invalidate,
  });
  const error = setNeeds.error ?? setReview.error;

  const review: ReviewChoice = task.review ?? "inherit";
  const reviewChoices = reviewOptions(tree.review);

  return (
    <>
      <Section label="Needs" meta={needs.length}>
        {needs.length === 0 ? (
          <EmptyState>{editable ? "None. A root: runs in parallel, starts when you start it." : "None."}</EmptyState>
        ) : (
          <ul className="flex flex-col">
            {needs.map((n) => (
              <MemberLine
                key={n.id}
                task={n}
                onSelect={onSelect}
                trailing={
                  <>
                    <NodeChip task={n} />
                    {editable ? (
                        <IconButton
                          small
                          label={`Remove need #${n.id}`}
                          icon={IconClose}
                          disabled={setNeeds.isPending}
                          onClick={() => setNeeds.mutate(task.needs.filter((id) => id !== n.id))}
                        />
                    ) : null}
                  </>
                }
              />
            ))}
          </ul>
        )}
        {editable ? (
          <NeedsPicker candidates={candidates} disabled={setNeeds.isPending} onAdd={(id) => setNeeds.mutate([...task.needs, id])} />
        ) : (
          <Hint>{closed ? "Reopen the tree to change needs." : task.closedAt !== null ? "Reopen the task to change needs." : "Needs change only while it is in backlog."}</Hint>
        )}
      </Section>

      <Section label="Dependents" meta={dependents.length}>
        {dependents.length === 0 ? (
          <EmptyState>Nothing runs after it yet.</EmptyState>
        ) : (
          <ul className="flex flex-col">
            {dependents.map((d) => (
              <MemberLine key={d.id} task={d} onSelect={onSelect} trailing={<NodeChip task={d} />} />
            ))}
          </ul>
        )}
        {closed ? null : (
          <div className="flex flex-col gap-2.5">
            <div className="flex flex-col gap-1">
              <Button
                small
                aria-describedby={newHintId}
                className="w-full justify-start"
                onClick={() => newTask(task.projectId, undefined, { treeId: tree.id, treeTitle: tree.title, needs: [task.id], runBy: tree.runBy, review: tree.review, ...(tree.visibility === undefined ? {} : { visibility: tree.visibility }) })}
              >
                <IconPlus size={12} />
                New task
              </Button>
              <Hint id={newHintId}>Create a new task that waits for #{task.id}.</Hint>
            </div>
            <div className="flex flex-col gap-1">
              <Button small aria-describedby={existingHintId} className="w-full justify-start" onClick={() => setLinking(true)}>
                <IconChainLink />
                Existing task
              </Button>
              <Hint id={existingHintId}>Pick one from any project. It moves into this tree and waits for #{task.id}.</Hint>
            </div>
          </div>
        )}
      </Section>
      {linking ? <AddExistingTaskDrawer tree={tree} after={task.id} onClose={() => setLinking(false)} /> : null}

      {/* Who runs it: its tree decides for a backlog member; work that ended without a result can go to an agent. */}
      {closed || !canHandToAgent(task) ? null : (
        <Section label="Who runs it">
          <MemberWhoRuns task={task} tree={tree} />
        </Section>
      )}

      {/* Review decides the next done report, so it stays editable after launch. */}
      {closed ? null : (
        <Section label="Review">
          <Combobox
            small
            aria-label="Review"
            value={review}
            disabled={setReview.isPending}
            onChange={(next) => {
              const picked = reviewChoices.find((o) => o.value === next);
              if (picked !== undefined && picked.value !== review) setReview.mutate(picked.value === "inherit" ? null : picked.value);
            }}
            listLabel="Review policies"
            className="w-full"
            options={reviewChoices}
          />
          <Hint>{REVIEW_MEANING[task.effectiveReview]}</Hint>
        </Section>
      )}

      {closed && error === null ? null : (
        <div className="flex flex-col gap-2 px-3 py-3">
          <ErrorText error={error} />
          {closed ? null : (
            <div className="flex flex-wrap items-center justify-end gap-2">
              <Button variant="danger" small onClick={() => {
                remove.reset();
                setConfirmRemove(true);
              }}>
                Remove from tree
              </Button>
            </div>
          )}
          {!closed && confirmRemove ? (
            <ConfirmDialog
              title="Remove this task from the tree?"
              subject={
                <>
                  <IdTag id={task.id} />
                  <span className="line-clamp-2 min-w-0 font-medium">{task.title}</span>
                </>
              }
              confirmLabel="Remove from tree"
              busy={remove.isPending}
              error={remove.error}
              onConfirm={() => remove.mutate()}
              onCancel={() => setConfirmRemove(false)}
            >
              <p>{dependents.length === 0 ? "The task stays, outside the tree." : "The task stays; its dependents take over its needs."}</p>
            </ConfirmDialog>
          ) : null}
        </div>
      )}
    </>
  );
}
