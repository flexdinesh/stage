import { useRef, useState, type ReactNode } from "react";
import { useMachines, useTasks } from "../api/queries.ts";
import type { Machine, SavedEntry, Task, VaultChange, VaultList } from "../api/types.ts";
import { changed, matchesVault, privateRun, vaultFailure, vaultName } from "../lib/vault.ts";
import { useApi } from "../platform/context.tsx";
import { useActiveTeam, useSharedAccount } from "./access/SessionContext.ts";
import { useVault } from "./useVault.ts";
import { PrivateInput, takeValue } from "./PrivateInput.tsx";
import {
  Alert, Button, Combobox, ConfirmDialog, Drawer, EmptyState, Field, Input,
  Muted, Panel, Row, RowList, SubHeading,
} from "./ui.tsx";

const runKey = (task: Task) => `${task.id}/${task.launchAttempt}`;

export function VaultSettings() {
  const active = useActiveTeam();
  const accountId = useSharedAccount()?.account.id;
  const tasks = useTasks({ state: ["running", "needs_input"], completed: false });
  const machines = useMachines();
  const [selected, setSelected] = useState("");
  const [refresh, setRefresh] = useState(0);
  const local = machines.machines.find((m) => m.kind === "local");
  const runs = tasks.data?.tasks.filter((task) => privateRun(task, active !== null) &&
    local?.connections.some((c) => c.id === task.session?.connectionId)) ?? [];
  const run = runs.find((task) => runKey(task) === selected);
  const key = JSON.stringify([accountId, active?.team.id, active?.generation, local?.id,
    selected, run?.projectId, run?.session, refresh]);
  return (
    <Panel title="Vault">
      <div className="flex flex-col gap-3">
        <Muted>Choose a live run to manage encrypted values for its project and machine. Every use needs your approval in the task.</Muted>
        {tasks.isError || machines.isError ? (
          <Alert tone="bad" actions={<Button onClick={() => { void tasks.refetch(); void machines.refetch(); }}>Retry</Button>}>
            Couldn’t check live runs.
          </Alert>
        ) : tasks.isPending || machines.isPending ? <Muted>Checking live runs…</Muted> : (
          <>
            {runs.length === 0 ? (
              <EmptyState>Vault unavailable. Start a task on the main machine with saved input enabled.</EmptyState>
            ) : (
              <Field label="Live run">
                {(id) => (
                  <Combobox id={id} value={run ? selected : ""} onChange={setSelected}
                    placeholder="Choose a task" listLabel="Live runs"
                    options={runs.map((t) => ({
                      value: runKey(t), label: `#${t.id} · ${t.title}`,
                      detail: `${t.projectTitle} · ${local?.label} · Attempt ${t.launchAttempt}`,
                    }))} />
                )}
              </Field>
            )}
            {run && local ? (
              <Catalog key={key} task={run} machine={local} onRefresh={() => setRefresh((n) => n + 1)} />
            ) : selected ? <p role="status" className="text-small">That run is no longer available. Choose another live run.</p> : null}
          </>
        )}
      </div>
    </Panel>
  );
}

type Edit = { action: "create" } | { action: "replace" | "delete"; entry: SavedEntry };

