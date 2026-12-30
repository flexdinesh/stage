// How the Stats page counts (DESIGN.md "Stats", docs/api/stats.md). The API counts work by the raw project, model,
// machine and harness it ran with; here those get the names people know, rows that share a name become one, and the
// filters narrow them. Pure: no React.
import type { PullRequestState, StatsPullRequests, StatsRun, StatsTree, StatsWork } from "../api/types.ts";
import { modelName } from "./format.ts";
import { PULL_REQUEST_STATES } from "./workDetails.ts";

export const STAT_KEYS = ["tasks", "trees", "sessions", "hours", "prs"] as const;
export type StatKey = (typeof STAT_KEYS)[number];
export type WorkStat = Exclude<StatKey, "prs">;

export const WORK_GROUPS = ["project", "model", "machine", "harness"] as const;
export type WorkGroup = (typeof WORK_GROUPS)[number];
export const PR_GROUPS = ["repo", "state", "list"] as const;
export type PrGroup = (typeof PR_GROUPS)[number];
export type StatGroup = WorkGroup | PrGroup;

/** What a filter or a row holds: a group's value. "" is work that recorded none. */
export type WorkKeys = Record<WorkGroup, string>;
export type StatFilters = Partial<Record<Exclude<StatGroup, "list">, string>>;

/** The API's word for a pull request with no recorded state. */
export const NO_PR_STATE = "none";
export type PrStateFilter = PullRequestState | typeof NO_PR_STATE;

interface WorkCell {
  keys: WorkKeys;
  tasks: number;
  sessions: number;
  /** Seconds. */
  hours: number;
}

export interface StatsWorkData {
  work: WorkCell[];
  trees: WorkKeys[][];
}

export interface StatRow {
  key: string;
  value: number;
}

const lastPart = (path: string) => path.split("/").at(-1) ?? path;

/** A model as people name it: no harness key around it, no provider before it ("" when none was recorded). */
const plainModel = (key: string) => lastPart(modelName(key) ?? "");

/** Names each count's model and machine (`machine`: a machine id's label), so the same one from two connections is one. */
export function statsWork(data: { work: readonly StatsWork[]; trees: readonly StatsTree[] }, machine: (id: number) => string): StatsWorkData {
  const keys = (run: StatsRun): WorkKeys => ({
    project: String(run.projectId),
    model: plainModel(run.model),
    machine: run.machineId === null ? "" : machine(run.machineId),
    harness: run.harness ?? "",
  });
  return {
    work: data.work.map((w) => ({ keys: keys(w), tasks: w.tasks, sessions: w.sessions, hours: w.runSeconds })),
    trees: data.trees.map((t) => t.runs.map(keys)),
  };
}

const matches = (keys: WorkKeys, filters: StatFilters) => WORK_GROUPS.every((g) => filters[g] === undefined || filters[g] === keys[g]);

/** A work stat over what the filters leave: hours in seconds. A tree counts once when any of its runs match. */
export function workTotal(data: StatsWorkData, stat: WorkStat, filters: StatFilters): number {
  if (stat === "trees") return data.trees.filter((runs) => runs.some((keys) => matches(keys, filters))).length;
  return data.work.reduce((sum, cell) => sum + (matches(cell.keys, filters) ? cell[stat] : 0), 0);
}

function ranked(counts: Map<string, number>): StatRow[] {
  return [...counts].map(([key, value]) => ({ key, value })).filter((row) => row.value > 0).toSorted((a, b) => b.value - a.value || a.key.localeCompare(b.key));
}

/** A work stat by one group, most first. A tree counts once under each value its matching runs had. */
export function workRows(data: StatsWorkData, stat: WorkStat, group: WorkGroup, filters: StatFilters): StatRow[] {
  const counts = new Map<string, number>();
  const add = (key: string, value: number) => counts.set(key, (counts.get(key) ?? 0) + value);
  if (stat === "trees") {
    for (const runs of data.trees) {
      for (const key of new Set(runs.filter((keys) => matches(keys, filters)).map((keys) => keys[group]))) add(key, 1);
    }
  } else {
    for (const cell of data.work) if (matches(cell.keys, filters)) add(cell.keys[group], cell[stat]);
  }
  return ranked(counts);
}

