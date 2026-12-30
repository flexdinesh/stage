import { useEffect, useId, useRef, type ReactNode } from "react";
import { Button, type IconComponent } from "./button.tsx";
import { cx } from "./cx.ts";
import { ErrorText } from "./feedback.tsx";
import { ModalLayer } from "./overlay.tsx";
import { SheetGrip, bottomSheetClass, sheetHandle } from "./sheet.tsx";

/**
 * Confirmation for a destructive action (delete, remove, disconnect, revoke): a small centered dialog on laptop, a
 * bottom sheet below 1024px. Cancel takes focus, so a stray Enter never confirms; Esc, the scrim and a drag down
 * cancel. While `busy` nothing closes it, and a failure (`error`) shows inside it. Focus returns to the trigger, which
 * stays mounted and enabled while this is open. An action that destroys nothing confirms with `ConfirmInline`.
 */
export function ConfirmDialog({
  title,
  heading,
  subject,
  confirmLabel,
  confirmIcon: Icon,
  cancelLabel = "Cancel",
  onConfirm,
  onCancel,
  busy = false,
  disabled = false,
  danger = true,
  error,
  children,
}: {
  /** The question ("Delete this task?"); names the dialog. */
  title: string;
  /** The visible question when it carries art `title` cannot (a machine glyph). */
  heading?: ReactNode;
  /** What the action applies to, boxed under the question: its name and id. */
  subject?: ReactNode;
  confirmLabel: string;
  /** Leads the confirm button in the sheet. */
  confirmIcon?: IconComponent;
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  busy?: boolean;
  /** Locks the confirm button alone (a choice is missing); Cancel still works. */
  disabled?: boolean;
  /** False: nothing is destroyed, so the confirm is a primary button. */
  danger?: boolean;
  error?: unknown;
  /** What is lost and what is kept. */
  children?: ReactNode;
}) {
  const bodyId = useId();
  const body = useRef<HTMLDivElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  // Busy locks both buttons, which would drop focus onto the page behind: the text holds it, then Cancel after a failure.
  useEffect(() => {
    if (busy) body.current?.focus();
    else if (document.activeElement === body.current) cancel.current?.focus();
  }, [busy]);
  return (
    <ModalLayer
      label={title}
      role="alertdialog"
      describedBy={bodyId}
      onClose={busy ? () => {} : onCancel}
      className={cx(
        "flex flex-col bg-bg lg:inset-0 lg:m-auto lg:h-fit lg:max-h-[calc(100dvh-4rem)] lg:w-[420px] lg:overflow-clip lg:rounded-panel lg:border lg:border-line-strong",
        bottomSheetClass,
      )}
    >
      <div {...sheetHandle} className="relative shrink-0 px-4 pt-6 pb-3 lg:pt-4 lg:pb-2">
        <SheetGrip />
        <h2 className="text-title font-semibold wrap-anywhere">{heading ?? title}</h2>
      </div>
      <div ref={body} id={bodyId} tabIndex={-1} className="flex min-h-0 flex-col gap-3 overflow-y-auto overscroll-contain px-4 pb-4 text-small outline-none wrap-anywhere [&>p]:text-muted">
        {subject === undefined ? null : (
          <div className="flex min-w-0 items-baseline gap-2 rounded-control border border-line-strong bg-panel px-2.5 py-2 text-fg">{subject}</div>
        )}
        {children}
        <ErrorText error={error} />
      </div>
      <div className="flex shrink-0 flex-col-reverse gap-2 px-4 pb-[calc(1rem+env(safe-area-inset-bottom))] max-lg:*:h-11 lg:flex-row lg:justify-end lg:border-t lg:border-line lg:bg-panel lg:py-3">
        <Button ref={cancel} data-autofocus="" disabled={busy} onClick={onCancel}>
          {cancelLabel}
        </Button>
        <Button variant={danger ? "destructive" : "primary"} busy={busy} disabled={disabled} onClick={onConfirm}>
          {Icon === undefined || busy ? null : <span className="lg:hidden"><Icon size={16} /></span>}
          {confirmLabel}
        </Button>
      </div>
    </ModalLayer>
  );
}
