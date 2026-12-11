import { useEffect, useState } from "react";
import { usePlatform } from "../../platform/context.tsx";
import { IconCheck } from "../icons.tsx";
import { Button, type IconComponent, type Variant } from "./button.tsx";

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
    <div className="flex items-start gap-2 border border-line bg-panel px-3 py-2">
      <code className="min-w-0 flex-1 font-mono text-detail wrap-anywhere text-fg">{command}</code>
      <CopyButton text={command} label="Copy" />
    </div>
  );
}
