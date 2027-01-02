// One elevated command, from approval to its exit (DESIGN.md "Elevated commands"): on a task's Session tab (its agent asked) and a
// machine's Commands tab (run by hand). Private values are read from the field only when sent and never enter React state (PrivateInput.tsx).
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { keys } from "../api/queries.ts";
import type { ElevatedCommand, ElevatedPrompt } from "../api/types.ts";
import { commandChip, commandMeta, commandNote, commandOpen, commandWaits } from "../lib/elevated.ts";
import type { MachineLook } from "../lib/machines.ts";
import { useNow } from "../lib/now.ts";
import { useApi } from "../platform/context.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { PrivateInput, takeValue } from "./PrivateInput.tsx";
import { Alert, Button, Chip, ErrorText, Input, Panel, TextButton, cx } from "./ui.tsx";

export type ElevatedActions = {
  /** A decision or reply is on its way. */
  busy: boolean;
  error: unknown;
  onRun: (password: string | undefined) => void;
  onDeny: () => void;
  onReply: (text: string, hidden: boolean) => void;
  onStop: () => void;
};

/** Sends to Stage without a mutation, which would keep a password in its variables. */
export function useSend() {
  const qc = useQueryClient();
  const [state, setState] = useState<{ busy: boolean; error: unknown }>({ busy: false, error: null });
  async function send(request: () => Promise<unknown>): Promise<boolean> {
    setState({ busy: true, error: null });
    let error: unknown = null;
    try {
      await request();
    } catch (e) {
      error = e;
    }
    await qc.invalidateQueries({ queryKey: keys.commands });
    setState({ busy: false, error });
    for (const queryKey of [keys.task, keys.tasks, keys.tree, keys.notifications, keys.badge]) void qc.invalidateQueries({ queryKey });
    return error === null;
  }
  return { ...state, send };
}

/** The panel of a command its server holds; `answerable`: this page's connection keeps a password private. */
export function ElevatedRun({ command, machine, taskMachine, answerable }: { command: ElevatedCommand; machine: OnMachine; taskMachine?: string | undefined; answerable: boolean }) {
  const actions = useElevatedActions(command.id);
  const now = useNow(1000, commandOpen(command));
  return <ElevatedRunPanel command={command} machine={machine} taskMachine={taskMachine} answerable={answerable} now={now} actions={actions} />;
}

/** What a person does with command `id`, sent to its server. */
export function useElevatedActions(id: string): ElevatedActions {
  const api = useApi();
  const { busy, error, send } = useSend();
  return {
    busy, error,
    onRun: (password) => void send(() => api.decideCommand(id, true, password)),
    onDeny: () => void send(() => api.decideCommand(id, false)),
    onReply: (text, hidden) => void send(() => api.replyCommand(id, text, hidden)),
    onStop: () => void send(() => api.stopCommand(id)),
  };
}

/** Where the command itself runs. */
type OnMachine = { label: string; look: MachineLook | undefined };

export const NOT_PRIVATE = "Open Stage over HTTPS, or on the computer it runs on, to answer. This connection could expose your password.";

export function ElevatedRunPanel({ command: c, machine, taskMachine, answerable, now, actions }: {
  command: ElevatedCommand;
  machine: OnMachine;
  /** Its task's machine, when that is another one. */
  taskMachine?: string | undefined;
  answerable: boolean;
  now: number;
  actions: ElevatedActions;
}) {
  const waits = commandWaits(c);
  const chip = commandChip(c);
  return (
    <Panel title={c.state === "pending" ? "Approve command" : waits ? "Command is asking" : "Command"} tone={waits ? "need" : undefined} meta={commandMeta(c, now)}
      actions={waits ? undefined : c.state === "running" ? <Chip tone="run" dot live>running</Chip> : <Chip tone={chip.tone} dot>{chip.text}</Chip>}>
      <div className="flex min-w-0 flex-col gap-3">
        <Summary command={c} machine={machine} taskMachine={taskMachine} />
        {c.state !== "pending" ? <RunOutput command={c} answerable={answerable} actions={actions} /> : (
          <>
            {answerable ? <Approve command={c} machine={machine} actions={actions} /> : <Alert>{NOT_PRIVATE}</Alert>}
            <ErrorText error={actions.error} />
          </>
        )}
      </div>
    </Panel>
  );
}

