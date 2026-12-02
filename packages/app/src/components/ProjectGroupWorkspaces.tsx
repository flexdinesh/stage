import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { keys, useDestinations, useInvalidateProjects, useProject } from "../api/queries.ts";
import type { GroupWorkspace, ProjectGroup } from "../api/types.ts";
import { canRunProjectActions, groupWorkspaceBlocked } from "../lib/projectGroups.ts";
import { useApi } from "../platform/context.tsx";
import { AddWorkspaceDrawer } from "./AddWorkspace.tsx";
import { DeclaredActions } from "./DeclaredActions.tsx";
import { GroupMembershipDrawer, type MembershipAction } from "./GroupMembershipDrawer.tsx";
import { GroupWorkspaceState, groupWorkspaceLabel, groupWorkspaceLocation } from "./GroupWorkspaceDisplay.tsx";
import { RecordedWorkspaceDisplay, type WorkspaceConnections } from "./WorkspaceDisplay.tsx";
import {
  Button, CopyButton, EmptyState, Meta, Panel, QueryState, Row, RowList, TextLink,
} from "./ui.tsx";

export function ProjectGroupWorkspaces({ group, connections }: {
  group: ProjectGroup;
  connections: WorkspaceConnections;
}) {
  const destinations = useDestinations();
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
        {group.members.length === 0 ? <EmptyState inset>No workspaces in this project. Recorded work stays here.</EmptyState> : (
          <RowList>
            {group.members.map((workspace) => {
              const site = groupWorkspaceLabel(workspace, connections);
              const path = groupWorkspaceLocation(workspace);
              const blocked = groupWorkspaceBlocked(workspace);
              return (
                <Row key={workspace.workspaceId} className="grid min-w-0 gap-2 md:grid-cols-[minmax(0,1fr)_auto] md:items-start">
                  <div className="flex min-w-0 flex-col gap-1">
                    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="wrap-anywhere text-small font-medium">{workspace.title}</span>
                      <GroupWorkspaceState workspace={workspace} connections={connections} />
                    </div>
                    <Meta className="wrap-anywhere">{site}</Meta>
                    <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
                      <code className="min-w-0 wrap-anywhere text-meta">{path}</code>
                      <CopyButton text={path} label="Copy" accessibleLabel={`Copy ${path} on ${site}`} variant="ghost" />
                    </div>
                    {blocked === null ? null : <p className="text-small text-muted wrap-anywhere">{blocked}</p>}
                    {canRunProjectActions(group.id, workspace, destinations.data?.destinations)
                      ? <ProjectHarnessActions projectId={group.id} workspace={workspace} initiallyOpen={blocked !== null} /> : null}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button small aria-label={`Move workspace ${path} on ${site} to another project`}
                      onClick={() => { setFeedback(null); setAction({ workspace, separate: false }); }}>Move to project</Button>
                    {group.members.length < 2 ? null : <Button small variant="ghost" aria-label={`Separate workspace ${path} on ${site}`}
                      onClick={() => { setFeedback(null); setAction({ workspace, separate: true }); }}>Separate</Button>}
                  </div>
                </Row>
              );
            })}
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

/** A blocked workspace opens its actions at once: one of them may be the fix (trusting the folder). */
function ProjectHarnessActions({ projectId, workspace, initiallyOpen }: { projectId: number; workspace: GroupWorkspace; initiallyOpen: boolean }) {
  const api = useApi();
  const refresh = useInvalidateProjects();
  const [open, setOpen] = useState(initiallyOpen);
  const scope = { connectionId: workspace.connectionId, workspaceId: workspace.workspaceId };
  const query = useQuery({
    queryKey: [...keys.projectActions, projectId, scope.connectionId, scope.workspaceId],
    queryFn: ({ signal }) => api.projectActions(projectId, scope, signal),
    enabled: open,
    retry: false,
  });
  const actions = query.data ?? [];
  return (
    <>
      <div><Button small variant="ghost" aria-expanded={open} onClick={() => setOpen(!open)}>Harness actions</Button></div>
      {open ? <QueryState isPending={query.isPending} error={query.error} hasData={query.data !== undefined}
        empty={actions.length === 0} emptyText="This workspace has no declared project actions.">
        <DeclaredActions actions={actions} connectionId={scope.connectionId} run={async (id, input, confirmed) => {
          const result = await api.runProjectAction(projectId, scope, id, input, confirmed);
          await refresh();
          return result;
        }} />
      </QueryState> : null}
    </>
  );
}
