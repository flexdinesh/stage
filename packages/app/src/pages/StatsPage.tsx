// Stats (DESIGN.md "Stats"): how much work got done. Five totals for the dates; the picked one is broken down by the
// groups that apply to it, most first, and a row narrows the rest. Everything on show is in the address. Counting:
// lib/stats.ts; dates: lib/period.ts.
import { useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { useMachines, useRemovedMachines, useStats, useStatsPullRequests } from "../api/queries.ts";
import type { Stats, StatsPullRequest, StatsPullRequestQuery } from "../api/types.ts";
import { HarnessLabel } from "../components/HarnessMark.tsx";
import { IconClose } from "../components/icons.tsx";
import { MachineName } from "../components/MachineLabel.tsx";
import { PeriodPicker } from "../components/PeriodPicker.tsx";
import { ProjectIcon } from "../components/ProjectIcon.tsx";
import { PullRequestIcon } from "../components/PullRequestIcon.tsx";
import { useCatalogProject, useScope } from "../components/Scope.tsx";
import {
  EmptyState, ExternalLink, LoadMoreRow, Muted, PageHeader, QueryState, Skeleton, SkeletonBar, SkeletonLine, SkeletonReveal, Stale, TextButton, TextLink, cx, folderTabClass,
} from "../components/ui.tsx";
import { useNow } from "../lib/now.ts";
import { PAGE_SIZE } from "../lib/pages.ts";
import { dayOf, dayText, daysText, parsePeriod, periodDays, periodLabel, periodParams, periodQuery, type Period } from "../lib/period.ts";
import { prLabel } from "../lib/result.ts";
import {
  NO_PR_STATE, STAT_KEYS, nextGroup, prRows, prStateFilter, prTotal, repoName, shareText, shownGroup, statFigure, statGroups, statText, statsWork, workRows, workTotal,
  type StatFilters, type StatGroup, type StatKey, type StatRow, type StatsWorkData,
} from "../lib/stats.ts";
import { isPullRequestState } from "../lib/workDetails.ts";

const STAT_LABEL: Record<StatKey, string> = {
  tasks: "Tasks completed",
  trees: "Trees finished",
  sessions: "Sessions",
  hours: "Agent hours",
  prs: "Pull requests",
};
const GROUP_LABEL: Record<StatGroup, string> = {
  project: "Project", model: "Model", machine: "Machine", harness: "Harness", repo: "Repo", state: "Status", list: "List",
};
/** Each filter's own param; `project` is the app-wide scope's. */
const FILTER_PARAM = { project: "in", model: "model", machine: "machine", harness: "harness", repo: "repo", state: "state" } as const;
/** Rows before "N more". */
const SHORT_LIST = 7;
/** The API's limit for one page of pull requests. */
const MAX_PULL_REQUESTS = 200;

type Params = Record<string, string | null>;

export function StatsPage() {
  const scope = useScope();
  const scoped = scope.projectId !== null;
  const [params, setParams] = useSearchParams();
  const update = (changes: Params) =>
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      for (const [key, value] of Object.entries(changes)) {
        if (value === null) next.delete(key);
        else next.set(key, value);
      }
      return next;
    }, { replace: true });

  const today = dayOf(useNow(60_000));
  const period = parsePeriod(params, today);
  const range = { ...periodQuery(period), ...scope.query };
  const stats = useStats(range);
  const data = stats.data;
  // Until the first load everything before today can be picked; without any work, only today.
  const bounds = { since: data === undefined ? 0 : data.since === null ? today : dayOf(Date.parse(data.since)), today };
  const days = periodDays(period, bounds);

  const stat = STAT_KEYS.find((s) => s === params.get("stat")) ?? "tasks";
  const filters: StatFilters = {};
  const groups = statGroups(stat, scoped);
  for (const group of groups) {
    if (group === "list") continue;
    const value = params.get(FILTER_PARAM[group]);
    if (value !== null) filters[group] = value;
  }

  const machines = useMachines();
  const removed = useRemovedMachines();
  const work = useMemo(() => {
    if (data === undefined || machines.isPending) return undefined;
    const known = [...machines.machines, ...removed.machines];
    return statsWork(data, (id) => known.find((m) => m.id === id)?.label || `Machine #${id}`);
  }, [data, machines.isPending, machines.machines, removed.machines]);

  const setPeriod = (next: Period) => update(periodParams(next, today));
  const meta = data !== undefined ? daysText(days.first, days.last, today) : stats.isError ? periodLabel(period, today) : <SkeletonLine />;
  const asked = params.get(stat === "prs" ? "prs" : "group");
  const picker = <PeriodPicker period={period} bounds={bounds} onChange={setPeriod} />;
  return (
    <>
      <PageHeader title="Stats" projectTitle={scope.project?.title} tabRoot meta={meta} actions={picker} />
      <div className="pt-3 lg:hidden">{picker}</div>
      <QueryState isPending={stats.isPending || (data !== undefined && work === undefined)} error={stats.error} hasData={data !== undefined} skeleton={<StatsSkeleton stat={stat} groups={groups} group={shownGroup(groups, asked, {})} />}>
        {data === undefined || work === undefined ? null : data.since === null ? (
          <EmptyState className="mt-4">{scoped ? "No work in this project yet." : "No work yet. Stats count tasks, sessions and pull requests as agents get them done."}</EmptyState>
        ) : (
          <Stale stale={stats.isPlaceholderData}>
            <Totals data={data} work={work} stat={stat} firstDay={days.first} lastDay={days.last} onPick={(next) => update({ stat: next === "tasks" ? null : next })} />
            <Breakdown
              key={stat}
              data={data}
              work={work}
              stat={stat}
              groups={groups}
              asked={asked}
              filters={filters}
              range={range}
              days={days}
              today={today}
              update={update}
            />
          </Stale>
        )}
      </QueryState>
    </>
  );
}

