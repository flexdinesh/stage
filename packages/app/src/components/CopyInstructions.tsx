// "Copy from a machine" on Agent setup (DESIGN.md "Agent setup"): one of a machine's own instructions files, read before it goes into the
// field as an unsaved change.
import { useId, useState } from "react";
import { ApiError } from "../api/client.ts";
import { useHarnesses, useInstructionsFiles, useMachines } from "../api/queries.ts";
import type { ExistingInstructions, Machine } from "../api/types.ts";
import { machinePath } from "../lib/machinePages.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { HarnessMark } from "./HarnessMark.tsx";
import { MachineIcon, MachineName } from "./MachineLabel.tsx";
import { Button, ChoiceRow, Combobox, ConfirmDialog, Drawer, ErrorText, Field, FieldGroup, Muted, QueryState, Radio, SkeletonRows, TextLink } from "./ui.tsx";

export function CopyInstructions({ current, dirty, onCopy, onClose }: {
  /** The field's text. */
  current: string;
  /** It is not saved, so replacing it asks first. */
  dirty: boolean;
  onCopy: (text: string) => void;
  onClose: () => void;
}) {
  const { machines } = useMachines();
  const own = machines.filter(ownsMachine);
  const [picked, setPicked] = useState<number | null>(null);
  const [path, setPath] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const machine = own.find((m) => m.id === picked) ?? own.find((m) => m.online);
  const read = useInstructionsFiles(machine?.id ?? null);
  const files = read.data?.files ?? [];
  const file = files.find((f) => f.path === path) ?? files[0];
  const text = file === undefined || file.tooLarge ? null : file.text;
  const copy = () => {
    if (text === null) return;
    onCopy(text);
    onClose();
  };
  return (
    <Drawer
      title="Copy from a machine"
      wide
      onClose={onClose}
      footer={
        <>
          <Button className="ml-auto" onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={text === null} onClick={() => (dirty && text !== current ? setAsking(true) : copy())}>Use this text</Button>
        </>
      }
    >
      <div className="flex min-w-0 flex-col gap-4">
        <Field label="Machine">
          {(id) => (
            <Combobox id={id} listLabel="Machines" value={machine === undefined ? "" : String(machine.id)} placeholder="No machine is online"
              options={own.map((m) => ({ value: String(m.id), label: m.label, icon: <MachineIcon look={m} />, disabled: !m.online, ...(m.online ? {} : { detail: "offline" }) }))}
              onChange={(next) => {
                setPicked(Number(next));
                setPath(null);
              }} />
          )}
        </Field>
        {machine === undefined ? null : read.error instanceof ApiError && read.error.code === "operation_unavailable" ? (
          <Muted>Update Stage on that machine to read its files here. <TextLink variant="rest" to={machinePath(machine.id, "settings")}>Update it in Settings</TextLink></Muted>
        ) : read.error !== null ? (
          <div className="flex flex-col items-start gap-2.5">
            <ErrorText error={read.error} />
            <Button busy={read.isFetching} onClick={() => void read.refetch()}>Try again</Button>
          </div>
        ) : (
          <QueryState isPending={read.isPending} error={null} hasData={read.data !== undefined} skeleton={<SkeletonRows rows={2} />}>
            {file === undefined ? <NoFiles machine={machine} /> : <Files files={files} file={file} onPick={setPath} />}
          </QueryState>
        )}
      </div>
      {asking && machine !== undefined && file !== undefined ? (
        <ConfirmDialog title="Replace your unsaved text?" confirmLabel="Replace text" cancelLabel="Keep mine" onConfirm={copy} onCancel={() => setAsking(false)}>
          <p>What you wrote in the shared instructions is not saved. <code className="font-mono text-fg">{file.path}</code> from <MachineName name={machine.label} look={machine} className="align-bottom text-fg" /> takes its place.</p>
        </ConfirmDialog>
      ) : null}
    </Drawer>
  );
}

const NoFiles = ({ machine: m }: { machine: Machine }) => (
  <Muted><MachineName name={m.label} look={m} className="align-bottom text-fg" /> has no instructions files for Claude Code, Codex or OpenCode.</Muted>
);

function Files({ files, file, onPick }: { files: readonly ExistingInstructions[]; file: ExistingInstructions; onPick: (path: string) => void }) {
  const { kindName } = useHarnesses();
  const group = useId();
  const title = useId();
  return (
    <>
      <FieldGroup label="File">
        {files.map((f) => (
          <ChoiceRow key={f.path} control={<Radio name={group} checked={f.path === file.path} onChange={() => onPick(f.path)} />}>
            <span className="flex min-w-0 flex-wrap items-center gap-x-2.5">
              <span className="flex items-center gap-1.5"><HarnessMark kind={f.agent} size={14} label={false} />{kindName(f.agent)}</span>
              <span className="font-mono text-meta wrap-anywhere text-muted">{f.path}</span>
            </span>
          </ChoiceRow>
        ))}
      </FieldGroup>
      <section aria-labelledby={title} className="flex min-w-0 flex-col gap-1.5">
        <h3 id={title} className="label-caps">Its text</h3>
        {file.tooLarge ? <Muted>This file is larger than 64 KiB, too large to share.</Muted> : (
          <pre className="min-w-0 rounded-control border border-line bg-panel px-3 py-2 font-mono text-detail leading-relaxed wrap-anywhere whitespace-pre-wrap">{file.text}</pre>
        )}
      </section>
    </>
  );
}
