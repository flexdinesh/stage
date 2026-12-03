// Agent-run tasks and trees (ADR 0016): Copy for agent, the agent meta line, Release, and Finished elsewhere.
import { useMutation } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { ReportTaskRequest, Task, TreeDetail } from "../api/types.ts";
import { actorLabel, agentRunMeta, canFinishElsewhere, finishedElsewhereRequest, isAgentRun, taskPickupText, treeAgentRunMeta, treePickupText } from "../lib/agentRun.ts";
import { dateTime } from "../lib/format.ts";
import { useNow } from "../lib/now.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { Button, Checkbox, ChoiceRow, CopyButton, Drawer, ErrorText, Field, Hint, Input, Meta, Textarea, cx } from "./ui.tsx";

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

export const RELEASE_TITLE = "Hand it back: ends the claim and returns it to backlog";

/**
 * An agent-run task's mono meta line: "agent · <session> · reported 12m ago", then "Original session no longer
 * followed" when the claim took a Stage-launched session over. Nothing for other tasks.
 */
export function AgentRunLine({ task, className }: { task: Pick<Task, "agentRun">; className?: string }) {
  const run = task.agentRun;
  const active = run?.active === true;
  // "reported 12m ago" keeps moving between task refreshes.
  const now = useNow(30_000, active);
  if (run === null || !run.active) return null;
  return (
    <span className={cx("flex min-w-0 flex-col gap-0.5 font-mono text-meta text-muted", className)}>
      <span title={`Claimed by ${actorLabel(run.actor)} ${dateTime(run.claimedAt)}. Stage launches and watches no session for it.`} className="break-words">
        {agentRunMeta(run, now)}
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

/** A claimed tree's strip under the header: who runs it and since when, with Release. Nothing while unclaimed. */
export function TreeAgentRunStrip({ tree }: { tree: Pick<TreeDetail, "id" | "agentRun"> }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const release = useMutation({ mutationFn: () => api.releaseTree(tree.id), onSettled: invalidate });
  const run = tree.agentRun;
  if (run === null) return null;
  return (
    <div className="flex flex-col gap-2">
      <section aria-label="Agent-run" className="flex flex-wrap items-center gap-x-3 gap-y-2 border border-line-strong bg-surface py-row pr-2.5 pl-3 md:pr-2">
        <span className="label-caps shrink-0 text-muted">Agent-run</span>
        <Meta className="min-w-0 tabular" title={`Claimed by ${actorLabel(run.actor)} ${dateTime(run.claimedAt)}`}>
          {treeAgentRunMeta(run)}
        </Meta>
        <Button small busy={release.isPending} title="Ends the claim: Stage starts members on their own again" onClick={() => release.mutate()} className="ml-auto">
          Release
        </Button>
      </section>
      <ErrorText error={release.error} />
    </div>
  );
}