// ---- Totals ----

/** One frame on the page's gutters; the gaps between its cells are the dividers. */
const TOTALS = "mt-3 grid grid-cols-6 gap-px overflow-clip rounded-panel border border-line-strong bg-line-strong bg-clip-padding md:mt-5 md:grid-cols-5";
/** Phone: tasks and trees on the first row, the other three under them. */
const totalCell = (i: number, on: boolean) =>
  cx("min-w-0 px-3 py-2.5 text-left md:col-span-1", i < 2 ? "col-span-3" : "col-span-2", on ? "bg-[color-mix(in_srgb,var(--fg)_8%,var(--surface))]" : "bg-surface");
const FIGURE = "block text-headline leading-tight font-bold tracking-[-0.03em] tabular";

function Figure({ stat, value }: { stat: StatKey; value: number }) {
  const { figure, unit } = statFigure(stat, value);
  return <>{figure}{unit === "" ? null : <span className="ml-px text-[0.62em] font-semibold tracking-normal">{unit}</span>}</>;
}

/** The day recording pull requests began, when these days start before it: they can't be counted from there. */
function pullRequestStart(data: Stats, firstDay: number): number | null {
  const since = data.pullRequestsSince === null ? null : dayOf(Date.parse(data.pullRequestsSince));
  return since !== null && firstDay < since ? since : null;
}

function Totals({ data, work, stat, firstDay, lastDay, onPick }: { data: Stats; work: StatsWorkData; stat: StatKey; firstDay: number; lastDay: number; onPick: (stat: StatKey) => void }) {
  const start = pullRequestStart(data, firstDay);
  return (
    <div role="group" aria-label="Totals" className={TOTALS}>
      {STAT_KEYS.map((key, i) => {
        const on = key === stat;
        const unrecorded = key === "prs" && start !== null && lastDay < start;
        return (
          <button key={key} type="button" aria-pressed={on} onClick={() => onPick(key)} className={cx(totalCell(i, on), "transition-colors duration-150 focus-visible:-outline-offset-2", !on && "hover:bg-row-hover")}>
            <span className={FIGURE}>
              {unrecorded ? <span aria-label="Not recorded">–</span> : <Figure stat={key} value={key === "prs" ? prTotal(data.pullRequests, {}) : workTotal(work, key, {})} />}
            </span>
            <span className={cx("block truncate text-small", on ? "text-fg" : "text-muted")}>{STAT_LABEL[key]}</span>
          </button>
        );
      })}
    </div>
  );
}

