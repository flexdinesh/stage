// The Session tab of an agent-run task (ADR 0016), open or reported: Stage follows no session for it, so the tab is
// the record under its claim. Why there is no session, the pending question (served by GET /tasks/:id/requests like a
// session's), a Message composer that leaves the agent a task note (while the claim is open), the timeline of notes,
// questions and messages, and the reported evidence. Logic: lib/agentInbox.ts, lib/agentRun.ts.
import { useMutation } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { useLocation } from "react-router";
import { useInvalidateWork, useSessionRequests } from "../../api/queries.ts";
import type { AgentMessage, AgentQuestion, JournalEntry, TaskDetail } from "../../api/types.ts";
import { conversation, conversationKey, messageBlock, questionStatus, speaker, withdrawnText } from "../../lib/agentInbox.ts";
import { agentRunSummary, httpUrl, reporterText } from "../../lib/agentRun.ts";
import { useNow } from "../../lib/now.ts";
import { taskPath } from "../../lib/taskSession.ts";
import { MAX_NOTE_BYTES, noteBytes, noteRequest, type NoteRequest } from "../../lib/journal.ts";
import { AGENT_TARGET } from "../../lib/requests.ts";
import { isSendKey } from "../../lib/sessionComposer.ts";
import { REQUESTS_ANCHOR } from "../../lib/taskSession.ts";
import { useApi } from "../../platform/context.tsx";
import { AgentRunLine, ClaimSessions } from "../AgentRun.tsx";
import { RequestsPanel } from "../Requests.tsx";
import { Button, Detail, Details, EmptyState, ErrorText, ExternalLink, Hint, InlineError, Kbd, MetaLine, Muted, Panel, RelTime, Row, RowList, TextLink, Textarea } from "../ui.tsx";
import { AttemptSwitcher } from "./AttemptSwitcher.tsx";

export function AgentView({ task }: { task: TaskDetail }) {
  const waiting = task.state === "needs_input";
  const open = task.agentRun?.active === true;
  // "Reported done 3h ago" keeps moving between task refreshes.
  const now = useNow(60_000);
  const summary = agentRunSummary(task, now);
  const requests = useSessionRequests({ taskId: waiting ? task.id : null, connectionId: task.connectionId, needsInput: waiting, agentRun: true });
  const requestsAnchor = useRef<HTMLDivElement>(null);
  const location = useLocation();
  useEffect(() => {
    if (!waiting || location.hash !== `#${REQUESTS_ANCHOR}`) return;
    requestsAnchor.current?.scrollIntoView({ block: "start" });
    requestsAnchor.current?.focus({ preventScroll: true });
  }, [waiting, location]);

  return (
    <section aria-label="Agent" className="flex min-w-0 flex-col gap-3.5">
      <Panel title="Agent" actions={<AttemptSwitcher taskId={task.id} sessions={task.sessions} selected={undefined} />} flush>
        <div className="flex min-w-0 flex-col gap-1.5 px-3 py-row">
          <AgentRunLine task={task} />
          {summary === null ? null : <Muted>{summary}</Muted>}
        </div>
        <ClaimSessions task={task} />
      </Panel>
      <div className="grid min-w-0 gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
        <div
          id={waiting ? REQUESTS_ANCHOR : undefined}
          ref={requestsAnchor}
          tabIndex={waiting ? -1 : undefined}
          className="flex min-w-0 scroll-mt-[calc(4.25rem+var(--inset-top))] flex-col gap-3.5 focus:outline-none lg:scroll-mt-[calc(1rem+var(--edge-band))]"
        >
          {waiting ? (
            <>
              <RequestsPanel key={task.launchAttempt} taskId={task.id} requests={requests.requests} target={AGENT_TARGET} stateRevision={task.stateRevision} />
              <ErrorText error={requests.error} />
            </>
          ) : null}
          {open ? <AgentMessageComposer task={task} /> : null}
          <ConversationPanel task={task} />
        </div>
        <EvidencePanel task={task} />
      </div>
    </section>
  );
}

