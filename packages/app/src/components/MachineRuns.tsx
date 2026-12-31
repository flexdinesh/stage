// Teams v1 owner run control (#900, #908; DESIGN.md "Active runs"): the active runs on the owner's machine, in Active
// now on its page (components/MachineSessions.tsx). The owner stops any of them by its opaque handle without reading its
// session or fetching its task; work the owner can't see reads "Private run". Stops are persisted: a pending one waits
// for the machine (it may be offline) and Stage retries it. Logic: lib/runs.ts.
import { useState } from "react";
import { useHarnesses, useStopMachineRun } from "../api/queries.ts";
import type { MachineRun } from "../api/types.ts";
import { confirmParts } from "../lib/confirm.ts";
import { canRequestStop, refusedStop, runMeta, runName, runStarter, stopFailureText, stopLabel, stopNotice, stopPrompt, stopWord } from "../lib/runs.ts";
import { Button, ConfirmDialog, ErrorText, Meta, RelTime, Row, RowList, TextLink, cx } from "./ui.tsx";

/** The runs as ruled rows; each row stops its run on `machineId`. */
export function ActiveRunsView({ machineId, runs }: { machineId: number; runs: readonly MachineRun[] }) {
  return (
    <RowList label="Active runs on this machine">
      {runs.map((run) => <RunRow key={run.handle} machineId={machineId} run={run} />)}
    </RowList>
  );
}

function RunRow({ machineId, run }: { machineId: number; run: MachineRun }) {
  const harnesses = useHarnesses();
  const stop = useStopMachineRun(machineId);
  const [open, setOpen] = useState(false);
  const prompt = confirmParts(stopPrompt(run), "Stop this run?");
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
        {offered ? (
          <Button small variant="ghost" className="max-md:h-11" aria-label={`${stopLabel({ stop: current })}: ${name}`}
            onClick={() => {
              stop.reset();
              setOpen(true);
            }}>
            {stopLabel({ stop: current })}
          </Button>
        ) : null}
      </div>
      {open ? (
        <ConfirmDialog
          title={prompt.title}
          confirmLabel="Stop run"
          busy={stop.isPending}
          onCancel={() => setOpen(false)}
          // A refused stop is the row's state, so any answer closes this.
          onConfirm={() => stop.mutate(run.handle, { onSettled: () => setOpen(false) })}
        >
          <p>{prompt.body}</p>
        </ConfirmDialog>
      ) : null}
      {notice !== null && (current?.state === "pending" || current?.state === "acknowledged" || current?.state === "failed") ? (
        <p role="status" className={cx("text-small", notice.tone === "bad" ? "text-bad" : "text-muted")}>{notice.text}</p>
      ) : null}
      {failure === null ? <ErrorText error={stop.error !== null && refusedStop(stop.error) === null ? stop.error : null} /> : null}
    </Row>
  );
}
