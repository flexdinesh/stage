// Team administration (Teams v1): the active team's people and invitations, for its Team Admins only. Every read and
// change names the team in its path; account-wide controls (reset, disable) stay under Instance Admin.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import type { TeamMember, TeamMembership, TeamRole } from "../api/types.ts";
import { AccessUnavailable, FocusedNotice, LoadMore, PAGE_SIZE, TeamInviteRow, issuedInvite, nextPage } from "../components/access/AdminParts.tsx";
import { EmailField, FormProblem, formText, useFormAction } from "../components/access/AccessScreens.tsx";
import { OneTimeSecret, type IssuedSecret } from "../components/access/OneTimeSecret.tsx";
import { useActiveTeam, useAdminScope, useSharedAccount } from "../components/access/SessionContext.ts";
import { Button, Chip, ConfirmDialog, ConfirmInline, EmptyState, FieldGroup, Meta, Muted, PageHeader, Panel, QueryState, Row, RowList, Segmented, TabNav } from "../components/ui.tsx";
import { canOpen, changeFailure, lastAdminText } from "../lib/adminAccess.ts";
import { TEAM_ROLE_LABEL } from "../lib/invitation.ts";
import { useApi } from "../platform/context.tsx";
import { NotFoundPage } from "./NotFoundPage.tsx";

const TEAM_TABS = [
  { to: "/team/people", label: "People" },
  { to: "/team/invitations", label: "Invitations" },
];

const membersKey = (teamId: number) => ["team", teamId, "members"];
const invitationsKey = (teamId: number) => ["team", teamId, "invitations"];

/** Guards before anything is fetched: only a Team Admin of this tab's team gets past it. */
function TeamAdmin({ title, children }: { title: string; children: (team: TeamMembership) => ReactNode }) {
  const shared = useSharedAccount();
  const active = useActiveTeam();
  const scope = useAdminScope();
  if (shared === null) return <NotFoundPage />;
  if (active === null || !canOpen(scope, "team")) {
    return <AccessUnavailable>Only a Team Admin of this team can manage its people and invitations.</AccessUnavailable>;
  }
  return (
    <>
      <PageHeader title="Team" tabs={{ label: "Team", items: TEAM_TABS }} name={`${title} · ${active.team.name}`} subtitle={active.team.name} />
      <TabNav label="Team" items={TEAM_TABS} className="mb-4 max-lg:hidden" />
      {/* Keyed by the entered team: nothing of a previous team's view, its issued links or pending changes survives. */}
      <div key={active.generation} className="flex flex-col gap-3.5 lg:max-w-[880px]">{children(active.team)}</div>
    </>
  );
}

type MemberChange = "promote" | "demote" | "remove";

function changeText(change: MemberChange, member: TeamMember, team: TeamMembership, self: boolean): string {
  const who = self ? "You" : member.displayName;
  switch (change) {
    case "promote":
      return `${member.displayName} will be able to manage ${team.name}'s people and invitations.`;
    case "demote":
      return self
        ? `You'll stay in ${team.name} as a Member and lose access to this page right away.`
        : `${who} will stay in ${team.name} as a Member and can no longer manage its people or invitations.`;
    default:
      return self
        ? `You'll lose access to ${team.name} right away. Your account and your other teams are kept.`
        : `${who} will lose access to ${team.name} right away. Their account and other team memberships are kept.`;
  }
}

const CHANGE_LABEL: Record<MemberChange, string> = { promote: "Make Team Admin", demote: "Make Member", remove: "Remove from team" };

function MemberRow({ member, team, self, onlyAdmin }: { member: TeamMember; team: TeamMembership; self: boolean; onlyAdmin: boolean }) {
  const api = useApi();
  const qc = useQueryClient();
  const shared = useSharedAccount();
  const [pending, setPending] = useState<MemberChange | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const refresh = () => qc.invalidateQueries({ queryKey: membersKey(team.id) });
  const change = useMutation({
    mutationFn: async (action: MemberChange) => {
      try {
        if (action === "remove") await api.removeMember(team.id, member.userId);
        else await api.setMemberRole(team.id, member.userId, action === "promote" ? "admin" : "member");
      } catch (error) {
        const failure = changeFailure(error);
        if (failure === null) throw error;
        setPending(null);
        if (failure === "last_admin") setNotice(lastAdminText(team.name));
        // This account no longer administers the team: recheck access, which retires this page.
        if (failure === "forbidden") shared?.refresh();
        await refresh();
        return;
      }
      setPending(null);
      // A change to your own membership changes what this view may do: recheck it now.
      if (self) shared?.refresh();
      await refresh();
    },
  });
  const roleChange: MemberChange = member.role === "admin" ? "demote" : "promote";
  function ask(action: MemberChange) {
    change.reset();
    setNotice(null);
    setPending(action);
  }
  // Giving up your own role or anyone's membership takes access away at once.
  const destructive = pending === "remove" || (self && pending === "demote");
  function cancel() {
    change.reset();
    setPending(null);
  }
  return (
    <Row className="flex flex-col gap-2">
      <div className="flex flex-col gap-2 md:flex-row md:items-start md:justify-between">
        <div className="min-w-0 flex-1">
          <p className="text-small font-medium [overflow-wrap:anywhere]">{member.displayName}{self ? <span className="text-muted"> (you)</span> : null}</p>
          <p className="text-small text-muted [overflow-wrap:anywhere]">{member.email}</p>
          <div className="mt-1 flex flex-wrap items-center gap-2">
            <Meta>{TEAM_ROLE_LABEL[member.role]}</Meta>
            {member.accountStatus === "active" ? null : <Chip tone="idle">Account disabled</Chip>}
          </div>
        </div>
        {onlyAdmin ? <Meta>Only Team Admin</Meta> : null}
        {(pending === null || destructive) && !onlyAdmin ? (
          <div className="flex flex-wrap gap-2 md:justify-end">
            <Button small onClick={() => ask(roleChange)}>{CHANGE_LABEL[roleChange]}</Button>
            <Button small onClick={() => ask("remove")}>{self ? "Leave team" : "Remove from team"}</Button>
          </div>
        ) : null}
      </div>
      {pending === null ? null : destructive ? (
        <ConfirmDialog title={pending === "demote" ? "Make yourself a Member?" : self ? `Leave ${team.name}?` : `Remove ${member.displayName} from ${team.name}?`}
          confirmLabel={pending === "remove" && self ? "Leave team" : CHANGE_LABEL[pending]}
          onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending}>
          <p>{changeText(pending, member, team, self)}</p>
          <FormProblem error={change.error} />
        </ConfirmDialog>
      ) : (
        <ConfirmInline confirmLabel={CHANGE_LABEL[pending]} onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending} stackActionsOnPhone>
          <span className="[overflow-wrap:anywhere]">{changeText(pending, member, team, self)}</span>
        </ConfirmInline>
      )}
      <FocusedNotice text={notice} />
      {destructive ? null : <FormProblem error={change.error} />}
    </Row>
  );
}

