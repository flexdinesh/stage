import { useMutation } from "@tanstack/react-query";
import { useRef, useState } from "react";
import type { ActionResult, HarnessAction } from "../api/types.ts";
import { confirmParts } from "../lib/confirm.ts";
import { HarnessFacts } from "./HarnessPresentation.tsx";
import { BlockedReason } from "./LaunchGate.tsx";
import { Button, ConfirmDialog, ConfirmInline, ErrorText, ExternalLink, Hint } from "./ui.tsx";

type RunAction = (id: string, input: Record<string, unknown>, confirmed: boolean) => Promise<ActionResult>;

const reasonOf = (action: HarnessAction) => (action.availability.available ? undefined : action.availability.reason || "This action is unavailable.");

/**
 * Session actions without input as task toolbar buttons (beside Open and
 * Stop). An unavailable one stays visible, disabled, with the harness's
 * reason. Its inline confirmation and outcome take a full row at the end of
 * the toolbar, so the buttons never shift; a destructive one confirms in a dialog.
 */
export function SessionToolbarActions({ actions, run }: { actions: readonly HarnessAction[]; run: RunAction }) {
  const [confirming, setConfirming] = useState<string | null>(null);
  const inFlight = useRef(false);
  const triggers = useRef(new Map<string, HTMLButtonElement>());
  const mutation = useMutation({
    mutationFn: ({ id, confirmed }: { id: string; confirmed: boolean }) => run(id, {}, confirmed),
    onSettled: () => { inFlight.current = false; },
  });
  if (actions.length === 0) return null;
  const pending = actions.find((action) => action.id === confirming);
  const dispatch = (action: HarnessAction, confirmed: boolean) => {
    if (inFlight.current || !action.availability.available) return;
    inFlight.current = true;
    // A destructive action keeps its dialog until it succeeds; a failure shows there.
    if (!action.destructive) setConfirming(null);
    mutation.mutate({ id: action.id, confirmed }, { onSuccess: () => setConfirming(null) });
    if (confirmed && !action.destructive) triggers.current.get(action.id)?.focus();
  };
  const press = (action: HarnessAction) => {
    if (inFlight.current) return;
    mutation.reset();
    if (action.destructive || action.confirm) setConfirming(action.id);
    else dispatch(action, false);
  };
  const cancel = () => {
    if (pending !== undefined) triggers.current.get(pending.id)?.focus();
    mutation.reset();
    setConfirming(null);
  };
  const result = mutation.data;
  const prompt = confirmParts(pending?.confirm ?? "", `${pending?.label ?? ""}?`);
  // Phone: blocked reasons print as lines under the whole row, so the buttons keep one baseline and equal widths.
  const reasons = [...new Set(actions.flatMap((action) => reasonOf(action) ?? []))];
  return (
    <>
      {actions.map((action) => {
        const reason = reasonOf(action);
        const running = mutation.isPending && mutation.variables.id === action.id && pending === undefined;
        return (
          <BlockedReason key={action.id} reason={reason} className="max-lg:flex-auto">
            <Button
              ref={(el) => { if (el === null) triggers.current.delete(action.id); else triggers.current.set(action.id, el); }}
              variant={action.primary ? "primary" : "secondary"}
              busy={running}
              disabled={reason !== undefined || (mutation.isPending && !running && pending === undefined)}
              aria-expanded={action.destructive || action.confirm ? confirming === action.id : undefined}
              onClick={() => press(action)}
              // Blocked, BlockedReason's span takes the flex share on a phone: the button fills it.
              className={reason === undefined ? "max-lg:flex-auto" : "max-lg:w-full"}
            >
              {action.label}
            </Button>
          </BlockedReason>
        );
      })}
      {reasons.length === 0 ? null : (
        <div className="order-last flex basis-full flex-col gap-1 lg:hidden">
          {reasons.map((reason) => <Hint key={reason} className="wrap-anywhere">{reason}</Hint>)}
        </div>
      )}
      {pending === undefined ? null : pending.destructive ? (
        <ConfirmDialog title={prompt.title} confirmLabel={pending.label} busy={mutation.isPending} disabled={!pending.availability.available}
          error={mutation.error} onConfirm={() => dispatch(pending, true)} onCancel={cancel}>
          {prompt.body === "" ? null : <p>{prompt.body}</p>}
        </ConfirmDialog>
      ) : (
        <div className="order-last basis-full">
          <ConfirmInline confirmLabel={pending.label}
            disabled={!pending.availability.available}
            onConfirm={() => dispatch(pending, true)} onCancel={cancel}>
            {pending.confirm || `Run ${pending.label}?`}
          </ConfirmInline>
        </div>
      )}
      <div role="status" className="order-last flex basis-full flex-col gap-1 empty:hidden">
        {mutation.error && pending === undefined ? <ErrorText error={mutation.error} /> : null}
        {result?.message ? <Hint className="wrap-anywhere">{result.message}</Hint> : null}
        {result?.link ? <ExternalLink href={result.link}>Open result</ExternalLink> : null}
        {result?.facts?.length ? <HarnessFacts facts={result.facts} /> : null}
        {result?.journalError ? <ErrorText error={result.journalError} /> : null}
      </div>
    </>
  );
}
