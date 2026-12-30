import { useSearchParams } from "react-router";
import { useGoals } from "../api/queries.ts";
import { GOAL_STATUSES, type GoalStatus } from "../api/types.ts";
import { GoalFormDrawer, GoalRows } from "../components/Goals.tsx";
import { IconPlus } from "../components/icons.tsx";
import { useScope } from "../components/Scope.tsx";
import { Button, PageHeader, Panel, QueryState, Segmented, SkeletonLine } from "../components/ui.tsx";
import { NEW_GOAL_PARAM } from "../lib/goals.ts";
import { useSearchParam } from "../lib/params.ts";

const VIEWS: { value: GoalStatus; label: string }[] = [
  { value: "open", label: "Open" },
  { value: "done", label: "Done" },
  { value: "all", label: "All" },
];

export function GoalsPage() {
  const scope = useScope();
  const [status, setStatus] = useSearchParam("status", GOAL_STATUSES, "open");
  const [params, setParams] = useSearchParams();
  const goals = useGoals({ status, ...scope.query });
  const list = goals.data?.goals ?? [];
  // In the address, so the phone's + and the palette open it from anywhere.
  const setCreating = (open: boolean) =>
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      if (open) next.set(NEW_GOAL_PARAM, "1");
      else next.delete(NEW_GOAL_PARAM);
      return next;
    }, { replace: true });
  const count = goals.data === undefined ? undefined : list.length;
  const empty = scope.project !== null
    ? status === "done" ? "No done goals in this project." : "No goals in this project."
    : status === "done" ? "No done goals yet." : "No goals yet. Write down what you want done, with a checklist if it helps, and tick it off yourself.";
  return (
    <>
      <PageHeader
        title="Goals"
        projectTitle={scope.project?.title}
        tabRoot
        meta={count === undefined ? <SkeletonLine /> : `${count} ${status === "all" ? "" : `${status} `}goal${count === 1 ? "" : "s"}`}
        actions={<Button variant="primary" onClick={() => setCreating(true)}><IconPlus /> New goal</Button>}
      />
      <Panel
        flush
        title="Goals"
        {...(count === undefined ? {} : { meta: <span className="tabular">{count}</span> })}
        actions={<Segmented label="Show goals" small options={VIEWS} value={status} onChange={setStatus} />}
      >
        <QueryState isPending={goals.isPending} error={goals.error} hasData={goals.data !== undefined} stale={goals.isPlaceholderData}>
          <GoalRows goals={list} emptyText={empty} showProject={scope.project === null} />
        </QueryState>
      </Panel>
      {params.has(NEW_GOAL_PARAM) ? <GoalFormDrawer projectId={scope.projectId} onClose={() => setCreating(false)} /> : null}
    </>
  );
}
