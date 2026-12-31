// The one list row of tasks, trees and schedules (DESIGN.md "Work row"): what and where, the title, its status, then
// where it runs, and one action slot. Every kind fills the same slots, so each is in the same place in every list.
import { type ReactNode } from "react";
import { IconCommand, IconMachines, IconRepeat, IconTaskKind, IconTree } from "./icons.tsx";
import { Row, RowList, Skeleton, SkeletonBar, cx, rowHoverClass, rowLiftClass, rowTipClass } from "./ui.tsx";

/** `session`: one no task owns, and `machine`: a worker's update (the inbox only). */
export type WorkKind = "task" | "tree" | "schedule" | "session" | "machine";

const KIND: Record<WorkKind, { word: string; icon: ReactNode }> = {
  task: { word: "Task", icon: <IconTaskKind size={12} /> },
  tree: { word: "Tree", icon: <IconTree size={12} /> },
  schedule: { word: "Schedule", icon: <IconRepeat size={12} /> },
  session: { word: "Session", icon: <IconCommand size={12} /> },
  machine: { word: "Machine", icon: <IconMachines size={12} /> },
};

/** The slot's main action (a button's class): one width in every row, so both its edges line up down a list. */
export const slotClass = "min-w-21 md:min-w-19";

/** One item of a line; `wide` shows it from 768px only, `key` names it. Null items drop out. */
export type RowItem = { key: string; node: ReactNode; wide?: boolean } | null;

const present = (items: readonly RowItem[]) => items.filter((item) => item !== null);

/** Items after a line's lead, each behind its own Slate dot, so a hidden one takes its dot along. */
function Items({ items }: { items: readonly RowItem[] }) {
  return present(items).map(({ key, node, wide = false }) => (
    <span key={key} className={wide ? "max-md:hidden" : undefined}>
      <span aria-hidden className="text-muted">{" · "}</span>
      {node}
    </span>
  ));
}

/** What leads the place line: the kind's glyph and word, and a task's number. */
function KindLead({ kind, id, need }: { kind: WorkKind; id: number | undefined; need: boolean }) {
  const { word, icon } = KIND[kind];
  return (
    <span title={id === undefined ? undefined : `${word} #${id}`} className={need ? "text-need-fg" : undefined}>
      <span aria-hidden className="mr-1 inline-flex w-[13px] justify-center align-[-1.5px]">{icon}</span>
      {word}
      {id === undefined ? null : ` #${id}`}
    </span>
  );
}

/**
 * Grid: the place line, the title, then status and run (two lines on phone, one from 768px). The action slot sits at the
 * right edge: beside status and run on phone, centered on all three lines from 768px. Lines under them (`children`: a
 * reply, an error, why Start is off) take the full width, so they never move the slot.
 */
const GRID = "relative grid grid-cols-[minmax(0,1fr)_auto] gap-x-2.5 px-3 py-row md:gap-x-5";

// Mono spaces are a full letter wide: tightened, so the dots read as separators and more of the line fits.
const MONO = "font-mono tabular [word-spacing:-3px] md:[word-spacing:-2px] [&_button]:[word-spacing:inherit]";
const LINE = `min-w-0 truncate leading-[18px] ${MONO}`;

export function WorkRow({
  kind,
  id,
  need = false,
  place,
  age,
  ageTitle,
  title,
  status,
  details = [],
  run,
  main,
  secondary,
  phoneAction = true,
  children,
}: {
  kind: WorkKind;
  /** A task's number, after its kind. */
  id?: number;
  /** Needs input: the kind reads in the waiting tone (The Needs Input Mark Rule). */
  need?: boolean;
  /** After the kind: private, project, tree. */
  place: readonly RowItem[];
  /** Compact time ("2h", "in 3d"): top right on phone, after the state from 768px. Null for none. */
  age: string | null;
  ageTitle?: string | undefined;
  /** The row's target, a `TextLink variant="row"`. */
  title: ReactNode;
  /** The state (`StateLead`). */
  status: ReactNode;
  details?: readonly RowItem[];
  /** Machine, harness, model; null for none. */
  run: ReactNode;
  /** The slot's main action, with `slotClass`; null for none. */
  main: ReactNode;
  /** Lesser actions, left of the main one. */
  secondary?: ReactNode;
  /** Whether any action shows on phone; without one the lines take the full width. */
  phoneAction?: boolean;
  children?: ReactNode;
}) {
  return (
    <div className={cx("group/row", GRID, rowHoverClass)}>
      <div className="col-span-2 flex min-w-0 gap-3 text-meta-sm text-muted md:col-span-1">
        <p className={cx(LINE, "flex-1")}>
          <KindLead kind={kind} id={id} need={need} />
          <Items items={place} />
        </p>
        {age === null ? null : (
          <span title={ageTitle} className="shrink-0 font-mono leading-[18px] tabular md:hidden">{age}</span>
        )}
      </div>

      <div className="col-span-2 mt-px mb-[3px] min-w-0 leading-[22px] max-md:truncate md:col-span-1 md:mb-0.5 md:leading-5">{title}</div>

      <div className={cx("flex min-w-0 flex-col gap-1 self-center text-meta text-muted md:col-span-1 md:flex-row md:gap-0", !phoneAction && "max-md:col-span-2")}>
        <p className={cx(LINE, "md:max-w-[65%] md:shrink-0")}>
          {status}
          <Items items={[age === null ? null : { key: "age", wide: true, node: <span title={ageTitle} className={rowTipClass}>{age}</span> }, ...details]} />
        </p>
        {run === null ? null : (
          <>
            <span aria-hidden className="font-mono leading-[18px] whitespace-pre max-md:hidden">{" · "}</span>
            <div className={LINE}>{run}</div>
          </>
        )}
      </div>

      <div
        className={cx(
          rowLiftClass,
          "col-start-2 row-start-3 flex items-center justify-end gap-1 md:row-span-3 md:row-start-1",
          !phoneAction && "max-md:hidden",
        )}
      >
        {secondary}
        {/* Without a main action its place stays, so lesser actions keep their column. */}
        {main ?? <span aria-hidden className={cx(slotClass, "max-md:hidden")} />}
      </div>

      <div className="col-span-2 flex min-w-0 flex-col *:mt-1 empty:hidden">{children}</div>
    </div>
  );
}

