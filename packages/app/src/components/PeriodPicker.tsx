// The Stats page's date control (DESIGN.md "Period picker"): how much time to show, arrows to the one before or after,
// and a calendar for any first and last day. Logic: lib/period.ts.
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import {
  PERIOD_UNITS, addMonths, customPeriod, dayOfMonth, dayText, monthDays, monthStart, monthTitle, periodDays, periodLabel, resizePeriod, stepPeriod, weekday,
  weekdayText, type Period, type PeriodBounds, type PeriodUnit,
} from "../lib/period.ts";
import { IconBack, IconForward } from "./icons.tsx";
import { IconButton, PopoverPanel, Segmented, cx, usePopover } from "./ui.tsx";

const UNIT_LABEL: Record<PeriodUnit, string> = { day: "Day", week: "Week", month: "Month", year: "Year", all: "All" };
const UNITS: readonly { value: Period["unit"]; label: string }[] = PERIOD_UNITS.map((value) => ({ value, label: UNIT_LABEL[value] }));
const WEEKDAY_LETTERS = ["M", "T", "W", "T", "F", "S", "S"];

const STEP = "hit-y flex h-[calc(var(--control-h)-2px)] items-center justify-center transition-colors duration-150 focus-visible:-outline-offset-2 enabled:hover:bg-panel disabled:cursor-not-allowed disabled:opacity-35";

export function PeriodPicker({ period, bounds, onChange, className }: { period: Period; bounds: PeriodBounds; onChange: (next: Period) => void; className?: string }) {
  const popover = usePopover();
  const trigger = useRef<HTMLButtonElement>(null);
  const earlier = stepPeriod(period, -1, bounds);
  const later = stepPeriod(period, 1, bounds);
  return (
    <div className={cx("flex flex-wrap items-center gap-2", className)}>
      <Segmented
        label="Period"
        fill
        options={UNITS}
        value={period.unit}
        onChange={(unit) => {
          if (unit !== "custom") onChange(resizePeriod(period, unit, bounds.today));
        }}
      />
      <div {...popover.wrapProps} className="relative flex w-full rounded-control border border-line-strong bg-surface md:w-auto">
        <button type="button" aria-label="Earlier" title="Earlier" disabled={earlier === null} onClick={() => earlier !== null && onChange(earlier)} className={cx(STEP, "w-control rounded-l-control-inner")}>
          <IconBack />
        </button>
        <button ref={trigger} type="button" {...popover.triggerProps} aria-haspopup="dialog" title="Pick dates" className={cx(STEP, "flex-1 border-x border-line-strong px-3 font-mono text-detail whitespace-nowrap md:min-w-36", popover.open && "bg-panel")}>
          {periodLabel(period, bounds.today)}
        </button>
        <button type="button" aria-label="Later" title="Later" disabled={later === null} onClick={() => later !== null && onChange(later)} className={cx(STEP, "w-control rounded-r-control-inner")}>
          <IconForward />
        </button>
        <PopoverPanel popover={popover} label="Pick dates" className="absolute inset-x-0 top-full mt-1.5 md:left-auto">
          <Calendar
            shown={periodDays(period, bounds)}
            bounds={bounds}
            onPick={(first, last) => {
              onChange(customPeriod(first, last, bounds.today));
              popover.close();
              trigger.current?.focus();
            }}
          />
        </PopoverPanel>
      </div>
    </div>
  );
}

const DAY_KEYS: Record<string, (day: number) => number> = {
  ArrowLeft: (d) => d - 1,
  ArrowRight: (d) => d + 1,
  ArrowUp: (d) => d - 7,
  ArrowDown: (d) => d + 7,
  Home: (d) => d - weekday(d),
  End: (d) => d - weekday(d) + 6,
  PageUp: (d) => addMonths(d, -1),
  PageDown: (d) => addMonths(d, 1),
};

/** One month; two picked days make the range. One tab stop: arrows, Home, End, Page Up and Page Down move the day. */
function Calendar({ shown, bounds, onPick }: { shown: { first: number; last: number }; bounds: PeriodBounds; onPick: (first: number, last: number) => void }) {
  const { since, today } = bounds;
  const clamp = (day: number) => Math.min(Math.max(day, since), today);
  const [cursor, setCursor] = useState(shown.last);
  const [start, setStart] = useState<number | null>(null);
  const grid = useRef<HTMLDivElement>(null);
  // The keyboard's day takes focus once it is drawn, on opening too; the month arrows keep theirs.
  const moved = useRef(true);
  useEffect(() => {
    if (!moved.current) return;
    moved.current = false;
    grid.current?.querySelector<HTMLElement>('[tabindex="0"]')?.focus();
  });

  const month = monthStart(cursor);
  const first = start ?? shown.first;
  const last = start ?? shown.last;
  const onKeyDown = (e: KeyboardEvent) => {
    const move = DAY_KEYS[e.key];
    if (move === undefined) return;
    e.preventDefault();
    const next = clamp(move(cursor));
    moved.current = next !== cursor;
    setCursor(next);
  };
  const pick = (day: number) => {
    if (start !== null) return onPick(start, day);
    setStart(day);
    setCursor(day);
  };
  return (
    <div className="p-2 md:w-60">
      <div className="flex items-center justify-between">
        <IconButton variant="ghost" icon={IconBack} label="Previous month" disabled={month <= since} onClick={() => setCursor(clamp(addMonths(cursor, -1)))} />
        <span aria-live="polite" className="text-small font-semibold">{monthTitle(month)}</span>
        <IconButton variant="ghost" icon={IconForward} label="Next month" disabled={monthStart(month, 1) > today} onClick={() => setCursor(clamp(addMonths(cursor, 1)))} />
      </div>
      <div aria-hidden className="mt-1 grid grid-cols-7 text-center font-mono text-meta-sm text-muted">
        {WEEKDAY_LETTERS.map((letter, i) => <span key={i} className="py-1">{letter}</span>)}
      </div>
      <div ref={grid} role="group" aria-label={monthTitle(month)} onKeyDown={onKeyDown} className="grid grid-cols-7 gap-y-0.5">
        {monthDays(month).map((day, i) => {
          const end = day === first || day === last;
          return (
            <button
              key={day}
              type="button"
              tabIndex={day === cursor ? 0 : -1}
              aria-label={weekdayText(day, today)}
              aria-pressed={end}
              disabled={day < since || day > today}
              style={i === 0 ? { gridColumnStart: weekday(day) + 1 } : undefined}
              onClick={() => pick(day)}
              className={cx(
                "h-9 font-mono text-detail tabular transition-colors duration-150 disabled:cursor-not-allowed disabled:opacity-35 md:h-[30px]",
                end ? "rounded-mark bg-accent text-on-accent" : day > first && day < last ? "bg-panel" : "rounded-mark enabled:hover:bg-row-hover",
              )}
            >
              {dayOfMonth(day)}
            </button>
          );
        })}
      </div>
      <p aria-live="polite" className="px-1 pt-2 pb-1 font-mono text-meta-sm text-muted">
        {start === null ? "Pick a first and last day" : `${dayText(start, today)} to …`}
      </p>
    </div>
  );
}
