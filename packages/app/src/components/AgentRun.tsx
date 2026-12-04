// Agent-run tasks (ADR 0016): Hand to agent, the agent meta line, Release, and the finished elsewhere report.
import { useMutation, useQuery } from "@tanstack/react-query";
import { useRef, useState, type ReactNode } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { ReportTaskRequest, Task, TreeDetail } from "../api/types.ts";
import {
  actorLabel,
  agentRunParts,
  agentRunReported,
  agentRunWho,
  canHandToAgent,
  claimSessionRows,
  finishedElsewhereRequest,
  handOff,
  isAgentRun,
  isStaleClaim,
  taskPickupText,
  treePickupText,
  type Who,
} from "../lib/agentRun.ts";
import { dateTime } from "../lib/format.ts";
import { useNow } from "../lib/now.ts";
import { waitTarget } from "../lib/tasks.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { StateChange } from "./Completion.tsx";
import { Alert, Button, CopyButton, Drawer, ErrorText, ExternalLink, Field, Hint, Input, Marker, MetaLine, PanelHeader, RelTime, Row, RowList, SkeletonBar, Textarea, cx } from "./ui.tsx";

type HandTask = Pick<Task, "id" | "title" | "state" | "readiness" | "needs" | "runBy" | "treeId" | "treeTitle" | "acceptanceId" | "archivedAt" | "treeStatus" | "agentRun">;

/**
 * Hand to agent, beside Start: opens the drawer that makes the task run by agent where needed and offers its pickup
 * text and full brief to copy. A standalone backlog task run by Stage switches at once (it then waits in Ready for
 * pickup); a member of a tree run by Stage switches only through its tree, confirmed in the drawer.
 */
export function HandToAgentButton({ task, small = false, className }: { task: HandTask; small?: boolean; className?: string }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [open, setOpen] = useState(false);
  const change = handOff(task);
  const runBy = useMutation({ mutationFn: () => api.updateTask(task.id, { runBy: "agent" }), onSettled: invalidate });
  if (!canHandToAgent(task) && !open) return null;
  return (
    <>
      <Button
        small={small}
        className={className}
        title="Let an agent run it anywhere: it claims the task in Stage and reports back"
        onClick={() => {
          setOpen(true);
          if (change.kind === "task" && !runBy.isPending) runBy.mutate();
        }}
      >
        Hand to agent
      </Button>
      {open ? (
        <HandToAgentDrawer
          heading={`#${task.id} ${task.title}`}
          onClose={() => setOpen(false)}
          pickup={(link) => taskPickupText(link, task.id)}
          brief={{ key: ["task-brief", task.id, task.runBy], load: async () => (await api.taskBrief(task.id)).brief }}
          // The switch outlives the refetch that makes the task run by agent, so its status line stays.
          step={!runBy.isIdle ? { kind: "task", state: runBy } : change.kind === "tree" ? { kind: "tree", treeId: change.treeId, treeTitle: change.treeTitle } : null}
        >
          {task.readiness === "blocked" ? <Hint>Waits on {waitTarget(task)}: an agent can claim it once they are completed in Stage.</Hint> : null}
        </HandToAgentDrawer>
      ) : null}
    </>
  );
}

/** Hand to agent for a whole tree: switches a tree run by Stage once confirmed, then offers its pickup text and brief. */
export function HandTreeToAgentButton({ tree, className }: { tree: Pick<TreeDetail, "id" | "title" | "runBy">; className?: string }) {
  const api = useApi();
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button className={className} title="Let an agent run the tree anywhere: it claims ready members in Stage and reports each one" onClick={() => setOpen(true)}>
        Hand to agent
      </Button>
      {open ? (
        <HandToAgentDrawer
          heading={tree.title}
          onClose={() => setOpen(false)}
          pickup={(link) => treePickupText(link, tree.id)}
          brief={{ key: ["tree-brief", tree.id, tree.runBy], load: async () => (await api.treeBrief(tree.id)).brief }}
          step={tree.runBy === "stage" ? { kind: "tree", treeId: tree.id, treeTitle: tree.title } : null}
        />
      ) : null}
    </>
  );
}

/** What has to change before an agent can take the work: a standalone task switching now, or a tree to confirm. */
type HandStep =
  | { kind: "task"; state: { isPending: boolean; isSuccess: boolean; error: unknown; mutate: () => void } }
  | { kind: "tree"; treeId: number; treeTitle: string };

