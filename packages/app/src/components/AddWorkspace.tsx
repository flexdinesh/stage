// Add workspace (ADR 0012): asks a connection's harness to add a workspace through one of its declared sources. The
// harness validates, creates and owns it; Stage lists and groups the row it reports. Labels, help and confirmation come
// from the harness's declarations, so nothing here names a harness.
import { useMutation, useQueries } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { connectionCapabilityOptions, useHarnesses, useInvalidateProjects, useMachines } from "../api/queries.ts";
import type { AddedWorkspace, HarnessConnection, Machine } from "../api/types.ts";
import type { SetupValues } from "../lib/connectionSetup.ts";
import {
  addConnection, addFailure, addRequest, canSubmit, mintRequestId, nextRequestKey, pickSource, requestSignature,
  sourceControl, sourceFields, type RequestKey,
} from "../lib/workspaceAdd.ts";
import { MACHINES_PATH } from "../lib/machinePages.ts";
import { distinctLabel } from "../lib/projectGroups.ts";
import { configuresConnection } from "../lib/sharing.ts";
import { useApi } from "../platform/context.tsx";
import { SetupInputs } from "./DeclaredActions.tsx";
import { useConnectionAvailability } from "./LaunchGate.tsx";
import { MachineIcon } from "./MachineLabel.tsx";
import { ConnectionLabel, HarnessMark } from "./HarnessMark.tsx";
import {
  Alert, Button, Checkbox, ChoiceRow, Combobox, Drawer, ErrorText, Field, FieldGroup, Hint, Muted, Segmented, Skeleton, SkeletonBar, TextLink, type ComboboxOption,
} from "./ui.tsx";

const NO_CONNECTIONS: readonly HarnessConnection[] = [];

/**
 * One add-workspace flow: the capable connections (every one that runs now, or just `fixedConnection`), the chosen source and
 * its input, and the request. `projectId` puts the new workspace in that project; omitted, Stage groups it.
 */
export function useWorkspaceAdd({ fixedConnection, projectId }: { fixedConnection?: number; projectId?: number }) {
  const api = useApi();
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const refresh = useInvalidateProjects();
  const { availability } = useConnectionAvailability();
  // Adding asks the harness now: only connections that run now (a broken or offline one can't answer). Teams v1: and
  // that the caller may configure (owner or machine grant); a connection grant permits starting work only.
  const candidates = harnesses.activeList.filter((c) =>
    (fixedConnection === undefined || c.id === fixedConnection) && configuresConnection(c) && availability(c).kind === "runnable");
  const reads = useQueries({
    queries: (harnesses.loaded ? candidates : NO_CONNECTIONS).map((c) => ({
      ...connectionCapabilityOptions(api, c.id),
      enabled: c.configured,
    })),
  });
  const options = candidates.map((c, i) => addConnection(c, { data: reads[i]?.data, error: reads[i]?.error }));
  const [chosenConnection, setChosenConnection] = useState<number | null>(fixedConnection ?? null);
  const [chosenSource, setChosenSource] = useState<string | null>(null);
  const [values, setValues] = useState<SetupValues>({});
  const [confirmed, setConfirmed] = useState(false);
  const key = useRef<RequestKey | null>(null);

  const current = options.find((o) => o.connection.id === chosenConnection) ?? options.find((o) => o.available);
  const sources = current?.available === true ? current.sources : [];
  const source = pickSource(sources, chosenSource);
  const machineOf = (c: HarnessConnection): Pick<Machine, "label" | "color" | "icon" | "formFactor"> => machines.find((m) => m.id === c.machineId) ?? { label: `Machine #${c.machineId}` };
  const connectionName = (c: HarnessConnection) => <ConnectionLabel kind={c.harness} machine={machineOf(c)} label={c.label} />;

  const mutation = useMutation({
    mutationFn: ({ connectionId, body }: { connectionId: number; body: ReturnType<typeof addRequest> }) => api.addWorkspace(connectionId, body),
    // Destinations, project groups, inventories and capabilities: the new row shows everywhere before success does.
    onSuccess: () => refresh(),
  });
  const ready = current?.available === true && canSubmit(source, values, confirmed);

  const reset = () => {
    mutation.reset();
    setValues({});
    setConfirmed(false);
  };
  const chooseConnection = (id: number) => {
    setChosenConnection(id);
    setChosenSource(null);
    reset();
  };
  return {
    harnesses,
    options,
    current,
    sources,
    source,
    values,
    confirmed,
    ready,
    mutation,
    failure: addFailure(mutation.error),
    /** Still reading whether any connection can add. */
    checking: !harnesses.loaded || options.some((o) => o.checking),
    capable: options.some((o) => o.available),
    machineOf,
    connectionName,
    harnessName: current === undefined ? "the harness" : harnesses.kindName(current.connection.harness),
    chooseConnection,
    /** Keeps the chosen harness when it can add workspaces there too. */
    chooseMachine(machineId: number) {
      const able = options.filter((o) => o.available && o.connection.machineId === machineId);
      const next = able.find((o) => o.connection.harness === current?.connection.harness) ?? able[0];
      if (next !== undefined) chooseConnection(next.connection.id);
    },
    chooseSource(id: string) {
      setChosenSource(id);
      reset();
    },
    setValue(id: string, value: string | boolean) {
      setValues((prev) => ({ ...prev, [id]: value }));
      // A changed target needs agreeing to again (the confirmation is per folder).
      setConfirmed(false);
    },
    setConfirmed,
    /** Sends the request. The same input resends the same key, so Check again after an uncertain outcome is safe. */
    submit(onAdded: (result: AddedWorkspace, connection: HarnessConnection) => void) {
      if (!ready || current === undefined || source === undefined || mutation.isPending) return;
      const draft = addRequest(source, values, { requestId: "", projectId, confirmed });
      key.current = nextRequestKey(key.current, requestSignature(current.connection.id, draft), () => mintRequestId());
      const connection = current.connection;
      mutation.mutate({ connectionId: connection.id, body: { ...draft, requestId: key.current.id } }, {
        onSuccess: (result) => onAdded(result, connection),
      });
    },
  };
}

