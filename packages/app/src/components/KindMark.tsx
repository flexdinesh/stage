import { IconTaskKind, IconTree } from "./icons.tsx";
import { cx } from "./ui.tsx";

/**
 * What a list row is, before its title (the Kind Mark Rule): an 18px slot holding a 12px glyph. A tree fills the slot
 * in ink around the network glyph; a task outlines it in Strong Hairline around the target square. Screen readers
 * hear "Tree" or "Task" ahead of the title.
 */
export function KindMark({ kind, className }: { kind: "tree" | "task"; className?: string }) {
  return (
    <span
      role="img"
      aria-label={kind === "tree" ? "Tree" : "Task"}
      className={cx(
        "inline-grid size-[18px] shrink-0 place-items-center",
        kind === "tree" ? "bg-accent text-on-accent" : "border border-line-strong text-fg",
        className,
      )}
    >
      {kind === "tree" ? <IconTree size={12} /> : <IconTaskKind size={12} />}
    </span>
  );
}
