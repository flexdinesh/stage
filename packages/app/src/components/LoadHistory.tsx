// A machine's load over time (DESIGN.md "Machine load"): bars for cpu, memory and Stage's runs on one time axis, read
// together, and the one-line strip of a machine row. Logic: lib/loadHistory.ts.
import { useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { HEAT_FROM, LOAD_HEATS, clock, cpuTotals, daySummary, loadHeat, loadTicks, spanText, weekSummary, weekday, type LoadHeat, type LoadRange, type LoadSeries, type LoadSlot } from "../lib/loadHistory.ts";
import type { LoadResource } from "../api/types.ts";
import { cx } from "./ui.tsx";

const HEAT_FILL: Record<LoadHeat, string> = { low: "fill-load-low", medium: "fill-load-medium", high: "fill-load-high", full: "fill-load-full" };
const HEAT_BG: Record<LoadHeat, string> = { low: "bg-load-low", medium: "bg-load-medium", high: "bg-load-high", full: "bg-load-full" };

/** Share of a slot left empty beside its bar. */
const GAP = 0.24;
/** The run row's scale never shrinks under this, so one run does not fill it. */
const RUNS_SCALE = 4;

const percent = (n: number) => `${Math.round(n)}%`;
const reading = (n: number | null) => (n === null ? "no readings" : percent(n));

const RANGE_NAME: Record<LoadRange, string> = { "1h": "hour", "24h": "24 hours", "7d": "7 days" };

/** `cpuNow` and the others: each chart's caption while no bar is read. */
export function LoadCharts({ slots, range, cpuNow, memoryNow, runsNow }: { slots: readonly LoadSlot[]; range: LoadRange; cpuNow: ReactNode; memoryNow: ReactNode; runsNow: ReactNode }) {
  // By time, so a refresh that moves the window keeps the bar being read.
  const [at, setAt] = useState<number | null>(null);
  const index = slots.findIndex((s) => s.at === at);
  const read = slots[index] ?? null;
  const pick = (i: number) => setAt(slots[Math.max(0, Math.min(slots.length - 1, i))]?.at ?? null);
  const point = (e: PointerEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    pick(Math.floor(((e.clientX - box.left) / box.width) * slots.length));
  };
  const key = (e: KeyboardEvent) => {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    const right = e.key === "ArrowRight";
    pick(read === null ? (right ? 0 : slots.length - 1) : index + (right ? 1 : -1));
  };
  const most = Math.max(RUNS_SCALE, ...slots.map((s) => s.runs));
  return (
    <div>
      <div aria-live="polite" className="min-h-10 text-small">{read === null ? <Summary slots={slots} range={range} /> : <Reading slot={read} range={range} />}</div>
      <div role="group" tabIndex={0} aria-label={`Load over the last ${RANGE_NAME[range]}. Arrow keys read each bar.`}
        className="mt-1.5 flex cursor-crosshair touch-pan-y flex-col gap-2.5 focus-visible:outline-offset-4"
        onPointerMove={point} onPointerDown={point} onPointerLeave={(e) => { if (e.pointerType === "mouse") setAt(null); }} onKeyDown={key} onBlur={() => setAt(null)}>
        <Row label="cpu" value={read === null ? cpuNow : reading(read.cpu)}>
          <Bars className="h-18" slots={slots} read={read}>{(s) => <HeatBar series="cpu" average={s.cpu} peak={s.cpuPeak} />}</Bars>
        </Row>
        <Row label="memory" value={read === null ? memoryNow : reading(read.memory)}>
          <Bars className="h-11" slots={slots} read={read}>{(s) => <HeatBar series="memory" average={s.memory} peak={s.memoryPeak} />}</Bars>
        </Row>
        <Row label="stage runs" value={read === null ? runsNow : String(read.runs)}>
          <Bars className="h-6" slots={slots} read={read} plain>{(s) => <Bar height={(100 * s.runs) / most} className="fill-muted" />}</Bars>
        </Row>
      </div>
      <Axis range={range} slots={slots} />
      <Legend />
    </div>
  );
}

function Summary({ slots, range }: { slots: readonly LoadSlot[]; range: LoadRange }) {
  const cpu = cpuTotals(slots);
  return (
    <>
      <p>{cpu === null ? "No readings yet" : range === "1h" ? "The last hour, by the minute" : range === "7d" ? weekSummary(slots) : daySummary(slots)}</p>
      {cpu === null ? null : <Figures>cpu average <Ink>{percent(cpu.average)}</Ink>, peak <Ink>{percent(cpu.peak)}</Ink></Figures>}
    </>
  );
}

function Reading({ slot: s, range }: { slot: LoadSlot; range: LoadRange }) {
  return (
    <>
      <p className="tabular">{range === "1h" ? clock(s.at) : `${range === "7d" ? `${weekday(s.at)}, ` : ""}${spanText(s.at, s.end)}`}</p>
      <Figures>
        {s.cpu === null ? "no readings" : <>cpu <Ink>{percent(s.cpu)}</Ink>{s.cpuPeak === null ? null : `, peak ${percent(s.cpuPeak)}`}</>}
        {s.memory === null ? null : <>, mem <Ink>{percent(s.memory)}</Ink></>}
        {", "}<Ink>{s.runs}</Ink>{s.runs === 1 ? " run" : " runs"}
      </Figures>
    </>
  );
}

const Figures = ({ children }: { children: ReactNode }) => <p className="font-mono text-meta text-muted tabular">{children}</p>;
const Ink = ({ children }: { children: ReactNode }) => <span className="text-fg">{children}</span>;

function Row({ label, value, children }: { label: string; value: ReactNode; children: ReactNode }) {
  return (
    <div>
      <div className="mb-1 flex items-baseline justify-between gap-2">
        <span className="label-caps">{label}</span>
        <span className="font-mono text-meta text-fg tabular">{value}</span>
      </div>
      {children}
    </div>
  );
}

/** One bar per slot from 0 to 100, the others dimmed while one is read. */
function Bars({ slots, read, plain = false, className, children }: { slots: readonly LoadSlot[]; read: LoadSlot | null; plain?: boolean; className: string; children: (slot: LoadSlot) => ReactNode }) {
  const n = slots.length;
  return (
    <svg viewBox={`0 0 ${n} 100`} preserveAspectRatio="none" aria-hidden className={cx("block w-full overflow-visible", className)}>
      {plain ? null : <path d={`M0 0H${n}M0 50H${n}`} className="stroke-line" strokeDasharray="2 3" vectorEffect="non-scaling-stroke" />}
      {slots.map((s, i) => (
        <g key={s.at} transform={`translate(${i + GAP / 2})`} opacity={read === null || read === s ? 1 : 0.38}>{children(s)}</g>
      ))}
      <path d={`M0 100H${n}`} className="stroke-line-strong" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

const Bar = ({ height, className }: { height: number; className: string }) => <rect y={100 - height} width={1 - GAP} height={height} className={className} />;

/** The average in its heat, under a grey cap up to the peak. */
function HeatBar({ series, average, peak }: { series: LoadSeries; average: number | null; peak: number | null }) {
  if (average === null) return null;
  return (
    <>
      {peak === null ? null : <Bar height={peak} className="fill-line" />}
      <Bar height={average} className={HEAT_FILL[loadHeat(series, average)]} />
    </>
  );
}

function Axis({ range, slots }: { range: LoadRange; slots: readonly LoadSlot[] }) {
  return (
    <div aria-hidden className="relative mt-1 h-4 font-mono text-meta-sm text-muted tabular">
      {loadTicks(range, slots).map((t) => (
        // Centered on its bar, kept inside at the ends.
        <span key={t.x} className="absolute whitespace-nowrap" style={{ left: `${t.x * 100}%`, transform: `translateX(-${Math.min(1, Math.max(0, (t.x - 0.06) / 0.88)) * 100}%)` }}>{t.text}</span>
      ))}
    </div>
  );
}

const steps = (series: LoadSeries) => `${HEAT_FROM[series].join("/")}%`;

function Legend() {
  return (
    <div className="mt-2.5 flex flex-wrap gap-x-3.5 gap-y-0.5 font-mono text-meta-sm text-muted">
      {LOAD_HEATS.map((h) => (
        <span key={h} className="inline-flex items-center gap-1.5"><span aria-hidden className={cx("size-2", HEAT_BG[h])} />{h}</span>
      ))}
      <span className="basis-full">steps at {steps("cpu")} cpu, {steps("memory")} memory; grey: peak</span>
    </div>
  );
}

/** How full something is now, as a bar: cpu and memory in their heat, the disk plain. Decorative: its figure is beside it. */
export function LoadMeter({ resource, percent: used }: { resource: LoadResource; percent: number }) {
  return (
    <span aria-hidden className="block h-1 bg-line">
      <span className={cx("block h-full", resource === "disk" ? "bg-muted" : HEAT_BG[loadHeat(resource, used)])} style={{ width: `${Math.min(100, Math.max(0, used))}%` }} />
    </span>
  );
}

/** A machine row's day: one cell per hour, colored by cpu. Its page says it in words. Nothing before the first reading. */
export function LoadStrip({ slots, className }: { slots: readonly LoadSlot[]; className?: string }) {
  if (slots.every((s) => s.cpu === null)) return null;
  return (
    <span aria-hidden title="CPU over the last 24 hours" className={cx("flex h-2 gap-px", className)}>
      {slots.map((s) => <span key={s.at} className={cx("flex-1", s.cpu === null ? "bg-line" : HEAT_BG[loadHeat("cpu", s.cpu)])} />)}
    </span>
  );
}
