// Teams v1 screens shown before any team work mounts: choosing a team, no membership, lost access, a link from another
// team. They never fetch work; their only reads are the account and its memberships (docs/adr/0033-teams-v1.md).
import { useEffect, useState, type ReactNode } from "react";
import { Link } from "react-router";
import type { TeamMembership } from "../../api/types.ts";
import type { TeamStep, Teams } from "../../lib/accessState.ts";
import { TEAM_ROLE_LABEL } from "../../lib/invitation.ts";
import { useApi } from "../../platform/context.tsx";
import { IconArrowRight } from "../icons.tsx";
import { Alert, Button, Muted, RowButton, SkeletonRows } from "../ui.tsx";
import { AccessFrame, FormProblem } from "./AccessScreens.tsx";

/** One ruled list of memberships: name, role, and the current team marked in words. */
export function TeamList({ teams, current, onPick, label = "Teams" }: {
  teams: readonly TeamMembership[];
  current?: number | null;
  onPick: (team: TeamMembership) => void;
  label?: string;
}) {
  return (
    <ul aria-label={label} className="flex flex-col border border-line bg-surface">
      {teams.map((team) => {
        const selected = team.id === current;
        return (
          <li key={team.id} className="border-b border-line last:border-b-0">
            <RowButton
              selected={selected}
              aria-current={selected ? "true" : undefined}
              onClick={() => onPick(team)}
              className="gap-3 focus-visible:relative focus-visible:z-10"
            >
              <span className="min-w-0 flex-1 truncate text-body font-medium">{team.name}</span>
              {selected ? <span className="shrink-0 font-mono text-meta text-fg">current</span> : null}
              <span className="shrink-0 text-right font-mono text-meta text-muted">{TEAM_ROLE_LABEL[team.role]}</span>
            </RowButton>
          </li>
        );
      })}
    </ul>
  );
}

function AccountActions({ instanceAdmin, onSignOut, signingOut }: { instanceAdmin: boolean; onSignOut: () => void; signingOut: boolean }) {
  return (
    <div className="mt-2 flex flex-col gap-3 border-t border-line pt-4">
      {instanceAdmin ? (
        <Muted>
          <span className="font-mono text-meta text-fg">Instance Admin</span>{" "}
          You can create teams and invite their first Team Admins. It gives no access to a team's work.
        </Muted>
      ) : null}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-small">
        <Link to="/settings/account" className="inline-flex items-center gap-1 underline-offset-4 hover:underline">
          Account <IconArrowRight size={12} />
        </Link>
        {instanceAdmin ? (
          <Link to="/admin/teams" className="inline-flex items-center gap-1 underline-offset-4 hover:underline">
            Instance Admin <IconArrowRight size={12} />
          </Link>
        ) : null}
        <Button small variant="ghost" className="ml-auto" busy={signingOut} onClick={onSignOut}>Sign out</Button>
      </div>
    </div>
  );
}

function useSignOut(sessionChanged: () => void) {
  const api = useApi();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const signOut = () => {
    setPending(true);
    setError(null);
    api.logout().then(sessionChanged, (failure: unknown) => {
      setError(failure);
      setPending(false);
    });
  };
  return { signOut, pending, error };
}

/** Opening a team: blank for a moment, then a titled skeleton, like the first access check. */
function Opening({ team }: { team: TeamMembership }) {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), 250);
    return () => clearTimeout(timer);
  }, []);
  return late
    ? <AccessFrame title={`Opening ${team.name}`}><SkeletonRows /></AccessFrame>
    : <div aria-busy="true" className="min-h-dvh bg-bg" />;
}

/** A Teams account without a mounted team. */
export function TeamStepScreen({ step, teams, onChoose, onRetry, onCheck, sessionChanged }: {
  step: TeamStep;
  teams: Teams;
  onChoose: (id: number) => void;
  onRetry: () => void;
  onCheck: () => void;
  sessionChanged: () => void;
}) {
  const out = useSignOut(sessionChanged);
  if (step.kind === "opening") return <Opening team={step.team} />;
  const pick = (team: TeamMembership) => onChoose(team.id);
  const actions = (
    <>
      <FormProblem error={out.error} />
      <AccountActions instanceAdmin={teams.instanceAdmin} onSignOut={out.signOut} signingOut={out.pending} />
    </>
  );
  const others = teams.memberships;
  let title: string;
  let body: ReactNode;
  switch (step.kind) {
    case "choose":
      title = "Choose a team";
      body = (
        <>
          <Muted>
            {step.unnamed
              ? "This link doesn't name a team. Pick the team it belongs to and it opens there."
              : "Your account belongs to several teams. Each tab works in one team at a time."}
          </Muted>
          <TeamList teams={others} onPick={pick} />
        </>
      );
      break;
    case "forbidden":
      title = "Link unavailable";
      body = (
        <>
          <Alert tone="plain">This link belongs to a team you're not a member of, or one that no longer exists.</Alert>
          {others.length > 0 ? <TeamList teams={others} onPick={pick} label="Your teams" /> : null}
        </>
      );
      break;
    case "lost":
      title = "Access ended";
      body = (
        <>
          <Alert tone="bad">You're no longer a member of {step.team.name}. Its work was closed in this tab.</Alert>
          {others.length > 0 ? (
            <>
              <Muted>Open one of your other teams:</Muted>
              <TeamList teams={others} onPick={pick} label="Your teams" />
            </>
          ) : <Muted>Ask a team admin to invite you, then check again.</Muted>}
          {others.length > 0 ? null : <div><Button onClick={onCheck}>Check again</Button></div>}
        </>
      );
      break;
    case "failed":
      title = `Couldn't open ${step.team.name}`;
      body = (
        <>
          <FormProblem error={step.error} />
          <div><Button variant="primary" onClick={onRetry}>Retry</Button></div>
          {others.length > 1 ? (
            <>
              <Muted>Or open another team:</Muted>
              <TeamList teams={others.filter((t) => t.id !== step.team.id)} onPick={pick} label="Your teams" />
            </>
          ) : null}
        </>
      );
      break;
    default:
      title = "No team yet";
      body = (
        <>
          <Muted>Your account isn't a member of any team. Ask a team admin to invite you, then check again.</Muted>
          <div><Button onClick={onCheck}>Check again</Button></div>
        </>
      );
  }
  return (
    <AccessFrame title={title}>
      {body}
      {actions}
    </AccessFrame>
  );
}

/** A location from another team, held inside this tab's team until the person decides. */
export function TeamPromptScreen({ prompt, active, onConfirm, onStay }: {
  prompt: { kind: "confirm"; team: TeamMembership } | { kind: "forbidden" };
  active: TeamMembership;
  onConfirm: () => void;
  onStay: () => void;
}) {
  if (prompt.kind === "forbidden") {
    return (
      <AccessFrame title="Link unavailable">
        <Alert tone="plain">This link belongs to a team you're not a member of, or one that no longer exists.</Alert>
        <div><Button variant="primary" autoFocus onClick={onStay}>Back to {active.name}</Button></div>
      </AccessFrame>
    );
  }
  return (
    <AccessFrame title={`Switch to ${prompt.team.name}?`}>
      <Muted>
        This link belongs to {prompt.team.name}. This tab works in {active.name}; switching closes its open work here.
        Other tabs keep their team.
      </Muted>
      <div className="flex flex-wrap gap-2">
        <Button variant="primary" autoFocus onClick={onConfirm}>Switch to {prompt.team.name}</Button>
        <Button onClick={onStay}>Stay in {active.name}</Button>
      </div>
    </AccessFrame>
  );
}
