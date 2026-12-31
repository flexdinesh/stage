// The rows of Machines (DESIGN.md "Machines"): one per machine, each a link to its page. A row says how the machine
// stands and never folds. Wide lists line every figure up under a heading; narrow ones label them in place.
import { useHarnesses, useLoadHistory } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import { connectedRows, connectionRows, machineRole } from "../lib/connectionRows.ts";
import { machinePath } from "../lib/machinePages.ts";
import { machineReadings, noReadings, type MachineReading } from "../lib/machineLoad.ts";
import { machineChip, machineProblem, machineUpdateNote, machineUpdating } from "../lib/machineState.ts";
import { osLabel } from "../lib/machines.ts";
import { useNow } from "../lib/now.ts";
import { connectionOnly, machineAccessLine } from "../lib/sharing.ts";
import { HarnessMarks } from "./HarnessMark.tsx";
import { IconStep } from "./icons.tsx";
import { LoadMeter, LoadStrip } from "./LoadHistory.tsx";
import { useBrokenConnections } from "./MachineAttention.ts";
import { MachineName } from "./MachineLabel.tsx";
import { Chip, Meta, Row, RowList, StateText, TextLink, cx, rowHoverClass, rowTipClass } from "./ui.tsx";

const COLUMNS = "@4xl:grid-cols-[minmax(11rem,1.5fr)_5.25rem_5.25rem_7rem_minmax(6rem,1fr)_2.75rem_4.5rem_0.75rem] @4xl:gap-x-5";

const HEADINGS = ["machine", "cpu", "memory", "disk", "cpu, last 24h", "active", "harnesses"];

export function MachineRows({ machines }: { machines: readonly Machine[] }) {
  return (
    <div className="page-panel @container overflow-clip rounded-panel border border-line bg-surface">
      <div aria-hidden className={cx("hidden border-b border-line bg-panel px-3 py-1.5 font-mono text-meta-sm text-muted @4xl:grid", COLUMNS)}>
        {HEADINGS.map((h) => <span key={h} className="whitespace-nowrap">{h}</span>)}
      </div>
      <RowList label="Machines">
        {machines.map((m) => <MachineRow key={m.id} machine={m} />)}
      </RowList>
    </div>
  );
}

function MachineRow({ machine: m }: { machine: Machine }) {
  const harnesses = useHarnesses();
  const now = useNow(60_000);
  const problem = machineProblem(m, useBrokenConnections()(m));
  const updating = machineUpdating(m, now);
  const note = machineUpdateNote(m, now);
  const chip = machineChip(m, now);
  const shared = connectionOnly(m);
  const kinds = shared ? m.connections.map((c) => c.harness) : connectedRows(connectionRows(m, harnesses.connection)).map((r) => r.harness);
  const active = m.load?.activeRuns;
  const access = machineAccessLine(m);
  const readings = machineReadings(m, now);
  const instead = m.status === "offline" ? "New work for it waits in the backlog until it is back." : noReadings(m);
  return (
    <Row bare className={cx("grid grid-cols-3 items-center gap-x-4 gap-y-2.5 px-3 py-3", COLUMNS, rowHoverClass)}>
      <div className="col-span-3 flex min-w-0 flex-col gap-0.5 pr-24 @4xl:col-span-1 @4xl:pr-0">
        <span className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
          <TextLink to={machinePath(m.id)} variant="row" className="min-w-0 text-body font-semibold">
            <MachineName name={m.label} look={m} />
          </TextLink>
          <Chip tone={chip.tone} dot {...(chip.title === undefined ? {} : { title: chip.title })} className={cx("shrink-0", rowTipClass)}>{chip.text}</Chip>
        </span>
        {updating !== null ? <StateText tone="run">{updating}</StateText>
          : problem !== null ? <StateText tone="need" className="whitespace-normal wrap-anywhere">{problem}</StateText>
          : <Meta className="wrap-anywhere">{[machineRole(m), ...(shared ? [] : [osLabel(m.os, m.distro)]), ...(note === null ? [] : [note])].join(" · ")}</Meta>}
        {access === null ? null : <Meta className="wrap-anywhere">{access}</Meta>}
      </div>
      {readings.length === 0 ? <p className="col-span-3 text-small text-muted empty:hidden @4xl:col-span-4 @4xl:empty:block">{instead}</p> : (
        <>
          {readings.map((r) => <Figure key={r.key} reading={r} />)}
          <DayStrip machine={m} />
        </>
      )}
      <span className="absolute top-3 right-9 flex items-baseline gap-1.5 @4xl:static">
        {active === undefined ? null : (
          <>
            <span className={cx("text-body tabular", active === 0 ? "text-muted" : "font-bold")}>{active}</span>
            <Meta className="@4xl:sr-only">active</Meta>
          </>
        )}
      </span>
      <span className="absolute top-10 right-9 flex @4xl:static"><HarnessMarks kinds={kinds} size={14} className={rowTipClass} /></span>
      <span aria-hidden className="absolute top-4 right-3 text-muted @4xl:static"><IconStep /></span>
    </Row>
  );
}

const FIGURE_COLUMN = { cpu: "@4xl:col-start-2", memory: "@4xl:col-start-3", disk: "@4xl:col-start-4" };
const FIGURE_LABEL = { cpu: "cpu", memory: "mem", disk: "disk" };

function Figure({ reading: r }: { reading: MachineReading }) {
  return (
    <span className={cx("flex min-w-0 flex-col gap-1.5 font-mono text-meta tabular", FIGURE_COLUMN[r.key])}>
      <span className="truncate"><span className={r.key === "disk" ? "sr-only" : "text-muted @4xl:sr-only"}>{FIGURE_LABEL[r.key]} </span>{r.value}</span>
      <LoadMeter resource={r.key} percent={r.percent} />
    </span>
  );
}

function DayStrip({ machine: m }: { machine: Machine }) {
  const history = useLoadHistory(m.id, "strip");
  return (
    <span className="col-span-3 min-w-0 empty:hidden @4xl:col-span-1 @4xl:col-start-5 @4xl:empty:block">
      {history.data === undefined ? null : <LoadStrip slots={history.data} />}
    </span>
  );
}