function Catalog({ task, machine, onRefresh }: { task: Task; machine: Machine; onRefresh: () => void }) {
  const api = useApi();
  const { view, setView } = useVault(api, task.id, task.launchAttempt);
  const [edit, setEdit] = useState<Edit | null>(null);
  const [message, setMessage] = useState("");
  const writing = useRef(false);
  const [busy, setBusy] = useState(false);
  const scope = {
    taskId: task.id, projectId: task.projectId, attempt: task.launchAttempt, machineId: machine.id,
    accountId: useSharedAccount()?.account.id, teamId: useActiveTeam()?.team.id,
  };
  if (view === null) return <p role="status" className="text-small">Checking vault…</p>;
  if (typeof view === "string" || !matchesVault(view, scope)) {
    return <Alert tone="plain" actions={<Button onClick={onRefresh}>Refresh</Button>}>
      <span role="status">{typeof view === "string" ? view : changed}</span>
    </Alert>;
  }
  const list = view;
  function change(body: VaultChange) {
    if (writing.current) return;
    writing.current = true;
    setBusy(true);
    setEdit(null);
    setMessage("Saving change…");
    const action = body.action;
    void api.changeSecretVault(task.id, task.launchAttempt, body).then(
      (next) => {
        setView(matchesVault(next, list) ? next : changed);
        setMessage(action === "delete" ? "Value deleted." : action === "replace" ? "Value replaced." : "Value added.");
      },
      (error: unknown) => setView(vaultFailure(error, true)),
    ).finally(() => { writing.current = false; setBusy(false); });
  }
  const details = (
    <p className="font-mono text-meta wrap-anywhere text-muted">
      Project #{list.projectId} · <bdi>{task.projectTitle}</bdi><br />
      Machine #{list.machineId} · <bdi>{machine.label}</bdi> · Target {list.target}<br />
      Team #{list.teamId} · Account #{list.accountId}
    </p>
  );
  return (
    <>
      {details}
      <div className="flex flex-wrap items-center gap-2 border-t border-line pt-3">
        <SubHeading title="Saved values" />
        <Button className="ml-auto" variant="ghost" disabled={busy} onClick={onRefresh}>Refresh</Button>
        <Button variant="primary" disabled={busy || list.entries.length >= 128} onClick={() => setEdit({ action: "create" })}>Add value</Button>
      </div>
      {message ? <p role="status" className="text-small">{message}</p> : null}
      {list.entries.length === 0 ? <EmptyState>No values saved for this target.</EmptyState> : (
        <RowList className="-mx-3 border-y border-line" label="Saved values">
          {list.entries.map((entry) => {
            const used = list.lastUsedAt[entry.id];
            return (
              <Row key={entry.id} className="flex flex-wrap items-center gap-2">
                <div className="min-w-0 grow basis-56 font-mono wrap-anywhere">
                  <p className="text-small font-medium">{entry.name}</p>
                  <p className="text-meta text-muted">v{entry.version} · {used
                    ? <time dateTime={used}>Last used {new Date(used).toLocaleString()}</time>
                    : "No recorded use"}</p>
                </div>
                <div className="flex gap-2">
                  <Button disabled={busy} aria-label={`Replace ${entry.name}`} onClick={() => setEdit({ action: "replace", entry })}>Replace</Button>
                  <Button disabled={busy} variant="danger" aria-label={`Delete ${entry.name}`} onClick={() => setEdit({ action: "delete", entry })}>Delete</Button>
                </div>
              </Row>
            );
          })}
        </RowList>
      )}
      <Muted>Replace or delete to block future use. Stage can’t recall a value already sent. Revoke it at the provider too.</Muted>
      {edit?.action === "delete" ? (
        <ConfirmDialog title="Delete saved value?" confirmLabel="Delete value"
          subject={<code>{edit.entry.name} · v{edit.entry.version}</code>}
          onCancel={() => setEdit(null)}
          onConfirm={() => change({ action: "delete", revision: list.revision, entry: edit.entry })}>
          {details}
          <p>This removes the saved value from Stage. Commands already approved may have received it.</p>
        </ConfirmDialog>
      ) : edit ? (
        <EditValue list={list} entry={edit.action === "create" ? null : edit.entry}
          onClose={() => setEdit(null)} onSave={change}>{details}</EditValue>
      ) : null}
    </>
  );
}

function EditValue({ list, entry, onClose, onSave, children }: {
  list: VaultList;
  entry: SavedEntry | null;
  onClose: () => void;
  onSave: (body: VaultChange) => void;
  children: ReactNode;
}) {
  const [name, setName] = useState(entry?.name ?? "");
  const input = useRef<HTMLInputElement>(null);
  const duplicate = !entry && list.entries.some((item) => item.name === name);
  const valid = vaultName.test(name) && !duplicate;
  const label = entry ? "Replace value" : "Add value";
  function save() {
    if (!valid) return;
    const value = takeValue(input.current);
    if (!value) return;
    const revision = list.revision;
    onSave(entry ? { action: "replace", revision, entry, value } : { action: "create", revision, name, value });
  }
  return (
    <Drawer title={label} onClose={onClose} footer={
      <>
        <Button className="ml-auto" onClick={onClose}>Cancel</Button>
        <Button variant="primary" disabled={!valid} onClick={save}>{label}</Button>
      </>
    }>
      <div className="flex min-w-0 flex-col gap-4 text-small wrap-anywhere">
        {children}
        {entry ? (
          <div>
            <code>{entry.name} · v{entry.version}</code>
            <Muted>Replacing this version stops future use of the old value.</Muted>
          </div>
        ) : (
          <Field label="Public name" hint="Use 1 to 64 letters, digits, dots, underscores or hyphens. Start with a letter or digit.">
            {(id) => <Input id={id} data-autofocus="" autoComplete="off" autoCapitalize="none" spellCheck={false}
              value={name} onChange={(event) => setName(event.target.value)} aria-invalid={!!name && !valid} />}
          </Field>
        )}
        {duplicate ? <Alert tone="bad">That name already exists. Use Replace to change its value.</Alert> : null}
        <PrivateInput input={input} label={entry ? "New private value" : "Private value"} focus={!!entry} />
        <Muted>You can’t view the value after saving. You’ll approve each use separately.</Muted>
      </div>
    </Drawer>
  );
}
