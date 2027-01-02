// A machine's Commands tab and its setting (DESIGN.md "Elevated commands"): run one by hand, answer it, see the latest. For whoever
// may use the machine; its owner also sees and stops everyone else's, and alone changes the setting. API: docs/reference/exec.md.
import { useRef, useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { keys, useMachineCommands } from "../api/queries.ts";
import type { ElevatedCommand, ElevatedPolicy, Machine, MachineCommands } from "../api/types.ts";
import { commandBy, commandChip, commandMeta, commandOpen, commandOwn, commandShown } from "../lib/elevated.ts";
import { relativeTime } from "../lib/format.ts";
import { machinePath } from "../lib/machinePages.ts";
import { useNow } from "../lib/now.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { taskSessionPath } from "../lib/taskSession.ts";
import { useApi } from "../platform/context.tsx";
import { useSharedAccount } from "./access/SessionContext.ts";
import { AS_USER_NOTE, ElevatedRun, NOT_PRIVATE, useSend } from "./ElevatedRun.tsx";
import { PrivateInput, takeValue } from "./PrivateInput.tsx";
import { Button, Chip, ErrorText, Hint, Input, Meta, Panel, QueryState, Row, RowList, Segmented, TextLink } from "./ui.tsx";

export function MachineCommandsTab({ machine: m }: { machine: Machine }) {
  const { data, isPending, error } = useMachineCommands(m.id);
  const now = useNow(30_000);
  const account = useSharedAccount()?.account.id;
  if (data === undefined) return <QueryState isPending={isPending} error={error} hasData={false}>{null}</QueryState>;
  const mine = commandShown(data.commands.filter((c) => c.taskId === null && commandOwn(c, account)), now);
  const rows = data.commands.filter((c) => c !== mine);
  return (
    <div className="flex min-w-0 flex-col gap-3.5 lg:max-w-[720px]">
      {mine === null ? null : <ElevatedRun key={mine.id} command={mine} answerable={data.answerable} machine={{ label: m.label, look: m }} />}
      {mine !== null && commandOpen(mine) ? null : <RunCommand machine={m} data={data} />}
      {rows.length === 0 ? null : (
        <Panel title="Recent" flush>
          <RowList>{rows.map((c) => <CommandRow key={c.id} command={c} now={now} account={account} stops={ownsMachine(m)} />)}</RowList>
        </Panel>
      )}
      <Hint>Stage keeps each command and its result, not what it printed.</Hint>
    </div>
  );
}

/** `stops`: the machine's owner, who can end someone else's here. Their own task's is answered on the task. */
function CommandRow({ command: c, now, account, stops }: { command: ElevatedCommand; now: number; account: number | undefined; stops: boolean }) {
  const own = commandOwn(c, account);
  const by = commandBy(c, account);
  const chip = commandChip(c, own);
  const meta = commandOpen(c) ? undefined : commandMeta(c, now);
  return (
    <Row className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <span className="min-w-0 flex-1 basis-48">
        <span className="block font-mono text-detail wrap-anywhere">{c.command}</span>
        <Meta>
          {c.taskId === null ? null : <TextLink to={taskSessionPath(c.taskId)} variant="hover">Task #{c.taskId}</TextLink>}
          {c.taskId === null || by === null ? null : " · "}{by === null ? null : <bdi>{by}</bdi>}
          {` · ${relativeTime(c.createdAt, now)}`}{meta === undefined || meta === "" ? null : ` · ${meta}`}
        </Meta>
      </span>
      <Chip tone={chip.tone} dot>{chip.text}</Chip>
      {stops && !own && commandOpen(c) && c.state !== "pending" ? <StopCommand command={c} /> : null}
    </Row>
  );
}

function StopCommand({ command: c }: { command: ElevatedCommand }) {
  const api = useApi();
  const { busy, error, send } = useSend();
  return (
    <>
      <Button small variant="danger" busy={busy} aria-label={`Stop ${c.command}`} onClick={() => void send(() => api.stopCommand(c.id))}>Stop</Button>
      <ErrorText error={error} />
    </>
  );
}

/** Why nobody can run a command on the machine from this page, with the way out; null when they can. */
export function commandsProblem(m: Machine, { support, answerable }: Pick<MachineCommands, "support" | "answerable">): ReactNode {
  return m.elevated === "off" ? ownsMachine(m) ? <>Commands are off for this machine. <TextLink variant="rest" to={machinePath(m.id, "settings")}>Turn them on in Settings</TextLink></>
    : "This machine’s owner turned commands off."
    : !support.available ? support.reason : !answerable ? NOT_PRIVATE : null;
}

function RunCommand({ machine: m, data: { support, answerable } }: { machine: Machine; data: MachineCommands }) {
  const api = useApi();
  const { busy, error, send } = useSend();
  const password = useRef<HTMLInputElement>(null);
  const [command, setCommand] = useState("");
  const [as, setAs] = useState<"root" | "user">("root");
  const root = as === "root" && support.root;
  const problem = commandsProblem(m, { support, answerable });
  async function run(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    const value = root ? takeValue(password.current) : undefined;
    if (root && value === undefined) return;
    if (await send(() => api.runMachineCommand(m.id, { command, root, dir: "", ...(value === undefined ? {} : { password: value }) }))) setCommand("");
  }
  return (
    <Panel title="Run a command">
      {problem !== null ? <p className="text-small text-muted">{problem}</p> : (
        <form className="flex flex-col gap-3" autoComplete="off" onSubmit={(e) => void run(e)}>
          <label className="flex flex-col gap-1.5 text-small">
            <span className="font-medium">Command</span>
            <Input className="font-mono" value={command} onChange={(e) => setCommand(e.target.value)} autoCapitalize="none" autoCorrect="off" spellCheck={false} />
          </label>
          {!support.root ? null : (
            <div className="flex flex-wrap items-center gap-2 text-small">
              <span className="text-muted">Run as</span>
              <Segmented label="Run as" value={as} onChange={setAs} options={[{ value: "root", label: "root" }, { value: "user", label: support.user }]} />
            </div>
          )}
          {root ? (
            <div className="flex flex-col gap-1.5">
              <div className="md:max-w-[360px]"><PrivateInput input={password} label={`Password for ${support.user} on ${m.label}`} /></div>
              <p className="text-meta text-muted">Used once. Stage doesn’t keep it.</p>
            </div>
          )
            : <p className="text-small text-muted">{support.root ? AS_USER_NOTE : "Sudo is not installed here, so commands run without root."}</p>}
          <div><Button type="submit" variant="primary" busy={busy} disabled={command.trim() === ""}>Run</Button></div>
          <ErrorText error={error} />
        </form>
      )}
    </Panel>
  );
}

const POLICY_HINT: Record<ElevatedPolicy, string> = {
  ask: "Agents can ask to run a command here, as root too. The person whose run asked approves each one.",
  off: "Agents can’t ask, and nobody can run commands here from Stage.",
};

/** Whether commands can be requested on this machine. */
export function ElevatedPolicyPanel({ machine: m, policy }: { machine: Machine; policy: ElevatedPolicy }) {
  const api = useApi();
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: (next: ElevatedPolicy) => api.setMachineElevated(m.id, next),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.machines }),
  });
  const shown = save.isPending ? save.variables : policy;
  return (
    <Panel title="Elevated commands">
      <div className="flex flex-col gap-2.5">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <Segmented<ElevatedPolicy> small label={`Elevated commands on ${m.label}`} value={shown} onChange={(next) => save.mutate(next)}
            options={[{ value: "ask", label: "Ask each time", disabled: save.isPending }, { value: "off", label: "Off", disabled: save.isPending }]} />
          <p className="min-w-0 text-meta text-muted">{POLICY_HINT[shown]}</p>
        </div>
        <ErrorText error={save.error} />
      </div>
    </Panel>
  );
}
