// Settings > Connections: enrollment keys, reusable keys that join unattended workers from an init script or a
// container's start command (ADR 0034). The panel lists keys with their use and expiry and revokes one; New key opens a
// drawer that creates a key and shows it once with the boot command. Logic: lib/enrollmentKeys.ts. API: docs/api.md
// "Enrollment keys".
import { useId, useState, type FormEvent } from "react";
import { ApiError } from "../api/client.ts";
import { useCreateEnrollmentKey, useEnrollmentKeys, useRevokeEnrollmentKey } from "../api/queries.ts";
import type { EnrollmentKey, NewEnrollmentKey } from "../api/types.ts";
import { KEY_EXPIRIES, KEY_POLICIES, SUGGESTED_EXPIRY, keyBootCommand, keyExpiry, keyInput, keyUsage, type KeyExpiry, type KeyPolicy } from "../lib/enrollmentKeys.ts";
import { dateTime, relativeTime } from "../lib/format.ts";
import { useNow } from "../lib/now.ts";
import { Alert, Button, Chip, CommandBox, ConfirmInline, Drawer, ErrorText, Field, Hint, Input, Muted, QueryState, Row, RowList, Segmented, SubHeading } from "./ui.tsx";

/** The enrollment keys panel; place inside the 14px-gap column under the machines. */
export function EnrollmentKeysPanel() {
  const list = useEnrollmentKeys();
  const [creating, setCreating] = useState(false);
  const now = useNow(60_000);
  return (
    <section aria-label="Enrollment keys" className="page-panel min-w-0 overflow-clip rounded-panel border border-line bg-surface">
      <div className="flex flex-col gap-1 border-b border-line bg-panel px-3 py-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <h2 className="min-w-0 flex-1 text-body font-semibold text-fg">Enrollment keys</h2>
          <Button small variant="ghost" onClick={() => setCreating(true)}>
            New key
          </Button>
        </div>
        <Hint>Join machines without a pairing link: an init script or a container&apos;s start command runs one join command on every boot.</Hint>
      </div>
      <QueryState isPending={list.isPending} error={list.error} hasData={list.data !== undefined}>
        {list.keys.length === 0 ? (
          <Muted className="block px-3 py-2">No enrollment keys.</Muted>
        ) : (
          <RowList label="Enrollment keys">
            {list.keys.map((k) => (
              <KeyRow key={k.id} enrollmentKey={k} now={now} />
            ))}
          </RowList>
        )}
      </QueryState>
      {creating ? <NewKeyDrawer onClose={() => setCreating(false)} /> : null}
    </section>
  );
}

function KeyRow({ enrollmentKey: k, now }: { enrollmentKey: EnrollmentKey; now: number }) {
  const [confirming, setConfirming] = useState(false);
  const revoke = useRevokeEnrollmentKey();
  const expiry = keyExpiry(k, now);
  const name = k.label === "" ? `Key #${k.id}` : k.label;
  const policy = KEY_POLICIES.find((p) => p.value === (k.updatePolicy === "" ? "default" : k.updatePolicy))?.label ?? "Default";
  return (
    <Row>
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <div className="min-w-0 flex-[1_1_14rem]">
            <p className="flex flex-wrap items-center gap-x-2 text-ui font-medium wrap-anywhere">
              {name}
              {expiry.usable ? null : <Chip tone="idle">expired</Chip>}
            </p>
            <Hint className="wrap-anywhere">
              <span className="tabular">{keyUsage(k)}</span> · <span title={k.expiresAt === null ? undefined : dateTime(k.expiresAt)}>{expiry.text}</span> · updates {policy.toLowerCase()}
              {k.lastUsedAt === null ? " · never used" : ` · last used ${relativeTime(k.lastUsedAt, now)}`}
            </Hint>
          </div>
          <Button small variant="danger" disabled={confirming} aria-label={`Revoke ${name}`} onClick={() => { revoke.reset(); setConfirming(true); }}>
            Revoke
          </Button>
        </div>
        {confirming ? (
          <ConfirmInline danger confirmLabel="Revoke key" busy={revoke.isPending} error={revoke.error} onConfirm={() => revoke.mutate(k.id)} onCancel={() => setConfirming(false)}>
            <p className="font-medium">Revoke {name}?</p>
            <p className="mt-1">It stops joining machines. Machines it already joined keep running with their own tokens.</p>
          </ConfirmInline>
        ) : null}
      </div>
    </Row>
  );
}

/** New key: name, expiry, machine limit and update policy, then the key (shown once) and the boot command. */
function NewKeyDrawer({ onClose }: { onClose: () => void }) {
  const [created, setCreated] = useState<NewEnrollmentKey | null>(null);
  const formId = useId();
  return (
    <Drawer
      title="New enrollment key"
      onClose={onClose}
      footer={
        created === null ? (
          <>
            <Button variant="primary" type="submit" form={formId}>
              Create key
            </Button>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
          </>
        ) : (
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        )
      }
    >
      {created === null ? <KeyForm id={formId} onCreated={setCreated} /> : <CreatedKey created={created} />}
    </Drawer>
  );
}

