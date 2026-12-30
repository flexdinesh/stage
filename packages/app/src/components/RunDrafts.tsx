// Unsaved run-target drafts (components/RunTarget.tsx): a backlog task whose run target has a cleared box. The launch
// gate reads them so Start waits for the box instead of launching the saved target.
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import type { RunTarget } from "../lib/runTarget.ts";

/** A target with a cleared box, and Start's reason while it waits ("Choose a model to start"). */
export interface RunDraft {
  target: RunTarget;
  reason: string;
}

interface RunDraftsApi {
  drafts: ReadonlyMap<number, RunDraft>;
  /** Null drops the task's draft. */
  setDraft: (taskId: number, draft: RunDraft | null) => void;
}

const NO_DRAFTS: ReadonlyMap<number, RunDraft> = new Map();
const RunDraftsContext = createContext<RunDraftsApi>({ drafts: NO_DRAFTS, setDraft: () => {} });

/** Drafts live in memory for the session: they follow a task to every row that shows it; a reload drops them. */
export function RunDraftProvider({ children }: { children: ReactNode }) {
  const [drafts, setDrafts] = useState<ReadonlyMap<number, RunDraft>>(NO_DRAFTS);
  const setDraft = useCallback((taskId: number, draft: RunDraft | null) => {
    setDrafts((prev) => {
      if (draft === null && !prev.has(taskId)) return prev;
      const next = new Map(prev);
      if (draft === null) next.delete(taskId);
      else next.set(taskId, draft);
      return next;
    });
  }, []);
  const value = useMemo(() => ({ drafts, setDraft }), [drafts, setDraft]);
  return <RunDraftsContext.Provider value={value}>{children}</RunDraftsContext.Provider>;
}

export const useRunDrafts = (): RunDraftsApi => useContext(RunDraftsContext);
