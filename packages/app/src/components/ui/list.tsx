import type { ComponentProps, ReactNode } from "react";
import { Button } from "./button.tsx";
import { cx } from "./cx.ts";

/** Current or highlighted row (sidebar nav, palette, pickers): Bench Gray fill boxed by an inset Strong Hairline. */
export const activeRowClass = "bg-panel shadow-[inset_0_0_0_1px_var(--line-strong)]";

/**
 * The needs-input edge (One Yellow Edge Rule): a 2px Waiting Yellow left edge. Rows that can carry it reserve the
 * space while clear so their content never shifts.
 */
export function needEdgeClass(need: boolean): string {
  return cx("border-l-2", need ? "border-l-need" : "border-l-transparent");
}

/**
 * A row that is one target (Row Wash): the Row Wash fills it on hover (pointer devices only) and while pressed, and
 * keyboard focus on its target rings the whole row. The row needs a positioned box (`relative`, or `absolute` in the
 * graph) for its target's hit area; its title carries `rowTargetClass` and a `data-row-target` attribute
 * (`TextLink variant="row"` sets both).
 */
export const rowHoverClass = cx(
  "transition-colors duration-150 hover:bg-row-hover active:bg-row-hover",
  "has-[[data-row-target]:focus-visible]:outline-2 has-[[data-row-target]:focus-visible]:-outline-offset-2 has-[[data-row-target]:focus-visible]:outline-accent",
);

/**
 * A row's one target (its title link, or the select button of a tree member): the hit area covers the row, no
 * underline, and the focus ring moves to the row. Every other control in the row, and anything with a tooltip, sits
 * above it with `rowLiftClass`.
 */
export const rowTargetClass = "after:absolute after:inset-0 focus-visible:outline-none hover:no-underline!";

/** Lifts a control above the row's target, so it stays clickable. */
export const rowLiftClass = "relative z-[2]";

/**
 * Lifts meta with a tooltip (exact time, harness mark, machine list, cut text) above the row's target on pointer
 * devices, so its tooltip shows; there a click on it does not open the row. Touch has no tooltips, so the whole row
 * stays the tap target.
 */
export const rowTipClass = "pointer-fine:relative pointer-fine:z-[2]";

/**
 * The hairline under every row but the last, stopping 12px short of the panel's edges. It is drawn over a transparent
 * border, so a row's own fill (hover, selection) never covers it.
 */
export const rowRuleClass =
  "relative border-b border-transparent last:border-b-0 not-last:before:pointer-events-none not-last:before:absolute not-last:before:inset-x-3 not-last:before:-bottom-px not-last:before:h-px not-last:before:bg-line";

/** A ruled row's box: the row rule, 12px sides, the row-padding token top and bottom. */
export const rowClass = `${rowRuleClass} px-3 py-row`;

/** A ruled list inside a flush Panel (or a bordered box). Children are `Row`s or `<li>`s holding a row component. */
export function RowList({ label, className, children }: { label?: string; className?: string; children: ReactNode }) {
  return (
    <ul aria-label={label} className={className}>
      {children}
    </ul>
  );
}

/** One display row. `bare` drops the box (the child row component draws its own grid and padding). */
export function Row({
  need = false,
  bare = false,
  className,
  children,
  ...rest
}: Omit<ComponentProps<"li">, "className"> & { need?: boolean; bare?: boolean; className?: string }) {
  return (
    <li className={cx(bare ? rowRuleClass : rowClass, need && needEdgeClass(true), className)} {...rest}>
      {children}
    </li>
  );
}

/**
 * A whole-row control (pick a server, a task, a project, a history entry): full width, 44px on phone, hover fill,
 * and the active row box while `selected`.
 */
export function rowButtonClass(selected = false): string {
  return cx(
    "flex min-h-11 w-full min-w-0 items-center gap-2 px-3 py-1.5 text-left transition-colors duration-150 hover:bg-panel focus-visible:-outline-offset-2 disabled:cursor-not-allowed disabled:opacity-45 disabled:hover:bg-transparent md:min-h-control",
    selected && activeRowClass,
  );
}

export function RowButton({
  selected = false,
  className,
  type,
  ...rest
}: Omit<ComponentProps<"button">, "className"> & { selected?: boolean; className?: string }) {
  return <button type={type ?? "button"} className={cx(rowButtonClass(selected), className)} {...rest} />;
}

/** A labelled break inside a ruled list (e.g. where older rows begin): a Bench Gray band with mono meta text. */
export function ListDivider({ children }: { children: ReactNode }) {
  return <div className="border-y border-line bg-panel px-3 py-1 font-mono text-meta-sm text-muted">{children}</div>;
}

/**
 * Footer of a paged list in a flush Panel: the loaded-of-total count and the control that loads the next page.
 * The caller renders it only while rows remain. While a page loads the control stays focusable (it does not disable), so
 * keyboard focus holds its place as new rows insert above it.
 */
export function LoadMoreRow({
  loaded,
  total,
  pending,
  failed,
  onLoad,
  label = "Load more",
}: {
  /** With `total`: the "loaded of total" count; omitted before the first page (the count is not known yet). */
  loaded?: number;
  total?: number;
  pending: boolean;
  failed: boolean;
  onLoad: () => void;
  label?: string;
}) {
  return (
    <div className="flex min-h-11 items-center justify-between gap-3 border-t border-line px-3 py-1.5 md:min-h-control">
      {loaded === undefined || total === undefined ? <span /> : (
        <span className="font-mono text-meta-sm text-muted tabular">
          {loaded} of {total}
        </span>
      )}
      <Button small aria-disabled={pending || undefined} onClick={pending ? undefined : onLoad}>
        {pending ? "Loading…" : failed ? "Try loading more again" : label}
      </Button>
    </div>
  );
}
