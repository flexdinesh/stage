// A machine's Setup tab (DESIGN.md "Machines"): what a person may install on it from here, each part optional. Packages: a row
// each with its one next action, and a drawer that runs its steps (PackageDrawer.tsx), for whoever may run commands there.
// Instructions (MachineInstructions.tsx): the owner's.
import { useState } from "react";
import { useHarnesses, useMachineCommands, useMachinePackages } from "../api/queries.ts";
import { ApiError } from "../api/client.ts";
import type { Machine, MachineCommands, MachinePackage } from "../api/types.ts";
import { connectionRows } from "../lib/connectionRows.ts";
import { commandOpen, commandOwn } from "../lib/elevated.ts";
import { machinePath } from "../lib/machinePages.ts";
import { useNow } from "../lib/now.ts";
import { lastEnded, packageRun, packageView, serviceStarting, type PackageAgain, type PackageRun, type PackageView } from "../lib/packages.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { useSharedAccount } from "./access/SessionContext.ts";
import { IconMore } from "./icons.tsx";
import { commandsProblem } from "./MachineCommands.tsx";
import { MachineInstructionsPanel } from "./MachineInstructions.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { PackageDrawer, PackageMark } from "./PackageDrawer.tsx";
import { Button, ErrorText, IconButton, Menu, MenuItem, Panel, QueryState, Row, RowList, SkeletonRows, StateText, TextLink, errorText, useMenu } from "./ui.tsx";

export function MachineSetupTab({ machine: m }: { machine: Machine }) {
  const { data, isPending, error } = useMachineCommands(m.id);
  return (
    <div className="flex min-w-0 flex-col gap-3.5 lg:max-w-[720px]">
      <p className="text-small text-muted">
        Everything here is optional. Stage changes nothing on <MachineName name={m.label} look={m} className="align-bottom text-fg" /> until you press a button.
      </p>
      {data === undefined ? (
        <QueryState isPending={isPending} error={error} hasData={false} skeleton={<Panel title="Packages" flush><SkeletonRows /></Panel>}>{null}</QueryState>
      ) : <Packages machine={m} data={data} />}
      {ownsMachine(m) ? <MachineInstructionsPanel machine={m} /> : null}
    </div>
  );
}

function Packages({ machine: m, data }: { machine: Machine; data: MachineCommands }) {
  const harnesses = useHarnesses();
  const account = useSharedAccount()?.account.id;
  const now = useNow(5000);
  const [opened, setOpened] = useState<{ id: string; again: PackageAgain | null } | null>(null);
  const own = data.commands.filter((c) => c.taskId === null && commandOwn(c, account));
  const last = lastEnded(own);
  const read = useMachinePackages(m.id, last, data.support.available);
  // A failed read keeps the list, so the drawer stays where it is.
  const [known, setKnown] = useState<MachinePackage[] | undefined>(undefined);
  const fresh = read.data?.packages;
  if (fresh !== undefined && fresh !== known) setKnown(fresh);
  const problem = commandsProblem(m, data);
  const list = fresh ?? known;
  if (!data.support.available || (read.error instanceof ApiError && read.error.code === "operation_unavailable")) {
    return (
      <Panel title="Packages">
        <p className="text-small text-muted">
          {!data.support.available ? problem : <>Update Stage on that machine to see its packages here.{ownsMachine(m) ? <> <TextLink variant="rest" to={machinePath(m.id, "settings")}>Update it in Settings</TextLink></> : null}</>}
        </p>
      </Panel>
    );
  }
  const check = () => void read.refetch();
  const connections = connectionRows(m, harnesses.connection);
  const items = (list ?? []).map((found) => {
    const run = packageRun(found, own, now);
    const ended = run !== null && run.command.id === last?.id;
    // Nobody knows what its command did until the machine says so.
    const unread = ended && read.error !== null && fresh === undefined;
    const p: MachinePackage = unread ? { ...found, state: "unknown", problem: errorText(read.error) ?? "The machine did not answer." } : found;
    const connected = p.kind !== "" && connections.some((r) => r.harness === p.kind && !r.disconnected);
    const checking = ended && (read.isPlaceholderData || serviceStarting(p, last, now));
    return { p, run, connected, checking, unread, view: packageView(p, run, { connected, checking }) };
  });
  const target = opened === null ? undefined : items.find((i) => i.p.id === opened.id);
  return (
    <>
      {items.length > 0 && problem !== null ? <p className="text-small">{problem}</p> : null}
      {read.error === null || items.some((i) => i.unread) ? null : (
        <div className="flex flex-col items-start gap-2.5">
          <ErrorText error={read.error} />
          {items.length > 0 ? null : <Button busy={read.isFetching} onClick={check}>Check again</Button>}
        </div>
      )}
      {list === undefined ? read.error === null ? <Panel title="Packages" flush><SkeletonRows /></Panel> : null : (
        <Panel title="Packages" flush>
          <RowList label="Packages">
            {items.map(({ p, run, view }) => (
              <PackageRow key={p.id} pkg={p} run={run} view={view} blocked={problem !== null} checking={read.isFetching} onCheck={check} onOpen={(again) => setOpened({ id: p.id, again })} />
            ))}
          </RowList>
        </Panel>
      )}
      {target === undefined || opened === null ? null : (
        <PackageDrawer key={target.p.id} machine={m} p={target.p} run={target.run} view={target.view} connected={target.connected} checking={target.checking} again={opened.again} support={data.support} answerable={data.answerable} problem={problem}
          reading={read.isFetching} onCheck={check} onStarted={() => setOpened({ id: target.p.id, again: null })} onClose={() => setOpened(null)} />
      )}
    </>
  );
}

