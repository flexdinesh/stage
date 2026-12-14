// Teams v1 owner run control (#900, #908; DESIGN.md "Active runs"): the active runs on the owner's machine, under its
// connections in Settings › Connections. The owner stops any of them by its opaque handle without reading its
// session or fetching its task; work the owner can't see reads "Private run". Stops are persisted: a pending one waits
// for the machine (it may be offline) and Stage retries it. Logic: lib/runs.ts.
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useHarnesses, useMachineRuns, useStopMachineRun } from "../api/queries.ts";
import type { MachineRun } from "../api/types.ts";
import { canRequestStop, refusedStop, runMeta, runName, runStarter, stopFailureText, stopLabel, stopNotice, stopPrompt, stopWord } from "../lib/runs.ts";
import { Button, ConfirmInline, ErrorText, Meta, RelTime, Row, RowList, SubHeading, TextLink, cx } from "./ui.tsx";

/**
 * An inline confirm that closes on Escape and returns focus to its trigger once it is back on screen (Cancel, Escape,
 * or a refusal that needs a fresh look).
 */
export function useInlineConfirm() {
  const [open, setOpen] = useState(false);
  const refocus = useRef(false);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (open || !refocus.current) return;
    refocus.current = false;
    trigger.current?.focus();
  }, [open]);
  const close = (returnFocus = true) => {
    refocus.current = returnFocus;
    setOpen(false);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key !== "Escape") return;
    e.stopPropagation();
    close();
  };
  return { open, show: () => setOpen(true), close, trigger, onKeyDown };
}

/** The owner's active runs on machine `machineId`; nothing while there are none (or before Teams: `enabled` false). */
export function MachineRuns({ machineId, enabled }: { machineId: number; enabled: boolean }) {
  const runs = useMachineRuns(machineId, enabled);
  const list = runs.data?.runs ?? [];
  if (!enabled) return null;
  if (runs.isError && runs.data === undefined) {
    return (
      <div className="flex flex-col gap-2 border-t border-line px-3 py-row">
        <SubHeading title="Active runs" />
        <ErrorText error={runs.error} />
        <div><Button small className="max-md:h-11" busy={runs.isFetching} onClick={() => void runs.refetch()}>Retry</Button></div>
      </div>
    );
  }
  return <ActiveRunsView machineId={machineId} runs={list} />;
}

/** The ruled Active runs rows (none: nothing); each row stops its run on `machineId`. */
export function ActiveRunsView({ machineId, runs: list }: { machineId: number; runs: readonly MachineRun[] }) {
  if (list.length === 0) return null;
  return (
    <section aria-label="Active runs" className="border-t border-line">
      <div className="px-3 pt-row">
        <SubHeading title="Active runs" meta={<span className="tabular">{list.length}</span>} />
      </div>
      <RowList label="Active runs on this machine">
        {list.map((run) => <RunRow key={run.handle} machineId={machineId} run={run} />)}
      </RowList>
    </section>
  );
}

function RunRow({ machineId, run }: { machineId: number; run: MachineRun }) {
  const harnesses = useHarnesses();
  const stop = useStopMachineRun(machineId);
  const { open, show, close, trigger, onKeyDown } = useInlineConfirm();
  const where = harnesses.connection(run.connectionId) === undefined ? "a connection" : harnesses.name(run.connectionId);
  // The newest known stop: the server's after a refresh, else what this request just answered.
  const current = run.stop ?? stop.data?.stop ?? refusedStop(stop.error);
  const notice = stopNotice(current);
  const word = stopWord(current);
  const failure = stopFailureText(stop.error);
  const offered = canRequestStop({ stop: current });
  const name = runName(run);
  const starter = runStarter(run);
  return (
    <Row className="flex flex-col gap-2">
      <div className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 md:min-h-control">
        <span className="min-w-0 flex-1 basis-48">
          {run.task === undefined ? (
            <span className="block text-ui font-medium">{name}</span>
          ) : (
            <TextLink to={`/tasks/${run.task.id}`} variant="rest" className="block text-ui font-medium wrap-anywhere">{name}</TextLink>
          )}
          <Meta className="wrap-anywhere">
            {runMeta(run, where).join(" · ")}
            {run.startedAt === null ? null : <> · <RelTime at={run.startedAt} prefix="started" /></>}
            {starter === null ? null : <>{run.startedAt === null ? " · started" : ""} {starter}</>}
            {word === null ? null : <> · <span className={cx("whitespace-nowrap", current?.state === "failed" || current?.state === "unsupported" ? "text-bad" : "text-fg")}>{word}</span></>}
          </Meta>
        </span>
        {offered && !open ? (
          <Button ref={trigger} small variant="ghost" className="max-md:h-11" aria-label={`${stopLabel({ stop: current })}: ${name}`}
            onClick={() => {
              stop.reset();
              show();
            }}>
            {stopLabel({ stop: current })}
          </Button>
        ) : null}
      </div>
      {open ? (
        <div onKeyDown={onKeyDown}>
          <ConfirmInline
            danger
            stackActionsOnPhone
            confirmLabel="Stop run"
            busy={stop.isPending}
            onCancel={() => close()}
            onConfirm={() => stop.mutate(run.handle, { onSettled: () => close() })}
          >
            {stopPrompt(run)}
          </ConfirmInline>
        </div>
      ) : null}
      {notice !== null && (current?.state === "pending" || current?.state === "acknowledged" || current?.state === "failed") ? (
        <p role="status" className={cx("text-small", notice.tone === "bad" ? "text-bad" : "text-muted")}>{notice.text}</p>
      ) : null}
      {failure === null ? <ErrorText error={stop.error !== null && refusedStop(stop.error) === null ? stop.error : null} /> : null}
    </Row>
  );
}