/**
 * The work row for a narrow list that is scanned, not worked through (the inbox): place and age, the title on one line,
 * then the state beside the action, one type step down and tighter, laid out the same at every width. No run line.
 */
export function CompactWorkRow({
  kind,
  id,
  need = false,
  place,
  age,
  ageTitle,
  title,
  note,
  status,
  fold,
  action,
  children,
}: {
  kind: WorkKind;
  id?: number | undefined;
  need?: boolean;
  place: readonly RowItem[];
  /** Null for none. */
  age: string | null;
  ageTitle?: string | undefined;
  /** The row's target, one line. */
  title: ReactNode;
  /** A line under the title: what a request asks. */
  note?: ReactNode;
  /** The state (`StateLead`). */
  status: ReactNode;
  /** A disclosure after the state; outside its cut line, so its hit area is not clipped. */
  fold?: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className={cx("group/row relative px-3 pt-[7px] pb-2", rowHoverClass)}>
      <div className={cx("flex min-w-0 gap-3 text-meta-sm leading-4 text-muted", MONO)}>
        <p className="min-w-0 flex-1 truncate">
          <KindLead kind={kind} id={id} need={need} />
          <Items items={place} />
        </p>
        {age === null ? null : <span title={ageTitle} className={cx("shrink-0", rowTipClass)}>{age}</span>}
      </div>
      <div className="min-w-0 truncate leading-5 md:leading-[18px]">{title}</div>
      {note}
      <div className="flex min-w-0 items-center gap-2.5">
        <div className={cx("flex min-w-0 flex-1 text-meta-sm leading-4 text-muted", MONO)}>
          <p className="min-w-0 truncate">{status}</p>
          {fold === undefined || fold === null ? null : (
            <span className="shrink-0">
              <span aria-hidden className="ml-1 whitespace-pre">{"· "}</span>
              {fold}
            </span>
          )}
        </div>
        {action === undefined || action === null ? null : <div className={cx(rowLiftClass, "flex shrink-0 items-center gap-1")}>{action}</div>}
      </div>
      <div className="flex min-w-0 flex-col *:mt-1 empty:hidden">{children}</div>
    </div>
  );
}

const TITLE_WIDTHS = ["w-3/5", "w-2/5", "w-1/2", "w-2/3", "w-1/3"];

/** Loading work rows on the row's own grid and line heights, so nothing moves when they load. */
export function WorkRowsSkeleton({ count = 3, label }: { count?: number; label?: string }) {
  const rows = (
    <RowList>
      {Array.from({ length: count }, (_, i) => (
        <Row key={i} bare>
          <div className={GRID}>
            <div className="col-span-2 flex h-[18px] items-center md:col-span-1"><SkeletonBar className="h-3 w-36" /></div>
            <div className="col-span-2 mt-px mb-[3px] flex h-[22px] items-center md:col-span-1 md:mb-0.5 md:h-5">
              <SkeletonBar className={cx("h-4", TITLE_WIDTHS[i % TITLE_WIDTHS.length])} />
            </div>
            <div className="flex min-w-0 flex-col gap-1 md:flex-row md:gap-3">
              <div className="flex h-[18px] items-center"><SkeletonBar className="h-3 w-24" /></div>
              <div className="flex h-[18px] items-center"><SkeletonBar className="h-3 w-48 max-w-full" /></div>
            </div>
            <div className="col-start-2 row-start-3 flex items-center justify-end md:row-span-3 md:row-start-1">
              <SkeletonBar className={cx("h-control-sm", slotClass)} />
            </div>
          </div>
        </Row>
      ))}
    </RowList>
  );
  return label === undefined ? rows : <Skeleton label={label}>{rows}</Skeleton>;
}