// ---- Breakdown ----

function Breakdown({ data, work, stat, groups, asked, filters, range, days, today, update }: {
  data: Stats;
  work: StatsWorkData;
  stat: StatKey;
  groups: readonly StatGroup[];
  asked: string | null;
  filters: StatFilters;
  range: StatsPullRequestQuery;
  days: { first: number; last: number };
  today: number;
  update: (changes: Params) => void;
}) {
  const groupParam = stat === "prs" ? "prs" : "group";
  const group = shownGroup(groups, asked, filters);
  const total = stat === "prs" ? prTotal(data.pullRequests, filters) : workTotal(work, stat, filters);
  const all = stat === "prs" ? prTotal(data.pullRequests, {}) : workTotal(work, stat, {});
  const isFiltered = Object.keys(filters).length > 0;
  const narrowed = isFiltered ? `${statText(stat, total)} of ${statText(stat, all)}` : null;
  const repos = data.pullRequests.map((p) => p.repo);
  const start = stat === "prs" ? pullRequestStart(data, days.first) : null;

  const rows: StatRow[] = group === undefined || group === "list" ? []
    : group === "repo" || group === "state" ? prRows(data.pullRequests, group, filters)
    : stat === "prs" ? [] : workRows(work, stat, group, filters);
  const next = group === undefined ? undefined : nextGroup(groups, group, filters);
  const pick = group === undefined || group === "list" || next === undefined ? undefined
    : (key: string) => update({ [FILTER_PARAM[group]]: key, [groupParam]: next });

  const note = start !== null ? `Stage has recorded pull requests from ${dayText(start, today)}.`
    : stat === "hours" && !isFiltered && total > data.clockSeconds * 1.05 ? `Agents ran in parallel: ${statText(stat, total)} of work in ${statText(stat, data.clockSeconds)} on the clock.`
    : stat === "trees" && group !== undefined && rows.reduce((sum, row) => sum + row.value, 0) > total ? `A tree that used more than one ${GROUP_LABEL[group].toLowerCase()} counts under each.`
    : null;
  return (
    <section aria-label={STAT_LABEL[stat]} className="mt-4">
      <div role="group" aria-label={`${STAT_LABEL[stat]} by`} className="flex items-stretch border-b border-line-strong">
        {groups.map((g) => {
          const value = g === "list" ? undefined : filters[g];
          if (g === "list" || value === undefined) {
            return (
              <button key={g} type="button" aria-pressed={g === group} onClick={() => update({ [groupParam]: g })} className={cx(folderTabClass(g === group), "min-w-fit!")}>
                <span className="py-1 [text-box:trim-both_cap_alphabetic]">{GROUP_LABEL[g]}</span>
              </button>
            );
          }
          return (
            <button
              key={g}
              type="button"
              title={`Clear ${GROUP_LABEL[g].toLowerCase()}`}
              onClick={() => update({ [FILTER_PARAM[g]]: null, [groupParam]: g })}
              className="hit-y mx-1 flex h-control-sm max-w-52 min-w-0 shrink items-center gap-1.5 self-center rounded-mark bg-accent px-2 font-mono text-meta-sm text-on-accent"
            >
              <span className="sr-only">Clear {GROUP_LABEL[g].toLowerCase()}</span>
              <span className="min-w-0 truncate"><GroupValue group={g} value={value} repos={repos} plain /></span>
              <IconClose size={12} />
            </button>
          );
        })}
        {narrowed === null ? null : <span className="ml-auto self-center pl-3 font-mono text-meta whitespace-nowrap text-muted tabular max-md:hidden">{narrowed}</span>}
      </div>
      {narrowed === null ? null : <p className="pt-2.5 font-mono text-meta text-muted tabular md:hidden">{narrowed}</p>}
      {note === null ? null : <Muted className="pt-2.5">{note}</Muted>}
      {start !== null && days.last < start ? null : group === "list" ? (
        <PullRequestList
          key={JSON.stringify([range, filters.repo, filters.state])}
          query={{ ...range, ...(filters.repo === undefined ? {} : { repo: filters.repo }), ...prStateQuery(filters.state) }}
          repos={repos}
          today={today}
        />
      ) : group === undefined ? null : (
        <RankedList key={group} stat={stat} group={group} rows={rows} total={total} repos={repos} onPick={pick} />
      )}
    </section>
  );
}

