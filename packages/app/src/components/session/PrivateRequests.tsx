import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { useLocation } from "react-router";
import { ApiError } from "../../api/client.ts";
import { keys } from "../../api/queries.ts";
import type { HostReview, SecretStatus, TaskDetail } from "../../api/types.ts";
import { canInteractLive } from "../../lib/liveAccess.ts";
import { REVIEW_PREFIX, reviewIdPattern } from "../../lib/taskSession.ts";
import { useApi } from "../../platform/context.tsx";
import { useActiveTeam, useSharedAccount } from "../access/SessionContext.ts";
import { Button, Input, Panel } from "../ui.tsx";

const stale = "This request expired, changed or was already answered.";
const unavailable = "No trusted target for this run. Ask the operator to check the local consumer configuration and startup log.";
const uncertain = "The result is unknown. Check the task before taking further action.";
const receipt: Record<SecretStatus["state"], string> = {
  denied: "Request denied.",
  ready: "Value provided. You’ll review the command separately before it can run.",
  running: "Command running.",
  succeeded: "Command succeeded.",
  failed: "Command failed.",
  expired: "Request expired.",
  unknown: uncertain,
  pending_input: uncertain,
  pending_approval: uncertain,
};

function failure(error: unknown, sending = false) {
  if (error instanceof ApiError) {
    if (error.status === 401 || error.status === 403) return "Open this request in the owning Stage browser or local desktop.";
    if (error.code === "secret_unavailable" || error.code === "secret_command_unavailable") return unavailable;
    if (error.status === 404 || error.status === 409) return stale;
    if (error.status === 400) return "Stage rejected this request.";
  }
  return sending ? uncertain : "Couldn’t load this request. Reopen it from the task.";
}

type Scope = {
  task: TaskDetail;
  machineId: number | undefined;
  machineName?: string | undefined;
  accountId: number | undefined;
  teamId: number | undefined;
};

const identifier = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

function matches(r: HostReview, { task, machineId, accountId, teamId }: Scope) {
  return [r.ref, r.revision, r.decision, r.reviewId].every((id) => typeof id === "string" && reviewIdPattern.test(id)) &&
    typeof r.target === "string" && identifier.test(r.target) && typeof r.key === "string" && identifier.test(r.key) &&
    typeof r.purpose === "string" && r.purpose.trim() !== "" &&
    r.reviewId === task.reviewId && r.taskId === task.id && r.attempt === task.launchAttempt &&
    r.projectId === task.projectId && r.session?.connectionId === task.session?.connectionId &&
    r.session?.externalSessionId === task.session?.externalSessionId && r.machineId > 0 &&
    (machineId === undefined || r.machineId === machineId) &&
    (accountId === undefined || r.accountId === accountId) && (teamId === undefined || r.teamId === teamId) &&
    (r.state === "pending_input" || (r.state === "pending_approval" && r.command !== null)) &&
    (r.command === null || (typeof r.command?.executable === "string" && r.command.executable.startsWith("/") &&
      typeof r.command.dir === "string" && r.command.dir.startsWith("/") &&
      Array.isArray(r.command.args) && r.command.args.every((arg) => typeof arg === "string"))) &&
    Date.parse(r.expires) > Date.now();
}

// Only a public, non-authorizing marker crosses from task data or the URL.
// A link for a spent request must never select another pending decision.
export function PrivateRequests({ task, machineId, machineName }: Pick<Scope, "task" | "machineId" | "machineName">) {
  const { hash, key } = useLocation();
  const account = useSharedAccount();
  const active = useActiveTeam();
  const accountId = account?.account.id;
  const teamId = active?.team.id;
  const linked = hash.startsWith(REVIEW_PREFIX);
  const eligible = task.runBy === "stage" && task.agentRun === null && task.session !== null &&
    task.launchAttempt > 0 && task.connectionActive && !task.pause && !task.archivedAt && task.scheduleId === null &&
    (task.state === "running" || task.state === "needs_input") && canInteractLive(task, active !== null);
  const identity = JSON.stringify([key, accountId, teamId, active?.generation, task.id, task.projectId, task.launchAttempt,
    task.session?.connectionId, task.session?.externalSessionId, machineId]);
  if (!eligible) return linked ? <Notice text={stale} /> : null;
  return <ReviewSlot key={identity} scope={{ task, machineId, machineName, accountId, teamId }} link={linked ? hash : null} />;
}

function Notice({ text }: { text: string }) {
  return <Panel title="Private request"><p role="status" className="text-small">{text}</p></Panel>;
}

function ReviewSlot({ scope, link }: { scope: Scope; link: string | null }) {
  const api = useApi();
  const qc = useQueryClient();
  const { task } = scope;
  const [result, setResult] = useState<{ id: string; text: string } | null>(null);
  const marker = task.reviewId;
  function decide(review: HostReview, allow: boolean, value?: string) {
    const { reviewId: id, ref } = review;
    setResult({ id, text: "Sending decision…" });
    void api.decideSecret(review, allow, value).then(
      (status) => setResult({ id, text: status.ref === ref && Object.hasOwn(receipt, status.state) ? receipt[status.state] : uncertain }),
      (error: unknown) => setResult({ id, text: failure(error, true) }),
    ).finally(() => {
      for (const queryKey of [keys.task, keys.tasks, keys.tree, keys.trees, keys.notifications, keys.badge]) {
        void qc.invalidateQueries({ queryKey });
      }
    });
  }
  if (result && (!marker || marker === result.id || link === REVIEW_PREFIX + result.id)) return <Notice text={result.text} />;
  if (link !== null && (!marker || link !== REVIEW_PREFIX + marker)) return <Notice text={stale} />;
  if (!marker) return null;
  return <ReadReview key={marker} scope={scope} decide={decide} />;
}

