import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { keys, useHarnesses, useInvalidateWork } from "../api/queries.ts";
import type { Capabilities, Task } from "../api/types.ts";
import { availableTaskWorkspaces } from "../lib/taskForm.ts";
import { useApi } from "../platform/context.tsx";
import { useConnectionMachines } from "./MachineLabel.tsx";
import { Alert, Button, ErrorText } from "./ui.tsx";

export function useWorkspaceRepair(task: Task, caps: Capabilities | undefined, resetStart: () => void) {
  const [saved, setSaved] = useState<Task>();
  if (task.state !== "backlog" || !task.connectionActive || task.closedAt !== null || task.startEligibility?.allowed === false ||
    !task.workspaceId || !task.workspace?.externalId || task.connectionId === null) return null;
  if (caps?.replacementExternalId && caps.operations.launch?.available === false) {
    return {
      changed: true,
      notice: <WorkspaceRepair key={`${task.workspaceId}:${caps.replacementExternalId}`}
        task={task} connection={task.connectionId} from={task.workspaceId} previous={task.workspace.externalId}
        path={task.workspace.path} replacement={caps.replacementExternalId} onSaved={(updated) => {
          resetStart();
          setSaved(updated);
        }} />,
    };
  }
  if (saved?.id !== task.id || saved.workspaceId !== task.workspaceId || saved.launchAttempt !== task.launchAttempt) return null;
  return {
    changed: false,
    notice: <Alert tone="plain">
      <div role="status">
        <p className="font-medium">Workspace updated</p>
        <p className="font-mono text-meta wrap-anywhere">{task.workspace.path} · {task.workspace.externalId.slice(0, 8)}</p>
      </div>
    </Alert>,
  };
}

function WorkspaceRepair({ task, connection, from, previous, path, replacement, onSaved }: {
  task: Task; connection: number; from: string; previous: string; path: string; replacement: string; onSaved: (task: Task) => void;
}) {
  const api = useApi();
  const qc = useQueryClient();
  const invalidate = useInvalidateWork();
  const [review, setReview] = useState(false);
  const { kindName } = useHarnesses();
  const machine = useConnectionMachines()([connection])[0]?.label || task.connectionLabel;
  const inventory = useQuery({
    queryKey: [...keys.workspaces, connection, "repair", from, replacement],
    queryFn: ({ signal }) => api.workspaces(connection, true, signal),
    enabled: review, retry: false, refetchOnWindowFocus: false,
  });
  const rows = inventory.data?.inventory?.state === "ready"
    ? availableTaskWorkspaces(inventory.data, connection, undefined) : [];
  const next = rows.find((row) => row.externalId === replacement && row.workspace === path);
  const old = rows.find((row) => row.workspaceId === from);
  const save = useMutation({
    mutationFn: (workspaceId: string) => api.updateTask(task.id, { repairFromWorkspaceId: from, workspaceId }),
    onSuccess: onSaved,
    onSettled: () => Promise.all([
      invalidate(),
      qc.invalidateQueries({ queryKey: ["capabilities", connection] }),
      qc.invalidateQueries({ queryKey: keys.projects }),
    ]),
  });
  const width = previous.slice(0, 8) === replacement.slice(0, 8) ? undefined : 8;
  return (
    <Alert>
      <div className="flex flex-col gap-2 wrap-anywhere">
        {!review ? <>
          <p className="font-medium">Workspace changed</p>
          <p>{kindName(task.harness)} now opens a different project in this folder.{" "}
            {task.launch?.phase === "rejected" ? "Stage didn’t send the prompt. The task is back in backlog." : "Review the workspace before starting."}</p>
          <p className="font-mono text-meta">{machine} · {path}</p>
          <div><Button variant="primary" onClick={() => setReview(true)}>Review workspace</Button></div>
        </> : <>
          <p className="font-medium">Use the current workspace?</p>
          <p>Only this task will change. It stays in the {task.projectTitle} project in Stage.</p>
          {inventory.isFetching ? <p role="status">Checking the workspace…</p> : inventory.isError || !next ? (
            <div>
              <p>Couldn’t verify the current workspace. Refresh and review it again.</p>
              <Button onClick={() => void inventory.refetch()}>Refresh workspaces</Button>
            </div>
          ) : <>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-meta">
              <dt>Machine</dt><dd className="font-mono">{machine}</dd>
              <dt>Folder</dt><dd className="font-mono">{path}</dd>
              {next.remote ? <><dt>Repository</dt><dd className="font-mono">{next.remote}</dd></> : null}
              <dt>Saved project</dt><dd className="font-mono">{old?.title || task.projectTitle} · {previous.slice(0, width)}</dd>
              <dt>Current project</dt><dd className="font-mono">{next.title} · {replacement.slice(0, width)}</dd>
            </dl>
            <p>{task.launchBlock ? "Saving lets Stage retry this automatic start." : "You can start the task after saving."}</p>
          </>}
          <div className="flex flex-wrap gap-2">
            {!next || inventory.isFetching || inventory.isError ? null :
              <Button variant="primary" busy={save.isPending} onClick={() => save.mutate(next.workspaceId)}>Use workspace</Button>}
            <Button variant="ghost" disabled={save.isPending} onClick={() => { setReview(false); save.reset(); }}>Cancel</Button>
          </div>
          <ErrorText error={save.error} />
        </>}
      </div>
    </Alert>
  );
}
