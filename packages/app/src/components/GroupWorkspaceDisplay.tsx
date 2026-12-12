import type { GroupWorkspace, ProjectGroup } from "../api/types.ts";
import { groupWorkspaceBlocked, sidebarProjectFacts } from "../lib/projectGroups.ts";
import { HarnessMark, HarnessMarks, useHarnessOrder } from "./HarnessMark.tsx";
import { IconMachine } from "./icons.tsx";
import { Chip, Meta, SkeletonBar, type ChipTone } from "./ui.tsx";
import type { WorkspaceConnections } from "./WorkspaceDisplay.tsx";

/** Where a workspace lives: its machine, its connection's name, and `#id` when another connection there shares that name. */
function groupWorkspaceSite(workspace: GroupWorkspace, connections: WorkspaceConnections) {
  const { harnesses, placement } = connections;
  const site = placement(workspace.connectionId, workspace);
  const duplicate = harnesses.list.some((other) =>
    other.id !== workspace.connectionId && other.machineId === workspace.machineId &&
    placement(other.id).harness === site.harness);
  return { kind: site.kind, machine: site.machineName, harness: site.harness, hint: duplicate ? `#${workspace.connectionId}` : null };
}

export function groupWorkspaceLabel(workspace: GroupWorkspace, connections: WorkspaceConnections): string {
  const site = groupWorkspaceSite(workspace, connections);
  return [site.machine, site.harness, ...(site.hint === null ? [] : [site.hint])].join(" · ");
}

/** A Workspaces panel row's place: machine glyph and machine, the harness's mark and connection name, then any `#id`. */
export function GroupWorkspacePlace({ workspace, connections }: { workspace: GroupWorkspace; connections: WorkspaceConnections }) {
  const site = groupWorkspaceSite(workspace, connections);
  return (
    <>
      <span className="inline-flex min-w-0 items-center gap-1 font-mono text-meta wrap-anywhere">
        <IconMachine />
        {site.machine}
      </span>
      <span className="inline-flex min-w-0 items-center gap-1 font-mono text-meta wrap-anywhere">
        {site.kind === undefined ? null : <HarnessMark kind={site.kind} label={false} />}
        {site.harness}
        {site.hint === null ? null : <span className="text-muted">{site.hint}</span>}
      </span>
    </>
  );
}

/**
 * The project header's place, as the sidebar names it: the machine glyph and every machine its live workspaces are on,
 * then its harness marks, then its state when it has no live workspace. A skeleton until connections and machines load.
 */
export function ProjectPlace({ group, connections }: { group: ProjectGroup; connections: WorkspaceConnections }) {
  const order = useHarnessOrder();
  const { harnesses, machines } = connections;
  const known = machines.data !== undefined || machines.isError ? machines.machines : undefined;
  const facts = sidebarProjectFacts([group], harnesses.loaded ? [group] : undefined, harnesses, order, known);
  const state = groupStateLabel(group);
  if (!facts.ready) return <SkeletonBar className="inline-block h-2.5 w-24 align-middle" />;
  const names = facts.machines.get(group.id) ?? [];
  return (
    <span className="inline-flex flex-wrap items-center gap-x-1.5 gap-y-1 align-bottom">
      {names.length === 0 ? null : (
        <span className="inline-flex items-center gap-1 wrap-anywhere">
          <IconMachine />
          {names.join(", ")}
        </span>
      )}
      <HarnessMarks kinds={facts.kinds.get(group.id) ?? []} />
      {state === null ? null : <Chip tone="idle">{state}</Chip>}
    </span>
  );
}

export function groupWorkspaceLocation(workspace: GroupWorkspace): string {
  return workspace.path || workspace.workspaceId;
}

export function groupStateLabel(group: ProjectGroup): string | null {
  if (group.archivedAt !== null) return "Archived";
  if (group.state === "empty") return "No workspaces";
  if (group.state === "retired") return "Retired workspaces";
  return null;
}

export function GroupSummary({ group, connections, disambiguate = false, hint = null }: {
  group: ProjectGroup;
  connections: WorkspaceConnections;
  disambiguate?: boolean;
  /** A duplicate hint's words the line does not already carry (an id). */
  hint?: string | null;
}) {
  const distinct = new Map(group.members.map((workspace) => [workspace.connectionId, workspace]));
  const labels = Array.from(distinct.values(), (workspace) => groupWorkspaceLabel(workspace, connections));
  const first = group.members[0];
  const state = groupStateLabel(group);
  return (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1">
      {labels.length === 0 ? null : (
        <Meta className="wrap-anywhere">
          {/* Each label leads with its machine; the glyph marks the line as where the project lives. */}
          <span className="mr-1 inline-block align-[-1px]">
            <IconMachine />
          </span>
          {labels.slice(0, 2).join(" / ")}
        </Meta>
      )}
      {labels.length <= 2 ? null : <Meta>+{labels.length - 2} more</Meta>}
      {group.members.length < 2 ? null : <Meta>{group.members.length} workspaces</Meta>}
      {first !== undefined && (disambiguate || group.members.length === 1)
        ? <Meta className="wrap-anywhere">{first.path || (disambiguate ? first.workspaceId : first.title)}</Meta> : null}
      {first !== undefined && state === null && group.members.length === 1
        ? <GroupWorkspaceState workspace={first} connections={connections} /> : null}
      {state === null ? null : <Chip tone="idle">{state}</Chip>}
      {hint === null ? null : <Meta>{hint}</Meta>}
    </span>
  );
}

export function GroupWorkspaceState({ workspace, connections }: {
  workspace: GroupWorkspace;
  connections: WorkspaceConnections;
}) {
  const site = connections.placement(workspace.connectionId, workspace);
  const state = workspace.catalogState;
  let label = "Listed";
  let tone: ChipTone = "idle";
  if (state === "retired" || site.retired) label = "Retired connection";
  else if (site.machineStatus !== null) label = `Machine ${site.machineStatus.toLowerCase()}`;
  else if (site.disconnected) label = "Disconnected";
  else if (state === "archived") label = "Archived by harness";
  else if (state === "missing") label = "Missing from catalog";
  else if (groupWorkspaceBlocked(workspace) !== null) label = "Can't start";
  else if (site.live) tone = "ok";
  return <Chip tone={tone} dot>{label}</Chip>;
}