function KeyForm({ id, onCreated }: { id: string; onCreated: (k: NewEnrollmentKey) => void }) {
  const create = useCreateEnrollmentKey();
  const [label, setLabel] = useState("");
  const [expiry, setExpiry] = useState<KeyExpiry>(SUGGESTED_EXPIRY);
  const [maxUses, setMaxUses] = useState("");
  const [policy, setPolicy] = useState<KeyPolicy>("default");
  const [invalid, setInvalid] = useState<string | null>(null);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (create.isPending) return;
    const input = keyInput({ label, expiry, maxUses, policy });
    if (typeof input === "string") {
      setInvalid(input);
      return;
    }
    setInvalid(null);
    create.mutate(input, { onSuccess: onCreated });
  };
  const needsPublicURL = create.error instanceof ApiError && create.error.code === "public_url_required";
  return (
    <form id={id} onSubmit={submit} aria-busy={create.isPending} className="flex flex-col gap-4">
      <p className="text-small text-fg">
        A machine joins with the key from a file, on every boot: once joined it changes nothing, and a rebuilt machine with the same identity comes back as
        the same machine. Keep the key secret: anyone with it can add machines.
      </p>
      <Field label="Name" hint="Optional. What the key is for.">
        {(fieldId) => (
          <Input id={fieldId} data-autofocus value={label} maxLength={100} placeholder="build fleet" autoComplete="off" spellCheck={false} onChange={(e) => setLabel(e.target.value)} />
        )}
      </Field>
      <div className="flex flex-col gap-1.5">
        <span className="label-caps">Expires</span>
        <div className="md:self-start">
          <Segmented<KeyExpiry> fill label="Expires" value={expiry} options={KEY_EXPIRIES} onChange={setExpiry} />
        </div>
        <p className="text-meta text-muted">Machines it joined keep working after it expires; new machines cannot join.</p>
      </div>
      <Field label="Machines" hint="Optional. How many machines it may add; empty = no limit. Re-joins are free.">
        {(fieldId) => (
          <Input id={fieldId} inputMode="numeric" className="md:max-w-40" value={maxUses} placeholder="no limit" autoComplete="off" onChange={(e) => setMaxUses(e.target.value)} />
        )}
      </Field>
      <div className="flex flex-col gap-1.5">
        <span className="label-caps">Updates</span>
        <div className="md:self-start">
          <Segmented<KeyPolicy> fill label="Update policy for machines it adds" value={policy} options={KEY_POLICIES} onChange={setPolicy} />
        </div>
        <p className="text-meta text-muted">The update policy of the machines it adds. Default notifies. A container&apos;s image is its update path.</p>
      </div>
      {needsPublicURL ? (
        <Alert tone="plain">
          <p className="font-medium">Stage has no public address.</p>
          <p className="mt-1">
            Set <code className="font-mono text-detail">STAGE_PUBLIC_URL</code> to the address machines reach Stage at, restart Stage, then create the key again.
          </p>
        </Alert>
      ) : (
        <ErrorText error={invalid ?? create.error} />
      )}
      {create.isPending ? <Muted>Creating key…</Muted> : null}
    </form>
  );
}

function CreatedKey({ created: k }: { created: NewEnrollmentKey }) {
  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-2" aria-label="Key">
        <SubHeading title="1. Store the key as a secret file" />
        <CommandBox command={k.key} />
        <Hint>
          Shown once. Mount it as a secret (Kubernetes, Docker) or write it with your provisioning, mode 600. The command below reads{" "}
          <code className="font-mono text-detail">{/--key-file (\S+)/.exec(k.command)?.[1] ?? "the key file"}</code>.
        </Hint>
      </section>
      <section className="flex flex-col gap-2" aria-label="Install">
        <SubHeading title="2. Install Stage Worker in the image or on the machine" />
        {k.install === "" ? <Hint>Use a Stage Worker build compatible with this server.</Hint> : <CommandBox command={k.install} />}
        <Hint>Use an account without a Stage desktop or server installation.</Hint>
      </section>
      <section className="flex flex-col gap-2" aria-label="Boot command">
        <SubHeading title="3. Join and run on every boot" />
        <CommandBox command={keyBootCommand(k)} />
        <Hint>
          Add <code className="font-mono text-detail">--id</code> with a stable name (a pod name, a cloud instance id) when the machine has no persistent{" "}
          <code className="font-mono text-detail">{k.cli}</code> data directory, so a rebuild rejoins as the same machine.
        </Hint>
      </section>
    </div>
  );
}
