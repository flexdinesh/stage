import { useEffect, useRef } from "react";
import { Link, useLocation, useOutletContext, useParams } from "react-router";
import { ApiError } from "../../api/client.ts";
import {
  useConnectionCapabilities, useHarnesses, useSessionPushRefresh, useSessionRequests, useTaskActions, useTaskActivity, useTaskSession,
} from "../../api/queries.ts";
import type { TaskDetail } from "../../api/types.ts";
import { harnessSessionSlots } from "../../harnesses/index.ts";
import { launchChoices } from "../../lib/capabilities.ts";
import { splitToolbarActions } from "../../lib/connectionSetup.ts";
import { agentRunView } from "../../lib/agentRun.ts";
import { isRetired, retiredHint } from "../../lib/harnesses.ts";
import { useOnHarnessMachine, useSessionAction } from "../../lib/hostState.ts";
import { harnessTarget } from "../../lib/requests.ts";
import { sessionDetails } from "../../lib/sessionDetails.ts";
import { liveActivity, planStepLive, sessionLive } from "../../lib/sessionActivity.ts";
import { composerDelivery, sessionMessage } from "../../lib/sessionComposer.ts";
import { taskQueueKey } from "../../lib/sessionQueue.ts";
import { connectionSettingsPath } from "../../lib/machinePages.ts";
import { parseAttempt, REQUESTS_ANCHOR, REVIEW_PREFIX, COMMAND_PREFIX, requestsPath } from "../../lib/taskSession.ts";
import { canStart, isPaused } from "../../lib/tasks.ts";
import { usePlatform } from "../../platform/context.tsx";
import { DeclaredActions } from "../DeclaredActions.tsx";
import { IconArrowRight } from "../icons.tsx";
import { LastWordPanel } from "../LastWord.tsx";
import { BlockedReason, useStartTask } from "../LaunchGate.tsx";
import { LaunchMeta } from "../LaunchMeta.tsx";
import { LaunchRecovery } from "../LaunchRecovery.tsx";
import { useWorkspaceRepair } from "../WorkspaceRepair.tsx";
import { useMarkNotificationGroupsRead } from "../Notifications.tsx";
import { RequestsPanel } from "../Requests.tsx";
import { MachineName, useConnectionMachines } from "../MachineLabel.tsx";
import { AnswerElsewhere, SessionActionButton } from "../SessionAction.tsx";
import { SessionToolbarActions } from "../SessionToolbarActions.tsx";
import { UsagePanel } from "../Usage.tsx";
import { Alert, Button, EmptyState, ErrorText, MetaLine, Panel, PhoneActionBar, QueryState, RelTime, TextLink, buttonClass, cx, linkClass } from "../ui.tsx";
import { ActivitySection } from "./ActivitySection.tsx";
import { AgentView } from "./AgentView.tsx";
import { PastSessionBanner } from "./PastSessionBanner.tsx";
import { TaskCommands } from "./TaskCommands.tsx";
import { PrivateRequests } from "./PrivateRequests.tsx";
import { SessionComposer } from "./SessionComposer.tsx";
import { useSessionDraft } from "./SessionDraft.tsx";
import { SESSION_ACTIONS_ANCHOR, SessionHeader } from "./SessionHeader.tsx";
import { SessionQueue } from "./SessionQueue.tsx";
import { useActiveTeam } from "../access/SessionContext.ts";
import { canInteractLive, canReadAttempt, canReadLive, PRIVATE_SESSION_HINT, PRIVATE_SESSION_TEXT } from "../../lib/liveAccess.ts";
import { taskPath } from "../../lib/taskSession.ts";

export function SessionRoute() {
  const task = useOutletContext<TaskDetail>();
  const { notifications } = usePlatform();
  const markViewed = useMarkNotificationGroupsRead();
  useEffect(() => {
    void notifications?.closeShown(`task-${task.id}`);
    void notifications?.closeShown(`task-${task.id}-message`);
    markViewed([`task:${task.id}`]);
  }, [notifications, markViewed, task.id]);
  const attempt = parseAttempt(useParams().attempt);
  if (attempt === null) return <Alert tone="bad">That session attempt is invalid.</Alert>;
  return <SessionView task={task} attempt={attempt} />;
}

