import type { ReactNode } from "react";
import { capCount } from "../../lib/format.ts";
import { cx } from "./cx.ts";
import { syncLive } from "./live.ts";

/** Semantic tone → CSS class from index.css (sets --c / --cf). */
export type ChipTone = "need" | "run" | "review" | "done" | "ok" | "bad" | "idle" | "plain";

const TONE_CLASS: Record<ChipTone, string> = {
  need: "tone-need",
  run: "tone-run",
  review: "tone-review",
  done: "tone-done",
  ok: "tone-ok",
  bad: "tone-bad",
  idle: "tone-idle",
  plain: "tone-plain",
};

export const toneClass = (t: ChipTone) => TONE_CLASS[t];

/**
 * 6px square state marker (never a dot). Decorative: the text beside it names the state. `hollow` (a task not started:
 * backlog, blocked) draws a Strong Hairline outline instead of the fill. `live` (work running now, see `isLive`) is the
 * Quarters mark: a 7px square cut in four, one cell dropping out at a time, clockwise (all four solid under reduced
 * motion). `halted` (work paused) is the same square as two bars.
 */
export function Marker({
  tone,
  size = "sm",
  hollow = false,
  live = false,
  halted = false,
  className,
}: {
  tone: ChipTone;
  size?: "sm" | "md";
  hollow?: boolean;
  live?: boolean;
  halted?: boolean;
  className?: string | undefined;
}) {
  if (live) {
    return (
      <span aria-hidden onAnimationStart={syncLive} className={cx("marker-live shrink-0", TONE_CLASS[tone], className)}>
        <span />
        <span />
        <span />
        <span />
      </span>
    );
  }
  return (
    <span
      aria-hidden
      className={cx(
        "shrink-0 transition-colors duration-150",
        hollow ? "shadow-[inset_0_0_0_1px_var(--line-strong)]" : halted ? "bg-[linear-gradient(90deg,var(--c)_0_2px,transparent_2px_calc(100%-2px),var(--c)_calc(100%-2px))]" : "bg-(--c)",
        size === "sm" ? "size-1.5" : "size-[7px]",
        TONE_CLASS[tone],
        className,
      )}
    />
  );
}

/** Tinted chip; `dot` adds the square state marker, `live` swaps in the live `Marker` (work running now, see `isLive`), `halted` the paused one. */
export function Chip({
  tone = "plain",
  dot = false,
  live = false,
  halted = false,
  title,
  className,
  children,
}: {
  tone?: ChipTone;
  dot?: boolean;
  live?: boolean;
  halted?: boolean;
  title?: string;
  className?: string | undefined;
  children: ReactNode;
}) {
  return (
    <span
      title={title}
      className={cx("chip", dot && !live && !halted && "chip-dot", TONE_CLASS[tone], className)}
    >
      {dot && (live || halted) ? <Marker tone={tone} live={live} halted={halted} /> : null}
      {children}
    </span>
  );
}

/**
 * A connection's own state: mono text led by its square, with no chip (a chip there is its machine's). Only a problem
 * colors the text.
 */
export function StateText({ tone, className, children }: { tone: ChipTone; className?: string | undefined; children: ReactNode }) {
  return (
    <span className={cx("inline-flex items-center gap-1.5 font-mono text-meta whitespace-nowrap", tone === "need" ? "text-need-fg" : tone === "bad" ? "text-bad" : "text-muted", className)}>
      <Marker tone={tone} />
      {children}
    </span>
  );
}

/**
 * A count on a square icon button's top-right corner (the button needs `relative`), capped at 99+, so the button
 * never widens. Plain is ink; need and bad fill their state color. Decorative: the button's name carries the count.
 * A button with no visible box anchors it to the `icon` instead, so it does not float beside it.
 */
export function CornerBadge({ count, tone = "plain", anchor = "box" }: { count: number; tone?: "plain" | "need" | "bad"; anchor?: "box" | "icon" }) {
  return (
    <span aria-hidden="true" className={cx("corner-badge", anchor === "icon" && "corner-badge-icon", tone === "plain" ? undefined : TONE_CLASS[tone])}>
      {capCount(count)}
    </span>
  );
}

export function Kbd({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <kbd className={cx("rounded-mark border border-line bg-panel px-1 font-mono text-label leading-4 text-muted", className)}>
      {children}
    </kbd>
  );
}
