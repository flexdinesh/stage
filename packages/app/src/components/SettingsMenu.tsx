import { NavLink } from "react-router";
import { SIDEBAR_DEFAULT_WIDTH, SIDEBAR_MIN_WIDTH, SIDEBAR_WIDTH_STEP } from "../lib/sidebarWidth.ts";
import { statusBadge } from "../lib/status.ts";
import { THEMES, useTheme } from "../lib/theme.ts";
import { useAdminScope } from "./access/SessionContext.ts";
import { settingsDestinations } from "./destinations.ts";
import { IconCog, IconStep } from "./icons.tsx";
import { StatusPanel, useStatus } from "./StatusRow.tsx";
import { Button, CornerBadge, Drawer, PanelHeader, PopoverPanel, Segmented, cx, rowButtonClass, usePopover } from "./ui.tsx";

const THEME_OPTIONS = THEMES.map((theme) => ({ value: theme, label: theme }));

/**
 * The settings menu's content, shared by the sidebar popover and the phone More sheet: the settings links (Settings,
 * Snippets, then Team and Instance Admin, or Admin, for those who administer), the live Status section and the Theme
 * control. `touch` sizes it for the phone.
 */
function SettingsMenuBody({ status: { row, details }, touch = false, onPick }: { status: ReturnType<typeof useStatus>; touch?: boolean; onPick: () => void }) {
  const { theme, setTheme } = useTheme();
  const admin = useAdminScope();
  return (
    <>
      <nav aria-label="Settings" className="flex flex-col py-1">
        {settingsDestinations(admin).map(({ to, label: name, icon: Icon }) => (
          <NavLink key={to} to={to} onClick={onPick} className={({ isActive }) => cx(rowButtonClass(isActive), "gap-2.5 text-ui text-fg", touch && "px-4")}>
            <Icon size={16} />
            {name}
            {touch ? <span className="ml-auto text-muted"><IconStep /></span> : null}
          </NavLink>
        ))}
      </nav>
      <div className="border-t border-line">
        <StatusPanel row={row} details={details} touch={touch} onPick={onPick} />
      </div>
      <PanelHeader title="Theme" className={cx("border-t border-line", touch && "px-4")} />
      <div className={cx("py-2.5", touch ? "px-4 pb-4" : "px-3")}>
        <Segmented label="Theme" options={THEME_OPTIONS} value={theme} onChange={setTheme} small={!touch} fill={touch} />
      </div>
    </>
  );
}

/** The phone More tab's sheet: the settings menu's content over the bottom tabs. */
export function MoreSheet({ onClose }: { onClose: () => void }) {
  const status = useStatus();
  return (
    <Drawer title="More" aboveTabs onClose={onClose}>
      <div className="-m-4">
        <SettingsMenuBody status={status} touch onPick={onClose} />
      </div>
    </Drawer>
  );
}

/**
 * Bottom-row settings menu: a cog that opens a panel above the row with the settings menu's content and the sidebar
 * width. The cog carries a corner badge in the worst tone while a connection has a problem; its name and title add the
 * status sentence then. The wrapper stays static so the panel anchors to the row (the nearest positioned ancestor).
 */
export function SettingsMenu({ sidebar }: {
  sidebar: { width: number; preferredWidth: number; maxWidth: number; setWidth: (width: number) => void };
}) {
  const status = useStatus();
  const popover = usePopover();
  const badge = statusBadge(status.row);
  const label = badge === null ? "Settings" : `Settings: ${status.row.text}`;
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
      <PopoverPanel popover={popover} label="Settings menu" className="absolute bottom-full left-3 mb-1 max-h-[calc(100dvh-var(--edge-band)-env(safe-area-inset-bottom)-3.5rem)] w-[300px] overflow-y-auto">
        <SettingsMenuBody status={status} onPick={popover.close} />
        <PanelHeader title="Sidebar width" meta={sidebar.width + " px"} className="border-t border-line" />
        <div className="flex items-center gap-2 px-3 py-2.5" role="group" aria-label="Sidebar width">
          <Button variant="secondary" small disabled={sidebar.width <= SIDEBAR_MIN_WIDTH} onClick={() => sidebar.setWidth(sidebar.width - SIDEBAR_WIDTH_STEP)}>Narrower</Button>
          <Button variant="secondary" small disabled={sidebar.width >= sidebar.maxWidth} onClick={() => sidebar.setWidth(sidebar.width + SIDEBAR_WIDTH_STEP)}>Wider</Button>
          <Button variant="ghost" small disabled={sidebar.preferredWidth === SIDEBAR_DEFAULT_WIDTH} onClick={() => sidebar.setWidth(SIDEBAR_DEFAULT_WIDTH)}>Reset</Button>
        </div>
      </PopoverPanel>
    </div>
  );
}
