// Agent-run tasks (ADR 0016): Copy for agent, the agent meta line, Release, and Finished elsewhere.
import { useMutation } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { ReportTaskRequest, Task } from "../api/types.ts";
import { actorLabel, agentRunReported, agentRunWho, canFinishElsewhere, finishedElsewhereRequest, isAgentRun, isStaleClaim, taskPickupText, treePickupText } from "../lib/agentRun.ts";
import { dateTime } from "../lib/format.ts";
import { useNow } from "../lib/now.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { Button, Checkbox, ChoiceRow, CopyButton, Drawer, ErrorText, Field, Hint, Input, Marker, Textarea, cx } from "./ui.tsx";

/** Copies a pickup prompt (link plus claim, work, report) for an agent to run the task or tree anywhere. */
export function CopyForAgent({ kind, id, small = false, className }: { kind: "task" | "tree"; id: number; small?: boolean; className?: string }) {
  const { links } = usePlatform();
  const link = (path: string) => links.stageLink(path);
  const text = kind === "task" ? taskPickupText(link, id) : treePickupText(link, id);
  return (
    <CopyButton
      text={text}
      label="Copy for agent"
      accessibleLabel={`Copy ${kind} #${id} for an agent`}
      title={text}
      small={small}
      className={className}
    />
  );
}

/** Release: ends the task's claim and returns it to backlog. Callers render the button and its error. */
export function useReleaseTask(task: Pick<Task, "id">) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  return useMutation({ mutationFn: () => api.releaseTask(task.id), onSettled: invalidate });
}

/**
 * An agent-run task's mono meta line: "agent · <session> · reported 12m ago", then "Original session no longer
 * followed" when the claim took a Stage-launched session over. A claim quiet past its stale time reads
 * "stale · reported 3h ago" in the waiting tone: someone should check on it or Release it. Nothing for other tasks.
 */
export function AgentRunLine({ task, className }: { task: Pick<Task, "agentRun">; className?: string }) {
  const run = task.agentRun;
  const active = run?.active === true;
  // "reported 12m ago" keeps moving between task refreshes.
  const now = useNow(30_000, active);
  if (run === null || !run.active) return null;
  const stale = isStaleClaim(run, now);
  const claimed = `Claimed by ${actorLabel(run.actor)} ${dateTime(run.claimedAt)}. Stage launches and watches no session for it.`;
  const title = stale ? `${claimed} No note or report since ${dateTime(run.reportedAt)}; Stage never releases it on its own.` : claimed;
  return (
    <span className={cx("flex min-w-0 flex-col gap-0.5 font-mono text-meta text-muted", className)}>
      <span title={title} className="break-words">
        {agentRunWho(run)} ·{" "}
        {stale ? (
          <span className="inline-flex items-center gap-1 text-need-fg">
            <Marker tone="need" />
            {agentRunReported(run, now)}
          </span>
        ) : (
          agentRunReported(run, now)
        )}
      </span>
      {run.tookOver ? <span>Original session no longer followed</span> : null}
    </span>
  );
}

/** "Finished elsewhere…": opens the report form for open work that is agent-run, stuck or ended. */
export function FinishedElsewhereButton({ task, reply, small = false, className }: { task: Task; reply?: string | null | undefined; small?: boolean; className?: string }) {
  const [open, setOpen] = useState(false);
  if (!canFinishElsewhere(task)) return null;
  return (
    <>
      <Button small={small} className={className} title="Report work done outside Stage's session; Stage stops following it" onClick={() => setOpen(true)}>
        Finished elsewhere…
      </Button>
      {open ? <FinishedElsewhereDrawer task={task} reply={reply ?? task.lastWordPreview} onClose={() => setOpen(false)} /> : null}
    </>
  );
}

/**
 * Reports the task done from outside Stage: a summary (required, prefilled from its last reply), an optional pull
 * request, and Complete (default on), which accepts the summary as its result. A task Stage launched is taken over:
 * Stage stops following its session.
 */
function FinishedElsewhereDrawer({ task, reply, onClose }: { task: Task; reply: string | null; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [summary, setSummary] = useState(reply ?? "");
  const [prUrl, setPrUrl] = useState("");
  const [complete, setComplete] = useState(true);
  const pending = useRef<ReportTaskRequest | null>(null);
  const report = useMutation({
    mutationFn: () => {
      const body = finishedElsewhereRequest(task.id, { summary, prUrl, complete }, pending.current);
      pending.current = body;
      return api.reportTask(task.id, body);
    },
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const empty = summary.trim() === "";
  const takesOver = !isAgentRun(task) && task.externalSessionId !== null;
  return (
    <Drawer
      title="Finished elsewhere"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={report.isPending}>
            Cancel
          </Button>
          <Button variant="primary" busy={report.isPending} disabled={empty} onClick={() => report.mutate()}>
            {complete ? "Report and complete" : "Report done"}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-body font-medium break-words">
          #{task.id} {task.title}
        </p>
        {takesOver ? <Hint>Stage stops following its session. The task reads done with your summary.</Hint> : null}
        <Field label="Summary" hint="What was done. Saved to the journal and, when completed, as the accepted result.">
          {(id) => <Textarea id={id} value={summary} onChange={(e) => setSummary(e.target.value)} rows={6} required aria-invalid={empty || undefined} />}
        </Field>
        <Field label="Pull request (optional)">
          {(id) => <Input id={id} type="url" inputMode="url" value={prUrl} onChange={(e) => setPrUrl(e.target.value)} placeholder="https://" />}
        </Field>
        <div className="flex flex-col gap-0.5">
          <ChoiceRow control={<Checkbox checked={complete} onChange={(e) => setComplete(e.target.checked)} />}>Complete the task</ChoiceRow>
          <Hint>{complete ? "Accepts the summary as its result and releases dependents." : "Leaves it to review."}</Hint>
        </div>
        <ErrorText error={report.error} />
      </div>
    </Drawer>
  );
}
