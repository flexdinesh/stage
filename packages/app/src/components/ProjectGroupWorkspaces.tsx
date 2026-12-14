import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { keys, useDestinations, useInvalidateProjects, useProject } from "../api/queries.ts";
import type { GroupWorkspace, ProjectGroup } from "../api/types.ts";
import { canRunProjectActions, groupWorkspaceBlocked } from "../lib/projectGroups.ts";
import { connectionAccessLine } from "../lib/sharing.ts";
import { useActiveTeam } from "./access/SessionContext.ts";
import { useApi } from "../platform/context.tsx";
import { AddWorkspaceDrawer } from "./AddWorkspace.tsx";
import { DeclaredActions } from "./DeclaredActions.tsx";
import { GroupMembershipDrawer, type MembershipAction } from "./GroupMembershipDrawer.tsx";
import { GroupWorkspacePlace, GroupWorkspaceState, groupWorkspaceLabel, groupWorkspaceLocation } from "./GroupWorkspaceDisplay.tsx";
import { RecordedWorkspaceDisplay, type WorkspaceConnections } from "./WorkspaceDisplay.tsx";
import {
  Button, CopyButton, DisclosureChevron, EmptyState, Panel, QueryState, Row, RowList, TextLink,
} from "./ui.tsx";

export function ProjectGroupWorkspaces({ group, connections }: {
  group: ProjectGroup;
  connections: WorkspaceConnections;
}) {
  const destinations = useDestinations();
  const inTeam = useActiveTeam() !== null;
  const [action, setAction] = useState<MembershipAction | null>(null);
  const closeMembership = useCallback(() => setAction(null), []);
  const [adding, setAdding] = useState(false);
  const [feedback, setFeedback] = useState<{ moved: Pick<ProjectGroup, "id" | "title"> } | "added" | null>(null);
  const feedbackLine = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (feedback !== null) feedbackLine.current?.focus(); }, [feedback]);

  return (
    <>
      <Panel flush title="Workspaces" meta={group.members.length} actions={
        <Button small onClick={() => { setFeedback(null); setAdding(true); }}>Add workspace</Button>
      }>
        {feedback === null ? null : <p ref={feedbackLine} tabIndex={-1} role="status" className="border-b border-line px-3 py-2 text-small wrap-anywhere">
          {feedback === "added" ? "Workspace added." : <>Workspace moved to <TextLink to={`/projects/${feedback.moved.id}`}>{feedback.moved.title}</TextLink>.</>}
        </p>}
        {group.members.length === 0 ? (
          <EmptyState inset>
            {inTeam
              ? "No workspaces you can use in this project. Its work stays here; a teammate can share a machine or connection that has one."
              : "No workspaces in this project. Recorded work stays here."}
          </EmptyState>
        ) : (
          <RowList>
            {group.members.map((workspace) => (
              <GroupWorkspaceRow key={workspace.workspaceId} group={group} workspace={workspace} connections={connections}
                actions={canRunProjectActions(group.id, workspace, destinations.data?.destinations)}
                onMove={(separate) => { setFeedback(null); setAction({ workspace, separate }); }} />
            ))}
          </RowList>
        )}
        <RecordedWorkspaces projectId={group.id} connections={connections} />
      </Panel>
      {action === null ? null : <GroupMembershipDrawer action={action} group={group} connections={connections}
        onClose={closeMembership} onApplied={(target) => { setFeedback({ moved: target }); closeMembership(); }} />}
      {adding ? <AddWorkspaceDrawer projectId={group.id} onClose={() => setAdding(false)}
        onAdded={() => { setAdding(false); setFeedback("added"); }} /> : null}
    </>
  );
}

function RecordedWorkspaces({ projectId, connections }: {
  projectId: number;
  connections: WorkspaceConnections;
}) {
  const project = useProject(projectId);
  const bindings = project.data?.bindings ?? [];
  if (bindings.length === 0) return null;
  return (
    <details className="border-t border-line">
      <summary className="cursor-pointer px-3 py-2 text-small text-muted">Recorded workspace bindings</summary>
      <RecordedWorkspaceDisplay bindings={bindings} connections={connections} />
    </details>
  );
}