export type WorkspaceAdd = ReturnType<typeof useWorkspaceAdd>;

/** The machines with a connection that runs now; one whose harnesses can't add a workspace says why and can't be picked. */
function machineOptions(add: WorkspaceAdd): ComboboxOption[] {
  return add.options.filter((o, i) => add.options.findIndex((p) => p.connection.machineId === o.connection.machineId) === i).map(({ connection }) => {
    const here = add.options.filter((o) => o.connection.machineId === connection.machineId);
    const machine = add.machineOf(connection);
    const able = here.some((o) => o.available);
    return {
      value: String(connection.machineId), label: machine.label, icon: <MachineIcon look={machine} />,
      marks: here.map((o) => <HarnessMark key={o.connection.id} kind={o.connection.harness} />),
      detail: able ? undefined : here[0]?.reason ?? undefined, disabled: !able,
    };
  });
}

/** The harnesses on the chosen machine. */
function harnessOptions(add: WorkspaceAdd): ComboboxOption[] {
  return add.options.filter((o) => o.connection.machineId === add.current?.connection.machineId).map((o) => {
    const c = o.connection;
    const name = add.harnesses.kindName(c.harness);
    return {
      value: String(c.id), label: name, icon: <HarnessMark kind={c.harness} size={14} label={false} />,
      detail: o.available ? distinctLabel(c.label, name, add.machineOf(c).label) : o.reason ?? undefined, disabled: !o.available,
    };
  });
}

/** Nothing can add a workspace: each connection's reason, and the way to Settings. */
function NoCapableConnection({ add, fixed }: { add: WorkspaceAdd; fixed: boolean }) {
  if (add.options.length === 0) {
    return (
      <Muted>
        No connected harness. Connect one in <TextLink to={MACHINES_PATH} variant="rest">Machines</TextLink>.
      </Muted>
    );
  }
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <p className="text-small">{fixed ? `${add.harnessName} can’t add workspaces from Stage.` : "No harness can add workspaces from Stage yet."}</p>
      <ul className="flex min-w-0 flex-col divide-y divide-line border-y border-line">
        {add.options.map((o) => (
          <li key={o.connection.id} className="flex min-w-0 flex-col gap-0.5 py-2">
            <span className="text-small font-medium">{add.connectionName(o.connection)}</span>
            <Hint className="wrap-anywhere">{o.reason}</Hint>
          </li>
        ))}
      </ul>
      {fixed ? null : (
        <Muted>Check harness setup in <TextLink to={MACHINES_PATH} variant="rest">Machines</TextLink>.</Muted>
      )}
    </div>
  );
}

