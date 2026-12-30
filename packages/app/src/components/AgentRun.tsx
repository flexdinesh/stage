// Agent-run tasks (ADR 0016): Full brief, the agent meta line, Release, and the finished elsewhere report.
import { useMutation, useQuery } from "@tanstack/react-query";
import { useRef, useState, type ReactNode } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { ReportTaskRequest, Task } from "../api/types.ts";
import {
  actorLabel,
  agentRunParts,
  agentRunReported,
  agentRunWho,
  claimSessionRows,
  finishedElsewhereRequest,
  isAgentRun,
  isStaleClaim,
  type Who,
} from "../lib/agentRun.ts";
import { dateTime } from "../lib/format.ts";
import { useNow } from "../lib/now.ts";
import { useApi } from "../platform/context.tsx";
import { StateChange } from "./Completion.tsx";
import { IconCopy, IconFile } from "./icons.tsx";
import { Button, CopyButton, Drawer, ErrorText, ExternalLink, Field, Hint, Input, Marker, MetaLine, PanelHeader, RelTime, Row, RowList, SkeletonBar, Textarea, cx } from "./ui.tsx";

/** How Full brief loads its text: a task's or tree's brief, cached under `key`. */
export type BriefSource = { key: readonly unknown[]; load: () => Promise<string> };

/**
 * Full brief, beside Copy for agent: opens the drawer with the self-contained brief, for an agent without the Stage
 * skill. Copy for agent's short prompt covers agents with it (ADR 0027).
 */
export function FullBriefButton({ heading, brief, small = false, children }: { heading: string; brief: BriefSource; small?: boolean; children?: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button small={small} variant="ghost" title="For an agent without the Stage skill: how to reach Stage, the prompt, accepted needs, and how to claim and report" onClick={() => setOpen(true)}>
        <IconFile size={small ? 12 : 14} />
        Full brief
      </Button>
      {open ? (
        <FullBriefDrawer heading={heading} brief={brief} onClose={() => setOpen(false)}>
          {children}
        </FullBriefDrawer>
      ) : null}
    </>
  );
}

/** The full brief to read and copy: how to reach Stage over CLI, MCP or HTTP, the prompt, accepted needs and how to claim and report. */
function FullBriefDrawer({ heading, brief, onClose, children }: { heading: string; brief: BriefSource; onClose: () => void; children?: ReactNode }) {
  const text = useQuery({ queryKey: brief.key, queryFn: brief.load, staleTime: 0, refetchOnWindowFocus: false });
  return (
    <Drawer
      title="Full brief"
      onClose={onClose}
      footer={
        <Button variant="ghost" onClick={onClose}>
          Done
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-body font-medium break-words">{heading}</p>
        {children}
        <section aria-label="Full brief" className="flex min-w-0 flex-col gap-1.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-meta text-muted">For an agent without the Stage skill; self-contained for any harness.</p>
            {text.data === undefined ? <Button disabled>Copy full brief</Button> : <CopyButton text={text.data} label="Copy full brief" icon={IconCopy} small={false} />}
          </div>
          {text.data !== undefined ? (
            <pre className="max-h-[60vh] overflow-auto rounded-control border border-line bg-panel px-3 py-2 font-mono text-detail whitespace-pre-wrap break-words text-fg">{text.data}</pre>
          ) : text.error !== null ? (
            <ErrorText error={text.error} />
          ) : (
            <div aria-busy="true" aria-label="Loading brief" className="flex flex-col gap-2 rounded-control border border-line bg-panel px-3 py-2.5">
              <SkeletonBar className="h-3 w-3/4" />
              <SkeletonBar className="h-3 w-full" />
              <SkeletonBar className="h-3 w-2/3" />
            </div>
          )}
        </section>
      </div>
    </Drawer>
  );
}

/** Release: ends the task's claim and returns it to backlog. Callers render the button and its error. */
export function useReleaseTask(task: Pick<Task, "id">) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  return useMutation({ mutationFn: () => api.releaseTask(task.id), onSettled: invalidate });
}

/** A claimant's or listed session's name: linked to its session when the reporter's url is http(s). */
function WhoName({ who }: { who: Who }) {
  if (who.name === null) return null;
  return who.href === null ? <>{who.name}</> : <ExternalLink href={who.href} variant="hover" title={who.href}>{who.name}</ExternalLink>;
}

/**
 * An agent-run task's mono meta line: "agent · Claude Desktop · Fix login · +2 sessions · reported 12m ago" (the
 * reporter's harness, its label or the session title linked to its session URL, and how many other sessions work
 * it), then "Original session no longer followed" when the claim took a Stage-launched session over. A claim quiet
 * past its stale time reads "stale · reported 3h ago" in the waiting tone: someone should check on it or Release it.
 * Rows truncate it (the full line is the tooltip); the Agent view wraps it. Nothing for other tasks.
 */
