import { useId, type ReactNode } from "react";
import { ApiError } from "../../api/client.ts";
import type { Delivery } from "../../api/types.ts";
import { harnessTarget } from "../../lib/requests.ts";
import { deliveryLabel, deliveryReceipt, isSendKey, sendable, tooLong } from "../../lib/sessionComposer.ts";
import { AnswerError } from "../Requests.tsx";
import { Alert, Button, InlineError, Kbd, Panel, RelTime, SkeletonLine, Textarea } from "../ui.tsx";

const ORDER: readonly Delivery[] = ["steer", "queue", "send"];

/**
 * One textarea with the deliveries the session takes now. When the session refuses them (`blocked`, e.g. it continues
 * in another app) it is read-only: `notice` says why above the draft, with `forward` (open or resume it) and
 * `destination` at hand, and the refused buttons stay visible, disabled.
 */
export function SessionComposer({
  harness, buttons, blocked = [], reasons, checking = false, notice = [], draft, onDraft, onSend, pending, result, destination, forward,
}: {
  harness: string;
  buttons: readonly Delivery[];
  blocked?: readonly Delivery[];
  reasons: readonly string[];
  /** Still reading what the session takes. */
  checking?: boolean;
  notice?: readonly string[];
  draft: string;
  onDraft: (text: string) => void;
  onSend: (delivery: Delivery) => void;
  pending?: Delivery | undefined;
  result?: { receipt?: { delivery: Delivery; at: string }; error?: unknown } | null;
  destination?: ReactNode;
  /** The session's open or resume button, beside the notice. */
  forward?: ReactNode;
}) {
  const id = useId();
  const hintId = `${id}-hint`;
  const primary = buttons[0];
  const readOnly = buttons.length === 0 && blocked.length > 0;
  const shown = ORDER.filter((delivery) => buttons.includes(delivery) || blocked.includes(delivery));
  const lead = primary ?? shown[0];
  const blockedReason = notice.join(" ");
  const long = tooLong(draft);
  const ready = pending === undefined && sendable(draft);
  const receipt = result?.receipt;
  const error = result?.error;
  return (
    <Panel
      title="Message"
      meta={receipt === undefined ? undefined : (
        <span role="status">{deliveryReceipt[receipt.delivery]} · <RelTime at={receipt.at} /></span>
      )}
    >
      <form className="flex flex-col gap-2.5" onSubmit={(event) => {
        event.preventDefault();
        if (primary !== undefined && ready) onSend(primary);
      }}>
        {notice.length === 0 ? null : (
          <Alert tone="plain" stackActionsOnPhone actions={(forward ?? null) === null && (destination ?? null) === null ? undefined : (
            <div className="flex flex-wrap items-center gap-3">{forward}{destination}</div>
          )}>
            {notice.map((reason) => <p key={reason}>{reason}</p>)}
          </Alert>
        )}
        <label htmlFor={id} className="sr-only">Message {harness}</label>
        <Textarea
          id={id}
          rows={3}
          value={draft}
          readOnly={readOnly}
          onChange={(event) => onDraft(event.target.value)}
          onKeyDown={(event) => {
            if (!isSendKey(event.nativeEvent)) return;
            event.preventDefault();
            if (primary !== undefined && ready) onSend(primary);
          }}
          placeholder={readOnly ? "This session takes no messages from Stage now." : `Message ${harness}`}
          aria-describedby={hintId}
          aria-invalid={long || undefined}
          className="min-h-20 resize-y read-only:border-line read-only:text-muted"
        />
        <div className="flex flex-wrap items-center gap-2.5">
          <div id={hintId} className="min-w-40 flex-1 text-small text-muted" aria-live="polite">
            {long ? <InlineError inline>Message exceeds 32 KiB.</InlineError> : null}
            {checking ? <SkeletonLine label="Checking message delivery" className="w-48" /> : null}
            {reasons.map((reason) => <p key={reason}>{reason}</p>)}
            {primary !== undefined ? null : notice.length === 0 ? destination : null}
            {primary === undefined ? null : (
              <p className="font-mono text-meta max-md:hidden"><Kbd>Ctrl / ⌘ Enter</Kbd> · {deliveryLabel[primary]}</p>
            )}
          </div>
          {shown.length === 0 ? null : (
            <div className="flex gap-2 max-sm:w-full">
              {shown.map((delivery) => {
                const refused = blocked.includes(delivery);
                return (
                  <Button
                    key={delivery}
                    type={delivery === primary ? "submit" : "button"}
                    variant={delivery === lead ? "primary" : "secondary"}
                    busy={pending === delivery}
                    disabled={refused || !ready}
                    title={refused ? blockedReason : undefined}
                    onClick={delivery === primary || refused ? undefined : () => { if (ready) onSend(delivery); }}
                    className="max-sm:flex-1"
                  >
                    {deliveryLabel[delivery]}
                  </Button>
                );
              })}
            </div>
          )}
        </div>
        {error instanceof ApiError && error.status === 409 && error.code === "session_busy"
          ? <InlineError inline><span role="status">{error.message}</span></InlineError>
          : <AnswerError error={error} target={harnessTarget(harness)} />}
      </form>
    </Panel>
  );
}
