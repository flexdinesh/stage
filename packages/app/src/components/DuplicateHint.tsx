// What tells a project from its same-named copies, after its title: one smaller, lighter mono word, or a compact plain
// `no workspace` chip. A harness hint draws nothing; the row's marks already differ.
import type { DuplicateHint } from "../lib/projectGroups.ts";
import { Chip, cx } from "./ui.tsx";

export function DuplicateHintLabel({ hint, className }: { hint: DuplicateHint | undefined; className?: string }) {
  if (hint === undefined || hint.kind === "harness") return null;
  if (hint.kind === "empty")
    return (
      <Chip title="No listed workspace on a live connection; only history" className={cx("shrink-0 px-1 py-0 text-label leading-4", className)}>
        no workspace
      </Chip>
    );
  return (
    <span
      title={hint.text}
      className={cx(
        "min-w-[3ch] truncate font-mono text-meta-sm font-normal text-[color-mix(in_srgb,var(--muted)_85%,var(--bg))]",
        className,
      )}
    >
      {hint.text}
    </span>
  );
}
