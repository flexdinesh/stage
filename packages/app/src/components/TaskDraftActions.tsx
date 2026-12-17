import { IconReset } from "./icons.tsx";
import { Button, IconButton } from "./ui/button.tsx";
import { Meta } from "./ui/text.tsx";

export function TaskDraftActions({ undo, onAction, disabled }: { undo: boolean; onAction: () => void; disabled: boolean }) {
  return (
    <div className="inline-flex items-center gap-2 [--control-h:var(--control-h-sm)]">
      <span aria-hidden className="mr-1 h-4 w-px bg-line max-md:hidden" />
      <span role="status" className="leading-tight">
        <Meta small>{undo ? "Form reset" : "Draft restored"}</Meta>
      </span>
      {undo ? (
        <Button small className="hit-y" disabled={disabled} onClick={onAction}>Undo</Button>
      ) : (
        <IconButton small variant="secondary" className="hit-xy" icon={IconReset} label="Reset form" disabled={disabled} onClick={onAction} />
      )}
    </div>
  );
}
