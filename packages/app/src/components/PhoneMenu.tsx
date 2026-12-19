import type { ReactNode } from "react";
import { IconClose, IconDashboard, IconSchedules, IconTaskKind, IconTree } from "./icons.tsx";
import { NotificationsBell } from "./Notifications.tsx";
import { SettingsMenu } from "./SettingsMenu.tsx";
import { LoadCount, ProjectNav, SideLink, useDashboardLoad } from "./Sidebar.tsx";
import { SidebarTeamTrigger, useTeamSwitcher } from "./TeamSwitcher.tsx";
import { IconButton, ModalLayer } from "./ui.tsx";

/**
 * The laptop sidebar as a left drawer below 1024px, opened by the top bar's burger: the views, the project scope list,
 * then the settings menu and the bell, at touch sizes. The caller closes it on navigation; picking a project closes it
 * here, since that can keep the page.
 */
export function PhoneMenu({ mark, onClose, onOpenInbox }: { mark: ReactNode; onClose: () => void; onOpenInbox: () => void }) {
  const dashboardLoad = useDashboardLoad();
  const team = useTeamSwitcher();
  return (
    <ModalLayer
      label="Menu"
      onClose={onClose}
      className="inset-y-0 left-0 flex w-[min(19.75rem,calc(100%-3rem))] flex-col border-r border-line-strong bg-bg pt-[var(--inset-top)] pl-[env(safe-area-inset-left)]"
    >
      <div className="flex h-[3.25rem] shrink-0 items-center border-b border-line pr-1.5 pl-4">
        {mark}
        <IconButton label="Close menu" icon={IconClose} onClick={onClose} data-autofocus="" className="ml-auto enabled:text-fg" />
      </div>
      {team === null ? null : (
        <div className="shrink-0 px-2 pt-3">
          <SidebarTeamTrigger active={team} />
        </div>
      )}
      <nav aria-label="Main" className="flex shrink-0 flex-col px-2 pt-3">
        <SideLink touch to="/" icon={<IconDashboard />} label="Dashboard" count={<LoadCount load={dashboardLoad} />} />
        <SideLink touch to="/tasks" icon={<IconTaskKind />} label="Tasks" />
        <SideLink touch to="/trees" icon={<IconTree />} label="Trees" />
        <SideLink touch to="/schedules" icon={<IconSchedules />} label="Schedules" />
      </nav>
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pt-1 pb-3">
        <ProjectNav touch onPick={onClose} />
      </div>
      {/* Positioned: the settings menu opens above this row, as in the sidebar. */}
      <div className="relative flex h-[calc(3.5rem+env(safe-area-inset-bottom))] shrink-0 items-center border-t border-line px-3 pb-[env(safe-area-inset-bottom)]">
        <SettingsMenu />
        <div className="ml-auto">
          <NotificationsBell onOpen={onOpenInbox} />
        </div>
      </div>
    </ModalLayer>
  );
}
