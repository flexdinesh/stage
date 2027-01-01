// The Settings tab of a machine's page (DESIGN.md "Machines"): updates (a worker against the main machine), the Stage
// skill of its agents, the run limit for Auto, name, icon and color, what it runs, Share and Remove. Everything here is the machine's; a connection's
// settings are its own Manage drawer (ConnectionRows.tsx). Logic: lib/machines.ts. API: docs/api.md "Machines".
import { useId, useState, type FormEvent } from "react";
import { useHarnesses, useRemoveMachine, useRenameMachine, useSetMachineColor, useSetMachineIcon, useSetMachineUpdatePolicy, useUpdateMachine } from "../api/queries.ts";
import type { Machine, MachineIconName, MachineUpdatePolicy, MachineUpdateProblem } from "../api/types.ts";
import { confirmParts } from "../lib/confirm.ts";
import { machineRole } from "../lib/connectionRows.ts";
import { dateTime } from "../lib/format.ts";
import { MACHINE_COLORS, MACHINE_ICONS, MACHINE_ICON_LABEL, UPDATE_POLICIES, UPDATE_POLICY_HINT, machineIcon, osLabel, problemText, removePrompt, targetHint, updateFailed, updateNeedsUser, updateProblem, updateRetry, updateView, type MachineLook } from "../lib/machines.ts";
import { useNow } from "../lib/now.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { AgentSkillPanel } from "./AgentSkillPanel.tsx";
import { ElevatedPolicyPanel } from "./MachineCommands.tsx";
import { RunLimitPanel } from "./MachineLoad.tsx";
import { MachineIcon } from "./MachineLabel.tsx";
import { MachineText } from "./MachineText.tsx";
import { Alert, Button, CommandBox, ConfirmDialog, Detail, Details, DisclosureButton, ErrorText, Input, Marker, Panel, Segmented, cx } from "./ui.tsx";

/** The machine's own settings. `onShare` (Teams v1, the owner) offers sharing it. */
export function MachineSettings({ machine: m, machines, container, runLimit, onShare }: {
  machine: Machine;
  machines: readonly Machine[];
  /** Stage runs in a container there. */
  container: boolean;
  /** It can run tasks, so its limit for Auto applies. */
  runLimit: boolean;
  onShare: (() => void) | undefined;
}) {
  const [renaming, setRenaming] = useState(false);
  const [removing, setRemoving] = useState(false);
  const owner = ownsMachine(m);
  const remote = m.kind === "remote";
  return (
    <>
      <div className="flex min-w-0 flex-col gap-3.5 lg:max-w-[720px]">
        {remote && owner && m.update !== null ? <MachineUpdates machine={m} /> : null}
        {owner ? <AgentSkillPanel machine={m} /> : null}
        {owner && m.elevated !== undefined ? <ElevatedPolicyPanel machine={m} policy={m.elevated} /> : null}
        {!owner || machines.length < 2 || m.runLimit === undefined || !runLimit ? null : <RunLimitPanel machine={m} />}
        {owner ? (
          <Panel title="Name and icon">
            <div className="flex flex-col gap-3">
              {renaming ? <RenameForm machine={m} onDone={() => setRenaming(false)} /> : (
                <div className="flex items-center gap-3 md:grid md:grid-cols-[4.5rem_minmax(0,1fr)_auto]">
                  <span className="label-caps max-md:hidden">name</span>
                  <span className="min-w-0 flex-1 text-body wrap-anywhere">{m.label}</span>
                  <Button small className="max-md:h-11" onClick={() => setRenaming(true)} aria-label={`Rename ${m.label}`}>Rename</Button>
                </div>
              )}
              {m.color === undefined ? null : <MachineAppearance machine={m} machines={machines} />}
            </div>
          </Panel>
        ) : null}
        <Panel title="About">
          <Details>
            <Detail label="Role">{machineRole(m) === "main" ? "main, where Stage runs" : "worker, runs harnesses for the main machine"}</Detail>
            <Detail label="System">{osLabel(m.os, m.distro)}{container ? ", in a container" : ""}</Detail>
            {m.version === null ? null : <Detail label="Stage build">{m.version}</Detail>}
            {remote && m.lastSeenAt !== null && !m.online ? <Detail label="Last seen">{dateTime(m.lastSeenAt)}</Detail> : null}
          </Details>
        </Panel>
        {onShare === undefined && !(remote && owner) ? null : (
          <div className="flex flex-wrap items-center gap-2">
            {onShare === undefined ? null : <Button className="max-md:h-11" onClick={onShare} aria-label={`Share ${m.label}`}>Share machine</Button>}
            {remote && owner ? <Button variant="danger" className="max-md:h-11" onClick={() => setRemoving(true)} aria-label={`Remove ${m.label}`}>Remove machine</Button> : null}
          </div>
        )}
      </div>
      {removing ? <RemoveMachineDialog machine={m} onClose={() => setRemoving(false)} /> : null}
    </>
  );
}