/**
 * Leaves the agent a message: a task note it reads with its next check-in. Off while a question pends (that takes an
 * answer). A failure keeps the draft and its retry key; only success clears them.
 */
function AgentMessageComposer({ task }: { task: Pick<TaskDetail, "id" | "state"> }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const id = useId();
  const hintId = `${id}-hint`;
  const [text, setText] = useState("");
  const [sent, setSent] = useState<JournalEntry | null>(null);
  const previous = useRef<NoteRequest | null>(null);
  const block = messageBlock(task);
  const long = noteBytes(text) > MAX_NOTE_BYTES;
  const ready = block === null && text.trim() !== "" && !long;
  const append = useMutation({
    mutationFn: (body: NoteRequest) => api.appendNote({ taskId: task.id }, body),
    onSuccess: (entry) => {
      setText("");
      previous.current = null;
      setSent(entry);
      void invalidate();
    },
  });
  const send = () => {
    if (!ready || append.isPending) return;
    previous.current = noteRequest(previous.current, text, "");
    setSent(null);
    append.mutate(previous.current);
  };
  return (
    <Panel
      title="Message"
      meta={sent === null ? undefined : <span role="status">Sent · <RelTime at={sent.createdAt} /></span>}
    >
      <form
        className="flex flex-col gap-2.5"
        onSubmit={(event: FormEvent) => {
          event.preventDefault();
          send();
        }}
      >
        <label htmlFor={id} className="sr-only">Message the agent</label>
        <Textarea
          id={id}
          rows={3}
          value={text}
          disabled={append.isPending}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if (!isSendKey(event.nativeEvent)) return;
            event.preventDefault();
            send();
          }}
          placeholder="Message the agent"
          aria-describedby={hintId}
          aria-invalid={long || undefined}
          className="min-h-20 resize-y"
        />
        <div className="flex flex-wrap items-center gap-2.5">
          <div id={hintId} className="min-w-40 flex-1 text-small text-muted" aria-live="polite">
            {long ? <InlineError inline>Message exceeds 16 KiB.</InlineError> : null}
            {block === null ? <p>Saved to the task's notes for the agent.</p> : <p>{block}</p>}
            {block === null ? <p className="font-mono text-meta max-md:hidden"><Kbd>Ctrl / ⌘ Enter</Kbd> · Send</p> : null}
          </div>
          <Button type="submit" variant="primary" busy={append.isPending} disabled={!ready} className="max-sm:w-full">
            Send to agent
          </Button>
        </div>
        <ErrorText error={append.error} />
      </form>
    </Panel>
  );
}

/** The claim's timeline: the agent's notes, its questions (with their answers or status) and people's messages, oldest first. */
export function ConversationPanel({ task }: { task: Pick<TaskDetail, "agentInbox"> }) {
  const items = conversation(task.agentInbox);
  return (
    <Panel title="Timeline" meta={items.length === 0 ? undefined : <span className="tabular">{items.length}</span>} flush>
      {items.length === 0 ? (
        <EmptyState inset>No notes yet. The agent's progress notes, its questions and your messages land here.</EmptyState>
      ) : (
        <RowList label="Timeline">
          {items.map((item) => (
            <Row key={conversationKey(item)} className="flex flex-col gap-2">
              {item.kind === "question" ? (
                <QuestionEntry question={item.question} />
              ) : (
                <MessageEntry message={item.message} by={item.kind === "note" ? "agent" : "you"} />
              )}
            </Row>
          ))}
        </RowList>
      )}
    </Panel>
  );
}

/**
 * What the agent's report left: once completed, the accepted result's summary attribution, branch, worktree and pull
 * request; before that, where the run stands (working, done for review, failed with its reason).
 */