/**
 * A workspace: its title only when the harness names it differently from the project, then where it lives (machine,
 * harness, state), then its path. Harness actions, Move and Separate sit right; the actions list opens under the row.
 * A blocked workspace opens its actions at once: one of them may be the fix (trusting the folder).
 */
function GroupWorkspaceRow({ group, workspace, connections, actions, onMove }: {
  group: ProjectGroup;
  workspace: GroupWorkspace;
  connections: WorkspaceConnections;
  /** Whether the harness's project actions can run here. */
  actions: boolean;
  onMove: (separate: boolean) => void;
}) {
  const site = groupWorkspaceLabel(workspace, connections);
  const path = groupWorkspaceLocation(workspace);
  const blocked = groupWorkspaceBlocked(workspace);
  const [open, setOpen] = useState(blocked !== null);
  // Teams v1: who owns the destination and how the viewer reaches it (the server lists only usable rows).
  const connection = connections.harnesses.connection(workspace.connectionId);
  const access = connectionAccessLine(connection, connections.machines.machines.find((m) => m.id === workspace.machineId));
  const panelId = useId();
  const showTitle = workspace.title !== "" && workspace.title.toLocaleLowerCase() !== group.title.toLocaleLowerCase();
  return (
    <Row className="grid min-w-0 gap-2 md:grid-cols-[minmax(0,1fr)_auto] md:items-start">
      <div className="flex min-w-0 flex-col gap-1">
        {showTitle ? <span className="wrap-anywhere text-small font-medium">{workspace.title}</span> : null}
        <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
          <GroupWorkspacePlace workspace={workspace} connections={connections} />
          <GroupWorkspaceState workspace={workspace} connections={connections} />
        </div>
        {access === null ? null : <span className="min-w-0 font-mono text-meta wrap-anywhere text-muted">{access}</span>}
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <code className="min-w-0 wrap-anywhere text-meta text-muted">{path}</code>
          <CopyButton text={path} label="Copy" accessibleLabel={`Copy ${path} on ${site}`} variant="ghost" />
        </div>
        {blocked === null ? null : <p className="text-small text-muted wrap-anywhere">{blocked}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {actions ? (
          <Button small variant="ghost" aria-expanded={open} aria-controls={panelId} onClick={() => setOpen(!open)}>
            <DisclosureChevron open={open} />
            Harness actions
          </Button>
        ) : null}
        <Button small aria-label={`Move workspace ${path} on ${site} to another project`} onClick={() => onMove(false)}>Move to project</Button>
        {group.members.length < 2 ? null : <Button small variant="ghost" aria-label={`Separate workspace ${path} on ${site}`}
          onClick={() => onMove(true)}>Separate</Button>}
      </div>
      {actions && open ? (
        <div id={panelId} className="min-w-0 md:col-span-2">
          <ProjectHarnessActions projectId={group.id} workspace={workspace} />
        </div>
      ) : null}
    </Row>
  );
}

/** The harness's declared project actions for one workspace, fetched while shown. */
function ProjectHarnessActions({ projectId, workspace }: { projectId: number; workspace: GroupWorkspace }) {
  const api = useApi();
  const refresh = useInvalidateProjects();
  const scope = { connectionId: workspace.connectionId, workspaceId: workspace.workspaceId };
  const query = useQuery({
    queryKey: [...keys.projectActions, projectId, scope.connectionId, scope.workspaceId],
    queryFn: ({ signal }) => api.projectActions(projectId, scope, signal),
    retry: false,
  });
  const actions = query.data ?? [];
  return (
    <QueryState isPending={query.isPending} error={query.error} hasData={query.data !== undefined}
      empty={actions.length === 0} emptyText="This workspace has no declared project actions.">
      <DeclaredActions actions={actions} connectionId={scope.connectionId} run={async (id, input, confirmed) => {
        const result = await api.runProjectAction(projectId, scope, id, input, confirmed);
        await refresh();
        return result;
      }} />
    </QueryState>
  );
}
