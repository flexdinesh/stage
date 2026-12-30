import type { ReactNode } from "react";
import { IconTaskKind, IconTree } from "./icons.tsx";
import { cx } from "./ui.tsx";

/**
 * What a tree member, graph node or palette result is, before its title (the Kind Mark Rule): a 16px slot holding an 11px glyph. A
 * tree fills the slot in ink around the network glyph; a task outlines it in Strong Hairline around the target square.
 * Screen readers hear "Tree" or "Task" ahead of the title. `need` (The Needs Input Mark Rule) turns it Waiting Yellow: a
 * task's outline and a pale fill in the need hue around a need-fg glyph, a tree's fill in solid need.
 */
export function KindMark({ kind, need = false, className }: { kind: "tree" | "task"; need?: boolean; className?: string }) {
  return (
    <span
      role="img"
      aria-label={kind === "tree" ? "Tree" : "Task"}
      className={cx(
        "grid size-4 shrink-0 place-items-center rounded-mark",
        kind === "tree"
          ? need ? "bg-need text-on-need" : "bg-accent text-on-accent"
          : need ? "border border-need bg-need/15 text-need-fg" : "border border-line-strong text-fg",
        className,
      )}
    >
      {kind === "tree" ? <IconTree size={11} /> : <IconTaskKind size={11} />}
    </span>
  );
}

/** Indents a line under a `KindTitleLine` past the kind mark (16px and its 6px gap), so it starts where the title block does. */
export const underKindClass = "pl-5.5";

/**
 * A row's line one: the kind mark in a leading slot one title line tall (`h-lh`), centered on the title's first line,
 * then the title block beside it, so a wrapped title hangs past the mark (lines under it take `underKindClass`). `className` goes on the title block. Spans
 * throughout (flex blockifies them), so it can sit inside a button or link, as on tree graph nodes.
 */
export function KindTitleLine({ kind, need = false, className, children }: { kind: "tree" | "task"; need?: boolean; className?: string; children: ReactNode }) {
  return (
    <span className="flex min-w-0 items-start gap-1.5">
      <span className="flex h-lh shrink-0 items-center">
        <KindMark kind={kind} need={need} />
      </span>
      <span className={cx("min-w-0", className)}>{children}</span>
    </span>
  );
}
