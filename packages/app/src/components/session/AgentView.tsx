// The Session tab of an agent-run task (ADR 0016): Stage launches no session for it, so the tab is the exchange with
// its claimant. The pending question (served by GET /tasks/:id/requests like a session's), a Message composer that
// leaves the agent a task note, and the Conversation so far. Logic: lib/agentInbox.ts.
import { useMutation } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { useLocation } from "react-router";
import { useInvalidateWork, useSessionRequests } from "../../api/queries.ts";
import type { AgentMessage, AgentQuestion, JournalEntry, TaskDetail } from "../../api/types.ts";
import { conversation, messageBlock, questionStatus, speaker, withdrawnText } from "../../lib/agentInbox.ts";
import { MAX_NOTE_BYTES, noteBytes, noteRequest, type NoteRequest } from "../../lib/journal.ts";
import { AGENT_TARGET } from "../../lib/requests.ts";
import { isSendKey } from "../../lib/sessionComposer.ts";
import { REQUESTS_ANCHOR } from "../../lib/taskSession.ts";
import { useApi } from "../../platform/context.tsx";
import { AgentRunLine } from "../AgentRun.tsx";
import { RequestsPanel } from "../Requests.tsx";
import { Button, EmptyState, ErrorText, InlineError, Kbd, MetaLine, Panel, RelTime, Row, RowList, Textarea } from "../ui.tsx";
import { AttemptSwitcher } from "./AttemptSwitcher.tsx";

export function AgentView({ task }: { task: TaskDetail }) {
  const waiting = task.state === "needs_input";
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
        <AgentRunLine task={task} className="px-3 py-row" />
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
          <AgentMessageComposer task={task} />
          <ConversationPanel task={task} />
        </div>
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

/** The claimant's questions (with their answers or status) and people's messages, oldest first. */
export function ConversationPanel({ task }: { task: Pick<TaskDetail, "agentInbox"> }) {
  const items = conversation(task.agentInbox);
  return (
    <Panel title="Conversation" meta={items.length === 0 ? undefined : <span className="tabular">{items.length}</span>} flush>
      {items.length === 0 ? (
        <EmptyState inset>No questions or messages yet.</EmptyState>
      ) : (
        <RowList label="Conversation">
          {items.map((item) => (
            <Row key={`${item.kind}-${item.kind === "question" ? item.question.id : item.message.id}`} className="flex flex-col gap-2">
              {item.kind === "question" ? <QuestionEntry question={item.question} /> : <MessageEntry message={item.message} />}
            </Row>
          ))}
        </RowList>
      )}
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

function MessageEntry({ message }: { message: AgentMessage }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <MetaLine>
        you
        <RelTime at={message.createdAt} className="tabular" />
      </MetaLine>
      <p className="text-body whitespace-pre-wrap break-words">{message.text}</p>
    </div>
  );
}
