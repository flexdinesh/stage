// What runs on a machine now (DESIGN.md "Machines"): Stage's own runs, and on request the harness sessions Stage did
// not start. Those come from the harnesses that list them (the sessionList operation); Stage shows and links them, and
// nothing else. Counts anywhere else are Stage's. API: docs/api/machines.md "Sessions started outside Stage".
import { useState } from "react";
import { useHarnesses, useMachineRuns, useOutsideSessions, useTasks } from "../api/queries.ts";
import type { Machine, OutsideSession, OutsideSessions, TaskState } from "../api/types.ts";
import { age, dateTime } from "../lib/format.ts";
import { useSessionAction } from "../lib/hostState.ts";
import { ownsMachine, sharesMachine } from "../lib/sharing.ts";
import { usePlatform } from "../platform/context.tsx";
import { HarnessLabel } from "./HarnessMark.tsx";
import { ActiveRunsView } from "./MachineRuns.tsx";
import { AnswerElsewhere, ResumeCommand, SessionActionButton } from "./SessionAction.tsx";
import { TaskRows } from "./TaskList.tsx";
import { StateLead } from "./trees/TreeNode.tsx";
import { WorkRow } from "./WorkRow.tsx";
import { EmptyState, ErrorText, Hint, Panel, QueryState, Row, RowList, Segmented, SubHeading, rowLiftClass, rowTipClass } from "./ui.tsx";

type SessionView = "stage" | "all";

/** Device preference: "all" while sessions started outside Stage show. */
const VIEW_KEY = "stage-machine-sessions";

const VIEWS: readonly { value: SessionView; label: string }[] = [{ value: "stage", label: "Stage" }, { value: "all", label: "All" }];

const ACTIVE_STATES: readonly TaskState[] = ["launching", "running", "needs_input"];

export function ActiveNow({ machine: m }: { machine: Machine }) {
  const { storage } = usePlatform();
  const [view, setView] = useState<SessionView>(() => (storage.get(VIEW_KEY) === "all" ? "all" : "stage"));
  // On a shared server they are the owner's own sessions.
  const offered = ownsMachine(m) && m.status === "online" && m.connections.length > 0;
  const all = offered && view === "all";
  const outside = useOutsideSessions(m.id, all);
  // Its owner on a shared server stops runs here without reading them, others' private ones too.
  const owned = sharesMachine(m);
  const runs = useMachineRuns(m.id, owned);
  const tasks = useTasks({ state: [...ACTIVE_STATES], completed: false }, { live: !owned });
  const connections = new Set(m.connections.map((c) => c.id));
  const here = (tasks.data?.tasks ?? []).filter((t) => t.connectionId !== null && connections.has(t.connectionId));
  const read = owned ? runs : tasks;
  const stage = owned ? runs.data?.runs.length ?? 0 : here.length;
  const loaded = read.data !== undefined;
  const count = stage + (all ? outside.data?.sessions.length ?? 0 : 0);
  return (
    <Panel
      title="Active now"
      meta={loaded ? count : undefined}
      flush
      actions={offered ? (
        <Segmented small label="Sessions to show" options={VIEWS} value={view} onChange={(next) => {
          storage.set(VIEW_KEY, next === "all" ? next : null);
          setView(next);
        }} />
      ) : undefined}
    >
      <QueryState isPending={read.isPending} error={read.error} hasData={loaded}>
        {stage === 0 ? (
          <EmptyState inset>{m.status === "offline" ? "Nothing can run here until it is back." : "Nothing from Stage is running here."}</EmptyState>
        ) : owned ? <ActiveRunsView machineId={m.id} runs={runs.data?.runs ?? []} /> : <TaskRows tasks={here} />}
      </QueryState>
      {all ? <Outside data={outside.data} isPending={outside.isPending} error={outside.error} /> : null}
    </Panel>
  );
}

function Outside({ data, isPending, error }: { data: OutsideSessions | undefined; isPending: boolean; error: unknown }) {
  const sessions = data?.sessions ?? [];
  const asked = data?.sources.some((s) => s.available) === true;
  return (
    <section aria-label="Started outside Stage" className="border-t border-line">
      <div className="px-3 pt-row"><SubHeading title="Started outside Stage" meta={data === undefined ? undefined : <span className="tabular">{sessions.length}</span>} /></div>
      {error !== null && data === undefined ? <div className="px-3 py-2"><ErrorText error={error} /></div> : (
        <QueryState isPending={isPending} error={error} hasData={data !== undefined}>
          {sessions.length === 0 ? (asked ? <EmptyState inset>No other session is active here.</EmptyState> : null) : (
            <RowList label="Sessions started outside Stage">
              {sessions.map((s) => <Row bare key={`${s.connectionId}:${s.id}`}><OutsideRow session={s} /></Row>)}
            </RowList>
          )}
          <Sources sources={data?.sources ?? []} />
        </QueryState>
      )}
    </section>
  );
}

/** What the list leaves out: harnesses that report none or did not answer, in their own words, and what was cut. */
function Sources({ sources }: { sources: OutsideSessions["sources"] }) {
  const harnesses = useHarnesses();
  const notes = sources.flatMap((s) => {
    const name = harnesses.kindName(harnesses.harness(s.connectionId));
    if (s.available) return s.truncated === true ? [`${name} has more than are listed.`] : [];
    const reason = s.reason ?? "It does not list active sessions.";
    return [reason.startsWith(name) ? reason : `${name}: ${reason}`];
  });
  if (notes.length === 0) return null;
  return (
    <div className="flex flex-col gap-0.5 border-t border-line px-3 py-2">
      {[...new Set(notes)].map((n) => <Hint key={n} className="wrap-anywhere">{n}</Hint>)}
    </div>
  );
}

/** Home folders read `~`: the machine is named by the page. */
const shortDirectory = (path: string) => path.replace(/^\/(?:home|Users)\/[^/]+(?=\/|$)/, "~");

function OutsideRow({ session: s }: { session: OutsideSession }) {
  const harnesses = useHarnesses();
  const action = useSessionAction()(s);
  const kind = harnesses.harness(s.connectionId);
  const title = s.title === "" ? "Untitled session" : s.title;
  return (
    <WorkRow
      kind="session"
      need={s.needsInput}
      place={[s.directory === "" ? null : { key: "directory", node: <span title={s.directory} className={rowTipClass}>{shortDirectory(s.directory)}</span> }]}
      age={age(s.updatedAt)}
      ageTitle={`Last active ${dateTime(s.updatedAt)}`}
      title={<span className="text-body font-medium break-words">{title}</span>}
      status={<StateLead tone={s.needsInput ? "need" : "run"} hollow={false} live={!s.needsInput}>{s.needsInput ? "needs input" : "working"}</StateLead>}
      run={kind === null ? null : <HarnessLabel kind={kind} />}
      phoneAction={action?.kind === "open"}
      main={action?.kind === "open" ? <SessionActionButton action={action} name={harnesses.kindName(kind)} small variant={s.needsInput ? "primary" : "secondary"} connectionId={s.connectionId} /> : null}
    >
      {action?.kind === "resume" ? <ResumeCommand command={action.command} connectionId={s.connectionId} className={rowLiftClass} />
        : action === null && s.needsInput ? <AnswerElsewhere connectionId={s.connectionId} className={rowTipClass} /> : null}
    </WorkRow>
  );
}