function prStateQuery(value: string | undefined): Pick<StatsPullRequestQuery, "state"> {
  const state = value === undefined ? undefined : prStateFilter(value);
  return state === undefined ? {} : { state };
}

const ROW = "grid w-full grid-cols-[minmax(0,1fr)_auto_5ch] items-center gap-x-2.5 gap-y-1.5 rounded-mark px-1.5 py-2 text-left font-mono text-detail md:h-9 md:grid-cols-[minmax(0,14rem)_minmax(0,1fr)_8ch_5ch] md:gap-x-3.5 md:py-0";
/** Phone: the bar under its name. */
const BAR = "max-md:col-span-3 max-md:row-start-2";

function RankedList({ stat, group, rows, total, repos, onPick }: {
  stat: StatKey;
  group: Exclude<StatGroup, "list">;
  rows: readonly StatRow[];
  total: number;
  repos: readonly string[];
  onPick: ((key: string) => void) | undefined;
}) {
  const [open, setOpen] = useState(false);
  if (rows.length === 0) return <EmptyState className="py-3">Nothing in these dates.</EmptyState>;
  const most = rows[0]?.value ?? 1;
  const extra = rows.length - SHORT_LIST;
  return (
    <>
      <ol aria-label={`${STAT_LABEL[stat]} by ${GROUP_LABEL[group].toLowerCase()}`} className="-mx-1.5 pt-1.5">
        {rows.slice(0, open ? undefined : SHORT_LIST).map((row) => {
          const cells = (
            <>
              <span className="min-w-0 truncate"><GroupValue group={group} value={row.key} repos={repos} /></span>
              <span aria-hidden className={BAR}>
                <span className="block h-1.5 min-w-0.5 rounded-r-mark bg-fg md:h-2" style={{ width: `${(row.value / most) * 100}%` }} />
              </span>
              <span className="text-right tabular">{statText(stat, row.value)}</span>
              <span className="text-right text-muted tabular">{shareText(row.value, total)}</span>
            </>
          );
          return (
            <li key={row.key}>
              {onPick === undefined ? <div className={ROW}>{cells}</div> : (
                <button type="button" onClick={() => onPick(row.key)} className={cx(ROW, "transition-colors duration-150 hover:bg-row-hover focus-visible:-outline-offset-2")}>{cells}</button>
              )}
            </li>
          );
        })}
      </ol>
      {extra > 0 ? (
        <TextButton onClick={() => setOpen(!open)} aria-expanded={open} className="flex min-h-11 items-center font-mono text-meta text-muted hover:text-fg md:min-h-9">
          {open ? "Show fewer" : `${extra} more`}
        </TextButton>
      ) : null}
    </>
  );
}

/** A group's value as the app names it anywhere, with its icon; `plain` (a filter's chip) leaves the icon out. */
function GroupValue({ group, value, repos, plain = false }: { group: Exclude<StatGroup, "list">; value: string; repos: readonly string[]; plain?: boolean }) {
  if (group === "project") return <ProjectValue id={Number(value)} plain={plain} />;
  if (value === (group === "state" ? NO_PR_STATE : "")) return <span className={plain ? undefined : "text-muted"}>Not recorded</span>;
  switch (group) {
    case "machine": return plain ? value : <MachineValue name={value} />;
    case "harness": return <HarnessLabel kind={value} />;
    case "repo": return <span title={value}>{repoName(value, repos)}</span>;
    case "state": return plain ? value : <span className="inline-flex items-center gap-1.5 align-middle">{isPullRequestState(value) ? <PullRequestIcon state={value} /> : null}{value}</span>;
    case "model": return <span title={value}>{value}</span>;
  }
}

function ProjectValue({ id, plain }: { id: number; plain: boolean }) {
  const title = useCatalogProject(id)?.title ?? `Project #${id}`;
  if (plain) return title;
  return (
    <span title={title} className="flex min-w-0 items-center gap-1.5">
      <ProjectIcon id={id} title={title} />
      <span className="min-w-0 truncate">{title}</span>
    </span>
  );
}