export function AgentRunLine({ task, className }: { task: Pick<Task, "agentRun">; className?: string }) {
  const run = task.agentRun;
  const active = run?.active === true;
  // "reported 12m ago" keeps moving between task refreshes.
  const now = useNow(30_000, active);
  if (run === null || !run.active) return null;
  const stale = isStaleClaim(run, now);
  const claimed = `Claimed by ${actorLabel(run.actor)} ${dateTime(run.claimedAt)}. Stage launches and watches no session for it.`;
  const who = `${agentRunWho(run)} · ${agentRunReported(run, now)}.`;
  const title = stale ? `${who} ${claimed} No journal entry or report since ${dateTime(run.reportedAt)}; Stage never releases it on its own.` : `${who} ${claimed}`;
  const parts = agentRunParts(run);
  return (
    <span className={cx("flex min-w-0 flex-col gap-0.5 font-mono text-meta text-muted", className)}>
      <span title={title} className="break-words">
        {parts.actor} ·{" "}
        {parts.harness === null ? null : (
          <>
            <span className="text-fg">{parts.harness}</span> ·{" "}
          </>
        )}
        {parts.name === null ? null : (
          <>
            <WhoName who={parts} /> ·{" "}
          </>
        )}
        {parts.more === null ? null : `${parts.more} · `}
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

/**
 * The claim's Sessions: the claimant first, then each other session working it, oldest first, as one mono meta line
 * each (harness, name linked to its session, when it claimed or attached, agent or you). Shown only while another
 * session is listed; no actions.
 */
export function ClaimSessions({ task }: { task: Pick<Task, "agentRun"> }) {
  const run = task.agentRun;
  if (run === null) return null;
  const rows = claimSessionRows(run);
  if (rows.length === 0) return null;
  return (
    <section aria-label="Sessions" className="border-t border-line">
      <PanelHeader as="h3" title="Sessions" meta={<span className="tabular">{rows.length}</span>} />
      <RowList label="Sessions">
        {rows.map((row) => (
          <Row key={row.key}>
            <MetaLine className="break-words">
              {row.harness === null ? "" : <span className="text-fg">{row.harness}</span>}
              {row.name === null ? "" : <WhoName who={row} />}
              <RelTime at={row.at} prefix={row.verb} className="tabular" />
              {row.actor}
            </MetaLine>
          </Row>
        ))}
      </RowList>
    </section>
  );
}

/**
 * Completes the task from a report of work finished outside Stage (the State picker's "finished elsewhere"): a summary
 * (required, prefilled from its last reply) and an optional pull request. A person's report is the review, so it
 * completes the task. A task Stage launched is taken over: Stage stops following its session.
 */
export function ReportDoneDrawer({ task, reply, onClose }: { task: Task; reply: string | null; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [summary, setSummary] = useState(reply ?? "");
  const [prUrl, setPrUrl] = useState("");
  const [commit, setCommit] = useState("");
  const pending = useRef<ReportTaskRequest | null>(null);
  const report = useMutation({
    mutationFn: () => {
      const body = finishedElsewhereRequest(task.id, { summary, prUrl, commit }, pending.current);
      pending.current = body;
      return api.reportTask(task.id, body);
    },
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const empty = summary.trim() === "";
  const agentRun = isAgentRun(task);
  const takesOver = !agentRun && task.externalSessionId !== null;
  return (
    <Drawer
      title="Complete task"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={report.isPending}>
            Cancel
          </Button>
          <Button variant="primary" busy={report.isPending} disabled={empty} onClick={() => report.mutate()}>
            Complete task
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-body font-medium break-words">
          #{task.id} {task.title}
        </p>
        <StateChange task={task} to="completed" />
        {agentRun ? <Hint>Finished outside Stage. Your report ends the claim.</Hint> : null}
        {takesOver ? <Hint>Finished outside Stage&apos;s session. Stage stops following it.</Hint> : null}
        <Field label="Summary" hint="What was done. Saved to the journal and as the accepted result.">
          {(id) => <Textarea id={id} value={summary} onChange={(e) => setSummary(e.target.value)} rows={6} required aria-invalid={empty || undefined} />}
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Pull request (optional)">
            {(id) => <Input id={id} type="url" inputMode="url" value={prUrl} onChange={(e) => setPrUrl(e.target.value)} placeholder="https://" />}
          </Field>
          <Field label="Commit (optional)">
            {(id) => (
              <Input id={id} value={commit} onChange={(e) => setCommit(e.target.value)} autoComplete="off" spellCheck={false} className="font-mono" />
            )}
          </Field>
        </div>
        <ErrorText error={report.error} />
      </div>
    </Drawer>
  );
}
