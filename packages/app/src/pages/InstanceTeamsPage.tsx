// Instance Admin teams (Teams v1): create teams and invite each team's first Team Admin. Instance authority reads team
// names and activation only, never a team's people or work; once a team has a member, its Team Admins take over.
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import type { TeamSummary } from "../api/types.ts";
import { LoadMore, PAGE_SIZE, TeamInviteRow, issuedInvite, nextPage } from "../components/access/AdminParts.tsx";
import { EmailField, FormProblem, formText, useFormAction } from "../components/access/AccessScreens.tsx";
import { OneTimeSecret, type IssuedSecret } from "../components/access/OneTimeSecret.tsx";
import { IconBack } from "../components/icons.tsx";
import { Button, Chip, EmptyState, Field, Input, Meta, Muted, Panel, QueryState, RowList, SkeletonRows, rowButtonClass, cx } from "../components/ui.tsx";
import { changeFailure } from "../lib/adminAccess.ts";
import { dateTime } from "../lib/format.ts";
import { useApi } from "../platform/context.tsx";
import { AdminFrame } from "./AdminPage.tsx";

const TEAMS = ["instance", "teams"];
const teamKey = (id: number) => ["instance", "teams", id];
const firstAdminKey = (id: number) => ["instance", "teams", id, "first-admin"];

function TeamStatus({ team }: { team: TeamSummary }) {
  return team.activated ? <Chip tone="ok">Active</Chip> : <Chip tone="need">Awaiting first Team Admin</Chip>;
}

function CreateTeam() {
  const api = useApi();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const form = useFormAction(async (fields) => {
    const team = await api.createTeam(formText(fields, "name"));
    await qc.invalidateQueries({ queryKey: TEAMS, exact: true });
    void navigate(`/admin/teams/${team.id}`);
  });
  return (
    <Panel title="Create a team">
      <div className="flex flex-col gap-3">
        <Muted>Creating a team gives you no access to it. Next, invite its first Team Admin.</Muted>
        <form onSubmit={form.submit} aria-busy={form.pending} className="flex max-w-md flex-col gap-3">
          <Field label="Team name">
            {(id) => <Input id={id} name="name" type="text" autoComplete="off" maxLength={100} required />}
          </Field>
          <FormProblem error={form.error} />
          <div><Button type="submit" variant="primary" busy={form.pending}>Create team</Button></div>
        </form>
      </div>
    </Panel>
  );
}

function TeamsList() {
  const api = useApi();
  const teams = useInfiniteQuery({
    queryKey: TEAMS,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => api.adminTeams(PAGE_SIZE, pageParam),
    getNextPageParam: nextPage,
  });
  const rows = teams.data?.pages.flat() ?? [];
  return (
    <Panel title="Teams" flush>
      <QueryState isPending={teams.isPending} error={teams.error} hasData={teams.data !== undefined}>
        {rows.length === 0 ? <EmptyState inset>No teams yet.</EmptyState> : (
          <RowList label="Teams">
            {rows.map((team) => (
              <li key={team.id} className="border-b border-line last:border-b-0">
                <Link to={`/admin/teams/${team.id}`} className={cx(rowButtonClass(), "flex-wrap gap-x-3 gap-y-1 focus-visible:relative focus-visible:z-10")}>
                  <span className="min-w-0 flex-1 text-small font-medium [overflow-wrap:anywhere]">{team.name}</span>
                  <TeamStatus team={team} />
                  <Meta>Created {dateTime(team.createdAt)}</Meta>
                </Link>
              </li>
            ))}
          </RowList>
        )}
      </QueryState>
      <LoadMore more={teams.hasNextPage} pending={teams.isFetchingNextPage} load={() => void teams.fetchNextPage()} />
      {teams.isLoadingError ? <div className="p-3"><Button onClick={() => void teams.refetch()}>Try again</Button></div> : null}
    </Panel>
  );
}

export function InstanceTeamsPage() {
  return (
    <AdminFrame title="Teams" area="teams">
      <CreateTeam />
      <TeamsList />
    </AdminFrame>
  );
}