/** An approved command: what it printed, then the one thing to do. */
export function RunOutput({ command: c, answerable, actions }: { command: ElevatedCommand; answerable: boolean; actions: ElevatedActions }) {
  const note = commandNote(c);
  const stop = <div><Button variant="danger" busy={actions.busy} onClick={actions.onStop}>Stop command</Button></div>;
  return (
    <>
      {c.output === "" ? null : <Output text={c.output} />}
      {note === null ? null : <p className="text-small text-muted">{note}</p>}
      {commandWaits(c) && !answerable ? <><Alert>{NOT_PRIVATE}</Alert>{stop}</>
        : c.state === "asking" && c.prompt !== null ? <Reply key={c.prompt.text} prompt={c.prompt} agent={c.taskId !== null} actions={actions} />
        : c.state === "running" ? <Running answerable={answerable} agent={c.taskId !== null} actions={actions} />
        : c.state === "screen" ? (
          <>
            <p className="text-small">This command opened a full-screen menu, which Stage can’t show. Stop it and {c.taskId === null ? "run it" : "ask the agent to run it"} without the menu.</p>
            {stop}
          </>
        ) : null}
      <ErrorText error={actions.error} />
    </>
  );
}

function Summary({ command: c, machine, taskMachine }: { command: ElevatedCommand; machine: OnMachine; taskMachine: string | undefined }) {
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <p className="flex flex-wrap items-center gap-x-1.5 text-body font-medium">
        {c.endedAt !== null && c.startedAt !== null ? "Ran" : "Runs"} as {c.root ? "root" : c.user} on <MachineName name={machine.label} look={machine.look} />
      </p>
      {taskMachine === undefined || c.state !== "pending" ? null : (
        <p className="text-small wrap-anywhere">This is another machine. The task runs on <bdi>{taskMachine}</bdi>.</p>
      )}
      <pre dir="ltr" className="rounded-control border border-line bg-panel px-3 py-2 font-mono text-detail whitespace-pre-wrap wrap-anywhere text-fg">{c.command}</pre>
      {c.state !== "pending" ? null : (
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-small">
          <Fact label="Folder"><span className="font-mono text-detail">{c.dir}</span></Fact>
          {c.reason === "" ? null : <Fact label="Agent’s reason"><bdi>{c.reason}</bdi></Fact>}
        </dl>
      )}
    </div>
  );
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return <><dt className="text-muted">{label}</dt><dd className="min-w-0 wrap-anywhere">{children}</dd></>;
}

/** What approving a command that is not root itself allows. */
export const AS_USER_NOTE = "If it needs root along the way, you’ll be asked for your password once. Anything it runs can then use root until it ends.";

function Approve({ command: c, machine, actions }: { command: ElevatedCommand; machine: OnMachine; actions: ElevatedActions }) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <form className="flex flex-col gap-3" autoComplete="off" onSubmit={(e) => {
      e.preventDefault();
      if (actions.busy) return;
      if (!c.root) return actions.onRun(undefined);
      const value = takeValue(input.current);
      if (value !== undefined) actions.onRun(value);
    }}>
      {c.rejected ? <Alert tone="bad">Wrong password. Nothing ran. Some systems lock the account after a few wrong ones.</Alert> : null}
      {c.root ? (
        <div className="flex flex-col gap-1.5">
          <div className="md:max-w-[360px]"><PrivateInput input={input} label={`Password for ${c.user} on ${machine.label}`} /></div>
          <p className="text-meta text-muted">Used once. {c.taskId === null ? "" : "The agent never sees it and "}Stage doesn’t keep it.</p>
        </div>
      ) : <p className="text-small text-muted">{AS_USER_NOTE}</p>}
      <div className="flex gap-2">
        <Button type="submit" variant="primary" busy={actions.busy}>Run once</Button>
        <Button disabled={actions.busy} onClick={actions.onDeny}>{c.taskId === null ? "Cancel" : "Deny"}</Button>
      </div>
    </form>
  );
}

