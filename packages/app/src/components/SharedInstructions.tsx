// The shared instructions' text on Agent setup (DESIGN.md "Agent setup"): one field, one save for every machine that uses it.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Fragment, useState, type ReactNode } from "react";
import { ApiError } from "../api/client.ts";
import { keys, useMachines, useSharedInstructions } from "../api/queries.ts";
import type { MachineInstructions, SharedInstructions } from "../api/types.ts";
import { afterSave, followSaved, missedReason, saveLabel, unsaved, type InstructionsEdit } from "../lib/instructions.ts";
import { MACHINES_PATH, machinePath } from "../lib/machinePages.ts";
import { useApi } from "../platform/context.tsx";
import { CopyInstructions } from "./CopyInstructions.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { InstructionsSkeleton } from "./PageSkeletons.tsx";
import { UnsavedGuard } from "./UnsavedGuard.tsx";
import { Alert, Button, ErrorText, Hint, Panel, QueryState, StateText, TextLink, Textarea } from "./ui.tsx";

const SHARED = [...keys.instructions, "shared"];

export function SharedInstructionsPanel() {
  const { data, isPending, error } = useSharedInstructions();
  return (
    <QueryState isPending={isPending} error={error} hasData={data !== undefined} skeleton={<InstructionsSkeleton />}>
      {data === undefined ? null : <Editor saved={data} />}
    </QueryState>
  );
}

function Editor({ saved }: { saved: SharedInstructions }) {
  const api = useApi();
  const qc = useQueryClient();
  const [edit, setEdit] = useState<InstructionsEdit>({ base: saved, text: saved.text });
  const [copying, setCopying] = useState(false);
  const following = followSaved(edit, saved);
  if (following !== edit) setEdit(following);
  const dirty = unsaved(edit);
  const save = useMutation({
    mutationFn: async ({ text, over }: { text: string; over: boolean }) => {
      const { revision } = over ? await api.instructions() : edit.base;
      return api.saveInstructions({ text, revision });
    },
    onSuccess: async (now, { text }) => {
      // A read from before the save must not replace its answer.
      await qc.cancelQueries({ queryKey: SHARED });
      setEdit((e) => afterSave(e, text, now));
      qc.setQueryData(SHARED, now);
      void qc.invalidateQueries({ queryKey: [...keys.instructions, "machine"] });
    },
  });
  const load = useMutation({
    mutationFn: api.instructions,
    onSuccess: (now) => {
      setEdit({ base: now, text: now.text });
      qc.setQueryData(SHARED, now);
      save.reset();
    },
  });
  const refused = save.error instanceof ApiError && save.error.code === "instructions_changed";
  const newer = dirty && !save.isPending && (refused || saved.revision > edit.base.revision);
  const submit = () => {
    if (dirty && !newer && !save.isPending) save.mutate({ text: edit.text, over: false });
  };
  const machines = saved.machines;
  return (
    <>
    <form
      aria-label="Shared instructions"
      className="flex flex-col gap-3.5"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
          e.preventDefault();
          submit();
        }
      }}
    >
      <Panel title="Shared instructions" actions={<Button small variant="ghost" className="ghost max-md:h-11" onClick={() => setCopying(true)}>Copy from a machine</Button>}>
        <div className="flex flex-col gap-3">
          <Textarea aria-label="Shared instructions" rows={12} value={edit.text} placeholder="What every agent should know, in Markdown." onChange={(e) => setEdit({ base: edit.base, text: e.target.value })} />
          {newer ? (
            <Alert
              stackActionsOnPhone
              actions={
                <>
                  <Button small className="max-md:h-11" busy={load.isPending} onClick={() => load.mutate()}>Discard mine, load newer</Button>
                  <Button small variant="primary" className="max-md:h-11" onClick={() => save.mutate({ text: edit.text, over: true })}>Save mine</Button>
                </>
              }
            >
              These instructions changed while you edited them. Saving yours replaces that change.
            </Alert>
          ) : refused ? null : <ErrorText error={save.error} />}
          <ErrorText error={load.error} />
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <Button type="submit" variant="primary" busy={save.isPending} disabled={!dirty || newer}>{saveLabel(machines.length)}</Button>
            <span role="status">{save.isSuccess && !dirty ? <StateText tone="ok">saved</StateText> : null}</span>
          </div>
          <Missed machines={machines} />
          <UsedOn machines={machines} />
        </div>
      </Panel>
      <Hint>Claude Code, Codex and OpenCode all get this text. Don’t put passwords or keys in it.</Hint>
    </form>
      {copying ? <CopyInstructions current={edit.text} dirty={dirty} onCopy={(text) => setEdit({ base: edit.base, text })} onClose={() => setCopying(false)} /> : null}
      <UnsavedGuard dirty={dirty} text="What you wrote in the shared instructions is not saved." />
    </>
  );
}

/** A machine's name, leading to its Setup tab where the current team shows that machine. */
function MachineLink({ machine: m }: { machine: MachineInstructions }) {
  const look = useMachines().machines.find((k) => k.id === m.machineId);
  const name = <MachineName name={m.label} look={look} className="align-bottom text-fg" />;
  return look === undefined ? name : <TextLink to={machinePath(m.machineId, "setup")}>{name}</TextLink>;
}

function listed(machines: readonly MachineInstructions[]): ReactNode {
  return machines.map((m, i) => (
    <Fragment key={m.machineId}>{i === 0 ? null : i === machines.length - 1 ? " and " : ", "}<MachineLink machine={m} /></Fragment>
  ));
}

function UsedOn({ machines }: { machines: readonly MachineInstructions[] }) {
  if (machines.length === 0) {
    return <p className="text-small text-muted">No machine uses these yet. Turn them on in a machine’s Setup tab, under <TextLink to={MACHINES_PATH} variant="rest">Machines</TextLink>.</p>;
  }
  const away = machines.filter((m) => m.status === "offline");
  const waiting = machines.filter((m) => m.status === "pending");
  return (
    <p className="text-small text-muted">
      Used on {listed(machines)}.
      {away.length === 0 ? null : <> {listed(away)} {away.length === 1 ? "is offline and updates when it’s back." : "are offline and update when they’re back."}</>}
      {waiting.length === 0 ? null : <> Waiting for {listed(waiting)} to answer.</>}
    </p>
  );
}

function Missed({ machines }: { machines: readonly MachineInstructions[] }) {
  const missed = machines.flatMap((m) => {
    const reason = missedReason(m);
    return reason === null ? [] : [{ m, reason }];
  });
  if (missed.length === 0) return null;
  return (
    <Alert>
      <ul className="flex flex-col gap-1.5">
        {missed.map(({ m, reason }) => <li key={m.machineId} className="wrap-anywhere"><MachineLink machine={m} /> doesn’t have the latest text. {reason}</li>)}
      </ul>
    </Alert>
  );
}
