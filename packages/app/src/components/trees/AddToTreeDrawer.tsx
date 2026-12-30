import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useInvalidateWork, useTree, useTrees } from "../../api/queries.ts";
import type { Review, RunBy, Task, Visibility } from "../../api/types.ts";
import { useApi } from "../../platform/context.tsx";
import { REVIEW_LABELS, REVIEW_MEANING } from "../../lib/tasks.ts";
import { RUN_BY_OPTIONS, joinSummary, runByCaption, treeMeta } from "../../lib/trees.ts";
import { VISIBILITY_LABELS, newTreeReason, treeJoinReason, visibilityHint } from "../../lib/visibility.ts";
import { useActiveTeam } from "../access/SessionContext.ts";
import { HowTheyDiffer } from "../WhoRuns.tsx";
import { Button, Drawer, ErrorText, Field, FieldGroup, Input, Meta, Muted, QueryState, Radio, Segmented, cx, Combobox, rowButtonClass } from "../ui.tsx";

const REVIEW_OPTIONS: { value: Review; label: string; short: string }[] = [
  { value: "optional", label: REVIEW_LABELS.optional, short: "Optional" },
  { value: "required", label: REVIEW_LABELS.required, short: "Required" },
];

/** "new" or an active tree's id. */
type TreeChoice = "new" | number;

/**
 * Put a task outside any tree into one: a new tree with it as the root (title defaults to the task's), or an active
 * tree, where it joins as a parallel root unless After picks a member for it to run after (backlog without a start
 * time only).
 */
