import type { ReactNode } from "react";
import type { Harness, TaskDetail } from "../../api/types.ts";
import { HarnessMark } from "../HarnessMark.tsx";
import { Chip, Meta, Panel, type ChipTone } from "../ui.tsx";
import type { SessionDetail } from "../../lib/sessionDetails.ts";
import { AttemptSwitcher } from "./AttemptSwitcher.tsx";
import { SessionDetails } from "./SessionDetails.tsx";

const STATE_TONE: Readonly<Record<string, ChipTone>> = {
  running: "run", launching: "run", needs_input: "need", done: "done", idle: "idle",
  failed: "bad", interrupted: "bad", stopped: "idle", cancelled: "idle",
};

export const SESSION_ACTIONS_ANCHOR = "session-actions";

export function SessionHeader({
  task, kind, harness, attempt, state, live = false, reason, sessionId, sessionTitle, context, extra, actions, details = [],
}: {
  task: TaskDetail;
  /** The shown attempt's harness (a past attempt may have run on another); null: no harness yet. */
  kind: Harness | null;
  harness: string;
  attempt: number | undefined;
  state?: string | undefined;
  /** The session is running now (`sessionLive`): the state's marker is live. */
  live?: boolean;
  reason?: string | undefined;
  sessionId?: string | undefined;
  sessionTitle?: string | undefined;
  context?: ReactNode;
  extra?: ReactNode;
  actions?: ReactNode;
  /** What the harness reports about the session (lib/sessionDetails.ts). */
  details?: readonly SessionDetail[];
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
              {state ? <Chip tone={STATE_TONE[state] ?? "plain"} dot live={live}>{state.replaceAll("_", " ")}</Chip> : null}
              {reason ? <Meta className="min-w-0 wrap-anywhere">{reason}</Meta> : null}
              {context}
              {sessionId ? (
                <div className="flex min-w-0 basis-full flex-col gap-0.5">
                  {sessionTitle?.trim() ? <span className="text-body font-medium wrap-anywhere">{sessionTitle}</span> : null}
                  <span className="font-mono text-detail break-all">
                    <span className="text-muted">ID</span> <span className="select-all">{sessionId}</span>
                  </span>
                </div>
              ) : null}
              {extra}
            </div>
          ) : null}
          {actions ? (
            <div id={SESSION_ACTIONS_ANCHOR} tabIndex={-1} className="flex scroll-mt-4 flex-wrap items-center gap-2 focus:outline-none lg:scroll-mt-[calc(1rem+var(--edge-band))]">
              {actions}
            </div>
          ) : null}
        </div>
      ) : null}
      <SessionDetails details={details} harness={harness} />
    </Panel>
  );
}
