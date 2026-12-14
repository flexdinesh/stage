// Teams v1 machine and connection sharing (#906, docs/api.md "Machine and connection sharing"): one Share drawer per
// resource, opened by its owner from Settings › Connections. Pick the entire team or a member, read what that permits,
// Share; below, everyone with access, this resource's grants removable, a connection's inherited machine grants linked
// to the machine's drawer. Nothing changes until the server confirms; a revocation the server would need a run choice
// for leaves the grants as they are. Logic: lib/sharing.ts.
import { useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { invalidateAccess, useGrantRecipients, useGrants, useRevokeGrant, useShareResource } from "../api/queries.ts";
import type { Grant, GrantRecipient, GrantResourceKind, GrantSubject, Machine } from "../api/types.ts";
import {
  accessRows, hasTeamGrant, recipientOptions, removalPrompt, revokeResult, shareExplanation, shareResult, sharingFailure, subjectName, type AccessRow,
} from "../lib/sharing.ts";
import { useActiveTeam } from "./access/SessionContext.ts";
import { MachineName } from "./MachineLabel.tsx";
import { Alert, Button, Combobox, ConfirmInline, Drawer, ErrorText, Field, Hint, Meta, Muted, QueryState, Row, RowList, Segmented, SubHeading, TextButton } from "./ui.tsx";

/** What a Share drawer shares: the machine, or one of its connections. */
export type ShareTarget = { kind: "machine" } | { kind: "connection"; id: number; name: string };

type Who = "team" | "member";

export function ShareDrawer({ machine, target, onClose, onOpenMachine }: {
  machine: Machine;
  target: ShareTarget;
  onClose: () => void;
  /** Switch this drawer to the machine's sharing (from an inherited row). */
  onOpenMachine: () => void;
}) {
  const destination = target.kind === "machine" ? machine.label : `${target.name} on ${machine.label}`;
  const team = useActiveTeam()?.team.name ?? null;
  return (
    <Drawer
      title={`Share ${destination}`}
      heading={target.kind === "machine" ? <>Share <MachineName name={machine.label} /></> : <>Share {target.name} on <MachineName name={machine.label} /></>}
      onClose={onClose}
    >
      {/* Keyed: switching between the machine and a connection starts clean (no stale selection or result). */}
      <ShareBody key={target.kind === "machine" ? "machine" : `connection:${target.id}`} machine={machine} target={target} destination={destination} team={team}
        onOpenMachine={onOpenMachine} />
    </Drawer>
  );
}

const NO_GRANTS: Grant[] = [];
const NO_RECIPIENTS: GrantRecipient[] = [];

function ShareBody({ machine, target, destination, team, onOpenMachine }: {
  machine: Machine;
  target: ShareTarget;
  destination: string;
  team: string | null;
  onOpenMachine: () => void;
}) {
  const kind: GrantResourceKind = target.kind;
  const id = target.kind === "machine" ? machine.id : target.id;
  const own = useGrants(kind, id);
  // A connection also lists what it inherits from its machine.
  const inherited = useGrants("machine", machine.id, kind === "connection");
  const recipients = useGrantRecipients(kind, id);
  const qc = useQueryClient();
  const [announcement, setAnnouncement] = useState("");
  const grants = own.data?.grants ?? NO_GRANTS;
  const machineGrants = kind === "connection" ? (inherited.data?.grants ?? NO_GRANTS) : NO_GRANTS;
  const names = new Map((recipients.data?.recipients ?? NO_RECIPIENTS).map((r) => [r.userId, r.displayName]));
  for (const g of [...grants, ...machineGrants]) if (g.subject.kind === "member") names.set(g.subject.userId, subjectName(g.subject));
  const refresh = () => invalidateAccess(qc);
  const pending = own.isPending || (kind === "connection" && inherited.isPending);
  const error = own.error ?? (kind === "connection" ? inherited.error : null);
  const hasData = own.data !== undefined && (kind === "machine" || inherited.data !== undefined);
  return (
    <div className="flex min-w-0 flex-col gap-5">
      <Muted>
        {team === null ? null : <>In <span className="font-medium text-fg">{team}</span>. </>}
        {kind === "machine"
          ? "Sharing a machine lets people use and add connections on it. Only you can share it."
          : "Sharing a connection lets people start work on it only."}
      </Muted>
      <AddAccess kind={kind} id={id} destination={destination} team={team} grants={grants} recipients={recipients} loaded={hasData}
        onDone={setAnnouncement} />
      <p className="sr-only" role="status" aria-live="polite">{announcement}</p>
      {announcement === "" ? null : <p className="text-small text-fg" aria-hidden="true">{announcement}</p>}
      <section className="flex min-w-0 flex-col gap-2" aria-label="Has access">
        <SubHeading title="Has access" />
        {error !== null && !hasData ? (
          <Alert tone="bad" actions={<Button small onClick={() => void refresh()}>Retry</Button>}>Couldn't load who has access. {errorMessage(error)}</Alert>
        ) : (
          <QueryState isPending={pending} error={error} hasData={hasData}>
            <AccessList kind={kind} id={id} destination={destination} grants={grants} machineGrants={machineGrants} names={names}
              onOpenMachine={onOpenMachine} onDone={setAnnouncement} />
          </QueryState>
        )}
      </section>
    </div>
  );
}

const errorMessage = (err: unknown) => (err instanceof Error ? err.message : "");

/** Entire team or a member, what that permits, then Share. */
function AddAccess({ kind, id, destination, team, grants, recipients, loaded, onDone }: {
  kind: GrantResourceKind;
  id: number;
  destination: string;
  team: string | null;
  grants: readonly Grant[];
  recipients: ReturnType<typeof useGrantRecipients>;
  loaded: boolean;
  onDone: (text: string) => void;
}) {
  const share = useShareResource();
  const teamGranted = hasTeamGrant(grants);
  const [who, setWho] = useState<Who>(teamGranted ? "member" : "team");
  const [member, setMember] = useState("");
  const options = recipientOptions(recipients.data?.recipients ?? NO_RECIPIENTS, grants);
  const picked = options.find((r) => String(r.userId) === member);
  const everyone = team === null ? "Everyone in the team" : `Everyone in ${team}`;
  const subject: GrantSubject | null = who === "team" ? (teamGranted ? null : { kind: "team" }) : picked === undefined ? null : { kind: "member", userId: picked.userId };
  const label = who === "team" ? everyone : (picked?.displayName ?? "The member you pick");
  const failure = sharingFailure(share.error);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (subject === null || share.isPending) return;
    share.mutate({ kind, id, subject }, {
      onSuccess: ({ created }) => {
        onDone(shareResult(who === "team" ? "The entire team" : label, created, destination));
        setMember("");
        if (who === "team") setWho("member");
      },
    });
  };
  return (
    <form onSubmit={submit} aria-busy={share.isPending} className="flex min-w-0 flex-col gap-3">
      <div className="md:self-start">
        <Segmented<Who>
          fill
          label="Share with"
          value={who}
          options={[
            { value: "team", label: "Entire team", disabled: teamGranted },
            { value: "member", label: "A member" },
          ]}
          onChange={(next) => {
            share.reset();
            setWho(next);
          }}
        />
      </div>
      {who === "team" && teamGranted ? <Hint>The entire team already has access. Add a member to keep their access if team sharing is removed.</Hint> : null}
      {who === "member" ? (
        recipients.error !== null && recipients.data === undefined ? (
          <Alert tone="bad" actions={<Button small onClick={() => void recipients.refetch()}>Retry</Button>}>Couldn't load team members. {errorMessage(recipients.error)}</Alert>
        ) : (
          <Field label="Member">
            {(fieldId) => (
              <Combobox
                id={fieldId}
                value={member}
                onChange={(v) => {
                  share.reset();
                  setMember(v);
                }}
                options={options.map((r) => ({ value: String(r.userId), label: r.displayName }))}
                placeholder={recipients.isPending ? "Loading members…" : options.length === 0 ? "No one else to add" : "Choose a member"}
                emptyText="No matching member"
                listLabel="Team members"
                disabled={recipients.isPending || options.length === 0}
              />
            )}
          </Field>
        )
      ) : null}
      {who === "member" && recipients.data !== undefined && options.length === 0 ? (
        <Hint>Everyone else in {team ?? "the team"} already has their own grant here, or you are its only member.</Hint>
      ) : null}
      <p className="text-small text-fg">{shareExplanation(kind, label, destination, team)}</p>
      {failure === null ? <ErrorText error={share.error} /> : <Alert tone="bad">{failure.text}</Alert>}
      <div>
        <Button type="submit" variant="primary" busy={share.isPending} disabled={subject === null || !loaded}>Share</Button>
      </div>
    </form>
  );
}