function People({ team }: { team: TeamMembership }) {
  const api = useApi();
  const shared = useSharedAccount();
  const members = useQuery({ queryKey: membersKey(team.id), queryFn: () => api.teamMembers(team.id) });
  const rows = members.data ?? [];
  const admins = rows.filter((m) => m.role === "admin" && m.accountStatus === "active");
  const onlyAdmin = admins.length === 1 ? admins[0]?.userId : undefined;
  return (
    <Panel title="People" meta={members.data === undefined ? undefined : String(rows.length)} flush>
      <QueryState isPending={members.isPending} error={members.error} hasData={members.data !== undefined}>
        {rows.length === 0 ? <EmptyState inset>No members yet.</EmptyState> : (
          <RowList label={`${team.name} people`}>
            {rows.map((member) => <MemberRow key={member.userId} member={member} team={team}
              self={shared?.account.id === member.userId} onlyAdmin={onlyAdmin === member.userId} />)}
          </RowList>
        )}
      </QueryState>
      {members.isError ? <div className="p-3"><Button onClick={() => void members.refetch()}>Try again</Button></div> : null}
    </Panel>
  );
}

const ROLE_OPTIONS: readonly { value: TeamRole; label: string }[] = [
  { value: "member", label: TEAM_ROLE_LABEL.member },
  { value: "admin", label: TEAM_ROLE_LABEL.admin },
];

function Invitations({ team }: { team: TeamMembership }) {
  const api = useApi();
  const qc = useQueryClient();
  const [secret, setSecret] = useState<IssuedSecret | null>(null);
  const [role, setRole] = useState<TeamRole>("member");
  const key = invitationsKey(team.id);
  const invites = useInfiniteQuery({
    queryKey: key,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => api.teamInvitations(team.id, PAGE_SIZE, pageParam),
    getNextPageParam: nextPage,
    refetchInterval: 60_000,
  });
  const rows = invites.data?.pages.flat() ?? [];
  const changed = () => qc.invalidateQueries({ queryKey: key });
  const form = useFormAction(async (fields) => {
    const link = await api.inviteTeamMember(team.id, formText(fields, "email"), role);
    setSecret(issuedInvite(link));
    setRole("member");
    await changed();
  });
  return (
    <>
      <Panel title="Invite to team">
        <div className="flex flex-col gap-3">
          <Muted>Create a single-use link for {team.name}. Someone new creates an account; someone with an account signs in and accepts.</Muted>
          <form onSubmit={form.submit} aria-busy={form.pending} className="flex max-w-md flex-col gap-3">
            <EmailField recipient />
            <FieldGroup label="Role" start hint={role === "admin" ? "Team Admins manage this team's people and invitations." : "Members work in this team."}>
              <Segmented label="Role" options={ROLE_OPTIONS} value={role} onChange={setRole} />
            </FieldGroup>
            <FormProblem error={form.error} />
            <div><Button type="submit" variant="primary" busy={form.pending}>Create invitation</Button></div>
          </form>
          <OneTimeSecret secret={secret} onClear={() => setSecret(null)} hint={`Share this link privately with the recipient. It joins ${team.name}.`} />
        </div>
      </Panel>
      <Panel title="Invitations" flush>
        <QueryState isPending={invites.isPending} error={invites.error} hasData={invites.data !== undefined}>
          {rows.length === 0 ? <EmptyState inset>No invitations yet.</EmptyState> : (
            <RowList label={`${team.name} invitations`}>
              {rows.map((invite) => <TeamInviteRow key={invite.id} invite={invite} onIssued={setSecret} changed={changed}
                replace={() => api.replaceTeamInvite(team.id, invite.id)} revoke={() => api.revokeTeamInvite(team.id, invite.id)} />)}
            </RowList>
          )}
        </QueryState>
        <LoadMore more={invites.hasNextPage} pending={invites.isFetchingNextPage} load={() => void invites.fetchNextPage()} />
        {invites.isLoadingError ? <div className="p-3"><Button onClick={() => void invites.refetch()}>Try again</Button></div> : null}
      </Panel>
    </>
  );
}

export function TeamPeoplePage() {
  return <TeamAdmin title="People">{(team) => <People team={team} />}</TeamAdmin>;
}

export function TeamInvitationsPage() {
  return <TeamAdmin title="Invitations">{(team) => <Invitations team={team} />}</TeamAdmin>;
}
