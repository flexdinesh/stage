import { Link } from "react-router";
import { moreDestinations } from "../components/destinations.ts";
import { useAdminScope } from "../components/access/SessionContext.ts";
import { IconStep } from "../components/icons.tsx";
import { StatusPanel, useStatus } from "../components/StatusRow.tsx";
import { MoreTeamRow, useTeamSwitcher } from "../components/TeamSwitcher.tsx";
import { PageHeader, Segmented, SubHeading, cx, rowButtonClass } from "../components/ui.tsx";
import { THEMES, useTheme } from "../lib/theme.ts";

const THEME_OPTIONS = THEMES.map((theme) => ({ value: theme, label: theme }));

export function MorePage() {
  const { theme, setTheme } = useTheme();
  const { row, details } = useStatus();
  const admin = useAdminScope();
  const team = useTeamSwitcher();

  return (
    <>
      <PageHeader title="More" tabRoot />
      <div className="flex max-w-lg flex-col gap-5">
        {team === null ? null : <MoreTeamRow active={team} />}
        <nav className="flex flex-col border border-line" aria-label="More destinations">
          {moreDestinations(admin).map(({ to, label, icon: Icon }) => (
            <Link
              key={to}
              to={to}
              className={cx(rowButtonClass(), "gap-3 border-b border-line text-body last:border-b-0 focus-visible:z-10")}
            >
              <Icon size={16} />
              <span className="min-w-0 flex-1 truncate">{label}</span>
              <span className="text-muted"><IconStep /></span>
            </Link>
          ))}
        </nav>
        <div className="flex flex-col border border-line">
          <StatusPanel row={row} details={details} touch />
        </div>
        <div className="flex flex-col items-start gap-2">
          <SubHeading title="Theme" />
          <Segmented label="Theme" options={THEME_OPTIONS} value={theme} onChange={setTheme} fill />
        </div>
      </div>
    </>
  );
}