const VIA: Record<AccessRow["via"], string> = { owner: "owner", direct: "", machine: "from machine" };

/** Everyone with access, sources together; direct rows remove, inherited rows link to the machine. */
function AccessList({ kind, id, destination, grants, machineGrants, names, onOpenMachine, onDone }: {
  kind: GrantResourceKind;
  id: number;
  destination: string;
  grants: readonly Grant[];
  machineGrants: readonly Grant[];
  names: ReadonlyMap<number, string>;
  onOpenMachine: () => void;
  onDone: (text: string) => void;
}) {
  const rows = accessRows(kind, grants, machineGrants);
  const revoke = useRevokeGrant();
  const [removing, setRemoving] = useState<number | null>(null);
  const failure = sharingFailure(revoke.error);
  const onlyOwner = rows.length === 1;
  return (
    <>
      {onlyOwner ? <Hint>Private: only you can use {kind === "machine" ? "it and its connections" : "it"}.</Hint> : null}
      <RowList label={`Who has access to ${destination}`} className="border-y border-line">
        {rows.map((row) => {
          const grant = row.grant;
          const confirming = grant !== null && removing === grant.id;
          const where = row.via === "direct" ? (kind === "machine" ? "machine" : "this connection") : VIA[row.via];
          return (
            <Row key={row.key} className="flex flex-col gap-2">
              <div className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 md:min-h-control">
                <span className="min-w-0 flex-1 basis-40">
                  <span className="block text-ui font-medium wrap-anywhere">{row.who}</span>
                  <Meta className="wrap-anywhere">
                    {[where, row.legacy ? "carried over" : null, row.overlap].filter((p) => p !== null && p !== "").join(" · ")}
                  </Meta>
                </span>
                {row.via === "machine" ? (
                  <TextButton className="min-h-11 text-small text-muted md:min-h-control" onClick={onOpenMachine}>Machine sharing</TextButton>
                ) : grant !== null && !confirming ? (
                  <Button small variant="ghost" className="max-md:h-11" aria-label={`Remove access for ${row.who}`} disabled={revoke.isPending}
                    onClick={() => {
                      revoke.reset();
                      setRemoving(grant.id);
                    }}>
                    Remove access
                  </Button>
                ) : null}
              </div>
              {confirming && grant !== null ? (
                <ConfirmInline
                  danger
                  stackActionsOnPhone
                  confirmLabel="Remove access"
                  busy={revoke.isPending}
                  error={failure === null ? revoke.error : null}
                  onCancel={() => setRemoving(null)}
                  onConfirm={() => revoke.mutate({ kind, id, grantId: grant.id }, {
                    onSuccess: ({ accessLoss }) => {
                      setRemoving(null);
                      onDone(revokeResult(accessLoss, names, destination));
                    },
                  })}
                >
                  {removalPrompt(kind, grant, grants, machineGrants, destination).map((line, i) => (
                    <p key={i} className={i === 0 ? "font-medium" : "mt-1"}>{line}</p>
                  ))}
                </ConfirmInline>
              ) : null}
            </Row>
          );
        })}
      </RowList>
      {failure === null ? null : (
        <Alert tone="need" actions={<Button small onClick={() => {
          revoke.reset();
          setRemoving(null);
        }}>Dismiss</Button>}>{failure.text}</Alert>
      )}
    </>
  );
}