/**
 * The fields, in order: Machine and Harness (unless fixed), Source (when the harness declares more than one), the source's
 * input, its confirmation, then the request's progress or failure. The caller places the Add and Cancel buttons.
 */
export function AddWorkspaceFields({ add, fixed, nested = false, onRetry }: {
  add: WorkspaceAdd;
  fixed: boolean;
  /** Inside another form: no native required checks (see SetupInputs). */
  nested?: boolean;
  onRetry: () => void;
}) {
  const pending = add.mutation.isPending;
  const source = add.source;
  const control = sourceControl(add.sources);
  const unavailableSources = add.sources.filter((s) => !s.availability.available);
  const failure = add.failure;
  if (!add.capable) {
    if (add.checking) return (
      <Skeleton label="Checking which harnesses can add workspaces" className="flex flex-col gap-2">
        <SkeletonBar className="h-2.5 w-20" />
        <SkeletonBar className="h-control w-full" />
      </Skeleton>
    );
    return <NoCapableConnection add={add} fixed={fixed} />;
  }
  return (
    <div className="flex min-w-0 flex-col gap-3.5">
      {fixed ? null : (
        <div className="grid min-w-0 grid-cols-2 gap-3">
          <Field label="Machine">
            {(id) => (
              <Combobox id={id} listLabel="Machines" autoFocus searchable={false} disabled={pending}
                value={add.current === undefined ? "" : String(add.current.connection.machineId)}
                options={machineOptions(add)} onChange={(next) => add.chooseMachine(Number(next))} />
            )}
          </Field>
          <Field label="Harness">
            {(id) => (
              <Combobox id={id} listLabel="Harnesses" searchable={false} disabled={pending}
                value={add.current === undefined ? "" : String(add.current.connection.id)}
                options={harnessOptions(add)} onChange={(next) => add.chooseConnection(Number(next))} />
            )}
          </Field>
        </div>
      )}
      {control === "segmented" ? (
        // Phone: harness labels run long, so the joined buttons become the dropdown below rather than clip.
        <FieldGroup label="Source" start disabled={pending} className="max-md:hidden">
          <Segmented label="Source" value={source?.id ?? ""} onChange={add.chooseSource}
            options={add.sources.map((s) => ({ value: s.id, label: s.label, disabled: !s.availability.available }))} />
        </FieldGroup>
      ) : null}
      {control === "hidden" ? null : (
        <Field label="Source" className={control === "segmented" ? "md:hidden" : ""}>
          {(id) => (
            <Combobox id={id} listLabel="Sources" disabled={pending} value={source?.id ?? ""} onChange={add.chooseSource}
              options={add.sources.map((s) => ({
                value: s.id, label: s.label, disabled: !s.availability.available,
                detail: s.availability.available ? undefined : s.availability.reason,
              }))} />
          )}
        </Field>
      )}
      {source?.help || (control === "segmented" && unavailableSources.length > 0) ? (
        <div className="-mt-2 flex min-w-0 flex-col gap-1">
          {source?.help ? <Hint className="wrap-anywhere">{source.help}</Hint> : null}
          {control === "segmented" ? unavailableSources.map((s) => (
            <Hint key={s.id} className="wrap-anywhere max-md:hidden">{s.label}: {s.availability.reason || "Unavailable."}</Hint>
          )) : null}
        </div>
      ) : null}
      <SetupInputs fields={sourceFields(source)} values={add.values} disabled={pending} nativeRequired={!nested}
        connectionId={add.current?.connection.id} onChange={add.setValue} />
      {source?.confirm ? (
        <ChoiceRow control={<Checkbox disabled={pending} checked={add.confirmed}
          onChange={(e) => add.setConfirmed(e.target.checked)} />}>
          <span className="wrap-anywhere">{source.confirm}</span>
        </ChoiceRow>
      ) : null}
      <div role="status" className="empty:hidden">
        {pending ? <Hint>Adding in {add.harnessName}… This can take a few minutes.</Hint> : null}
      </div>
      {failure === null || pending ? null : failure.kind === "error" ? <ErrorText error={add.mutation.error} /> : (
        <Alert actions={<Button small onClick={onRetry}>{failure.kind === "uncertain" ? "Check again" : "Try again"}</Button>}>
          {failure.kind === "uncertain"
            ? <>{add.harnessName} didn’t confirm the result. Check again to retry the same request; it won’t add a second workspace.</>
            : <>The workspace was added but not moved into this project. Try again to finish.</>}
          {failure.message ? <span className="mt-1 block text-muted wrap-anywhere">{failure.message}</span> : null}
        </Alert>
      )}
    </div>
  );
}