/** Confirms removing a worker: what happens to it, its connections and their tasks. */
export function RemoveMachineDialog({ machine: m, onClose }: { machine: Machine; onClose: () => void }) {
  const harnesses = useHarnesses();
  const remove = useRemoveMachine();
  // Usage counts come from GET /connections (which lists only connections this server can reach); unknown ones show none.
  const usage = m.connections.map((c) => harnesses.connection(c.id) ?? c);
  const [lead = "", ...lines] = removePrompt(m, usage, harnesses.kindName);
  const removal = confirmParts(lead, "Remove this machine?");
  return (
    <ConfirmDialog
      title={removal.title}
      heading={<MachineText text={removal.title} machine={m.label} />}
      confirmLabel="Remove machine"
      busy={remove.isPending}
      error={remove.error}
      onConfirm={() => remove.mutate(m.id)}
      onCancel={onClose}
    >
      {[removal.body, ...lines].map((line) => <p key={line}>{line}</p>)}
    </ConfirmDialog>
  );
}

const DETECTED_TEXT: Record<MachineIconName, string> = {
  macos: "macOS", arch: "Arch Linux", debian: "Debian", ubuntu: "Ubuntu", windows: "Windows",
  laptop: "a laptop", desktop: "a desktop", server: "a server",
};

/** One setting of a machine's appearance: its presets as rows of pressable buttons, "auto" first, then what Auto means. */
function AppearancePicker<T extends string>({ label, name, options, text, selected, look, note, busy, error, onPick }: {
  label: string;
  /** The group's accessible name. */
  name: string;
  options: readonly (readonly T[])[];
  /** An option's words; its own name, capitalized, without one. */
  text?: Record<T, string>;
  selected: T;
  /** The icon an option shows, as it would look; undefined for none. */
  look: (option: T) => MachineLook | undefined;
  note: string;
  busy: boolean;
  error: unknown;
  onPick: (option: T) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5 md:grid md:grid-cols-[4.5rem_minmax(0,1fr)] md:items-baseline md:gap-x-3">
      <span aria-hidden className="label-caps">{label}</span>
      <div role="group" aria-label={name} className="flex flex-col gap-1.5" aria-busy={busy}>
        {options.map((row) => (
          <div key={row.join()} className="flex flex-wrap gap-1.5">
            {row.map((option) => {
              const sample = look(option);
              return (
                <Button
                  key={option}
                  small
                  aria-pressed={selected === option}
                  className={cx("aria-pressed:outline aria-pressed:-outline-offset-1 aria-pressed:outline-fg max-md:h-11", text === undefined && "capitalize")}
                  disabled={busy}
                  onClick={() => {
                    if (option !== selected) onPick(option);
                  }}
                >
                  {sample === undefined ? null : <MachineIcon look={sample} />}
                  {text === undefined ? option : text[option]}
                </Button>
              );
            })}
          </div>
        ))}
      </div>
      <p className="text-meta wrap-anywhere text-muted md:col-start-2" role="status">{note}</p>
      <div className="empty:hidden md:col-start-2"><ErrorText error={error} /></div>
    </div>
  );
}

