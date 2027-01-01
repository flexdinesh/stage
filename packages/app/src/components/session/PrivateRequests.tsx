import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router";
import { ApiError } from "../../api/client.ts";
import { keys } from "../../api/queries.ts";
import type { HostReview, SecretStatus, TaskDetail, VaultApproval, VaultList } from "../../api/types.ts";
import { changed, matchesVault, privateRun, vaultFailure, vaultName } from "../../lib/vault.ts";
import { PrivateInput, takeValue } from "../PrivateInput.tsx";
import { useVault } from "../useVault.ts";
import { REVIEW_PREFIX, reviewIdPattern } from "../../lib/taskSession.ts";
import { useApi } from "../../platform/context.tsx";
import { useActiveTeam, useSharedAccount } from "../access/SessionContext.ts";
import { Button, Checkbox, Panel } from "../ui.tsx";

const stale = "This request expired, changed or was already answered.";
const unavailable = "No trusted target for this run. Check the consumer policy and startup logs on the server and target machine.";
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

function matches(r: HostReview, { task, machineId, accountId, teamId }: Scope) {
  return [r.ref, r.revision, r.decision, r.reviewId].every((id) => typeof id === "string" && reviewIdPattern.test(id)) &&
    typeof r.target === "string" && vaultName.test(r.target) && typeof r.key === "string" && vaultName.test(r.key) &&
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
  const eligible = privateRun(task, active !== null);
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
  function decide(review: HostReview, choice: Choice) {
    const { reviewId: id, ref } = review;
    setResult({ id, text: "Sending decision…" });
    const saved = !("allow" in choice);
    const request = saved ? api.approveVaultUse(review, choice) : api.decideSecret(review, choice.allow, choice.value);
    void request.then(
      (status) => setResult({ id, text: status.ref === ref && Object.hasOwn(receipt, status.state) ? receipt[status.state] : uncertain }),
      (error: unknown) => {
        const text = saved && error instanceof ApiError && error.status < 500
          ? vaultFailure(error, true) : failure(error, true);
        setResult({ id, text });
      },
    ).finally(() => {
      for (const queryKey of [keys.task, keys.tasks, keys.tree, keys.trees, keys.notifications, keys.badge]) {
        void qc.invalidateQueries({ queryKey });
      }
    });
  }
  if (result && (!marker || marker === result.id || link === REVIEW_PREFIX + result.id)) {
    if (result.text === changed && marker === result.id) {
      return <Panel title="Private request" actions={<Button onClick={() => setResult(null)}>Refresh</Button>}>
        <p role="status" className="text-small">{changed}</p>
      </Panel>;
    }
    return <Notice text={result.text} />;
  }
  if (link !== null && (!marker || link !== REVIEW_PREFIX + marker)) return <Notice text={stale} />;
  if (!marker) return null;
  return <ReadReview key={marker} scope={scope} decide={decide} />;
}

type Choice = { allow: false; value?: never } | { allow: true; value?: string | undefined } | VaultApproval;
type Decide = (review: HostReview, choice: Choice) => void;

// Older servers omit the delivery policy. Never infer saved use from a key or a cached machine label.
function canUseVault(review: HostReview) {
  return review.worker === false && review.vaultEnabled === true &&
    review.command !== null && review.state === "pending_input";
}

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
  const enabled = typeof view !== "string" && matches(view, scope) && canUseVault(view);
  const { view: vault } = useVault(api, id, launchAttempt, enabled);
  if (typeof view === "string") return <Notice text={view} />;
  return <ReviewContent scope={scope} review={view} decide={decide} vault={vault} />;
}

type ReviewProps = { scope: Scope; review: HostReview; decide: Decide; vault?: VaultList | string | null };

export function ReviewContent({ scope, review, decide, vault = null }: ReviewProps) {
  if (!matches(review, scope)) return <Notice text={stale} />;
  const checked = vault && typeof vault !== "string" && !matchesVault(vault, review) ? changed : vault;
  return <ReviewForm scope={scope} review={review} decide={decide} vault={canUseVault(review) ? checked : null} />;
}

// Preserve argument boundaries, empty strings, whitespace and literal escapes.
// Escape non-ASCII code units too, including invisible and directional text.
const quote = (value: string) => JSON.stringify(value).replace(/[^ -~]/g,
  (char) => "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0"));

function ReviewForm({ scope, review: r, decide, vault }: ReviewProps) {
  const input = useRef<HTMLInputElement>(null);
  const sent = useRef(false);
  const supply = r.state === "pending_input";
  const list = typeof vault === "string" ? null : vault;
  const entry = list?.entries.find((item) => item.name === r.key);
  const [selected, setSelected] = useState<VaultList | null>(null);
  const optIn = selected !== null && selected === list;
  const useSaved = optIn && entry !== undefined;
  function send(allow: boolean) {
    if (sent.current || !(Date.parse(r.expires) > Date.now())) return;
    let choice: Choice = { allow };
    if (!allow) {
      if (input.current) input.current.value = "";
    } else if (supply) {
      if (selected && selected !== list) return;
      if (useSaved) choice = { saved: entry };
      else {
        const value = takeValue(input.current);
        if (!value) return;
        choice = optIn && list ? { value, save: list.revision } : { allow, value };
      }
    }
    sent.current = true;
    decide(r, choice);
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
        {r.worker ? <p>Remote worker · One-time input only. Trust the worker account and anyone with its machine credential.</p> : null}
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
            <>
              {useSaved ? null : <PrivateInput input={input} label={`Private value for ${r.key}`} />}
              {list && (entry || list.entries.length < 128) ? (
                <label className="flex min-h-11 cursor-pointer items-center gap-2 lg:min-h-8">
                  <Checkbox checked={optIn} onChange={(event) => setSelected(event.target.checked ? list : null)} />
                  <span>{entry ? "Use saved" : "Save"} <code>{r.key}</code>{entry ? ` v${entry.version} once` : " in Vault"}</span>
                </label>
              ) : null}
              {entry && !useSaved ? <p className="text-muted">A one-time value leaves the saved version unchanged.</p> : null}
              {optIn && !entry ? <p className="text-muted">Saved for this project, machine and target even if the command fails. Each use needs approval.</p> : null}
              {typeof vault === "string" ? <p className="text-muted">{vault} One-time input is still available.</p> : null}
            </>
          ) : <p>Use the value you provided for <code>{r.key}</code>.</p>}
          <p className="text-muted">
            {cmd === null
              ? "Stage holds this value in memory until expiry. You’ll review the command separately before it can run."
              : "Stage sends the value once through standard input and discards output. The program can keep or forward it. Only approve a program and host account you trust."}
          </p>
        </div>
        <div className="flex gap-2">
          <Button variant="primary" onClick={() => send(true)}>{cmd === null ? "Provide once" : useSaved ? "Allow saved once" : optIn ? "Save and allow once" : "Allow once"}</Button>
          <Button onClick={() => send(false)}>Deny</Button>
        </div>
      </div>
    </Panel>
  );
}
