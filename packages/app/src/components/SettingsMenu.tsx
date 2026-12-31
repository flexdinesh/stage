import { NavLink } from "react-router";
import { MACHINES_PATH } from "../lib/machinePages.ts";
import { THEMES, useTheme } from "../lib/theme.ts";
import { useAdminScope } from "./access/SessionContext.ts";
import { MORE_DESTINATIONS, settingsDestinations } from "./destinations.ts";
import { IconCog, IconStep } from "./icons.tsx";
import { useMachineAttention } from "./MachineAttention.ts";
import { MachineName } from "./MachineLabel.tsx";
import { Button, Drawer, PanelHeader, PopoverPanel, Segmented, StateText, cx, rowButtonClass, usePopover } from "./ui.tsx";

const THEME_OPTIONS = THEMES.map((theme) => ({ value: theme, label: theme }));

/**
 * The settings menu's content, shared by the sidebar popover and the phone More sheet: the settings links (Settings,
 * then Team and Instance Admin, or Admin, for those who administer) and the Theme control. `touch` sizes it for the
 * phone and leads with what the sidebar keeps under its own More; Machines says how the machines stand.
 */
function SettingsMenuBody({ touch = false, onPick }: { touch?: boolean; onPick: () => void }) {
  const { theme, setTheme } = useTheme();
  const admin = useAdminScope();
  const { summary } = useMachineAttention();
  return (
    <>
      <nav aria-label="Settings" className="flex flex-col py-1">
        {[...(touch ? MORE_DESTINATIONS : []), ...settingsDestinations(admin)].map(({ to, label: name, icon: Icon }) => {
          const machines = to === MACHINES_PATH ? summary : null;
          return (
            <NavLink key={to} to={to} onClick={onPick} className={({ isActive }) => cx(rowButtonClass(isActive), "text-ui text-fg", touch && "px-4")}>
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="flex items-center gap-2.5">
                  <Icon size={16} />
                  <span className="min-w-0 truncate">{name}</span>
                </span>
                {machines?.one === undefined ? null : (
                  // Under the label, not the icon.
                  <StateText tone={machines.tone} className="pl-6.5">
                    {/* A long name leaves room for the reason. */}
                    <span className="flex min-w-0 flex-1 gap-[1ch]">
                      <span className="flex max-w-3/5 shrink-0"><MachineName name={machines.one.machine.label} look={machines.one.machine} /></span>
                      <span className="min-w-0 truncate">· {machines.one.reason}</span>
                    </span>
                  </StateText>
                )}
              </span>
              {machines === null || machines.one !== undefined ? null : <StateText tone={machines.tone}>{machines.text}</StateText>}
              {touch ? <span className="text-muted"><IconStep /></span> : null}
            </NavLink>
          );
        })}
      </nav>
      <PanelHeader title="Theme" className={cx("border-t border-line", touch && "px-4")} />
      <div className={cx("py-2.5", touch ? "px-4 pb-4" : "px-3")}>
        <Segmented label="Theme" options={THEME_OPTIONS} value={theme} onChange={setTheme} small={!touch} fill={touch} />
      </div>
    </>
  );
}

/** The phone More tab's sheet: the settings menu's content over the bottom tabs. */
export function MoreSheet({ onClose }: { onClose: () => void }) {
  return (
    <Drawer title="More" aboveTabs onClose={onClose}>
      <div className="-m-4">
        <SettingsMenuBody touch onPick={onClose} />
      </div>
    </Drawer>
  );
}

/**
 * Bottom-row settings menu: a cog that opens a panel above the row with the settings menu's content. The wrapper stays
 * static so the panel anchors to the row (the nearest positioned ancestor).
 */
export function SettingsMenu() {
  const popover = usePopover();
  return (
    <div {...popover.wrapProps}>
      <Button
        variant="secondary"
        {...popover.triggerProps}
        title="Settings"
        aria-label="Settings"
        className={cx("w-control px-0", popover.open && "bg-panel")}
      >
        <IconCog />
      </Button>
      <PopoverPanel popover={popover} label="Settings menu" className="absolute bottom-full left-3 mb-1 max-h-[calc(100dvh-var(--edge-band)-env(safe-area-inset-bottom)-3.5rem)] w-[300px] overflow-y-auto">
        <SettingsMenuBody onPick={popover.close} />
      </PopoverPanel>
    </div>
  );
}
