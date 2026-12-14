// The team switcher (Teams v1): shown only to accounts with two or more memberships. A switch changes this tab only.
import { useState } from "react";
import { TEAM_ROLE_LABEL } from "../lib/invitation.ts";
import { useActiveTeam, type ActiveTeam } from "./access/SessionContext.ts";
import { TeamList } from "./access/TeamScreens.tsx";
import { IconAdmin, IconStep, IconSwitch } from "./icons.tsx";
import { Drawer, Muted, RowButton } from "./ui.tsx";

/** The active team when a switcher is useful (two or more memberships), else null: no team UI. */
export function useTeamSwitcher(): ActiveTeam | null {
  const active = useActiveTeam();
  return active !== null && active.teams.length > 1 ? active : null;
}

function TeamDrawer({ active, onClose }: { active: ActiveTeam; onClose: () => void }) {
  return (
    <Drawer title="Switch team" onClose={onClose}>
      <div className="flex flex-col gap-3">
        <Muted>Switching changes this tab only. Other tabs, agents and schedules keep their team.</Muted>
        <TeamList
          teams={active.teams}
          current={active.team.id}
          onPick={(team) => {
            onClose();
            if (team.id !== active.team.id) active.switchTeam(team.id);
          }}
        />
      </div>
    </Drawer>
  );
}

const triggerLabel = (active: ActiveTeam) => `Team: ${active.team.name}, ${TEAM_ROLE_LABEL[active.team.role]}. Switch team`;

/** Laptop sidebar row under the mark: the current team and role; opens the switcher. */
export function SidebarTeamTrigger({ active }: { active: ActiveTeam }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <RowButton
        aria-haspopup="dialog"
        aria-label={triggerLabel(active)}
        title={`${active.team.name}: switch team`}
        onClick={() => setOpen(true)}
        className="border border-line-strong bg-surface"
      >
        <span className="min-w-0 flex-1 truncate text-small font-medium text-fg">{active.team.name}</span>
        <span className="shrink-0 font-mono text-meta text-muted">{TEAM_ROLE_LABEL[active.team.role]}</span>
        <span className="shrink-0 text-muted"><IconSwitch /></span>
      </RowButton>
      {open ? <TeamDrawer active={active} onClose={() => setOpen(false)} /> : null}
    </>
  );
}

/** More page row (phone): Team, the current team and role, and a chevron; opens the full-screen switcher. */
export function MoreTeamRow({ active }: { active: ActiveTeam }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <RowButton
        aria-haspopup="dialog"
        aria-label={triggerLabel(active)}
        onClick={() => setOpen(true)}
        className="gap-3 border border-line text-body focus-visible:z-10"
      >
        <IconAdmin size={16} />
        <span className="shrink-0">Team</span>
        <span className="min-w-0 flex-1 truncate text-right font-medium">{active.team.name}</span>
        <span className="shrink-0 font-mono text-meta text-muted">{TEAM_ROLE_LABEL[active.team.role]}</span>
        <span className="text-muted"><IconStep /></span>
      </RowButton>
      {open ? <TeamDrawer active={active} onClose={() => setOpen(false)} /> : null}
    </>
  );
}
