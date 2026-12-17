import { createContext, useCallback, useContext, useReducer, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { usePreferences } from "../api/queries.ts";
import { newTaskState } from "../lib/newTask.ts";
import { TaskFormModal, type Saved, type StartMode, type TreePrefill } from "./TaskForm.tsx";

/** Opens the New task drawer; `mode: "repeat"` opens it as a new schedule; `tree` joins a tree (tree view Add task). */
type Open = (defaultProjectId?: number, mode?: StartMode, tree?: TreePrefill) => void;

const NewTaskContext = createContext<Open>(() => {});

/** Global "New task" drawer: top bar button, command palette, `N` shortcut, New schedule actions. */
export function NewTaskProvider({ children }: { children: ReactNode }) {
  const [task, dispatch] = useReducer(newTaskState, null);
  const [special, setSpecial] = useState<{
    projectId: number | undefined;
    mode: StartMode | undefined;
    tree: TreePrefill | undefined;
  } | null>(null);
  const navigate = useNavigate();
  // Warm the model-defaults cache so the drawer opens prefilled without a loading step.
  usePreferences();
  const open = useCallback<Open>((projectId, mode, tree) => {
    if (tree !== undefined || mode === "repeat") setSpecial({ projectId, mode, tree });
    else dispatch({ type: "open", projectId, mode });
  }, []);
  const showSaved = (saved: Saved) => {
    void navigate(saved.kind === "task" ? `/tasks/${saved.task.id}` : `/schedules/${saved.schedule.id}`);
  };
  return (
    <NewTaskContext.Provider value={open}>
      {children}
      {task === null ? null : [task.form, task.undo].map((form) => form === null ? null : (
        <TaskFormModal
          key={form.key}
          {...(form.projectId === undefined ? {} : { defaultProjectId: form.projectId })}
          {...(form.mode === undefined ? {} : { defaultMode: form.mode })}
          recovery={{
            hidden: task.opening === null || form === task.undo,
            restored: task.restored,
            undo: task.undo !== null,
            onAction: () => dispatch({ type: task.undo === null ? "reset" : "undo" }),
            onEdit: () => dispatch({ type: "edit" }),
            onKeep: () => dispatch({ type: "keep" }),
          }}
          onClose={() => dispatch({ type: "clear" })}
          onSaved={showSaved}
        />
      ))}
      {special === null ? null : (
        <TaskFormModal
          {...(special.projectId === undefined ? {} : { defaultProjectId: special.projectId })}
          {...(special.mode === undefined ? {} : { defaultMode: special.mode })}
          {...(special.tree === undefined ? {} : { defaultTree: special.tree })}
          onClose={() => setSpecial(null)}
          onSaved={showSaved}
        />
      )}
    </NewTaskContext.Provider>
  );
}

export const useNewTask = (): Open => useContext(NewTaskContext);