/**
 * The hand-off drawer: the change it makes (or asks to confirm), then the two ways to brief an agent: the pickup
 * text (a link and the loop, for an agent with Stage's CLI or MCP) and the full brief (prompt, accepted needs and how
 * to claim and report, for any harness). The copies wait until the work is run by agent.
 */
function HandToAgentDrawer({
  heading,
  onClose,
  pickup,
  brief,
  step,
  children,
}: {
  heading: string;
  onClose: () => void;
  pickup: (link: (path: string) => string) => string;
  brief: { key: readonly unknown[]; load: () => Promise<string> };
  step: HandStep | null;
  children?: ReactNode;
}) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const { links } = usePlatform();
  const switchTree = useMutation({
    mutationFn: (treeId: number) => api.updateTree(treeId, { runBy: "agent" }),
    onSettled: invalidate,
  });
  const ready = step === null || (step.kind === "task" ? step.state.isSuccess : switchTree.isSuccess);
  const text = useQuery({ queryKey: brief.key, queryFn: brief.load, enabled: ready, staleTime: 0, refetchOnWindowFocus: false });
  const pickupText = pickup((path) => links.stageLink(path));
  return (
    <Drawer
      title="Hand to agent"
      onClose={onClose}
      footer={
        <Button variant="ghost" onClick={onClose}>
          Done
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-body font-medium break-words">{heading}</p>
        {step?.kind === "tree" && !switchTree.isSuccess ? (
          <div className="flex flex-col gap-2">
            <Alert tone="plain">
              Tree {step.treeTitle} is run by Stage. Handing it to an agent switches the whole tree to run by agent: Stage stops launching its members
              on its own, and members whose needs are completed wait for pickup.
            </Alert>
            <div>
              <Button variant="primary" busy={switchTree.isPending} onClick={() => switchTree.mutate(step.treeId)}>
                Switch tree to agent
              </Button>
            </div>
            <ErrorText error={switchTree.error} />
          </div>
        ) : null}
        {step?.kind === "task" ? (
          step.state.isSuccess ? (
            <Hint>Now run by agent: it waits in Ready for pickup, and Start still works.</Hint>
          ) : step.state.isPending ? (
            <Hint>Setting it to run by agent…</Hint>
          ) : step.state.error === null ? null : (
            <div className="flex flex-col gap-2">
              <ErrorText error={step.state.error} />
              <div>
                <Button onClick={step.state.mutate}>Try again</Button>
              </div>
            </div>
          )
        ) : null}
        {switchTree.isSuccess ? <Hint>Now run by agent: Stage launches none of its members on its own.</Hint> : null}
        {children}
        {ready ? (
          <>
            <BriefSection
              title="Pickup text"
              hint="A link and what to do, for an agent with Stage's CLI or MCP: it reads the rest from Stage."
              copy={<CopyButton text={pickupText} label="Copy pickup text" small={false} />}
            >
              <p className="border border-line bg-panel px-3 py-2 font-mono text-detail break-words text-fg">{pickupText}</p>
            </BriefSection>
            <BriefSection
              title="Full brief"
              hint="The prompt, accepted needs and how to claim and report, for any harness."
              copy={text.data === undefined ? <Button disabled>Copy full brief</Button> : <CopyButton text={text.data} label="Copy full brief" small={false} />}
            >
              {text.data !== undefined ? (
                <pre className="max-h-72 overflow-auto border border-line bg-panel px-3 py-2 font-mono text-detail whitespace-pre-wrap break-words text-fg">{text.data}</pre>
              ) : text.error !== null ? (
                <ErrorText error={text.error} />
              ) : (
                <div aria-busy="true" aria-label="Loading brief" className="flex flex-col gap-2 border border-line bg-panel px-3 py-2.5">
                  <SkeletonBar className="h-3 w-3/4" />
                  <SkeletonBar className="h-3 w-full" />
                  <SkeletonBar className="h-3 w-2/3" />
                </div>
              )}
            </BriefSection>
          </>
        ) : null}
      </div>
    </Drawer>
  );
}

function BriefSection({ title, hint, copy, children }: { title: string; hint: string; copy: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="label-caps">{title}</h3>
        {copy}
      </div>
      <p className="text-meta text-muted">{hint}</p>
      {children}
    </section>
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
  const title = stale ? `${who} ${claimed} No note or report since ${dateTime(run.reportedAt)}; Stage never releases it on its own.` : `${who} ${claimed}`;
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
