import { useId, useState } from "react";
import type { OfflineGuide } from "../lib/machines.ts";
import { MachineText } from "./MachineText.tsx";
import { Button, CommandBox, CopyButton, Detail, Details, DisclosureButton, Hint } from "./ui.tsx";

/**
 * How to bring an offline worker back. Away (likely just off): a calm line, the start command and checks folded under
 * "Not coming back?". Stale or never connected: the start command in view, checks under "Still offline?", and for a
 * stale one Remove as the other way out.
 */
export function OfflineGuideView({ guide, machine, onRemove }: { guide: OfflineGuide; machine: string; onRemove: (() => void) | null }) {
  const [open, setOpen] = useState(guide.open);
  const moreId = useId();
  const start = (
    <>
      <CommandBox command={guide.start} />
      {guide.caveat === null ? null : <Hint><MachineText text={guide.caveat} machine={machine} /></Hint>}
    </>
  );
  return (
    <section className="flex flex-col gap-2" aria-label={`Bring ${machine} online`}>
      <p className={guide.kind === "away" ? "text-small text-muted" : "text-small text-fg"}><MachineText text={guide.lead} machine={machine} /></p>
      {guide.folded ? null : start}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <DisclosureButton open={open} aria-controls={moreId} onClick={() => setOpen((v) => !v)} className="min-h-control self-start text-small text-muted hover:text-fg">
          {guide.toggle}
        </DisclosureButton>
        {guide.offerRemove && onRemove !== null ? (
          <span className="flex items-center gap-1 text-small text-muted">
            No longer used?
            <Button small variant="ghost" onClick={onRemove} aria-label={`Remove ${machine}`}>Remove it</Button>
          </span>
        ) : null}
      </div>
      {open ? (
        <div id={moreId} className="flex flex-col gap-2">
          {guide.folded ? (
            <>
              <p className="text-small text-fg"><MachineText text={guide.startLead} machine={machine} /></p>
              {start}
            </>
          ) : null}
          <Details>
            {guide.more.map((c) => (
              <Detail key={c.label} label={c.label}>
                <span className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
                  <span className="min-w-0 wrap-anywhere text-fg">{c.command}</span>
                  <CopyButton text={c.command} label="Copy" accessibleLabel={`Copy ${c.command}`} variant="ghost" />
                </span>
              </Detail>
            ))}
          </Details>
          <Hint><MachineText text={guide.reach} machine={machine} /></Hint>
        </div>
      ) : null}
    </section>
  );
}
