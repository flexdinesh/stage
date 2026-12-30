import { useInfiniteQuery, useMutation, useQueries, useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Navigate } from "react-router";
import type { Account, Invitation } from "../api/types.ts";
import { AccessUnavailable, LoadMore, PAGE_SIZE, nextPage } from "../components/access/AdminParts.tsx";
import { EmailField, FormProblem, formText, useFormAction } from "../components/access/AccessScreens.tsx";
import { OneTimeSecret, type IssuedSecret } from "../components/access/OneTimeSecret.tsx";
import { useAdminScope, useSharedAccount } from "../components/access/SessionContext.ts";
import { Button, Chip, ConfirmDialog, ConfirmInline, EmptyState, Meta, Muted, PageHeader, Panel, QueryState, Row, RowList, TabNav, type ChipTone } from "../components/ui.tsx";
import { adminHome, canOpen } from "../lib/adminAccess.ts";
import { dateTime } from "../lib/format.ts";
import { useApi } from "../platform/context.tsx";
import { NotFoundPage } from "./NotFoundPage.tsx";

const PEOPLE = ["admin", "people"];
const INVITATIONS = ["admin", "invitations"];
const ADMIN_TABS = [
  { to: "/admin/people", label: "People" },
  { to: "/admin/invitations", label: "Invitations" },
];
const INSTANCE_TABS = [{ to: "/admin/teams", label: "Teams" }, ...ADMIN_TABS];

/** Instance administration's frame: Admin before Teams v1, Instance Admin with it. Guards before anything is fetched. */
export function AdminFrame({ title, area = "accounts", children }: { title: string; area?: "accounts" | "teams"; children: ReactNode }) {
  const shared = useSharedAccount();
  const scope = useAdminScope();
  if (shared === null) return <NotFoundPage />;
  const teams = shared.instanceAdmin !== null;
  if (!canOpen(scope, area)) {
    return (
      <AccessUnavailable>
        {teams ? "Only an Instance Admin can open Instance Admin." : "Only a Stage admin can open Admin."}
      </AccessUnavailable>
    );
  }
  const heading = teams ? "Instance Admin" : "Admin";
  return (
    <>
      <PageHeader title={heading} name={`${title} · ${heading}`} tabs={{ label: heading, items: teams ? INSTANCE_TABS : ADMIN_TABS }} />
      <TabNav label={heading} items={teams ? INSTANCE_TABS : ADMIN_TABS} className="mb-4 max-lg:[main[data-sheet]_&]:hidden" />
      <div className="flex flex-col gap-3.5 lg:max-w-[880px]">{children}</div>
    </>
  );
}

/** `/admin`: Teams for an Instance Admin, People before Teams v1. */
export function AdminHomePage() {
  const shared = useSharedAccount();
  const scope = useAdminScope();
  if (shared === null) return <NotFoundPage />;
  if (!canOpen(scope, "accounts")) return <AdminFrame title="Admin">{null}</AdminFrame>;
  return <Navigate to={adminHome(scope)} replace />;
}

type PersonChange = "promote" | "demote" | "disable" | "reset";

const PERSON_CHANGE = {
  promote: { label: "Make admin", description: "They’ll be able to manage people, roles, and invitations." },
  demote: { label: "Make member", description: "They’ll keep access to shared work and lose access to Admin." },
  disable: { label: "Disable access", description: "Their sessions and agent credential will be revoked immediately." },
  reset: { label: "Create reset link", description: "Share the new link privately with this member. Any earlier reset link will stop working." },
};

/** Teams v1: the instance role is Instance Admin, separate from any team role; disabling an account ends it in every team. */
const INSTANCE_CHANGE: typeof PERSON_CHANGE = {
  promote: { label: "Make Instance Admin", description: "They’ll be able to create teams, manage accounts and issue instance invitations. It gives no access to a team’s work." },
  demote: { label: "Remove Instance Admin", description: "They’ll keep their team memberships and lose access to Instance Admin." },
  disable: { label: "Disable account", description: "Their sessions and agent credentials will be revoked immediately, in every team." },
  reset: { label: "Create reset link", description: "Share the new link privately with this person. Any earlier reset link will stop working." },
};