export function AddToTreeDrawer({ task, onClose }: { task: Task; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const trees = useTrees();
  const list = trees.data?.trees ?? [];
  const [picked, setPicked] = useState<TreeChoice>("new");
  const [title, setTitle] = useState(task.title);
  // A new tree starts with the task's own run by and review.
  const [runBy, setRunBy] = useState<RunBy>(task.runBy);
  const [review, setReview] = useState<Review>(task.effectiveReview);
  const [after, setAfter] = useState<number | null>(null);
  // Inside a team: a tree and its members share one visibility, set at creation. A new tree takes its root's; trees of
  // the other visibility are listed with why the task can't join (a move never widens or narrows it). Personal mode
  // shows none of it.
  const activeTeam = useActiveTeam();
  const teams = activeTeam !== null;
  const teamName = activeTeam?.team.name;
  const rootVisibility = task.visibility;
  const shownVisibility = teams ? rootVisibility : undefined;
  const visibilityOptions = (["team", "private"] as const).map((v: Visibility) => ({ value: v, label: VISIBILITY_LABELS[v], disabled: newTreeReason(task, v, teams) !== null }));
  const otherReason = rootVisibility === undefined ? null : newTreeReason(task, rootVisibility === "team" ? "private" : "team", teams);
  const detail = useTree(typeof picked === "number" ? picked : 0, typeof picked === "number");
  const canNeed = task.state === "backlog";
  const members = typeof picked === "number" && detail.data?.id === picked ? detail.data.tasks : [];
  const afterTask = canNeed ? (members.find((m) => m.id === after) ?? null) : null;
  const pick = (choice: TreeChoice) => {
    setPicked(choice);
    setAfter(null);
  };

  const add = useMutation({
    mutationFn: async (choice: TreeChoice) => {
      if (choice === "new") {
        await api.createTree({ title: title.trim(), runBy, review, tasks: [{ taskId: task.id }], ...(rootVisibility === undefined ? {} : { visibility: rootVisibility }) });
      } else await api.addToTree(choice, task.id, afterTask === null ? undefined : [afterTask.id]);
    },
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });

  const target = picked === "new" ? null : (list.find((t) => t.id === picked) ?? null);
  const blocked = picked === "new" && title.trim() === "";
  const footer = (
    <>
      <Meta small className="min-w-0 flex-1 md:text-right">
        {blocked
          ? "required: title"
          : target === null
            ? `#${task.id} roots a new tree`
            : joinSummary(task.id, afterTask === null ? [] : [afterTask], target.runBy, target.title)}
      </Meta>
      <Button variant="primary" busy={add.isPending} disabled={blocked} onClick={() => add.mutate(picked)}>
        {picked === "new" ? "Create tree" : "Add to tree"}
      </Button>
    </>
  );

  // `reason`: the task can't join this tree; the row stays listed, disabled, with why (wrapped, never truncated).
  const option = (key: TreeChoice, label: string, meta: string, reason: string | null = null) => (
    <label
      key={key}
      className={cx(rowButtonClass(picked === key), "border-b border-line last:border-b-0", reason === null ? "cursor-pointer" : "cursor-not-allowed")}
    >
      <Radio name="tree" checked={picked === key} disabled={reason !== null} onChange={() => pick(key)} />
      <span className="min-w-0 flex-1">
        <span className={cx("block", reason !== null && "opacity-55")}>
          <span className="block text-small font-medium break-words">{label}</span>
          <Meta className="mt-0.5 block break-words tabular">{meta}</Meta>
        </span>
        {reason === null ? null : <Meta className="mt-0.5 block break-words">{reason}</Meta>}
      </span>
    </label>
  );

  return (
    <Drawer title="Add to tree" onClose={onClose} footer={footer}>
      <div className="flex flex-col gap-4">
        <Muted>
          <span className="font-mono tabular">#{task.id}</span> {task.title} joins as a parallel root: it waits on nothing. To run it
          after a task, pick its tree, then that task under After.
        </Muted>
        <QueryState isPending={trees.isPending} error={trees.error} hasData={trees.data !== undefined}>
          <div role="radiogroup" aria-label="Tree" className="overflow-clip rounded-panel border border-line">
            {option("new", "New tree", "with this task as its root")}
            {list.map((t) => option(t.id, t.title, treeMeta(t, teams), treeJoinReason(task, t, teams)))}
          </div>
        </QueryState>
        {picked === "new" ? (
          <>
            <Field label="Title">{(id) => <Input id={id} data-autofocus value={title} onChange={(e) => setTitle(e.target.value)} />}</Field>
            <FieldGroup start label="Run by" hint={runByCaption({ runBy, needs: [0] })}>
              <div className="flex flex-wrap items-center gap-2">
                <Segmented label="Run by" options={RUN_BY_OPTIONS} value={runBy} onChange={setRunBy} />
                <HowTheyDiffer scope="tree" runBy={runBy} review={review} lead="The new tree" />
              </div>
            </FieldGroup>
            <FieldGroup start label="Review" hint={REVIEW_MEANING[review]}>
              <div>
                <Segmented label="Review" options={REVIEW_OPTIONS} value={review} onChange={setReview} />
              </div>
            </FieldGroup>
            {shownVisibility === undefined ? null : (
              <FieldGroup start label="Visibility" hint={<>{visibilityHint(shownVisibility, teamName)}{otherReason === null ? null : <> {otherReason}</>}</>}>
                <div>
                  <Segmented label="Visibility" options={visibilityOptions} value={shownVisibility} onChange={() => undefined} />
                </div>
              </FieldGroup>
            )}
          </>
        ) : (
          <Field
            label="After"
            hint={
              !canNeed
                ? "It has already run, so it joins as a parallel root."
                : afterTask === null
                  ? "A parallel root starts when you start it."
                  : `Waits until #${afterTask.id} is completed.`
            }
          >
            {(id) => (
              <Combobox
                id={id}
                value={afterTask === null ? "" : String(afterTask.id)}
                disabled={!canNeed || detail.isPending}
                onChange={(next) => setAfter(next === "" ? null : Number(next))}
                listLabel="Tree members"
                className="w-full"
                options={[
                  { value: "", label: "Nothing: runs in parallel" },
                  ...members.map((m) => ({ value: String(m.id), label: `#${m.id} ${m.title}` })),
                ]}
              />
            )}
          </Field>
        )}
        <ErrorText error={add.error ?? detail.error} />
      </div>
    </Drawer>
  );
}