/** What it printed, kept at the end while it grows, unless the reader scrolled up. */
export function Output({ text }: { text: string }) {
  const box = useRef<HTMLPreElement>(null);
  const atEnd = useRef(true);
  useEffect(() => {
    const node = box.current;
    if (node && atEnd.current) node.scrollTop = node.scrollHeight;
  });
  return (
    <pre ref={box} onScroll={(e) => { const n = e.currentTarget; atEnd.current = n.scrollHeight - n.scrollTop - n.clientHeight < 8; }} tabIndex={0} dir="ltr" aria-label="Command output"
      className="max-h-52 overflow-y-auto overscroll-contain rounded-control border border-line px-3 py-2 font-mono text-meta whitespace-pre-wrap wrap-anywhere text-muted">
      {text}
    </pre>
  );
}

/** Stage can miss a question, so a reply is always one press away. */
function Running({ answerable, agent, actions }: { answerable: boolean; agent: boolean; actions: ElevatedActions }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      {open ? <Reply prompt={null} agent={agent} actions={actions} /> : (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button variant="danger" disabled={actions.busy} onClick={actions.onStop}>Stop command</Button>
          {!answerable ? null : <span className="text-small text-muted">Waiting for you? <TextButton className="underline underline-offset-2" onClick={() => setOpen(true)}>Send a reply</TextButton></span>}
        </div>
      )}
    </>
  );
}

function Reply({ prompt, agent, actions }: { prompt: ElevatedPrompt | null; agent: boolean; actions: ElevatedActions }) {
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const [hidden, setHidden] = useState(prompt?.hidden ?? false);
  const label = prompt?.text ?? "Reply to the command";
  function send() {
    if (actions.busy) return;
    if (hidden) {
      const value = takeValue(input.current);
      if (value !== undefined) actions.onReply(value, true);
      return;
    }
    const value = input.current?.value ?? "";
    if (input.current) input.current.value = "";
    actions.onReply(value, false);
  }
  return (
    <form className="flex flex-col gap-2.5" autoComplete="off" onSubmit={(e) => { e.preventDefault(); send(); }}>
      {prompt?.confirm === true ? (
        <>
          <p className="font-mono text-ui font-medium wrap-anywhere">{prompt.text}</p>
          <div className="flex gap-2">
            <Button variant="primary" busy={actions.busy} onClick={() => actions.onReply("y", false)}>Yes</Button>
            <Button disabled={actions.busy} onClick={() => actions.onReply("n", false)}>No</Button>
            <Button variant="danger" className="ml-auto" disabled={actions.busy} onClick={actions.onStop}>Stop command</Button>
          </div>
        </>
      ) : (
        <>
          <div className="flex flex-col gap-1.5 md:max-w-[420px]">
            {hidden ? <PrivateInput input={input} label={label} focus /> : (
              <>
                <label htmlFor={id} className={cx("font-medium wrap-anywhere", prompt === null ? "text-small" : "font-mono text-ui")}>{label}</label>
                <Input ref={input} id={id} autoCapitalize="none" spellCheck={false} />
              </>
            )}
          </div>
          <p className="text-meta text-muted">
            {hidden ? agent ? "Hidden from the agent." : "Hidden from the output." : agent ? "The agent can see this reply." : null}{" "}
            {prompt?.hidden === true ? null : <TextButton className="underline underline-offset-2" onClick={() => setHidden((h) => !h)}>{hidden ? "Show what I type" : "Hide it, this is a secret"}</TextButton>}
          </p>
          <div className="flex gap-2">
            <Button type="submit" variant="primary" busy={actions.busy}>Send</Button>
            <Button variant="danger" className="ml-auto" disabled={actions.busy} onClick={actions.onStop}>Stop command</Button>
          </div>
        </>
      )}
    </form>
  );
}