function PersonRow({ person, lastAdmin, current, onReset }: {
  person: Account;
  lastAdmin: boolean;
  current: boolean;
  onReset: (secret: IssuedSecret) => void;
}) {
  const api = useApi();
  const qc = useQueryClient();
  const shared = useSharedAccount();
  const legacy = shared?.instanceAdmin === null;
  const text = legacy ? PERSON_CHANGE : INSTANCE_CHANGE;
  const [pending, setPending] = useState<PersonChange | null>(null);
  const change = useMutation({
    mutationFn: async (action: PersonChange) => {
      if (action === "promote") await api.setAccountRole(person.id, "admin");
      else if (action === "demote") await api.setAccountRole(person.id, "member");
      else if (action === "disable") await api.disableAccount(person.id);
      else {
        const link = await api.issueResetLink(person.id);
        onReset({ value: link.url, expiresAt: link.expiresAt, label: "Reset link" });
      }
      setPending(null);
      if (current && action === "disable") shared?.sessionChanged();
      else if (current) shared?.refresh();
      await qc.invalidateQueries({ queryKey: PEOPLE });
    },
  });
  const roleAction = person.role === "admin" ? "demote" : "promote";
  function ask(action: PersonChange) {
    change.reset();
    setPending(action);
  }
  function cancel() {
    change.reset();
    setPending(null);
  }
  return (
    <Row className="flex flex-col gap-2">
      <div className="flex flex-col gap-2 md:flex-row md:items-start md:justify-between">
        <div className="min-w-0 flex-1">
          <p className="text-small font-medium [overflow-wrap:anywhere]">{person.displayName}{current ? <span className="text-muted"> (you)</span> : null}</p>
          <p className="text-small text-muted [overflow-wrap:anywhere]">{person.email ?? "No email"}</p>
          <div className="mt-1 flex flex-wrap items-center gap-2">
            <Meta>{person.role === "admin" ? legacy ? "Admin" : "Instance Admin" : legacy ? "Member" : "Account"}</Meta>
            <Chip tone={person.status === "active" ? "ok" : "idle"}>{person.status === "active" ? "Active" : "Disabled"}</Chip>
          </div>
        </div>
        {person.status === "active" && (pending === null || pending === "disable") && !lastAdmin ? (
          <div className="flex flex-wrap gap-2 md:justify-end">
            <Button small onClick={() => ask(roleAction)}>{text[roleAction].label}</Button>
            {person.role === "member" ? <Button small onClick={() => ask("reset")}>Create reset link</Button> : null}
            <Button small onClick={() => ask("disable")}>{text.disable.label}</Button>
          </div>
        ) : null}
        {lastAdmin ? <Meta>{legacy ? "Last active admin" : "Last Instance Admin"}</Meta> : null}
      </div>
      {pending === null || pending === "disable" ? null : (
        <ConfirmInline confirmLabel={text[pending].label} onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending} stackActionsOnPhone>
          <span className="[overflow-wrap:anywhere]">{person.email ?? person.displayName}. {text[pending].description}</span>
        </ConfirmInline>
      )}
      {pending === "disable" ? (
        <ConfirmDialog title={`${text.disable.label}?`} subject={<span className="min-w-0 font-medium">{person.email ?? person.displayName}</span>}
          confirmLabel={text.disable.label} onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending}>
          <p>{text.disable.description}</p>
          <FormProblem error={change.error} />
        </ConfirmDialog>
      ) : <FormProblem error={change.error} />}
    </Row>
  );
}

function People() {
  const api = useApi();
  const shared = useSharedAccount();
  const [secret, setSecret] = useState<IssuedSecret | null>(null);
  const accounts = useInfiniteQuery({
    queryKey: PEOPLE,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => api.accounts(PAGE_SIZE, pageParam),
    getNextPageParam: nextPage,
  });
  const people = accounts.data?.pages.flat() ?? [];
  const activeAdmins = people.filter((person) => person.role === "admin" && person.status === "active");
  const lastAdmin = accounts.hasNextPage ? undefined : activeAdmins.length === 1 ? activeAdmins[0]?.id : undefined;
  return (
    <>
      <OneTimeSecret secret={secret} onClear={() => setSecret(null)}
        hint="Share this single-use link privately with the member." />
      <Panel title="People" flush>
        <QueryState isPending={accounts.isPending} error={accounts.error} hasData={accounts.data !== undefined}>
          {people.length === 0 ? <EmptyState inset>No accounts yet.</EmptyState> : (
            <RowList>
              {people.map((person) => <PersonRow key={person.id} person={person} lastAdmin={lastAdmin === person.id}
                current={shared?.account.id === person.id} onReset={setSecret} />)}
            </RowList>
          )}
        </QueryState>
        <LoadMore more={accounts.hasNextPage} pending={accounts.isFetchingNextPage} load={() => void accounts.fetchNextPage()} />
        {accounts.isLoadingError ? <div className="p-3"><Button onClick={() => void accounts.refetch()}>Try again</Button></div> : null}
      </Panel>
    </>
  );
}

const INVITE_STATUS: Record<Invitation["status"], { label: string; tone: ChipTone }> = {
  pending: { label: "Pending", tone: "idle" },
  used: { label: "Used", tone: "ok" },
  revoked: { label: "Revoked", tone: "idle" },
  expired: { label: "Expired", tone: "idle" },
};