/**
 * The current view of an agent-run task, its claim open or reported, is its Agent view (Stage follows no session for
 * it); past attempts stay sessions.
 */
export function SessionView({ task, attempt }: { task: TaskDetail; attempt?: number | undefined }) {
  const teams = useActiveTeam() !== null;
  const current = attempt === undefined || task.sessions.some((session) => session.current && session.attempt === attempt);
  if (current && agentRunView(task)) return <AgentView task={task} />;
  // Teams v1 (#900, #908): a run's live session is its initiator's. Decide before mounting anything that reads it
  // (requests, activity, the past snapshot, actions, queue, composer); a never-launched task has nothing to hide.
  const readable = current
    ? task.launchAttempt === 0 || canReadLive(task, teams)
    : canReadAttempt(task.sessions.find((session) => session.attempt === attempt), teams);
  return readable ? <HarnessSessionView task={task} attempt={attempt} /> : <PrivateSessionView task={task} attempt={attempt} current={current} />;
}

/**
 * A run attempt's session for anyone but its initiator (Teams v1): the header keeps progress (harness, attempt, state)
 * without the session ID or any session action, then one generic line that names nobody and no session.
 */
function PrivateSessionView({ task, attempt, current }: { task: TaskDetail; attempt: number | undefined; current: boolean }) {
  const harnesses = useHarnesses();
  const summary = current ? task.sessions.find((session) => session.current) : task.sessions.find((session) => session.attempt === attempt);
  const kind = current ? task.harness : harnesses.connection(summary?.session?.connectionId ?? task.connectionId)?.harness ?? task.harness;
  const harness = harnesses.kindName(kind);
  const state = current ? summary?.state || task.state : summary?.state;
  const discarded = current && task.session === null && task.runDiscardedAt !== null;
  return (
    <section aria-label={kind === null ? "Session" : `${harness} session`} className="flex min-w-0 flex-col gap-3.5">
      <SessionHeader kind={kind} task={task} harness={harness} attempt={summary?.attempt ?? attempt} state={state} live={sessionLive(current, state ?? "", false)} />
      {current || attempt === undefined ? null : <PastSessionBanner taskId={task.id} attempt={attempt} />}
      <PrivateSessionNotice taskId={task.id} text={discarded ? discardedText(task.launchAttempt) : null} />
    </section>
  );
}

/** The denied Session body: one generic line (or `text`) and the way to the Task tab. */
export function PrivateSessionNotice({ taskId, text = null }: { taskId: number; text?: string | null }) {
  return (
    <Panel>
      <EmptyState action={<TextLink to={taskPath(taskId)} className="inline-flex min-h-11 items-center gap-1 text-small md:min-h-control">Task <IconArrowRight size={12} /></TextLink>}>
        {text ?? <>{PRIVATE_SESSION_TEXT} {PRIVATE_SESSION_HINT}</>}
      </EmptyState>
    </Panel>
  );
}

/** The current Session after a discarded run (ADR 0029): no session; the discarded attempt is a past attempt. */
function discardedText(attempt: number): string {
  const past = attempt > 0 ? ` Attempt ${attempt} was discarded; open it from Session attempts.` : " Its run was discarded.";
  return `No current session.${past} Start on the Task tab runs attempt ${attempt + 1}.`;
}

