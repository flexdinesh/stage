// /machines/:id (DESIGN.md "Machines"): one machine, its Overview, Harnesses, Setup, Commands and Settings as tabs. A machine reached only
// through connections shared with the viewer (Teams v1) has its overview alone.
import { useState } from "react";
import { Link, Navigate, useParams } from "react-router";
import { useMachines, useUpdateMachine } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import { ConnectionRowList, MachineScope, ManageDrawer, useClearTarget, useMachineConnections, type ManageTarget } from "../components/ConnectionRows.tsx";
import { useBrokenConnections } from "../components/MachineAttention.ts";
import { MachineCommandsTab } from "../components/MachineCommands.tsx";
import { MachineName } from "../components/MachineLabel.tsx";
import { MachineOverview } from "../components/MachineOverview.tsx";
import { MachineSettings } from "../components/MachineSettings.tsx";
import { MachineSetupTab } from "../components/MachineSetup.tsx";
import { MachineText } from "../components/MachineText.tsx";
import { PackageDrawer, PackagePending } from "../components/PackageDrawer.tsx";
import { MachineSkeleton } from "../components/PageSkeletons.tsx";
import { ShareDrawer, type ShareTarget } from "../components/Sharing.tsx";
import { Alert, Button, Chip, ErrorText, Hint, Marker, MetaLine, PageHeader, Panel, QueryState, StateText, TabNav, buttonClass, type TabNavItem } from "../components/ui.tsx";
import { harnessPackage, usePackages } from "../components/usePackages.ts";
import { machineLive, machineRole } from "../lib/connectionRows.ts";
import { MACHINES_PATH, machinePath, machineTab, type MachineTab } from "../lib/machinePages.ts";
import { coresText } from "../lib/machineLoad.ts";
import { machineChip, machineUpdating } from "../lib/machineState.ts";
import { machineSetupAlert, osLabel, rowUpdateAction, shortRef } from "../lib/machines.ts";
import { useNow } from "../lib/now.ts";
import { packageUnready, type PackageAgain } from "../lib/packages.ts";
import { connectionOnly, machineAccessLine, ownsMachine, sharesMachine } from "../lib/sharing.ts";
import { NotFoundPage, RecordNotFound } from "./NotFoundPage.tsx";

export function MachinePage() {
  const { id = "", tab: step } = useParams();
  const { machines, data, isPending, error } = useMachines();
  const machine = machines.find((m) => String(m.id) === id);
  const tab = machineTab(step);
  // Removed while open, here or elsewhere: its page closes to the list.
  const [seen, setSeen] = useState<string | null>(null);
  if (machine !== undefined && seen !== id) setSeen(id);
  if (tab === null || !/^\d+$/.test(id)) return <NotFoundPage />;
  if (machine !== undefined) return <Page key={machine.id} machine={machine} machines={machines} tab={tab} />;
  if (data === undefined) return isPending ? <MachineSkeleton /> : <QueryState isPending={false} error={error} hasData={false}>{null}</QueryState>;
  if (seen === id) return <Navigate to={MACHINES_PATH} replace />;
  return <RecordNotFound title="Machine not found" meta={`machine ${id}`} text="It was removed, or it isn't shared with you." back={{ to: MACHINES_PATH, label: "Back to machines" }} />;
}