function EvidencePanel({ task }: { task: Pick<TaskDetail, "id" | "state" | "agentRun" | "acceptanceId" | "acceptances" | "lastError"> }) {
  const accepted = task.acceptances.find((a) => a.id === task.acceptanceId) ?? null;
  const e = accepted?.evidence;
  const pr = e?.prUrl === undefined ? null : { text: e.prUrl, href: httpUrl(e.prUrl) };
  const reporter = e?.reporter === undefined ? null : reporterText(e.reporter);
  return (
    <Panel title="Evidence">
      {e !== undefined ? (
        <div className="flex min-w-0 flex-col gap-3">
          <Details>
            <Detail label="Result">{e.reportedBy === undefined ? "completed" : `completed · summary by ${e.reportedBy}`}</Detail>
            {e.branch === null ? null : <Detail label="Branch">{e.branch}</Detail>}
            {e.worktreePath === null ? null : <Detail label="Worktree">{e.worktreePath}</Detail>}
            {pr === null ? null : <Detail label="Pull request">{pr.href === null ? pr.text : <ExternalLink href={pr.href}>{pr.text}</ExternalLink>}</Detail>}
            {e.commit === undefined ? null : <Detail label="Commit">{e.commit}</Detail>}
            {e.links === undefined || e.links.length === 0 ? null : (
              <Detail label="Links">
                <ul aria-label="Links">
                  {e.links.map((l, i) => {
                    const href = httpUrl(l.url);
                    return <li key={i} className="break-all">{l.label}: {href === null ? l.url : <ExternalLink href={href}>{l.url}</ExternalLink>}</li>;
                  })}
                </ul>
              </Detail>
            )}
            {reporter === null ? null : <Detail label="Reported by">{reporter.href === null ? reporter.text : <ExternalLink href={reporter.href} title={reporter.href}>{reporter.text}</ExternalLink>}</Detail>}
          </Details>
          <TextLink to={taskPath(task.id)} variant="rest" className="text-small">Accepted result on the Task tab</TextLink>
        </div>
      ) : task.state === "failed" ? (
        <div className="flex min-w-0 flex-col gap-1">
          <Muted>Reported failed.</Muted>
          {task.lastError === null ? null : <p className="text-small whitespace-pre-wrap break-words">{task.lastError}</p>}
        </div>
      ) : task.agentRun?.active === false && task.state === "done" ? (
        <Muted>Reported done for review: the summary is in the timeline. Review and complete it on the Task tab.</Muted>
      ) : (
        <Muted>Nothing reported yet. The agent's summary, branch, pull request, commit and links land here when it reports done.</Muted>
      )}
      <Hint className="mt-3">Stage records what the agent reports and verifies none of it.</Hint>
    </Panel>
  );
}

function QuestionEntry({ question }: { question: AgentQuestion }) {
  const status = questionStatus(question);
  return (
    <>
      <div className="flex min-w-0 flex-col gap-0.5">
        <MetaLine>
          {`${speaker(question.askedBy) ?? "agent"} asked`}
          <RelTime at={question.askedAt} className="tabular" />
        </MetaLine>
        <p className="text-body whitespace-pre-wrap break-words">{question.question}</p>
        {question.options.length === 0 ? null : <MetaLine className="break-words">{["options", ...question.options]}</MetaLine>}
      </div>
      {status.kind === "answered" ? (
        <div className="flex min-w-0 flex-col gap-0.5">
          <MetaLine>
            {speaker(status.by) === null ? "answered" : `${speaker(status.by)} answered`}
            {status.at === null ? "" : <RelTime at={status.at} className="tabular" />}
          </MetaLine>
          <p className="text-body whitespace-pre-wrap break-words">{status.answer}</p>
        </div>
      ) : status.kind === "withdrawn" ? (
        <MetaLine>
          {withdrawnText(question.closeReason)}
          <RelTime at={status.at} className="tabular" />
        </MetaLine>
      ) : (
        <MetaLine>Waiting for your answer</MetaLine>
      )}
    </>
  );
}

function MessageEntry({ message, by }: { message: AgentMessage; by: "agent" | "you" }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <MetaLine>
        {by}
        {message.category ?? ""}
        <RelTime at={message.createdAt} className="tabular" />
      </MetaLine>
      <p className="text-body whitespace-pre-wrap break-words">{message.text}</p>
    </div>
  );
}
