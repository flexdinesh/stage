// Pages that load on first visit, drawn while their code loads: the parts that are already known (title, tabs, panel
// names) in place, bars for the rest. A detail page shows the same skeleton while its record loads.
import { AGENT_SETUP_META } from "../lib/instructions.ts";
import { settingsTabLabel, settingsTabs, type SettingsTab } from "../lib/settings.ts";
import { useSharedAccount } from "./access/SessionContext.ts";
import { TreeCountStrip } from "./trees/TreeCounts.tsx";
import { TreeViewSkeleton } from "./trees/TreeView.tsx";
import { PageHeader, Panel, Skeleton, SkeletonBar, SkeletonLine, SkeletonReveal, SkeletonRows, TabNav, cx, type TabNavItem } from "./ui.tsx";

/** Ruled rows under a title bar: a panel whose name is not known yet. */
const RowsPanel = ({ rows }: { rows?: number }) => (
  <Panel flush title={<SkeletonLine onPanel className="w-28" />}><SkeletonRows {...(rows === undefined ? {} : { rows })} /></Panel>
);

/** A record's title while it loads. */
export const HeaderTitleSkeleton = ({ className }: { className: string }) => (
  <SkeletonBar className={cx("h-7 max-w-full", className)} />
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
  return <TabbedSkeleton title="Settings" name={`${settingsTabLabel(tab)} · Settings`} tabs={items} width="lg:max-w-[720px]" />;
}

/** A page of one area: its title and tab bar over loading panels. Without `tabs`, a bar holds theirs. */
export function TabbedSkeleton({ title, name, tabs, width = "lg:max-w-[880px]" }: { title: string; name?: string; tabs?: readonly TabNavItem[]; width?: string }) {
  return (
    <>
      <PageHeader title={title} {...(name === undefined ? {} : { name })} {...(tabs === undefined ? {} : { tabs: { label: title, items: tabs } })} />
      {tabs === undefined ? (
        <SkeletonReveal className="mb-4 block"><SkeletonBar className="h-11 w-full md:h-[calc(var(--control-h)+2px)] md:w-56" /></SkeletonReveal>
      ) : <TabNav label={title} items={tabs} className="mb-4 max-lg:hidden" />}
      <div className={cx("flex flex-col gap-3.5", width)}>
        <RowsPanel rows={2} />
        <RowsPanel />
      </div>
    </>
  );
}

export const MACHINES_META = <SkeletonLine className="w-64" />;

export function MachinesSkeleton() {
  return (
    <>
      <PageHeader title="Machines" tabRoot meta={MACHINES_META} actions={<SkeletonReveal className="flex gap-2"><SkeletonBar className="h-control w-22" /><SkeletonBar className="h-control w-28" /></SkeletonReveal>} />
      <RowsPanel />
    </>
  );
}

export function MachineSkeleton() {
  return (
    <Skeleton label="Loading machine">
      <div className="mb-4 flex flex-col gap-2">{TITLE_BARS}</div>
      <SkeletonBar className="mb-4 h-11 w-full md:h-[calc(var(--control-h)+2px)] md:w-72" />
      <div className="grid grid-cols-1 gap-3.5 lg:grid-cols-[minmax(0,1fr)_18.75rem]">
        <Panel title="Active now"><Lines widths={["w-3/5", "w-1/2", "w-2/3"]} /></Panel>
        <Panel title="Harnesses"><Lines widths={["w-1/2", "w-1/3"]} /></Panel>
      </div>
    </Skeleton>
  );
}

export function SharedInstructionsSkeleton() {
  return (
    <>
      <PageHeader title="Agent setup" meta={AGENT_SETUP_META} />
      <div className="lg:max-w-[720px]"><InstructionsSkeleton /></div>
    </>
  );
}

/** The text's panel while it loads. */
export function InstructionsSkeleton() {
  return (
    <Panel title="Shared instructions">
      <div className="flex flex-col gap-3">
        <SkeletonBar className="h-64 w-full" />
        <SkeletonBar className="h-control w-20" />
      </div>
    </Panel>
  );
}

export function SnippetsSkeleton() {
  return (
    <>
      <PageHeader title="Snippets" meta={<SkeletonLine className="w-64" />} actions={<SkeletonReveal><SkeletonBar className="h-control w-28" /></SkeletonReveal>} />
      <RowsPanel />
    </>
  );
}
