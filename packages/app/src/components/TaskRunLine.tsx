// Where and how a task runs, on list rows (task rows, the tree view's member rows): its harness mark (the name only
// for screen readers and in the tooltip), the connection's label when another live connection runs the same harness,
// then the model and each non-default choice in the harness's own labels (lib/capabilities.ts runSummary), then the
// machine glyph and its connection's machine. A default model says nothing. The machine keeps its own color.
// The whole launch config is the line's tooltip. The line is inline text, not a wrapping flex row, so a row can wrap
// it or cut it to one line with an ellipsis (the tree list does on wide lists).
import type { ReactNode } from "react";
import { useConnectionCapabilities, useHarnesses } from "../api/queries.ts";
import type { Harness, Task } from "../api/types.ts";
import { configChosen, runSummary, runTitle, type RunSummary } from "../lib/capabilities.ts";
import type { MachineRef } from "../lib/projectGroups.ts";
import { NO_HARNESS } from "../lib/harnesses.ts";
import { HarnessMark } from "./HarnessMark.tsx";
import { MachineName, useConnectionMachines } from "./MachineLabel.tsx";
import { ReplacedChip } from "./HarnessName.tsx";
import { cx } from "./ui.tsx";

type RunTask = Pick<Task, "harness" | "connectionId" | "connectionActive" | "connectionLabel" | "executionConfig">;

/** Keeps a separator on the line of the value it introduces. */
const NBSP = " ";

/** One value after the mark; its separator (none for the first) travels with it when the line wraps. */
function Part({ children, first = false }: { children: ReactNode; first?: boolean }) {
  return (
    <>
      {" "}
      <span className="break-words text-fg">
        {first ? null : (
          <>
            <span aria-hidden className="text-muted">
              ·
            </span>
            {NBSP}
          </>
        )}
        {children}
      </span>
    </>
  );
}

/** The task's run line, its labels read from its connection's capabilities. */
export function TaskRunLine({ task, className }: { task: RunTask; className?: string | undefined }) {
  const { connectedList } = useHarnesses();
  const config = task.executionConfig;
  // Labels come from the harness; a config with no choices has nothing to label.
  const caps = useConnectionCapabilities(task.connectionId, configChosen(config));
  // Set-up connections only: a placeholder never set up shares no harness name with anything.
  const shared = connectedList.filter((c) => c.harness === task.harness).length > 1;
  const [machine] = useConnectionMachines()(task.connectionId === null ? [] : [task.connectionId]);
  // A machine runs at most one active connection per harness, so its name already tells shared harnesses apart.
  return (
    <RunLine
      harness={task.harness}
      connection={shared && machine === undefined && task.connectionLabel !== "" ? task.connectionLabel : null}
      machine={machine ?? null}
      run={runSummary(config, caps.data)}
      className={className}
      trailing={<ReplacedChip task={task} />}
    />
  );
}

/**
 * The run line itself: the harness mark, the connection label when given, the summary's values, then the machine. A
 * null harness (no harness yet) reads one muted "No harness yet": no mark, no model.
 */
export function RunLine({
  harness,
  connection,
  machine = null,
  run,
  className,
  trailing,
}: {
  harness: Harness | null;
  /** Shown only when another live connection runs the same harness; null otherwise. */
  connection: string | null;
  /** The machine its connection runs on, its glyph and name at the end; null when unknown. */
  machine?: MachineRef | null;
  run: RunSummary;
  className?: string | undefined;
  trailing?: ReactNode;
}) {
  const { kindName } = useHarnesses();
  if (harness === null) {
    return (
      <span title={NO_HARNESS} className={cx("min-w-0 text-muted", className)}>
        {NO_HARNESS}
        {trailing === undefined ? null : <> {trailing}</>}
      </span>
    );
  }
  const name = kindName(harness);
  const title = runTitle({ harness: name, connection, detail: run.detail, machine: machine?.label ?? null });
  return (
    <span title={title} className={cx("min-w-0", className)}>
      <HarnessMark kind={harness} label={false} className="align-[-2px]" />
      <span className="sr-only">{name}</span>
      {connection === null ? null : (
        <>
          {" "}
          <span className="break-words text-muted">{connection}</span>
        </>
      )}
      {run.values.map((v, i) => (
        <Part key={i} first={i === 0 && connection === null}>
          {v}
        </Part>
      ))}
      {machine === null ? null : (
        <>
          {" "}
          <MachineName name={machine.label} color={machine.color} srPrefix="on" className={cx("text-fg", (connection !== null || run.values.length > 0) && "ml-1.5")} />
        </>
      )}
      {trailing === undefined ? null : <> {trailing}</>}
    </span>
  );
}
