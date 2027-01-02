// The Instructions panel of a machine's Setup tab (DESIGN.md "Machines"), for its owner: whether the agents there use the owner's shared
// instructions, and how each file stands. A file Stage didn't write changes only on a press.
import { useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { useChangeMachineInstructions, useHarnesses, useMachineInstructions, useSharedInstructions } from "../api/queries.ts";
import type { InstructionsFile, Machine, MachineInstructions } from "../api/types.ts";
import { AGENT_SETUP_PATH, fileName, fileView, sentence } from "../lib/instructions.ts";
import { machinePath } from "../lib/machinePages.ts";
import { HarnessMark } from "./HarnessMark.tsx";
import { IconMore } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { UnsavedGuard } from "./UnsavedGuard.tsx";
import { Button, CommandBox, ConfirmInline, ErrorText, Field, Hint, IconButton, Menu, MenuItem, MenuSeparator, Meta, Panel, QueryState, Row, RowList, SkeletonRows, StateText, TextLink, Textarea, useMenu } from "./ui.tsx";

type Change = ReturnType<typeof useChangeMachineInstructions>;
/** Sends a change whose button goes with it. */
type Run = (change: Parameters<Change["mutate"]>[0]) => void;

export function MachineInstructionsPanel({ machine: m }: { machine: Machine }) {
  const shared = useSharedInstructions();
  const { data, error } = useMachineInstructions(m.id);
  const change = useChangeMachineInstructions(m.id);
  const text = shared.data?.text;
  const box = useRef<HTMLDivElement>(null);
  const failed = error ?? shared.error;
  if (data === undefined || text === undefined) {
    return <QueryState isPending={failed === null} error={failed} hasData={false} skeleton={<Panel title="Instructions" flush><SkeletonRows rows={2} /></Panel>}>{null}</QueryState>;
  }
  // The pressed button is gone then, so the panel takes the focus it had.
  const run: Run = (next) => change.mutate(next, { onSuccess: () => requestAnimationFrame(() => {
    if (document.activeElement === document.body) box.current?.focus();
  }) });
  const State = data.on ? On : Off;
  return <div ref={box} tabIndex={-1} role="group" aria-label="Instructions" className="outline-none"><State machine={m} now={data} written={text !== ""} change={change} run={run} /></div>;
}

const Name = ({ machine: m }: { machine: Machine }) => <MachineName name={m.label} look={m} className="align-bottom text-fg" />;

/** What keeps the machine from answering now; null for nothing. */
function standing(m: Machine, now: MachineInstructions): ReactNode {
  switch (now.status) {
    case "offline":
      return <><Name machine={m} /> is offline. {now.files.length > 0 ? "This is how it was when last seen. " : null}Changes arrive when it’s back.</>;
    case "pending":
      return <>Waiting for <Name machine={m} /> to answer.</>;
    case "worker_outdated":
      return <>Update Stage on that machine first. <TextLink variant="rest" to={machinePath(m.id, "settings")}>Update it in Settings</TextLink></>;
    case "failed":
      return now.reason === undefined ? null : <><Name machine={m} /> didn’t take the change. {sentence(now.reason)} Stage tries again by itself.</>;
    case "updated":
      return null;
  }
}

interface StateProps {
  machine: Machine;
  now: MachineInstructions;
  /** There is a shared text. */
  written: boolean;
  change: Change;
  run: Run;
}

function Off({ machine: m, now, written, change, run }: StateProps) {
  // Away, the rest of what it last said was from before this.
  const stayed = now.files.filter((f) => f.status === "left" || (f.status === "failed" && now.status !== "offline"));
  const note = standing(m, { ...now, files: [] });
  const ready = written && now.status !== "worker_outdated";
  return (
    <Panel title="Instructions" flush>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2.5 p-3">
        <div className="flex min-w-0 flex-1 basis-60 flex-col gap-1 text-small text-muted">
          <p>
            {written ? "Agents here use this machine’s own files." : (
              <>You have no shared instructions yet. <TextLink variant="rest" to={AGENT_SETUP_PATH}>Write them in Agent setup</TextLink></>
            )}
          </p>
          {note === null ? null : <p>{note}</p>}
        </div>
        {ready ? <Button small className="max-md:h-11" busy={change.isPending} onClick={() => run({ on: true })}>Use shared instructions</Button> : null}
      </div>
      {change.error === null ? null : <div className="px-3 pb-3"><ErrorText error={change.error} /></div>}
      {stayed.length === 0 ? null : (
        <RowList label="Files that stayed" className="border-t border-line">
          {stayed.map((f) => <FileRow key={f.path} file={f} away={now.status === "offline"} />)}
        </RowList>
      )}
    </Panel>
  );
}

function On({ machine: m, now, written, change, run }: StateProps) {
  const navigate = useNavigate();
  const menu = useMenu();
  const [stopping, setStopping] = useState(false);
  const away = now.status === "offline";
  const note = standing(m, now);
  const any = written || now.extra !== "";
  const pressed = change.isPending ? change.variables : null;
  const using = pressed !== null && "use" in pressed ? pressed.use : null;
  return (
    <Panel
      title="Instructions"
      flush
      actions={
        <>
          <IconButton small className="ghost max-md:-mr-2 max-md:size-11" label="Instructions actions" icon={IconMore} aria-haspopup="menu" {...menu.triggerProps} />
          <Menu menu={menu} label="Instructions actions" align="right">
            <MenuItem onSelect={() => void navigate(AGENT_SETUP_PATH)}>Edit shared instructions</MenuItem>
            <MenuSeparator />
            <MenuItem onSelect={() => setStopping(true)}>Stop using them here</MenuItem>
          </Menu>
        </>
      }
    >
      {stopping ? (
        <ConfirmInline
          attached
          stackActionsOnPhone
          confirmLabel="Stop using them here"
          busy={pressed !== null && "on" in pressed}
          error={change.error}
          onConfirm={() => run({ on: false })}
          onCancel={() => {
            setStopping(false);
            document.getElementById(menu.triggerId)?.focus();
          }}
        >
          Stage takes its files away from <Name machine={m} /> and puts your originals back. A file that was changed there stays, with your original next to it.
        </ConfirmInline>
      ) : null}
      {note === null ? null : <p className="border-b border-line px-3 py-row text-small text-muted">{note}</p>}
      {any ? null : <p className="border-b border-line px-3 py-row text-small text-muted">You have no shared instructions yet. <TextLink variant="rest" to={AGENT_SETUP_PATH}>Write them in Agent setup</TextLink></p>}
      {now.status === "updated" && now.files.length === 0 ? <p className="border-b border-line px-3 py-row text-small text-muted">No agents found. Stage adds the file once Claude Code, Codex or OpenCode is there.</p> : null}
      <RowList label="Instructions files">
        {now.files.map((f) => (
          <FileRow key={f.path} file={f} away={away}
            use={away || !any ? undefined : { busy: using === f.agent, disabled: pressed !== null, run: () => run({ use: f.agent }) }} />
        ))}
        <Extra machine={m} extra={now.extra} change={change} />
      </RowList>
      {stopping || change.error === null ? null : <div className="p-3 pt-0"><ErrorText error={change.error} /></div>}
    </Panel>
  );
}

const Path = ({ children }: { children: string }) => <code className="font-mono wrap-anywhere text-fg">{children}</code>;

function FileRow({ file: f, away, use }: { file: InstructionsFile; away: boolean; use?: { busy: boolean; disabled: boolean; run: () => void } | undefined }) {
  const { kindName } = useHarnesses();
  const view = fileView(f, away);
  const usable = view.use && use !== undefined;
  return (
    <Row className="flex flex-wrap items-start gap-x-3 gap-y-2">
      <span aria-hidden className="flex h-lh w-4 shrink-0 items-center justify-center text-detail"><HarnessMark kind={f.agent} size={14} label={false} /></span>
      <div className="flex min-w-0 flex-1 basis-56 flex-col gap-0.5">
        <span className="font-mono text-detail wrap-anywhere">{f.path}</span>
        <span className="flex flex-wrap items-center gap-x-2"><Meta>{kindName(f.agent)}</Meta><StateText tone={view.tone}>{view.text}</StateText></span>
        {f.hiddenBy === undefined ? null : <Hint>{kindName(f.agent)} reads <Path>{f.hiddenBy}</Path> instead of this file. Rename or remove it to use this one.</Hint>}
        {usable && f.status !== "removed" ? <Hint>“Use shared” keeps {f.status === "own" ? "your file" : "the changed file"} next to it as <Path>{fileName(f.aside ?? `${f.path}.before-stage`)}</Path>.</Hint> : null}
        {f.backup !== undefined && (f.status === "current" || f.status === "left") ? <Hint>Your original is next to it as <Path>{fileName(f.backup)}</Path>.</Hint> : null}
        {f.problem === undefined ? null : (
          <div className="flex flex-col gap-1.5 pt-0.5">
            <Hint className="wrap-anywhere">{f.problem.message} Stage tries again by itself.</Hint>
            {f.problem.command === undefined ? null : <CommandBox command={f.problem.command} />}
          </div>
        )}
      </div>
      {usable ? <Button small className="max-md:h-11" aria-label={`Use shared: ${f.path}`} busy={use.busy} disabled={use.disabled} onClick={use.run}>Use shared</Button> : null}
    </Row>
  );
}

/** What only this machine's agents read, after the shared text. */
function Extra({ machine: m, extra, change }: { machine: Machine; extra: string; change: Change }) {
  const [draft, setDraft] = useState<string | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const close = () => {
    setDraft(null);
    requestAnimationFrame(() => button.current?.focus());
  };
  const saving = change.isPending && "extra" in change.variables;
  if (draft === null) {
    return (
      <Row className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <p className="text-small">Only on <Name machine={m} /></p>
          {extra === "" ? <Hint>Nothing extra for this machine.</Hint> : <p className="mt-1 font-mono text-detail wrap-anywhere whitespace-pre-wrap text-muted">{extra}</p>}
        </div>
        <Button ref={button} small className="max-md:h-11" aria-label={extra === "" ? "Add text for this machine" : "Edit this machine’s text"} disabled={change.isPending} onClick={() => setDraft(extra)}>{extra === "" ? "Add" : "Edit"}</Button>
      </Row>
    );
  }
  return (
    <Row>
      <form
        className="flex flex-col gap-2.5"
        onSubmit={(e) => {
          e.preventDefault();
          if (draft !== extra) change.mutate({ extra: draft }, { onSuccess: close });
        }}
      >
        <Field label={`Only on ${m.label}`} hint="Added after the shared instructions.">
          {(id) => <Textarea id={id} rows={3} autoFocus value={draft} onChange={(e) => setDraft(e.target.value)} />}
        </Field>
        <div className="flex gap-2">
          <Button small type="submit" variant="primary" className="max-md:h-11" busy={saving} disabled={draft === extra || (change.isPending && !saving)}>Save</Button>
          <Button small className="max-md:h-11" disabled={saving} onClick={close}>Cancel</Button>
        </div>
      </form>
      <UnsavedGuard dirty={draft !== extra} text={`What you wrote for ${m.label} is not saved.`} />
    </Row>
  );
}