function HarnessSessionView({ task, attempt }: { task: TaskDetail; attempt?: number | undefined }) {
  const team = useActiveTeam() !== null;
  const harnesses = useHarnesses();
  const resolveAction = useSessionAction();
  const onHarnessMachine = useOnHarnessMachine();
  const draft = useSessionDraft();
  const activeSession = task.sessions.find((session) => session.current);
  const current = attempt === undefined || activeSession?.attempt === attempt;
  const summary = current ? activeSession : task.sessions.find((session) => session.attempt === attempt);
  const past = useTaskSession(task.id, current ? undefined : attempt);
  const snapshot = current ? undefined : past.data;
  const recovering = current && task.state === "launching";
  const seen = recovering ? task.launch?.session : undefined;
  const ref = current ? task.session ?? seen : snapshot?.session ?? summary?.session;
  const connectionId = ref?.connectionId ?? task.connectionId;
  const kind = current ? task.harness : harnesses.connection(connectionId)?.harness ?? task.harness;
  const harness = harnesses.kindName(kind);
  const [machine] = useConnectionMachines()(ref ? [ref.connectionId] : []);
  const connection = harnesses.label(connectionId) || (current ? task.connectionLabel : "");
  const connectionActive = current ? !isRetired(task) : !harnesses.retired(connectionId);
  const recorded = current ? task.session !== null : snapshot !== undefined;
  const queueSession = { launchAttempt: task.launchAttempt, externalSessionId: task.externalSessionId };
  const state = current ? summary?.state || task.state : snapshot?.state || summary?.state;
  const links = current ? task.links ?? seen?.links : snapshot?.links ?? summary?.links;
  const action = resolveAction({ ...(links === undefined ? {} : { links }), connectionActive, connectionId });
  const destination = action?.kind === "open" ? action.href : action?.kind === "resume" ? `#${SESSION_ACTIONS_ANCHOR}` : null;
  const waiting = current && task.state === "needs_input";
  const caps = useConnectionCapabilities(connectionId, recorded && connectionActive);
  const operations = caps.data?.operations;
  const scope = task.workspaceId ? { workspaceId: task.workspaceId } : undefined;
  const launchCaps = useConnectionCapabilities(task.connectionId, current, scope);
  const { start, begin, block } = useStartTask(task);
  const repair = useWorkspaceRepair(task, launchCaps.data, start.reset);
  const requests = useSessionRequests({ taskId: waiting && recorded && connectionActive ? task.id : null, connectionId, needsInput: waiting, agentRun: false });
  // Stage lists nothing to answer and this device can't open the session: say where to.
  const elsewhere = waiting && recorded && connectionActive && requests.ready && requests.error === null && requests.requests.length === 0 && action === null;
  const active = liveActivity(current, state ?? "");
  const activityOffered = recorded && connectionActive && operations?.activity?.available === true;
  const activity = useTaskActivity(task.id, current ? undefined : attempt, active, activityOffered, current ? summary?.attempt : undefined);
  useSessionPushRefresh(task.id, queueSession, current ? task.sessionPush?.changedAt : undefined);
  const slots = harnessSessionSlots(kind);
  const slotProps = summary === undefined ? undefined : { task, session: summary, activity: activityOffered ? activity.data : undefined, current };
  const { Sections } = slots ?? {};
  const result = draft.result?.attempt === task.launchAttempt ? draft.result : null;
  const unlisted = harnesses.descriptor(kind)?.unlistedRequests;
  // An interrupted session a pause holds takes a message like one whose turn ended; it resumes the task.
  const delivery = composerDelivery(current && isPaused(task) ? "done" : state ?? "", operations, {
    ready: requests.ready,
    count: requests.requests.length,
    ...(unlisted ? { unlisted } : {}),
  }, harness, current ? task.sessionOperations : undefined);
  const reasons = !connectionActive ? [retiredHint(harness)]
    : caps.isError && operations === undefined ? ["Message delivery is unavailable."] : delivery.reasons;

  const { actions, run } = useTaskActions(task, current && recorded && connectionActive);
  const sessionActions = splitToolbarActions(actions);
  const hasPrimaryActions = action !== null || waiting;
  const hasActions = hasPrimaryActions || sessionActions.buttons.length > 0 || sessionActions.forms.length > 0;
  const requestsAnchor = useRef<HTMLDivElement>(null);
  const location = useLocation();
  useEffect(() => {
    if (!location.hash.startsWith(REVIEW_PREFIX) && !location.hash.startsWith(COMMAND_PREFIX) && (!waiting || location.hash !== `#${REQUESTS_ANCHOR}`)) return;
    requestsAnchor.current?.scrollIntoView({ block: "start" });
    requestsAnchor.current?.focus({ preventScroll: true });
  }, [waiting, location]);

  const choices = current ? launchChoices(task.executionConfig, launchCaps.data) : [];
  // Only where Open would show: elsewhere an address changes nothing.
  const configure = current && recorded && action === null && onHarnessMachine(connectionId) && connectionActive && harnesses.descriptor(kind)?.webAddress === true;
  const details = recorded ? sessionDetails({
    facts: current ? task.facts : snapshot?.facts,
    reported: current ? task.reported : snapshot?.reported,
    choices,
    modeLabel: caps.data?.modeLabel,
  }) : [];
  const usage = current ? task.usage : snapshot?.usage;
  const launchDetails = current && !recorded;
  const side = usage != null || launchDetails;

  const activityError = activity.error;
  const offline = activity.fetchStatus === "paused" || (activityError instanceof ApiError && activityError.status === 503);
  const header = (
    <SessionHeader
      kind={kind}
      task={task}
      harness={harness}
      attempt={summary?.attempt ?? attempt}
      state={recorded || recovering ? state : undefined}
      live={sessionLive(current, state ?? "", offline)}
      reason={snapshot?.stateReason ?? summary?.stateReason}
      sessionId={ref?.externalSessionId}
      sessionTitle={snapshot?.title ?? summary?.title ?? seen?.title}
      context={ref ? (
        <MetaLine className="min-w-0 wrap-anywhere">
          {machine ? <MachineName name={machine.label} look={machine} className="align-bottom" /> : null}
          {connection && connection !== machine?.label ? `Connection ${connection}` : null}
          {summary ? <RelTime at={summary.createdAt ?? summary.recordedAt} prefix="Started" /> : null}
          {summary?.activeAt ? <RelTime at={summary.activeAt} prefix="Last active" /> : null}
        </MetaLine>
      ) : null}
      extra={configure && connectionId !== null ? <TextLink to={connectionSettingsPath(connectionId)} className="inline-flex items-center gap-1 text-small">Configure browser address <IconArrowRight size={12} /></TextLink> : null}
      details={details}
      actions={hasActions ? (
        <PhoneActionBar>
          {hasPrimaryActions ? (
            <>
              {waiting ? <Link to={requestsPath(task.id)} className={cx(buttonClass("primary"), "lg:hidden")}>Answer</Link> : null}
              <SessionActionButton action={action} name={harness} connectionId={connectionId} variant={recovering ? "primary" : "secondary"} />
            </>
          ) : null}
          <SessionToolbarActions key={`buttons:${task.launchAttempt}:${task.externalSessionId}`} actions={sessionActions.buttons} run={run} />
          <DeclaredActions key={`forms:${task.launchAttempt}:${task.externalSessionId}`} actions={sessionActions.forms} run={run} connectionId={connectionId ?? undefined} className="max-lg:basis-full" />
        </PhoneActionBar>
      ) : null}
    />
  );

  return (
    <section aria-label={kind === null ? "Session" : `${harness} session`} className="flex min-w-0 flex-col gap-3.5">
      {header}
      {current || attempt === undefined ? null : <PastSessionBanner taskId={task.id} attempt={attempt} />}
      <QueryState isPending={!current && past.isPending} error={current ? null : past.error} hasData={current || snapshot !== undefined}>
        {recovering ? <LaunchRecovery task={task} /> : null}
        {current && !recovering && !repair && task.lastError !== null ? (
          <Alert tone="bad"><span className="font-medium">Last error:</span> {task.lastError}</Alert>
        ) : null}
        <div className={cx("grid min-w-0 gap-3.5", side && "lg:grid-cols-[minmax(0,1fr)_340px]")}>
          <div className="flex min-w-0 flex-col gap-3.5">
            {current && repair ? <>
              {repair.notice}
              {!repair.changed && canStart(task) ? (
                <div>
                  <BlockedReason reason={block?.reason}>
                    <Button variant="primary" busy={start.isPending} disabled={block !== null} onClick={begin}>Start</Button>
                  </BlockedReason>
                  <ErrorText error={start.error} />
                </div>
              ) : null}
            </> : !recorded && !recovering ? <Panel><EmptyState>{current && task.runDiscardedAt !== null ? discardedText(task.launchAttempt) : "No session yet. Start the task to launch one."}</EmptyState></Panel> : null}
            {current && recorded ? (
              <div
                id={waiting ? REQUESTS_ANCHOR : undefined}
                ref={requestsAnchor}
                tabIndex={-1}
                className="flex scroll-mt-4 flex-col gap-3.5 focus:outline-none lg:scroll-mt-[calc(1rem+var(--edge-band))]"
              >
                <PrivateRequests task={task} machineId={machine?.id} machineName={machine?.label} />
                {canInteractLive(task, team) ? <TaskCommands taskId={task.id} machine={machine} /> : null}
                {waiting ? (
                  <>
                    <RequestsPanel key={task.launchAttempt} taskId={task.id} requests={requests.requests} target={harnessTarget(harness)} stateRevision={task.stateRevision} />
                    <ErrorText error={requests.error} />
                    {elsewhere ? <Alert><AnswerElsewhere connectionId={connectionId} ink /></Alert> : null}
                  </>
                ) : null}
                <SessionComposer
                  harness={harness}
                  buttons={connectionActive && requests.error === null ? delivery.buttons : []}
                  blocked={connectionActive && requests.error === null ? delivery.blocked : []}
                  checking={connectionActive && requests.error === null && !caps.isError && delivery.checking === true}
                  reasons={requests.error === null ? reasons : ["Pending requests could not be checked."]}
                  notice={connectionActive && requests.error === null ? delivery.notice : []}
                  forward={action === null ? null : <SessionActionButton action={action} name={harness} connectionId={connectionId} small />}
                  draft={draft.text}
                  onDraft={draft.setText}
                  onSend={(mode) => draft.send(queueSession, sessionMessage(draft.text, mode, task.state, task.stateRevision))}
                  pending={draft.pending}
                  result={result}
                  destination={action === null ? null : (
                    <a href={`#${SESSION_ACTIONS_ANCHOR}`} className={`${linkClass("rest")} inline-flex items-center gap-1`}>
                      Session actions <IconArrowRight size={12} />
                    </a>
                  )}
                />
                {connectionActive && operations?.queueManage?.available === true ? (
                  <SessionQueue
                    key={JSON.stringify(taskQueueKey(task.id, queueSession))}
                    taskId={task.id}
                    session={queueSession}
                    live={active}
                    canEdit={operations.queueEdit?.available === true}
                    canReorder={operations.queueReorder?.available === true}
                    push={task.sessionPush}
                  />
                ) : null}
              </div>
            ) : null}
            <LastWordPanel reply={current ? task.finalReply : snapshot?.reply} harness={harness} href={destination} />
            {activityOffered ? <ActivitySection activity={activity.data} loading={activity.isPending} offline={offline} working={planStepLive(current, state ?? "", offline)} error={activityError} harness={harness} href={destination} showModel={!details.some((d) => d.id === "model" && !d.chosen)} /> : null}
            {Sections && slotProps ? <Sections {...slotProps} /> : null}
          </div>
          {side ? (
            <div className="flex min-w-0 flex-col gap-3.5">
              <UsagePanel usage={usage} live={active} />
              {launchDetails ? (
                <Panel title="Launch details">
                  {choices.length === 0 ? <EmptyState>Harness defaults</EmptyState> : <LaunchMeta parts={choices} />}
                </Panel>
              ) : null}
            </div>
          ) : null}
        </div>
      </QueryState>
    </section>
  );
}
