// Pages that load on first visit, drawn while their code loads: the parts that are already known (title, tabs, panel
// names) in place, bars for the rest. A detail page shows the same skeleton while its record loads.
import type { ReactNode } from "react";
import { settingsTabLabel, settingsTabs, type SettingsTab } from "../lib/settings.ts";
import { IconSettings, IconSnippets } from "./icons.tsx";
import { useSharedAccount } from "./access/SessionContext.ts";
import { TreeCountStrip } from "./trees/TreeCounts.tsx";
import { TreeViewSkeleton } from "./trees/TreeView.tsx";
import { PageHeader, Panel, SHEET_TITLE, Skeleton, SkeletonBar, SkeletonLine, SkeletonReveal, SkeletonRows, TabNav, cx, type TabNavItem } from "./ui.tsx";

/** Ruled rows under a title bar: a panel whose name is not known yet. */
const RowsPanel = ({ rows }: { rows?: number }) => (
  <Panel flush title={<SkeletonLine onPanel className="w-28" />}><SkeletonRows {...(rows === undefined ? {} : { rows })} /></Panel>
);

/** A record's title while it loads: in the sheet's header below 1024px, like `PageHeader`'s. */
export const HeaderTitleSkeleton = ({ className }: { className: string }) => (
  <div className={SHEET_TITLE}><SkeletonBar className={cx("h-7 max-w-full max-lg:h-4", className)} /></div>
);

const TITLE_BARS = (
  <>
    <HeaderTitleSkeleton className="w-64" />
    <SkeletonBar className="h-3.5 w-80 max-w-full" />
  </>
);

export function TreeSkeleton() {
  return (
    <>
      <SkeletonReveal className="mb-4 flex flex-col gap-2">
        {TITLE_BARS}
        <TreeCountStrip />
      </SkeletonReveal>
      <Panel title="Tree" flush>
        <TreeViewSkeleton />
      </Panel>
    </>
  );
}

const Lines = ({ widths }: { widths: readonly string[] }) => (
  <div className="flex flex-col gap-3 py-0.5">{widths.map((w, i) => <SkeletonBar key={i} className={cx("h-3", w)} />)}</div>
);

export function ScheduleSkeleton() {
  return (
    <Skeleton label="Loading schedule">
      <div className="mb-4 flex flex-col gap-2">{TITLE_BARS}</div>
      <div className="flex flex-col gap-3.5">
        <div className="flex flex-wrap items-center gap-2 max-lg:hidden">
          <SkeletonBar className="h-control w-20" />
          <SkeletonBar className="h-control w-16" />
          <SkeletonBar className="h-control w-14" />
          <SkeletonBar className="ml-auto h-control w-18" />
        </div>
        <div className="grid grid-cols-1 gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
          <Panel title="Runs"><Lines widths={["w-3/5", "w-1/2", "w-2/3"]} /></Panel>
          <div className="flex min-w-0 flex-col gap-3.5">
            <Panel title="When"><Lines widths={["w-1/2", "w-1/3", "w-2/5"]} /></Panel>
            <Panel title="Prompt"><Lines widths={["w-full", "w-11/12", "w-2/3"]} /></Panel>
          </div>
        </div>
      </div>
    </Skeleton>
  );
}

export function SettingsSkeleton({ tab }: { tab: SettingsTab }) {
  const items = settingsTabs(useSharedAccount() !== null || tab === "account").map((t) => ({ to: t.to, label: t.label, end: t.tab === "general" }));
  return <TabbedSkeleton title="Settings" glyph={<IconSettings />} name={`${settingsTabLabel(tab)} · Settings`} tabs={items} {...(tab === "connections" ? { width: "", toolbar: CONNECTIONS_TOOLBAR } : { width: "max-w-[720px]" })} />;
}

/** Connections' summary and actions, under the tabs. */
const CONNECTIONS_TOOLBAR = (
  <SkeletonReveal className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
    <span className="font-mono text-detail"><SkeletonLine className="w-64" /></span>
    <span className="flex gap-2 max-lg:hidden">
      <SkeletonBar className="h-control w-22" />
      <SkeletonBar className="h-control w-28" />
    </span>
  </SkeletonReveal>
);

/** A page of one area: its title and tab bar over loading panels. Without `tabs`, a bar holds theirs. `toolbar` leads the panels. */
export function TabbedSkeleton({ title, name, tabs, toolbar, glyph, width = "max-w-[880px]" }: { title: string; glyph?: ReactNode; name?: string; tabs?: readonly TabNavItem[]; toolbar?: ReactNode; width?: string }) {
  return (
    <>
      <PageHeader title={title} {...(name === undefined ? {} : { name })} {...(tabs === undefined ? {} : { tabs: { label: title, items: tabs } })} {...(glyph === undefined ? {} : { glyph })} />
      {tabs === undefined ? (
        <SkeletonReveal className="mb-4 block"><SkeletonBar className="h-11 w-full md:h-[calc(var(--control-h)+2px)] md:w-56" /></SkeletonReveal>
      ) : <TabNav label={title} items={tabs} className="mb-4 max-lg:hidden" />}
      <div className={cx("flex flex-col gap-3.5", width)}>
        {toolbar}
        <RowsPanel rows={2} />
        <RowsPanel />
      </div>
    </>
  );
}

export function SnippetsSkeleton() {
  return (
    <>
      <PageHeader title="Snippets" glyph={<IconSnippets />} meta={<SkeletonLine className="w-64" />} actions={<SkeletonReveal><SkeletonBar className="h-control w-28" /></SkeletonReveal>} />
      <RowsPanel />
    </>
  );
}
