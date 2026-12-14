// A schedule's or task's automation pause (Teams v1, #899): the server's reason, and for a person with Start an
// inline confirm that makes them the authorizer of the instructions on the page. Nothing shows unless the server
// reports a pause; a refused resume keeps it paused and refreshes the page's data.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { keys, useInvalidateWork } from "../api/queries.ts";
import type { AutomationView } from "../api/types.ts";
import { automationPause, resumeFailure, resumeQuestion, type AutomationSubject } from "../lib/automation.ts";
import { Alert, Button, ConfirmInline, ErrorText } from "./ui.tsx";

export function AutomationPauseAlert({ subject, automation, resume }: {
  subject: AutomationSubject;
  automation: AutomationView | undefined;
  /** Sends the resume for the revision the person reviewed (`expectedRevision`). */
  resume: (expectedRevision: number) => Promise<unknown>;
}) {
  const pause = automationPause(automation, subject);
  const [confirming, setConfirming] = useState(false);
  // Closing the confirm (Cancel or a refusal) returns focus to Review and resume once it is back on screen.
  const refocus = useRef(false);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!refocus.current || confirming) return;
    refocus.current = false;
    trigger.current?.focus();
  }, [confirming]);
  const qc = useQueryClient();
  const invalidate = useInvalidateWork();
  const mutation = useMutation({
    mutationFn: resume,
    // Success or refusal, the page reads the current instructions and access again; a refusal closes the confirm so
    // the person reviews what changed before confirming again (never retried on its own).
    onSettled: () => Promise.all([invalidate(), qc.invalidateQueries({ queryKey: keys.connections })]),
    onSuccess: () => setConfirming(false),
    onError: () => {
      setConfirming(false);
      refocus.current = true;
    },
  });
  if (pause === null) return null;
  const close = () => {
    setConfirming(false);
    refocus.current = true;
  };
  const known = resumeFailure(mutation.error);
  return (
    <div className="flex flex-col gap-2">
      <Alert
        tone={pause.canResume ? "need" : "plain"}
        stackActionsOnPhone
        actions={pause.canResume && !confirming ? (
          <Button ref={trigger} small onClick={() => { mutation.reset(); setConfirming(true); }}>Review and resume</Button>
        ) : undefined}
      >
        <span className="break-words">{pause.reason} {pause.next}</span>
      </Alert>
      {confirming ? (
        <ConfirmInline confirmLabel="Resume" busy={mutation.isPending} stackActionsOnPhone onConfirm={() => mutation.mutate(pause.revision)} onCancel={close}>
          {resumeQuestion(subject)}
        </ConfirmInline>
      ) : null}
      <ErrorText error={known === null ? mutation.error : new Error(known)} />
    </div>
  );
}
