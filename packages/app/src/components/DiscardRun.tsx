import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useHarnesses, useInvalidateWork } from "../api/queries.ts";
import type { DiscardRunRequest, Task } from "../api/types.ts";
import { canStop, isActive } from "../lib/tasks.ts";
import { useApi } from "../platform/context.tsx";
import { StateChange } from "./Completion.tsx";
import { useOperationGate } from "./LaunchGate.tsx";
import { Button, Checkbox, ChoiceRow, DisclosureButton, Drawer, ErrorText, Field, Hint, Textarea } from "./ui.tsx";

/**
 * Confirm drawer for the State picker's backlog move (ADR 0029): the current run is discarded (stopped first while it
 * runs, when the harness can stop it), Stage stops following its session, and the task waits in backlog until the
 * person presses Start. Says each consequence plainly; the prompt for the next run can be edited here.
 */
export function DiscardRunDrawer({ task, onClose }: { task: Task; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const harness = useHarnesses().kindName(task.harness);
  const gate = useOperationGate();
  const active = isActive(task);
  const stopBlock = active && canStop(task) ? gate(task.connectionId, "stop") : null;
  const stoppable = active && canStop(task) && stopBlock === null;
  const [stop, setStop] = useState(true);
  const [editing, setEditing] = useState(false);
  const [prompt, setPrompt] = useState(task.prompt);
  const discard = useMutation({
    mutationFn: (withStop: boolean) => {
      const body: DiscardRunRequest = { attempt: task.launchAttempt, stop: withStop };
      if (editing && prompt !== task.prompt) body.prompt = prompt;
      return api.discardRun(task.id, body);
    },
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const stopping = stoppable && stop;
  const attempt = task.launchAttempt > 0 ? `Attempt ${task.launchAttempt}` : "This run";
  const followed = task.externalSessionId !== null;
  const emptyPrompt = editing && prompt.trim() === "";
  const failedStop = discard.isError && discard.variables === true;
  const dependents = task.dependents.map((id) => `#${id}`).join(", ");

  return (
    <Drawer
      title={active ? "Stop and discard this run?" : "Discard this run?"}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={discard.isPending}>
            {active ? "Keep running" : "Keep this run"}
          </Button>
          <Button variant="primary" busy={discard.isPending} disabled={emptyPrompt} onClick={() => discard.mutate(stopping)}>
            {stopping ? "Stop, discard run, move to backlog" : "Discard run, move to backlog"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-body font-medium break-words">
          #{task.id} {task.title}
        </p>
        <StateChange task={task} to="backlog" />
        <p className="text-body">
          {active ? `${attempt} is still running in ${harness}. Discarding it moves #${task.id} back to backlog.` : `${attempt} is discarded and #${task.id} moves back to backlog.`}{" "}
          Nothing starts until you press <strong className="font-semibold">Start</strong>.
        </p>

        {!active ? null : stoppable ? (
          <ChoiceRow
            control={<Checkbox checked={stop} disabled={discard.isPending} onChange={(e) => setStop(e.target.checked)} />}
            detail={stop ? `${harness} is asked to stop it first.` : `It keeps running in ${harness}, unwatched, and can still change files.`}
          >
            Stop the {harness} session
          </ChoiceRow>
        ) : (
          <Hint>
            {stopBlock?.reason ?? `${harness} cannot stop this session from Stage.`} It keeps running in {harness}, unwatched; stop it there.
          </Hint>
        )}

        <ul aria-label="What happens" className="flex list-none flex-col gap-2 border-y border-line py-3 text-small">
          {followed ? (
            <li>
              <span className="font-medium">Stage stops following</span> the {harness} session. {harness} keeps it; Stage deletes nothing.
            </li>
          ) : null}
          {task.launchAttempt > 0 && followed ? (
            <li>
              <span className="font-medium">{attempt} stays readable</span> under Session attempts: last reply, usage and facts.
            </li>
          ) : null}
          <li>
            <span className="font-medium">Prompt and settings unlock.</span> Start runs attempt {task.launchAttempt + 1} in a new session.
          </li>
          <li>
            <span className="font-medium">Its journal stays{task.treeId === null ? "" : ", and so do its tree position and needs"}.</span>
            {dependents === "" ? null : ` ${dependents} still ${task.dependents.length === 1 ? "waits" : "wait"} for #${task.id}.`}
          </li>
          {followed ? (
            <li>
              <span className="font-medium">A late report</span> from {attempt.toLowerCase()} is kept in the journal; it cannot move #{task.id}.
            </li>
          ) : null}
        </ul>

        <div className="flex flex-col gap-2">
          <DisclosureButton open={editing} onClick={() => setEditing((v) => !v)} className="min-h-control self-start text-ui">
            Edit prompt for the next run <span className="font-mono text-meta text-muted">optional</span>
          </DisclosureButton>
          {editing ? (
            <Field label="Prompt" hint="Model, workspace and harness options: Edit after the move.">
              {(id) => <Textarea id={id} value={prompt} onChange={(e) => setPrompt(e.target.value)} rows={8} required aria-invalid={emptyPrompt || undefined} />}
            </Field>
          ) : null}
        </div>

        <ErrorText error={discard.error} />
        {failedStop ? (
          <div className="flex flex-wrap items-center gap-2">
            <Hint>The session did not stop, so nothing changed.</Hint>
            <Button small disabled={discard.isPending || emptyPrompt} onClick={() => discard.mutate(false)}>
              Discard without stopping
            </Button>
          </div>
        ) : null}
      </div>
    </Drawer>
  );
}