function MachineValue({ name }: { name: string }) {
  const { machines } = useMachines();
  return <MachineName name={name} look={machines.find((m) => m.label === name)} />;
}

// ---- Pull requests ----

function PullRequestList({ query, repos, today }: { query: StatsPullRequestQuery; repos: readonly string[]; today: number }) {
  const [limit, setLimit] = useState(PAGE_SIZE);
  const page = useStatsPullRequests({ ...query, limit });
  const list = page.data?.pullRequests ?? [];
  const total = page.data?.total ?? 0;
  return (
    <QueryState isPending={page.isPending} error={page.error} hasData={page.data !== undefined}>
      {list.length === 0 ? <EmptyState className="py-3">None in these dates.</EmptyState> : (
        <ul aria-label="Pull requests">
          {list.map((pr) => <PullRequestRow key={pr.url} pr={pr} oneRepo={query.repo !== undefined} repos={repos} today={today} />)}
        </ul>
      )}
      {total <= list.length ? null : limit >= MAX_PULL_REQUESTS ? (
        <Muted className="py-3">The newest {list.length} of {total}. Pick a repo, a status or fewer days to see the rest.</Muted>
      ) : (
        <LoadMoreRow loaded={list.length} total={total} pending={page.isPlaceholderData} failed={page.isError} onLoad={() => setLimit(Math.min(limit + PAGE_SIZE, MAX_PULL_REQUESTS))} />
      )}
    </QueryState>
  );
}

function PullRequestRow({ pr, oneRepo, repos, today }: { pr: StatsPullRequest; oneRepo: boolean; repos: readonly string[]; today: number }) {
  const label = prLabel(pr.url);
  const number = label.startsWith(`${pr.repo}#`) ? label.slice(pr.repo.length) : null;
  return (
    <li className="flex flex-col gap-x-4 gap-y-0.5 border-b border-line py-2 md:flex-row md:items-center md:justify-between">
      <TextLink to={`/tasks/${pr.taskId}`} className="min-w-0 truncate text-ui" title={pr.taskTitle}>{pr.taskTitle}</TextLink>
      <span className="flex min-w-0 shrink-0 items-center gap-1.5 font-mono text-meta-sm text-muted md:max-w-[50%]">
        <PullRequestIcon state={pr.state} />
        <ExternalLink href={pr.url} title={pr.url} className="min-w-0 truncate">{number === null ? label : `${oneRepo ? "" : repoName(pr.repo, repos)}${number}`}</ExternalLink>
        <span className="shrink-0">{pr.state === null ? "" : `· ${pr.state} `}· {dayText(dayOf(Date.parse(pr.at)), today)}</span>
      </span>
    </li>
  );
}

// ---- Loading ----

function StatsSkeleton({ stat, groups, group }: { stat: StatKey; groups: readonly StatGroup[]; group: StatGroup | undefined }) {
  const widths = ["w-full", "w-2/3", "w-1/2", "w-1/3", "w-1/5"];
  return (
    <>
      <div className={TOTALS}>
        {STAT_KEYS.map((key, i) => (
          <div key={key} className={totalCell(i, key === stat)}>
            <span className={cx(FIGURE, "flex h-[1.25em] items-center")}><SkeletonReveal><SkeletonBar onPanel={key === stat} className="h-5 w-16" /></SkeletonReveal></span>
            <span className={cx("block truncate text-small", key === stat ? "text-fg" : "text-muted")}>{STAT_LABEL[key]}</span>
          </div>
        ))}
      </div>
      <div aria-hidden className="mt-4 flex border-b border-line-strong">
        {groups.map((g) => <span key={g} className={folderTabClass(g === group)}>{GROUP_LABEL[g]}</span>)}
      </div>
      <Skeleton label="Loading stats" className="pt-1.5">
        {widths.map((width) => (
          <div key={width} className="flex h-9 items-center gap-3.5">
            <SkeletonBar className="h-3 w-28 md:w-40" />
            <span className="min-w-0 flex-1"><SkeletonBar className={cx("h-2", width)} /></span>
          </div>
        ))}
      </Skeleton>
    </>
  );
}