/** `blocked`: this page can't run commands there. What runs already still opens. */
function PackageRow({ pkg: p, run, view, blocked, checking, onCheck, onOpen }: {
  pkg: MachinePackage;
  run: PackageRun | null;
  view: PackageView;
  blocked: boolean;
  checking: boolean;
  onCheck: () => void;
  onOpen: (again: PackageAgain | null) => void;
}) {
  const open = run !== null && commandOpen(run.command);
  const next = blocked && !open && view.next?.label !== "Connect" && view.next?.action !== "check" ? null : view.next;
  const update = !blocked && !open && p.steps.update !== null;
  const signIn = !blocked && !open && p.state === "ready" && p.steps.signIn !== null;
  return (
    <Row className="flex min-h-12 items-center gap-3">
      <span aria-hidden className="flex w-4 shrink-0 justify-center"><PackageMark pkg={p} /></span>
      <span className="min-w-0 flex-1">
        <span className="flex flex-wrap items-baseline gap-x-2.5">
          <span className="text-ui font-medium">{p.name}</span>
          <span className="font-mono text-meta text-muted"><StateText tone={view.tone}>{view.text}</StateText>{p.version === "" ? null : <span className="whitespace-nowrap"> · {p.version}</span>}</span>
        </span>
        {p.state === "unknown" && p.problem !== "" && !open ? <span className="block text-meta wrap-anywhere text-muted">{p.problem}</span> : null}
      </span>
      {next === null ? null : (
        <Button small className="max-md:h-11" aria-label={`${next.label}: ${p.name}`} busy={next.action === "check" && checking} onClick={() => (next.action === "check" ? onCheck() : onOpen(null))}>{next.label}</Button>
      )}
      {update || signIn ? <PackageMenu name={p.name} update={update} signIn={signIn} onOpen={onOpen} /> : null}
    </Row>
  );
}

function PackageMenu({ name, update, signIn, onOpen }: { name: string; update: boolean; signIn: boolean; onOpen: (again: PackageAgain) => void }) {
  const menu = useMenu();
  const label = `${name} actions`;
  return (
    <>
      <IconButton small className="max-md:-mx-2 max-md:size-11" label={label} icon={IconMore} aria-haspopup="menu" {...menu.triggerProps} />
      <Menu menu={menu} label={label} align="right">
        {update ? <MenuItem onSelect={() => onOpen("update")}>Update</MenuItem> : null}
        {signIn ? <MenuItem onSelect={() => onOpen("signIn")}>Sign in again</MenuItem> : null}
      </Menu>
    </>
  );
}