function InviteRow({ invite, inviter, onReplace }: { invite: Invitation; inviter: string; onReplace: (secret: IssuedSecret) => void }) {
  const api = useApi();
  const qc = useQueryClient();
  const [pending, setPending] = useState<"replace" | "revoke" | null>(null);
  const change = useMutation({
    mutationFn: async (action: "replace" | "revoke") => {
      if (action === "replace") {
        const link = await api.replaceInvite(invite.id);
        onReplace({ value: link.url, expiresAt: link.expiresAt, label: "Invitation link" });
      } else await api.revokeInvite(invite.id);
      setPending(null);
      await qc.invalidateQueries({ queryKey: INVITATIONS });
    },
  });
  const { tone, label } = INVITE_STATUS[invite.status];
  const [dateLabel, date] = invite.consumedAt !== null ? ["Used", invite.consumedAt]
    : invite.revokedAt !== null ? ["Revoked", invite.revokedAt] : ["Expires", invite.expiresAt];

  function ask(action: "replace" | "revoke") {
    change.reset();
    setPending(action);
  }
  function cancel() {
    change.reset();
    setPending(null);
  }
  return (
    <Row className="flex flex-col gap-2">
      <div className="flex flex-col gap-2 md:flex-row md:items-start md:justify-between">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <p className="min-w-0 text-small font-medium [overflow-wrap:anywhere]">{invite.email ?? "Unknown recipient"}</p>
            <Chip tone={tone}>{label}</Chip>
          </div>
          <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 [overflow-wrap:anywhere]">
            <Meta>Invited {dateTime(invite.createdAt)} by {inviter}</Meta>
            <Meta>{dateLabel} {dateTime(date)}</Meta>
          </div>
        </div>
        {pending !== "replace" && (invite.status === "pending" || invite.status === "expired") ? (
          <div className="flex flex-wrap gap-2 md:justify-end">
            <Button small onClick={() => ask("replace")}>Replace link</Button>
            {invite.status === "pending" ? <Button small onClick={() => ask("revoke")}>Revoke link</Button> : null}
          </div>
        ) : null}
      </div>
      {pending === "replace" ? (
        <ConfirmInline confirmLabel="Replace link" onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending} stackActionsOnPhone>
          The previous link for <span className="[overflow-wrap:anywhere]">{invite.email}</span> will stop working.
        </ConfirmInline>
      ) : null}
      {pending === "revoke" ? (
        <ConfirmDialog title="Revoke this link?" confirmLabel="Revoke link" onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending}>
          <p>The link for {invite.email ?? "this recipient"} will stop working.</p>
          <FormProblem error={change.error} />
        </ConfirmDialog>
      ) : <FormProblem error={change.error} />}
    </Row>
  );
}

function Invitations() {
  const api = useApi();
  const teams = typeof useSharedAccount()?.instanceAdmin === "boolean";
  const qc = useQueryClient();
  const [secret, setSecret] = useState<IssuedSecret | null>(null);
  const invites = useInfiniteQuery({
    queryKey: INVITATIONS,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => api.invitations(PAGE_SIZE, pageParam),
    getNextPageParam: nextPage,
    refetchInterval: 60_000,
  });
  const rows = invites.data?.pages.flat() ?? [];
  const issuerIds = [...new Set(rows.flatMap(({ issuerUserId }) => issuerUserId === null ? [] : [issuerUserId]))];
  const issuers = useQueries({
    queries: issuerIds.map((id) => ({
      queryKey: [...PEOPLE, id],
      queryFn: async () => (await api.accounts(1, id + 1)).find((account) => account.id === id) ?? null,
    })),
  });
  const names = new Map(issuerIds.map((id, i) => [id, issuers[i]?.data?.displayName ?? `User #${id}`]));
  const form = useFormAction(async (fields) => {
    const link = await api.invite(formText(fields, "email"));
    setSecret({ value: link.url, expiresAt: link.expiresAt, label: "Invitation link" });
    await qc.invalidateQueries({ queryKey: INVITATIONS });
  });
  return (
    <>
      <Panel title="Invite someone">
        <div className="flex flex-col gap-3">
          <Muted>
            {teams
              ? "Create a single-use link for someone new. They join the default team as a Member. Team Admins invite people to their own teams."
              : "Create a single-use link to send in a private message or email."}
          </Muted>
          <form onSubmit={form.submit} aria-busy={form.pending} className="flex max-w-md flex-col gap-3">
            <EmailField recipient />
            <FormProblem error={form.error} />
            <div><Button type="submit" variant="primary" busy={form.pending}>Create invitation</Button></div>
          </form>
          <OneTimeSecret secret={secret} onClear={() => setSecret(null)} hint="Copy and share this link with the recipient." />
        </div>
      </Panel>
      <Panel title="Invitations" flush>
        <QueryState isPending={invites.isPending} error={invites.error} hasData={invites.data !== undefined}>
          {rows.length === 0 ? <EmptyState inset>No invitations yet.</EmptyState> : (
            <RowList>
              {rows.map((invite) => <InviteRow key={invite.id} invite={invite}
                inviter={invite.issuerUserId === null ? "installation owner" : names.get(invite.issuerUserId) ?? `User #${invite.issuerUserId}`}
                onReplace={setSecret} />)}
            </RowList>
          )}
        </QueryState>
        <LoadMore more={invites.hasNextPage} pending={invites.isFetchingNextPage} load={() => void invites.fetchNextPage()} />
        {invites.isLoadingError ? <div className="p-3"><Button onClick={() => void invites.refetch()}>Try again</Button></div> : null}
      </Panel>
    </>
  );
}

export function AdminPeoplePage() {
  return <AdminFrame title="People"><People /></AdminFrame>;
}

export function AdminInvitationsPage() {
  return <AdminFrame title="Invitations"><Invitations /></AdminFrame>;
}
