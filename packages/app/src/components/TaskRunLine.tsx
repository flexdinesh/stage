// Where and how a task runs, on list rows (task rows, the tree view's member rows): its harness mark and name, the
// connection's label when another live connection runs the same harness, then the model and each non-default choice
// in the harness's own labels (lib/capabilities.ts runSummary), then "on <machine>" for its connection's machine. A
// default model reads muted; chosen values in Ink.
// The whole launch config is the line's tooltip. The line is inline text, not a wrapping flex row, so a row can wrap
// it or cut it to one line with an ellipsis (the tree list does on wide lists).
import type { ReactNode } from "react";
import { useConnectionCapabilities, useHarnesses } from "../api/queries.ts";
import type { Harness, Task } from "../api/types.ts";
import { runSummary, type RunSummary } from "../lib/capabilities.ts";
import { NO_HARNESS } from "../lib/harnesses.ts";
import { HarnessMark } from "./HarnessMark.tsx";
import { useConnectionMachines } from "./MachineLabel.tsx";
import { ReplacedChip } from "./HarnessName.tsx";
import { cx } from "./ui.tsx";

type RunTask = Pick<Task, "harness" | "connectionId" | "connectionActive" | "connectionLabel" | "executionConfig">;

/** Keeps a separator on the line of the value it introduces. */
const NBSP = " ";

/** One value after the harness; its separator travels with it when the line wraps. */
function Part({ children, muted = false }: { children: ReactNode; muted?: boolean }) {
  return (
    <>
      {" "}
      <span className={cx("break-words", muted ? "text-muted" : "text-fg")}>
        <span aria-hidden className="text-muted">
          ·
        </span>
        {NBSP}
        {children}
      </span>
    </>
  );
}

/** The task's run line, its labels read from its connection's capabilities. */
export function TaskRunLine({ task, className }: { task: RunTask; className?: string }) {
  const { activeList } = useHarnesses();
  const config = task.executionConfig;
  // Labels come from the harness; a config with no choices has nothing to label.
  const chosen = config != null && (config.model !== "" || (config.options ?? []).length > 0 || config.permission !== "" || config.mode !== "");
  const caps = useConnectionCapabilities(task.connectionId, chosen);
  const shared = activeList.filter((c) => c.harness === task.harness).length > 1;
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
 * The run line itself: mark and harness name, the connection label when given, then the summary's values. A null
 * harness (no harness yet) reads one muted "No harness yet": no mark, no model.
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
  /** The machine its connection runs on, read "on studio" at the end; null when unknown. */
  machine?: string | null;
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
  const title = [connection === null ? name : `${name} '${connection}'`, run.detail].filter((s) => s !== "").join(" · ") +
    (machine === null ? "" : ` on ${machine}`);
  return (
    <span title={title} className={cx("min-w-0", className)}>
      <span className="inline-flex items-center gap-[5px] align-top whitespace-nowrap text-fg">
        <HarnessMark kind={harness} label={false} />
        {name}
      </span>
      {connection === null ? null : (
        <>
          {" "}
          <span className="break-words text-muted">{connection}</span>
        </>
      )}
      {run.defaultModel ? <Part muted>default model</Part> : null}
      {run.values.map((v, i) => (
        <Part key={i}>{v}</Part>
      ))}
      {machine === null ? null : (
        <>
          {" "}
          <span className="break-words">
            <span className="text-muted">on</span>
            {NBSP}
            <span className="text-fg">{machine}</span>
          </span>
        </>
      )}
      {trailing === undefined ? null : <> {trailing}</>}
    </span>
  );
}