/** A machine's icon and color, for everyone who sees it (DESIGN.md "Machine icons"). */
function MachineAppearance({ machine, machines }: { machine: Machine; machines: readonly Machine[] }) {
  const saveColor = useSetMachineColor();
  const saveIcon = useSetMachineIcon();
  const icon = machineIcon(machine);
  const same = machines.filter((m) => m.id !== machine.id && m.color === machine.color);
  const colorNote = machine.colorOverride === undefined ? `Auto uses ${machine.color}.` : "Choose Auto to restore the original color.";
  return (
    <>
      {machine.icon === undefined ? null : (
        <AppearancePicker
          label="icon"
          name={`Icon for ${machine.label}`}
          options={MACHINE_ICONS}
          text={MACHINE_ICON_LABEL}
          selected={machine.iconOverride ?? "auto"}
          look={(i) => (i === "auto" ? undefined : { ...machine, icon: i })}
          note={machine.iconOverride !== undefined ? "Choose Auto to use the system or type it detects."
            : icon === null ? "Auto has not detected its system or type yet. A worker reports them once updated and connected."
            : `Auto detected ${DETECTED_TEXT[icon]}.`}
          busy={saveIcon.isPending}
          error={saveIcon.error}
          onPick={(i) => saveIcon.mutate({ id: machine.id, icon: i })}
        />
      )}
      <AppearancePicker
        label="color"
        name={`Color for ${machine.label}`}
        options={[MACHINE_COLORS]}
        selected={machine.colorOverride ?? "auto"}
        look={(c) => (c === "auto" ? undefined : { ...machine, color: c })}
        note={`${colorNote}${same.length === 0 ? "" : ` Also used by ${same.map((m) => m.label).join(", ")}.`}`}
        busy={saveColor.isPending}
        error={saveColor.error}
        onPick={(c) => saveColor.mutate({ id: machine.id, color: c })}
      />
    </>
  );
}

/** Prose with `code` spans. */
function CodeText({ text }: { text: string }) {
  return text.split("`").map((part, i) => (i % 2 === 1 ? <code key={i} className="font-mono wrap-anywhere">{part}</code> : part));
}

/** What stops the update and how to fix it; `tone` need when the update is expected (Auto, or a try that failed). */
function UpdateProblemAlert({ problem, tone }: { problem: MachineUpdateProblem; tone: "need" | "plain" }) {
  const { title, message, fix } = problemText(problem);
  return (
    <Alert tone={tone}>
      <div className="flex min-w-0 flex-col gap-1.5">
        <p className="font-semibold text-fg wrap-anywhere">{title}</p>
        <p className="wrap-anywhere"><CodeText text={message} /></p>
        {fix === null ? null : <p className="wrap-anywhere"><CodeText text={fix} /></p>}
        {problem.command === undefined ? null : <CommandBox command={problem.command} />}
      </div>
    </Alert>
  );
}

/** The end of a failed update's log, folded unless nothing else explains the failure. */
function UpdateLog({ text, open }: { text: string; open: boolean }) {
  const [shown, setShown] = useState(open);
  const id = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <DisclosureButton open={shown} aria-controls={id} onClick={() => setShown((v) => !v)} className="min-h-control self-start text-small text-muted hover:text-fg">
        Update log
      </DisclosureButton>
      {shown ? <pre id={id} tabIndex={0} className="max-h-60 overflow-auto rounded-control border border-line bg-panel p-2.5 font-mono text-meta whitespace-pre-wrap wrap-anywhere text-fg">{text}</pre> : null}
    </div>
  );
}