const prKeys = (p: StatsPullRequests) => ({ repo: p.repo, state: p.state ?? NO_PR_STATE });
const prMatches = (p: StatsPullRequests, { repo, state }: StatFilters) => {
  const keys = prKeys(p);
  return (repo === undefined || repo === keys.repo) && (state === undefined || state === keys.state);
};

export const prTotal = (prs: readonly StatsPullRequests[], filters: StatFilters) =>
  prs.reduce((sum, p) => sum + (prMatches(p, filters) ? p.count : 0), 0);

export function prRows(prs: readonly StatsPullRequests[], group: Exclude<PrGroup, "list">, filters: StatFilters): StatRow[] {
  const counts = new Map<string, number>();
  for (const p of prs) if (prMatches(p, filters)) counts.set(prKeys(p)[group], (counts.get(prKeys(p)[group]) ?? 0) + p.count);
  return ranked(counts);
}

export const prStateFilter = (value: string): PrStateFilter | undefined =>
  value === NO_PR_STATE ? value : PULL_REQUEST_STATES.find((s) => s === value);

/** `owner/repo` as `repo`, unless another owner's has the same name. */
export function repoName(repo: string, all: readonly string[]): string {
  return all.some((other) => other !== repo && lastPart(other) === lastPart(repo)) ? repo : lastPart(repo);
}

// ---- Groups ----

/** The groups a stat has. In one project's scope there is no project to pick. */
export function statGroups(stat: StatKey, scoped: boolean): readonly StatGroup[] {
  if (stat === "prs") return PR_GROUPS;
  return scoped ? WORK_GROUPS.filter((g) => g !== "project") : WORK_GROUPS;
}

const filtered = (group: StatGroup, filters: StatFilters) => group !== "list" && filters[group] !== undefined;

/** The group on show: the asked one, else the first that is not a filter already. */
export function shownGroup(groups: readonly StatGroup[], asked: string | null, filters: StatFilters): StatGroup | undefined {
  return groups.find((g) => g === asked && !filtered(g, filters)) ?? groups.find((g) => !filtered(g, filters));
}

/** Where picking a row of `group` leads: a pull request filter to the list, else the next open group. Undefined: nowhere. */
export function nextGroup(groups: readonly StatGroup[], group: StatGroup, filters: StatFilters): StatGroup | undefined {
  if (groups.includes("list")) return group === "list" ? undefined : "list";
  const at = groups.indexOf(group);
  return [...groups.slice(at + 1), ...groups.slice(0, at)].find((g) => !filtered(g, filters));
}

// ---- Words ----

const count = (n: number) => Math.round(n).toLocaleString("en-US");

/** A stat as a figure and its unit: 1,154; 531 h; 3.4 h; 40 m. `value` is seconds for hours. */
export function statFigure(stat: StatKey, value: number): { figure: string; unit: string } {
  if (stat !== "hours") return { figure: count(value), unit: "" };
  const hours = value / 3600;
  if (hours > 0 && hours < 0.95) return { figure: count(Math.max(1, value / 60)), unit: "m" };
  return { figure: hours < 9.95 ? String(Math.round(hours * 10) / 10) : count(hours), unit: "h" };
}

export function statText(stat: StatKey, value: number): string {
  const { figure, unit } = statFigure(stat, value);
  return figure + unit;
}

/** A row's part of the total: "42%", "<1%". */
export function shareText(value: number, total: number): string {
  if (total <= 0) return "0%";
  const share = (value / total) * 100;
  return share > 0 && share < 0.5 ? "<1%" : `${Math.round(share)}%`;
}
