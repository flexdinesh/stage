import { useNavigate } from "react-router";
import { isNotFound, useGoal, useGoalWrite } from "../api/queries.ts";
import type { Goal } from "../api/types.ts";
import { GoalItems, GoalMeta, useGoalDialogs } from "../components/Goals.tsx";
import { IconPencil, IconTrash } from "../components/icons.tsx";
import { ProjectLabel } from "../components/ProjectLabel.tsx";
import { CopyLink, CopyLinkItem, RefText } from "../components/StageLinks.tsx";
import { Button, EmptyState, ErrorText, PageHeader, Panel, PhoneMenuItem, PhonePageMenu, QueryState } from "../components/ui.tsx";
import { useIdParam } from "../lib/params.ts";
import { NotFoundPage, RecordNotFound } from "./NotFoundPage.tsx";

export function GoalDetailPage() {
  const id = useIdParam();
  return id === null ? <NotFoundPage /> : <GoalRecord key={id} id={id} />;
}

function GoalRecord({ id }: { id: number }) {
  const goal = useGoal(id);
  if (isNotFound(goal.error)) {
    return <RecordNotFound title="Goal not found" meta={`goal ${id}`} text="This goal was deleted or does not exist." back={{ to: "/goals", label: "Back to goals" }} />;
  }
  return (
    <QueryState isPending={goal.isPending} error={goal.error} hasData={goal.data !== undefined}>
      {goal.data === undefined ? null : <GoalDetail goal={goal.data} />}
    </QueryState>
  );
}

function GoalDetail({ goal }: { goal: Goal }) {
  const navigate = useNavigate();
  const { edit, remove, dialogs } = useGoalDialogs(goal, () => void navigate("/goals", { replace: true }));
  const finish = useGoalWrite();
  const done = goal.doneAt !== null;
  return (
    <>
      <PageHeader
        title={goal.title}
        titleAction={<CopyLink subject={{ kind: "goal", id: goal.id }} />}
        number={goal.id}
        trail={[{ label: "Goals", to: "/goals" }, { label: `goal ${goal.id}` }]}
        meta={
          <span className="inline-flex flex-wrap items-center gap-x-2">
            {goal.projectId !== null && goal.projectTitle !== null ? <ProjectLabel projects={[{ id: goal.projectId, title: goal.projectTitle }]} /> : <span>no project</span>}
            <GoalMeta goal={goal} />
          </span>
        }
        actions={
          <>
            <Button variant="danger" onClick={remove} className="max-lg:hidden">Delete</Button>
            {done ? null : <Button onClick={edit} className="max-lg:hidden">Edit</Button>}
            <Button variant={done ? "secondary" : "primary"} busy={finish.isPending} onClick={() => finish.mutate((api) => api.updateGoal(goal.id, { done: !done }))}>
              {done ? "Reopen goal" : "Finish goal"}
            </Button>
          </>
        }
      />
      <PhonePageMenu label="Goal actions">
        {(close) => (
          <>
            {done ? null : <PhoneMenuItem icon={IconPencil} close={close} onSelect={edit}>Edit</PhoneMenuItem>}
            <CopyLinkItem subject={{ kind: "goal", id: goal.id }} />
            <PhoneMenuItem icon={IconTrash} danger close={close} onSelect={remove}>Delete</PhoneMenuItem>
          </>
        )}
      </PhonePageMenu>
      <div className="flex flex-col gap-3.5">
        <ErrorText error={finish.error} />
        {goal.note === "" ? null : <Panel title="Note"><p className="text-small wrap-anywhere whitespace-pre-wrap"><RefText text={goal.note} /></p></Panel>}
        <Panel title="Items">
          {done && goal.items.length === 0 ? <EmptyState>No items.</EmptyState> : <GoalItems goal={goal} offerFinish={false} />}
        </Panel>
      </div>
      {dialogs}
    </>
  );
}