/** A not-yet-activated team: the first Team Admin invitation (always Team Admin) and its history. */
function FirstAdmin({ team }: { team: TeamSummary }) {
  const api = useApi();
  const qc = useQueryClient();
  const [secret, setSecret] = useState<IssuedSecret | null>(null);
  const key = firstAdminKey(team.id);
  const invites = useInfiniteQuery({
    queryKey: key,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => api.firstAdminInvitations(team.id, PAGE_SIZE, pageParam),
    getNextPageParam: nextPage,
    refetchInterval: 60_000,
  });
  const rows = invites.data?.pages.flat() ?? [];
  // Activation (someone accepted) closes these routes: refresh the team so the page says so.
  const changed = async () => {
    await qc.invalidateQueries({ queryKey: key });
    await qc.invalidateQueries({ queryKey: teamKey(team.id), exact: true });
  };
  const form = useFormAction(async (fields) => {
    try {
      setSecret(issuedInvite(await api.inviteFirstAdmin(team.id, formText(fields, "email"))));
    } catch (error) {
      if (changeFailure(error) !== null) await changed();
      throw error;
    }
    await changed();
  });
  return (
    <>
      <Panel title="Invite the first Team Admin">
        <div className="flex flex-col gap-3">
          <Muted>
            They manage {team.name}'s people and invitations once they accept. You can invite yourself; accepting makes you a
            member like anyone else.
          </Muted>
          <form onSubmit={form.submit} aria-busy={form.pending} className="flex max-w-md flex-col gap-3">
            <EmailField recipient />
            <div className="flex flex-col gap-1.5">
              <p className="label-caps">Role</p>
              <p className="text-body">Team Admin</p>
            </div>
            <FormProblem error={form.error} />
            <div><Button type="submit" variant="primary" busy={form.pending}>Create invitation</Button></div>
          </form>
          <OneTimeSecret secret={secret} onClear={() => setSecret(null)} hint={`Share this link privately with the recipient. It makes them Team Admin of ${team.name}.`} />
        </div>
      </Panel>
      <Panel title="Invitations" flush>
        <QueryState isPending={invites.isPending} error={invites.error} hasData={invites.data !== undefined}>
          {rows.length === 0 ? <EmptyState inset>No invitations yet.</EmptyState> : (
            <RowList label={`${team.name} first Team Admin invitations`}>
              {rows.map((invite) => <TeamInviteRow key={invite.id} invite={invite} onIssued={setSecret} changed={changed}
                replace={() => api.replaceFirstAdminInvite(team.id, invite.id)} revoke={() => api.revokeFirstAdminInvite(team.id, invite.id)} />)}
            </RowList>
          )}
        </QueryState>
        <LoadMore more={invites.hasNextPage} pending={invites.isFetchingNextPage} load={() => void invites.fetchNextPage()} />
        {invites.isLoadingError ? <div className="p-3"><Button onClick={() => void invites.refetch()}>Try again</Button></div> : null}
      </Panel>
    </>
  );
}

function TeamDetail({ id }: { id: number }) {
  const api = useApi();
  // Teams list newest first by ID: the page before `id + 1` starts with this team, if it exists.
  const team = useQuery({ queryKey: teamKey(id), queryFn: async () => (await api.adminTeams(1, id + 1)).find((t) => t.id === id) ?? null });
  return (
    <>
      <Link to="/admin/teams" className="hit-y inline-flex items-center gap-1 self-start text-small text-muted transition-colors duration-150 hover:text-fg">
        <IconBack size={14} /> All teams
      </Link>
      <QueryState isPending={team.isPending} error={team.error} hasData={team.data !== undefined} skeleton={<SkeletonRows />}>
        {team.data == null ? <EmptyState>This team does not exist.</EmptyState> : (
          <>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h2 className="min-w-0 text-title font-semibold [overflow-wrap:anywhere]">{team.data.name}</h2>
              <TeamStatus team={team.data} />
              <Meta>Created {dateTime(team.data.createdAt)}</Meta>
            </div>
            {team.data.activated ? (
              <Panel>
                <Muted>
                  {team.data.name} has members. Its Team Admins manage its people and invitations. Instance Admin gives no access
                  to its work or its member list.
                </Muted>
              </Panel>
            ) : <FirstAdmin key={team.data.id} team={team.data} />}
          </>
        )}
      </QueryState>
    </>
  );
}

export function InstanceTeamPage() {
  const { teamId } = useParams();
  const id = Number(teamId);
  return (
    <AdminFrame title="Team" area="teams">
      {Number.isSafeInteger(id) && id > 0 ? <TeamDetail id={id} /> : <EmptyState>This team does not exist.</EmptyState>}
    </AdminFrame>
  );
}
