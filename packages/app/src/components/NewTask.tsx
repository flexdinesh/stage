import { createContext, useCallback, useContext, useReducer, useState, type Dispatch, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { usePreferences } from "../api/queries.ts";
import { newTaskState } from "../lib/newTask.ts";
import { TaskFormModal, type Saved, type StartMode, type TreePrefill } from "./TaskForm.tsx";

/** Opens the New task drawer; `mode: "repeat"` opens it as a new schedule; `tree` joins a tree (tree view Add task). */
type Open = (defaultProjectId?: number, mode?: StartMode, tree?: TreePrefill) => void;

const NewTaskContext = createContext<Open>(() => {});

type Draft = ReturnType<typeof newTaskState>;

/** One kind's open form, resumed where it was left, and the one a reset replaced while it can be undone. */
function DraftForms({ draft, dispatch, onSaved }: { draft: Draft; dispatch: Dispatch<Parameters<typeof newTaskState>[1]>; onSaved: (saved: Saved) => void }) {
  if (draft === null) return null;
  return [draft.form, draft.undo].map((form) => form === null ? null : (
    <TaskFormModal
      key={form.key}
      {...(form.projectId === undefined ? {} : { defaultProjectId: form.projectId })}
      {...(form.mode === undefined ? {} : { defaultMode: form.mode })}
      recovery={{
        hidden: draft.opening === null || form === draft.undo,
        restored: draft.restored,
        undo: draft.undo !== null,
        onAction: () => dispatch({ type: draft.undo === null ? "reset" : "undo" }),
        onEdit: () => dispatch({ type: "edit" }),
        onKeep: () => dispatch({ type: "keep" }),
      }}
      onClose={() => dispatch({ type: "clear" })}
      onSaved={onSaved}
    />
  ));
}

/** Global "New task" drawer: the `+` button, command palette, `N` shortcut, New schedule actions. */
export function NewTaskProvider({ children }: { children: ReactNode }) {
  const [task, dispatchTask] = useReducer(newTaskState, null);
  const [schedule, dispatchSchedule] = useReducer(newTaskState, null);
  const [member, setMember] = useState<{ projectId: number | undefined; mode: StartMode | undefined; tree: TreePrefill } | null>(null);
  const navigate = useNavigate();
  // Warm the model-defaults cache so the drawer opens prefilled without a loading step.
  usePreferences();
  const open = useCallback<Open>((projectId, mode, tree) => {
    if (tree !== undefined) setMember({ projectId, mode, tree });
    else (mode === "repeat" ? dispatchSchedule : dispatchTask)({ type: "open", projectId, mode });
  }, []);
  const showSaved = (saved: Saved) => {
    void navigate(saved.kind === "task" ? `/tasks/${saved.task.id}` : `/schedules/${saved.schedule.id}`);
  };
  return (
    <NewTaskContext.Provider value={open}>
      {children}
      <DraftForms draft={task} dispatch={dispatchTask} onSaved={showSaved} />
      <DraftForms draft={schedule} dispatch={dispatchSchedule} onSaved={showSaved} />
      {member === null ? null : (
        <TaskFormModal
          {...(member.projectId === undefined ? {} : { defaultProjectId: member.projectId })}
          {...(member.mode === undefined ? {} : { defaultMode: member.mode })}
          defaultTree={member.tree}
          onClose={() => setMember(null)}
          onSaved={showSaved}
        />
      )}
    </NewTaskContext.Provider>
  );
}

export const useNewTask = (): Open => useContext(NewTaskContext);