function Page({ machine: m, machines, tab }: { machine: Machine; machines: readonly Machine[]; tab: MachineTab }) {
  const shared = connectionOnly(m);
  const now = useNow(60_000);
  const update = useUpdateMachine();
  const broken = useBrokenConnections()(m).length > 0 && m.status === "online";
  const chip = machineChip(m, now);
  const updating = machineUpdating(m, now);
  const action = ownsMachine(m) ? rowUpdateAction(m) : null;
  const target = m.update?.target ?? null;
  const cores = m.load?.cpu?.cores;
  const access = machineAccessLine(m);
  const alert = m.status === "negotiating" || m.status === "needs_update" ? machineSetupAlert(m) : null;
  // Older servers run none.
  const commands = !shared && m.elevated !== undefined;
  const items: TabNavItem[] = [
    { to: machinePath(m.id), label: "Overview", end: true },
    { to: machinePath(m.id, "harnesses"), label: "Harnesses", ...(broken ? { marker: <><Marker tone="need" /><span className="sr-only">needs attention</span></> } : {}) },
    ...(commands ? [{ to: machinePath(m.id, "setup"), label: "Setup" }, { to: machinePath(m.id, "commands"), label: "Commands" }] : []),
    { to: machinePath(m.id, "settings"), label: "Settings" },
  ];
  const state = (
    <>
      {updating === null ? null : <StateText tone="run">{updating}</StateText>}
      <Chip tone={chip.tone} dot {...(chip.title === undefined ? {} : { title: chip.title })}>{chip.text}</Chip>
      {action === null || (action === "fix" && tab === "settings") ? null : action === "fix" ? (
        <Link to={machinePath(m.id, "settings")} className={buttonClass("secondary")}>Fix updates</Link>
      ) : (
        <Button busy={update.isPending} onClick={() => update.mutate({ id: m.id })}
          title={target === null ? undefined : `Update to ${shortRef(target)}. Running sessions keep going.`}>
          {action === "retry" ? "Retry update" : "Update"}
        </Button>
      )}
    </>
  );
  return (
    <>
      <PageHeader
        title={<MachineName name={m.label} look={m} className="machine-title gap-2!" />}
        name={m.label}
        trail={[{ label: "Machines", to: MACHINES_PATH }]}
        meta={[machineRole(m), ...(shared ? [] : [osLabel(m.os, m.distro)]), ...(cores === undefined ? [] : [coresText(cores)]), ...(m.version === null ? [] : [`Stage ${shortRef(m.version)}`])].join(" · ")}
        tools={state}
      />
      <div className="-mt-1 mb-4 flex flex-wrap items-center gap-2 lg:hidden">{state}</div>
      {access === null ? null : <MetaLine className="-mt-2 mb-4 wrap-anywhere">{access}</MetaLine>}
      {update.error === null ? null : <div className="mb-4"><ErrorText error={update.error} /></div>}
      {shared ? null : (
        <>
          <TabNav label={m.label} items={items} sheet className="lg:hidden" />
          <TabNav label={m.label} items={items} className="mb-4 max-lg:hidden" />
        </>
      )}
      {alert === null ? null : <Alert tone={m.status === "needs_update" ? "bad" : "plain"} className="mb-3.5"><MachineText text={alert} machine={m.label} /></Alert>}
      {(shared && tab !== "overview") || ((tab === "setup" || tab === "commands") && !commands) ? <Navigate to={machinePath(m.id)} replace />
        : tab === "overview" ? <MachineOverview machine={m} />
        : tab === "setup" ? <MachineSetupTab machine={m} />
        : tab === "commands" ? <MachineCommandsTab machine={m} />
        : <MachineScope machine={m}><Connections machine={m} machines={machines} tab={tab} /></MachineScope>}
    </>
  );
}

/** The drawer of one harness: `adding` until it is known whether its package needs its `steps` first, or today's `manage`. */
type Opened = { target: ManageTarget; as: "adding" | "steps" | "manage"; again: PackageAgain | null };

/** Its harnesses, or its own settings; sharing (Teams v1, the owner in person) opens from both. */
function Connections({ machine: m, machines, tab }: { machine: Machine; machines: readonly Machine[]; tab: "harnesses" | "settings" }) {
  const packages = usePackages(m, tab === "harnesses" && m.elevated !== undefined && machineLive(m));
  const connections = useMachineConnections(m, machines, (kind) => {
    const item = harnessPackage(packages, kind);
    return item === undefined || item === null ? item : packageUnready(item.p) ? item.view.text : null;
  });
  const [opened, setOpened] = useState<Opened | null>(null);
  const found = opened === null ? null : harnessPackage(packages, opened.target.descriptor.kind);
  // Add harness takes the package's steps where it isn't ready. Decided once: it gets ready while they are open.
  if (opened?.as === "adding" && found !== undefined) setOpened({ ...opened, as: found !== null && packageUnready(found.p) ? "steps" : "manage" });
  const item = packages.items?.find((i) => i.p.kind === opened?.target.descriptor.kind);
  const close = () => setOpened(null);
  const [sharing, setSharing] = useState<ShareTarget | null>(null);
  useClearTarget();
  const share = sharesMachine(m);
  return (
    <>
      {tab === "harnesses" ? (
        <div className="flex flex-col gap-3.5">
          <Panel title="Harnesses" meta={connections.rows.length === 0 ? undefined : connections.rows.length} flush>
            <ConnectionRowList machine={m} connections={connections} onManage={(target) => setOpened({ target, as: target.connectionId === undefined ? "adding" : "manage", again: null })}
              onShare={share ? (c) => setSharing({ kind: "connection", id: c.id, name: c.name }) : undefined} />
          </Panel>
          <Hint>Credentials stay on <MachineName name={m.label} look={m} className="align-bottom" />. Defaults for new tasks are under Manage.</Hint>
        </div>
      ) : (
        <MachineSettings machine={m} machines={machines} container={connections.container} runLimit={connections.rows.some((r) => !r.disconnected)}
          onShare={share ? () => setSharing({ kind: "machine" }) : undefined} />
      )}
      {opened === null ? null : opened.as === "adding" ? <PackagePending machine={m} descriptor={opened.target.descriptor} onConnect={() => setOpened({ ...opened, as: "manage" })} onClose={close} />
        : opened.as === "manage" ? <ManageDrawer machine={m} target={opened.target} fix={{ p: found?.p, open: (again) => setOpened({ ...opened, as: "steps", again }) }} onClose={close} />
        : item === undefined || packages.commands.data === undefined ? null
        : <PackageDrawer machine={m} item={item} packages={packages} commands={packages.commands.data} again={opened.again} onAgain={(again) => setOpened({ ...opened, again })} onClose={close} />}
      {sharing === null ? null : <ShareDrawer machine={m} target={sharing} onClose={() => setSharing(null)} onOpenMachine={() => setSharing({ kind: "machine" })} />}
    </>
  );
}
