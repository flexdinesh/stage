import type { ReactNode } from "react";
import type { Harness, TaskDetail } from "../../api/types.ts";
import { HarnessMark } from "../HarnessMark.tsx";
import { Chip, CopyButton, Meta, Panel, type ChipTone } from "../ui.tsx";
import { AttemptSwitcher } from "./AttemptSwitcher.tsx";

const STATE_TONE: Readonly<Record<string, ChipTone>> = {
  running: "run", launching: "run", needs_input: "need", done: "done", idle: "idle",
  failed: "bad", interrupted: "bad", stopped: "idle", cancelled: "idle",
};

export const SESSION_ACTIONS_ANCHOR = "session-actions";

export function SessionHeader({
  task, kind, harness, attempt, state, reason, sessionId, sessionTitle, context, extra, actions,
}: {
  task: TaskDetail;
  /** The shown attempt's harness (a past attempt may have run on another); null: no harness yet. */
  kind: Harness | null;
  harness: string;
  attempt: number | undefined;
  state?: string | undefined;
  reason?: string | undefined;
  sessionId?: string | undefined;
  sessionTitle?: string | undefined;
  context?: ReactNode;
  extra?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <Panel
      title={
        <span className="inline-flex items-center gap-2">
          <HarnessMark kind={kind} size={16} label={false} />
          {kind === null ? "Session" : `${harness} session`}
        </span>
      }
      actions={<AttemptSwitcher taskId={task.id} sessions={task.sessions} selected={attempt} />}
      flush
    >
      {state || sessionId || extra || actions ? (
        <div className="flex flex-col gap-2.5 px-3 py-row">
          {state || sessionId || extra ? (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
              {state ? <Chip tone={STATE_TONE[state] ?? "plain"} dot>{state.replaceAll("_", " ")}</Chip> : null}
              {reason ? <Meta className="min-w-0 wrap-anywhere">{reason}</Meta> : null}
              {context}
              {sessionId ? (
                <div className="grid min-w-0 basis-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5">
                  {sessionTitle?.trim() ? (
                    <>
                      <span className="text-body font-medium wrap-anywhere">{sessionTitle}</span>
                      <CopyButton key={sessionTitle} text={sessionTitle} label="Copy title" accessibleLabel="Copy session title" />
                    </>
                  ) : null}
                  <Meta className="wrap-anywhere">{sessionId}</Meta>
                  <CopyButton key={sessionId} text={sessionId} label="Copy session ID" className="min-w-30 md:min-w-28" />
                </div>
              ) : null}
              {extra}
            </div>
          ) : null}
          {actions ? (
            <div id={SESSION_ACTIONS_ANCHOR} tabIndex={-1} className="flex scroll-mt-[calc(4.25rem+var(--inset-top))] flex-wrap items-center gap-2 focus:outline-none lg:scroll-mt-[calc(1rem+var(--edge-band))]">
              {actions}
            </div>
          ) : null}
        </div>
      ) : null}
    </Panel>
  );
}