type Decide = (review: HostReview, allow: boolean, value?: string) => void;

function ReadReview({ scope, decide }: { scope: Scope; decide: Decide }) {
  const api = useApi();
  const { id, launchAttempt } = scope.task;
  const [view, setView] = useState<HostReview | string>("Checking private request…");
  useEffect(() => {
    const controller = new AbortController();
    void api.secretReviews(id, launchAttempt, controller.signal).then(({ reviews, available }) => {
      if (controller.signal.aborted) return;
      const [review] = reviews;
      if (available !== true) setView(unavailable);
      else if (reviews.length === 0) setView("No private requests pending.");
      else setView(reviews.length === 1 && review ? review : stale);
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setView(failure(error));
    });
    return () => controller.abort();
  }, [api, id, launchAttempt]);
  useEffect(() => {
    if (typeof view === "string") return;
    const expire = () => setView(stale);
    const timer = window.setTimeout(expire, Date.parse(view.expires) - Date.now());
    window.addEventListener("pagehide", expire);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pagehide", expire);
    };
  }, [view]);
  if (typeof view === "string") return <Notice text={view} />;
  return <ReviewContent scope={scope} review={view} decide={decide} />;
}

export function ReviewContent({ scope, review, decide }: { scope: Scope; review: HostReview; decide: Decide }) {
  if (!matches(review, scope)) return <Notice text={stale} />;
  return <ReviewForm scope={scope} review={review} decide={decide} />;
}

// Preserve argument boundaries, empty strings, whitespace and literal escapes.
// Escape non-ASCII code units too, including invisible and directional text.
const quote = (value: string) => JSON.stringify(value).replace(/[^ -~]/g,
  (char) => "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0"));

function ReviewForm({ scope, review: r, decide }: { scope: Scope; review: HostReview; decide: Decide }) {
  const input = useRef<HTMLInputElement>(null);
  const sent = useRef(false);
  const hint = useId();
  const [invalid, setInvalid] = useState(false);
  const supply = r.state === "pending_input";
  useLayoutEffect(() => {
    const node = input.current;
    const clear = () => { if (node) node.value = ""; };
    window.addEventListener("pagehide", clear);
    return () => {
      clear();
      window.removeEventListener("pagehide", clear);
    };
  }, []);
  function send(allow: boolean) {
    if (sent.current || !(Date.parse(r.expires) > Date.now())) return;
    const field = input.current;
    const value = allow && supply ? field?.value : undefined;
    if (allow && supply && (!value || /[\0\r\n]/.test(value) || new TextEncoder().encode(value).length > 4096)) {
      setInvalid(true);
      field?.focus();
      return;
    }
    sent.current = true;
    if (field) field.value = "";
    decide(r, allow, value);
  }
  const cmd = r.command;
  return (
    <Panel title="Private request" tone="need" meta={<time dateTime={r.expires}>Expires {new Date(r.expires).toLocaleTimeString()}</time>}>
      <div className="flex min-w-0 flex-col gap-3 wrap-anywhere text-small">
        <div>
          <h3 className="text-body font-medium">Task #{r.taskId} · <bdi>{scope.task.title}</bdi></h3>
          <p className="font-mono text-meta text-muted">Project #{r.projectId} · Attempt {r.attempt} · Team #{r.teamId} · Account #{r.accountId}</p>
          <p className="font-mono text-meta text-muted">Connection #{r.session.connectionId} · Session <bdi>{r.session.externalSessionId}</bdi></p>
        </div>
        <p>Machine #{r.machineId} <bdi>{scope.machineName}</bdi> · Target <code className="font-medium">{r.target}</code></p>
        <div className="border-t border-line pt-2">
          <p className="font-medium">Agent’s reason <span className="text-muted">(untrusted)</span></p>
          <p className="mt-1 whitespace-pre-wrap"><bdi>{r.purpose}</bdi></p>
        </div>
        {cmd === null ? null : (
          <div>
            <p className="mb-1 font-medium">Exact command</p>
            <pre dir="ltr" className="rounded-control border border-line bg-panel px-3 py-2 font-mono text-detail whitespace-pre-wrap wrap-anywhere">
              {[`Executable  ${quote(cmd.executable)}`, ...cmd.args.map((arg, i) => `Argument ${i + 1}  ${quote(arg)}`), `Directory   ${quote(cmd.dir)}`].join("\n")}
            </pre>
          </div>
        )}
        <div className="flex flex-col gap-1.5">
          {supply ? (
            <label className="flex flex-col gap-1.5">
              <span className="font-medium">Private value for <code>{r.key}</code></span>
              <Input ref={input} type="password" autoComplete="off" autoCapitalize="none" spellCheck={false}
                aria-describedby={hint} aria-invalid={invalid} onInput={() => setInvalid(false)} onPaste={(event) => {
                  if (/[\r\n]/.test(event.clipboardData.getData("text"))) {
                    event.preventDefault();
                    event.currentTarget.value = "";
                    setInvalid(true);
                  }
                }} />
            </label>
          ) : <p>Use the value you provided for <code>{r.key}</code>.</p>}
          <p id={hint} className="text-muted">
            {cmd === null
              ? "Stage holds this value in memory until expiry. You’ll review the command separately before it can run."
              : "Only allow a target you trust. Stage sends the value once through standard input and discards the output."}
          </p>
          {invalid ? <p role="alert" className="text-bad">Enter one line of 1 to 4096 bytes.</p> : null}
        </div>
        <div className="flex gap-2">
          <Button variant="primary" onClick={() => send(true)}>{cmd === null ? "Provide once" : "Allow once"}</Button>
          <Button onClick={() => send(false)}>Deny</Button>
        </div>
      </div>
    </Panel>
  );
}