/**
 * The drawer. `onAdded` hears each success; a caller that shows its own success view passes it as `done`, which
 * replaces the form and footer (otherwise the caller closes the drawer).
 */
export function AddWorkspaceDrawer({ projectId, onClose, onAdded, done = null }: {
  projectId?: number;
  onClose: () => void;
  onAdded: (result: AddedWorkspace, connectionName: ReactNode) => void;
  done?: { body: ReactNode; footer: ReactNode } | null;
}) {
  const add = useWorkspaceAdd(projectId === undefined ? {} : { projectId });
  const formId = useId();
  const pending = add.mutation.isPending;
  const submit = (event?: FormEvent) => {
    event?.preventDefault();
    add.submit((result, connection) => onAdded(result, add.connectionName(connection)));
  };
  return (
    <Drawer title="Add workspace" onClose={pending ? () => {} : onClose}
      footer={done !== null ? done.footer : <>
        {add.capable ? (
          <Button type="submit" form={formId} variant="primary" busy={pending} disabled={!add.ready}>Add workspace</Button>
        ) : null}
        <Button disabled={pending} onClick={onClose}>{add.capable ? "Cancel" : "Close"}</Button>
      </>}>
      {done !== null ? done.body : (
        <form id={formId} onSubmit={submit} className="flex min-w-0 flex-col">
          <AddWorkspaceFields add={add} fixed={false} onRetry={() => submit()} />
        </form>
      )}
    </Drawer>
  );
}

/**
 * The task form's inline panel: the form's connection, fixed. Not a nested form (it sits inside the task form), so
 * Enter in a field adds the workspace here instead of saving the task.
 */
export function AddWorkspacePanel({ connectionId, projectId, onAdded, onClose }: {
  connectionId: number;
  projectId: number | undefined;
  onAdded: (result: AddedWorkspace) => void;
  onClose: () => void;
}) {
  const add = useWorkspaceAdd(projectId === undefined ? { fixedConnection: connectionId } : { fixedConnection: connectionId, projectId });
  const headingId = useId();
  const panel = useRef<HTMLDivElement>(null);
  const pending = add.mutation.isPending;
  // Focus the first control once the capabilities answer (the first field, or Close when the harness can't add).
  const focused = useRef(false);
  useEffect(() => {
    if (focused.current || add.checking) return;
    const first = [...(panel.current?.querySelectorAll<HTMLElement>("input:not(:disabled), button:not(:disabled)") ?? [])]
      .find((el) => el.getClientRects().length > 0);
    if (first === undefined) return;
    first.focus();
    focused.current = true;
  });
  const submit = () => add.submit(onAdded);
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape" && !pending) {
      // Close the panel, not the drawer around it.
      event.preventDefault();
      event.stopPropagation();
      onClose();
      return;
    }
    if (event.key !== "Enter" || !(event.target instanceof HTMLInputElement) || event.target.type === "checkbox") return;
    event.preventDefault();
    event.stopPropagation();
    submit();
  };
  return (
    <div ref={panel} role="group" aria-labelledby={headingId} onKeyDown={onKeyDown}
      className="flex min-w-0 flex-col gap-3 rounded-control border border-line-strong bg-panel p-3">
      <h3 id={headingId} className="text-small font-semibold">Add workspace in {add.harnessName}</h3>
      <AddWorkspaceFields add={add} fixed nested onRetry={submit} />
      <div className="flex flex-wrap gap-2">
        {add.capable ? <Button small variant="primary" busy={pending} disabled={!add.ready} onClick={submit}>Add workspace</Button> : null}
        <Button small disabled={pending} onClick={onClose}>{add.capable ? "Cancel" : "Close"}</Button>
      </div>
    </div>
  );
}
