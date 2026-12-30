import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import { usePlatform } from "../../platform/context.tsx";
import { IconCheck } from "../icons.tsx";
import { Button, type IconComponent, type Variant } from "./button.tsx";
import { cx } from "./cx.ts";
import { rovingIndex } from "./overlay.tsx";

export type CopyStatus = "idle" | "copied" | "failed";

/** Copy with a status that resets after a moment. */
export function useCopy(): [CopyStatus, (text: string) => void] {
  const { clipboard } = usePlatform();
  const [status, setStatus] = useState<CopyStatus>("idle");
  useEffect(() => {
    if (status === "idle") return;
    const t = setTimeout(() => setStatus("idle"), 1500);
    return () => clearTimeout(t);
  }, [status]);
  const copy = (text: string) => {
    clipboard.writeText(text).then(
      () => setStatus("copied"),
      () => setStatus("failed"),
    );
  };
  return [status, copy];
}

/** A copy control's label for its status: "Copied", "Copy failed", else the idle label. */
export function copyStatusText(status: CopyStatus, idle: string): string {
  return status === "copied" ? "Copied" : status === "failed" ? "Copy failed" : idle;
}

/** Copy button whose label confirms the copy for 1.5s; the result is announced politely. `icon` leads the label and turns into a check once copied. */
export function CopyButton({
  text,
  label,
  accessibleLabel,
  small = true,
  variant = "secondary",
  icon: Icon,
  title,
  className,
}: {
  text: string;
  label: string;
  accessibleLabel?: string;
  small?: boolean;
  variant?: Variant;
  icon?: IconComponent;
  title?: string;
  className?: string | undefined;
}) {
  const [status, copy] = useCopy();
  return (
    <>
      <Button small={small} variant={variant} title={title} aria-label={accessibleLabel} className={className} onClick={() => copy(text)}>
        {Icon === undefined ? null : status === "copied" ? <IconCheck size={small ? 12 : 14} /> : <Icon size={small ? 12 : 14} />}
        {copyStatusText(status, label)}
      </Button>
      <span className="sr-only" aria-live="polite">
        {status === "copied" ? `${accessibleLabel ?? label}: copied` : status === "failed" ? `${accessibleLabel ?? label}: copy failed` : ""}
      </span>
    </>
  );
}

/** A remedy command in a Bench Gray mono box with Copy. */
export function CommandBox({ command }: { command: string }) {
  return (
    <div className="flex items-start gap-2 rounded-control border border-line bg-panel px-3 py-2">
      <code className="min-w-0 flex-1 font-mono text-detail wrap-anywhere text-fg">{command}</code>
      <CopyButton text={command} label="Copy" />
    </div>
  );
}

/**
 * A command that differs by tool, one tab per variant (like npm | pnpm | bun in package docs), in the CommandBox well.
 * The header holds the tabs (arrow keys, Home and End move between them) and Copy for the shown command.
 */
export function CommandTabs({ label, tabs }: { label: string; tabs: readonly { id: string; label: string; command: string }[] }) {
  const base = useId();
  const [picked, setPicked] = useState(tabs[0]?.id);
  const list = useRef<HTMLDivElement>(null);
  const at = Math.max(0, tabs.findIndex((t) => t.id === picked));
  const current = tabs[at];
  if (current === undefined) return null;
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const key = e.key === "ArrowRight" ? "ArrowDown" : e.key === "ArrowLeft" ? "ArrowUp" : e.key;
    const next = rovingIndex(key, at, tabs.length);
    if (next === null) return;
    const tab = tabs[next];
    if (tab === undefined) return;
    e.preventDefault();
    setPicked(tab.id);
    list.current?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus();
  };
  return (
    <div className="min-w-0 overflow-clip rounded-control border border-line bg-panel">
      <div className="flex items-stretch bg-surface">
        <div ref={list} role="tablist" aria-label={label} onKeyDown={onKeyDown} className="flex min-w-0 flex-1 self-stretch overflow-x-auto [scrollbar-width:none]">
          {tabs.map((t, i) => {
            const selected = i === at;
            return (
              <button
                key={t.id}
                type="button"
                role="tab"
                id={`${base}-tab-${i}`}
                aria-selected={selected}
                aria-controls={`${base}-panel`}
                tabIndex={selected ? 0 : -1}
                onClick={() => setPicked(t.id)}
                className={cx(
                  "min-h-control shrink-0 border-r border-b border-line px-2.5 font-mono text-meta-sm whitespace-nowrap transition-colors duration-150",
                  // The Folder Tab Rule: the shown tab takes the well's ground and opens into it.
                  selected ? "border-b-transparent bg-panel text-fg" : "text-muted hover:text-fg",
                )}
              >
                {t.label}
              </button>
            );
          })}
          <span aria-hidden className="min-w-0 flex-1 border-b border-line" />
        </div>
        <div className="flex shrink-0 items-center border-b border-line px-1">
          <CopyButton text={current.command} label="Copy" accessibleLabel={`Copy ${label}, ${current.label}`} />
        </div>
      </div>
      <div role="tabpanel" id={`${base}-panel`} aria-labelledby={`${base}-tab-${at}`} className="px-3 py-2">
        <code className="block font-mono text-detail whitespace-pre-wrap wrap-anywhere text-fg">{current.command}</code>
      </div>
    </div>
  );
}
