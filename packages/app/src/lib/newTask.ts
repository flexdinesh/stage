/** Ordinary New task openings share one form's state, New schedule openings another's. The key keeps the previous form
 * mounted for Undo until the first edit of its replacement. */
interface Defaults {
  projectId: number | undefined;
  mode: "now" | "backlog" | "repeat" | undefined;
}

interface Form extends Defaults {
  key: number;
}

interface NewTask {
  form: Form;
  opening: Defaults | null;
  restored: boolean;
  undo: Form | null;
}

type Action =
  | ({ type: "open" } & Defaults)
  | { type: "keep" | "clear" | "reset" | "undo" | "edit" };

export function newTaskState(state: NewTask | null, action: Action): NewTask | null {
  if (action.type === "open") {
    const opening = { projectId: action.projectId, mode: action.mode };
    return { opening, form: state?.form ?? { ...opening, key: 0 }, restored: state !== null, undo: null };
  }
  if (state === null || action.type === "clear") return null;
  switch (action.type) {
    case "keep":
      return { ...state, opening: null, undo: null };
    case "reset":
      if (state.opening === null) return state;
      return { ...state, form: { ...state.opening, key: state.form.key + 1 }, undo: state.form, restored: false };
    case "undo":
      return state.undo === null ? state : { ...state, form: state.undo, undo: null, restored: true };
    case "edit":
      return { ...state, undo: null };
  }
}
