import { NavLink } from "react-router";
import { statusBadge } from "../lib/status.ts";
import { THEMES, useTheme } from "../lib/theme.ts";
import { useAdminScope } from "./access/SessionContext.ts";
import { settingsDestinations } from "./destinations.ts";
import { IconCog } from "./icons.tsx";
import { StatusPanel, useStatus } from "./StatusRow.tsx";
import { Button, CornerBadge, PanelHeader, PopoverPanel, Segmented, cx, rowButtonClass, usePopover } from "./ui.tsx";

const THEME_OPTIONS = THEMES.map((theme) => ({ value: theme, label: theme }));

/**
 * Sidebar bottom-row settings menu: a cog that opens a panel above the row with the settings links (Settings,
 * Snippets, then Team and Instance Admin, or Admin, for those who administer), the live Status section and the Theme control. The cog carries a corner badge in the
 * worst tone while a connection has a problem; its name and title add the status sentence then. The wrapper stays
 * static so the panel anchors to the row (the nearest positioned ancestor).
 */
export function SettingsMenu() {
  const { row, details } = useStatus();
  const { theme, setTheme } = useTheme();
  const admin = useAdminScope();
  const popover = usePopover();
  const badge = statusBadge(row);
  const label = badge === null ? "Settings" : `Settings: ${row.text}`;
  return (
    <div {...popover.wrapProps}>
      <Button
        variant="secondary"
        {...popover.triggerProps}
        title={label}
        aria-label={label}
        className={cx("relative w-control px-0", popover.open && "bg-panel")}
      >
        <IconCog />
        {badge === null ? null : <CornerBadge count={badge.count} tone={badge.tone} />}
      </Button>
      <PopoverPanel popover={popover} label="Settings menu" className="absolute bottom-full left-3 mb-1 w-[300px]">
        <nav aria-label="Settings" className="flex flex-col py-1">
          {settingsDestinations(admin).map(({ to, label: name, icon: Icon }) => (
            <NavLink key={to} to={to} onClick={popover.close} className={({ isActive }) => cx(rowButtonClass(isActive), "gap-2.5 text-ui text-fg")}>
              <Icon size={16} />
              {name}
            </NavLink>
          ))}
        </nav>
        <div className="border-t border-line">
          <StatusPanel row={row} details={details} onPick={popover.close} />
        </div>
        <PanelHeader title="Theme" className="border-t border-line" />
        <div className="px-3 py-2.5">
          <Segmented label="Theme" options={THEME_OPTIONS} value={theme} onChange={setTheme} small />
        </div>
      </PopoverPanel>
    </div>
  );
}
