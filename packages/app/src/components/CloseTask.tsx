import { useMutation } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { FinishRequest, Task } from "../api/types.ts";
import { noteRequest, type NoteRequest } from "../lib/journal.ts";
import type { StatusChip } from "../lib/tasks.ts";
import { useApi } from "../platform/context.tsx";
import { StateChange } from "./Completion.tsx";
import { Alert, Button, Drawer, ErrorText, Field, Input } from "./ui.tsx";

/** The close body: the same requestId while the reason is unchanged, so a retry after an ambiguous failure is idempotent. */
export function finishBody(previous: { current: NoteRequest | null }, reason: string): FinishRequest {
  const text = reason.trim();
  const request = noteRequest(previous.current, text, "decision");
  previous.current = request;
  return text === "" ? { requestId: request.requestId } : { requestId: request.requestId, reason: text };
}

/** An optional one-line reason for a close or a tree's outcome. */
export function ReasonField({ value, onChange, disabled, placeholder }: { value: string; onChange: (next: string) => void; disabled: boolean; placeholder: string }) {
  return (
    <Field label="Reason (optional)">
      {(id) => <Input id={id} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} autoComplete="off" />}
    </Field>
  );
}

/**
 * Confirm drawer for Close (ADR 0031): a decision not to do the task, or to throw away what was done. Its execution
 * state, journal and tree position stay; dependents stay blocked (a closed need never releases them). Reopen undoes it.
 */
export function CloseTaskDrawer({ task, onClose }: { task: Task; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [reason, setReason] = useState("");
  const last = useRef<NoteRequest | null>(null);
  const close = useMutation({
    mutationFn: () => api.closeTask(task.id, finishBody(last, reason)),
    // Review required holds only an agent's close; a person's applies at once.
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const dependents = task.dependents.map((id) => `#${id}`).join(", ");
  return (
    <Drawer
      title="Close task"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={close.isPending}>
            Cancel
          </Button>
          <Button variant="primary" busy={close.isPending} onClick={() => close.mutate()}>
            Close task
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!close.isPending) close.mutate();
        }}
      >
        <p className="text-body font-medium break-words">
          #{task.id} {task.title}
        </p>
        <StateChange task={task} to="closed" />
        <p className="text-body">
          Closing records that this work will not be done. Its journal{task.treeId === null ? " stays" : " and tree position stay"}, and the harness keeps its sessions. Reopen it to change course.
        </p>
        {dependents === "" ? null : (
          <p className="text-small">
            {dependents} {task.dependents.length === 1 ? "stays" : "stay"} blocked: a closed need never releases its dependents. Remove the need or close {task.dependents.length === 1 ? "it" : "them"} too.
          </p>
        )}
        <ReasonField value={reason} onChange={setReason} disabled={close.isPending} placeholder="Why it will not be done" />
        <ErrorText error={close.error} />
      </form>
    </Drawer>
  );
}

/**
 * Confirm drawer for reopening a closed task: it returns to the status its execution state shows. A task closed with
 * its tree reopens with the tree instead; a finished tree refuses it.
 */
export function ReopenClosedDrawer({ task, to, onClose }: { task: Task; to: StatusChip; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [requestId] = useState(() => noteRequest(null, "reopen", "decision").requestId);
  const reopen = useMutation({
    mutationFn: () => api.reopenTask(task.id, { requestId }),
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const treeFinished = task.treeStatus !== null && task.treeStatus !== "open";
  return (
    <Drawer
      title="Reopen task"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={reopen.isPending}>
            Cancel
          </Button>
          <Button variant="primary" busy={reopen.isPending} disabled={treeFinished} onClick={() => reopen.mutate()}>
            Reopen task
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-body font-medium break-words">
          #{task.id} {task.title}
        </p>
        <StateChange task={task} to={to} />
        {treeFinished ? (
          <Alert>Its tree is {task.treeStatus}. Reopen the tree; the tasks closed with it reopen too.</Alert>
        ) : (
          <p className="text-body">Clears the close. Nothing starts until you start it{task.dependents.length === 0 ? "" : ", and its dependents wait for it again"}.</p>
        )}
        <ErrorText error={reopen.error} />
      </div>
    </Drawer>
  );
}