/** A worker's updates: how it stands against the main machine, what stops it and the fix, its actions, then the policy. */
function MachineUpdates({ machine: m }: { machine: Machine }) {
  const now = useNow(15_000);
  const view = updateView(m, now);
  const setPolicy = useSetMachineUpdatePolicy();
  const update = useUpdateMachine();
  const [picking, setPicking] = useState(false);
  const [to, setTo] = useState("");
  if (view === null || m.update === null) return null;
  const policy = m.update.policy;
  const retry = updateRetry(m, now);
  const problem = updateProblem(m);
  const failed = updateFailed(m);
  const logTail = failed && retry === null ? m.update.last?.logTail : undefined;
  // An install Stage's installer made updates from a shell on that machine, whatever keeps its worker from doing it.
  // A server that names the problem gives its own command.
  const byHand = problem === null && m.status === "online" && m.update.status === "behind" && !view.running && m.build?.updatable === false && m.build.mode === "worker";
  const send = (target: string) => update.mutate({ id: m.id, to: target }, { onSuccess: () => setPicking(false) });
  const action = retry !== null ? "Try now" : problem !== null || failed ? "Retry update" : "Update now";
  return (
    <Panel title="Updates">
      <div className="flex flex-col gap-2.5">
        {problem !== null ? <UpdateProblemAlert problem={problem} tone={updateNeedsUser(m) === null ? "plain" : "need"} /> : (
          <div className="flex items-baseline gap-2 text-detail text-muted">
            <Marker tone={view.tone} />
            <div className="min-w-0 wrap-anywhere">
              <p>{view.line}</p>
              {retry === null ? null : <p className="text-meta">{retry.detail}</p>}
            </div>
          </div>
        )}
        {logTail === undefined || logTail === "" ? null : <UpdateLog key={m.update.last?.startedAt} text={logTail} open={problem?.log === true} />}
        {byHand ? (
          <div className="flex flex-col gap-1.5">
            <p className="text-small text-fg">Update it from a terminal on {m.label}:</p>
            <CommandBox command={`${m.cli} worker update`} />
          </div>
        ) : null}
        {!view.canUpdate && !view.canPick && problem === null ? null : (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            {/* A worker that reported a blocker looks again when asked. */}
            {view.canUpdate || problem !== null ? (
              <Button small variant={retry === null ? "primary" : "secondary"} className="max-md:h-11" busy={update.isPending && !picking} onClick={() => send("")} aria-label={`${action}: ${m.label}`}>
                {action}
              </Button>
            ) : null}
            {view.canPick && !picking ? (
              <Button small variant="ghost" className="max-md:h-11" onClick={() => setPicking(true)} aria-label={`Update ${m.label} to another version`}>
                Other version
              </Button>
            ) : null}
          </div>
        )}
        {picking ? (
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              send(to.trim());
            }}
          >
            <Input
              aria-label={`Version for ${m.label}`}
              className="min-w-0 flex-1 basis-56 font-mono"
              placeholder={targetHint(m.build?.channel)}
              value={to}
              autoFocus
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setTo(e.target.value)}
            />
            <Button small type="submit" variant="primary" busy={update.isPending} disabled={to.trim() === ""}>
              Update
            </Button>
            <Button small variant="ghost" disabled={update.isPending} onClick={() => setPicking(false)}>
              Cancel
            </Button>
          </form>
        ) : null}
        <ErrorText error={update.error} />
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t border-line pt-2.5">
          <Segmented<MachineUpdatePolicy>
            small
            label={`Update policy for ${m.label}`}
            value={policy}
            options={UPDATE_POLICIES.map((p) => ({ ...p, disabled: setPolicy.isPending }))}
            onChange={(next) => setPolicy.mutate({ id: m.id, policy: next })}
          />
          <p className="min-w-0 text-meta text-muted">{UPDATE_POLICY_HINT[policy]}</p>
        </div>
        <ErrorText error={setPolicy.error} />
      </div>
    </Panel>
  );
}

function RenameForm({ machine, onDone }: { machine: Machine; onDone: () => void }) {
  const [label, setLabel] = useState(machine.label);
  const rename = useRenameMachine();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (label.trim() === machine.label) {
      onDone();
      return;
    }
    rename.mutate({ id: machine.id, label }, { onSuccess: onDone });
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label="Machine name"
          className="min-w-0 flex-1 basis-48"
          value={label}
          maxLength={100}
          autoFocus
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setLabel(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.stopPropagation();
              onDone();
            }
          }}
        />
        <Button small type="submit" variant="primary" busy={rename.isPending} disabled={label.trim() === ""}>
          Save
        </Button>
        <Button small variant="ghost" disabled={rename.isPending} onClick={onDone}>
          Cancel
        </Button>
      </div>
      <ErrorText error={rename.error} />
    </form>
  );
}

