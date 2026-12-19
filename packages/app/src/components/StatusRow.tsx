import { Link } from "react-router";
import { useHarnesses, useMachines } from "../api/queries.ts";
import { useConnectionStatuses } from "../harnesses/index.ts";
import { machineSetupState } from "../lib/machines.ts";
import { CHECKING_STATE, connectionStatusItem, statusTargets, unreachableDetail, type StatusDetail, type StatusView } from "../lib/connections.ts";
import { statusGroups, statusRow, type StatusItem, type StatusRow as Row, type StatusTone } from "../lib/status.ts";
import { HarnessLabel } from "./HarnessMark.tsx";
import { IconStep } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { InlineError, Marker, Meta, PanelHeader, Row as ListRow, RowList, SkeletonLine, cx, linkClass } from "./ui.tsx";

/** Detail per item key, for the panel. */
type Details = Record<string, StatusDetail>;

/**
 * The status sentence, kind and tone, and each item's detail lines: every set-up connection on every machine, read on
 * its machine. A machine that cannot answer counts its connections as problems; with two or more machines the panel
 * has a section per machine.
 */
export function useStatus(): { row: Row; details: Details } {
  const harnesses = useHarnesses();
  const { machines, data } = useMachines();
  // Until connections and machines load, keep checking.
  const loaded = harnesses.loaded && data !== undefined;
  const targets = loaded ? statusTargets(machines, harnesses.connection) : [];
  const reads = useConnectionStatuses(
    targets.filter((t) => machineSetupState(t.machine) === "ready"),
    harnesses.kindName,
  );
  const live = new Map<number, StatusView>(reads.map(({ connection, view }) => [connection.connectionId, view]));
  const grouped = machines.length > 1;
  const items: StatusItem[] = [];
  const details: Details = {};
  for (const target of targets) {
    const entry = live.get(target.connectionId);
    const item = connectionStatusItem(target, harnesses.kindName(target.harness), entry?.summary, grouped);
    items.push(item);
    details[item.key] = entry?.detail ?? { lines: unreachableDetail(target.machine), error: null };
  }
  return { row: statusRow(items, { checking: !loaded, empty: "Connect a harness" }), details };
}

const TEXT: Record<StatusTone, string> = { ok: "text-muted", idle: "text-muted", need: "text-need-fg", bad: "text-bad" };

/** One ruled line per item, each linking to Settings › Connections. */
function StatusItems({ items, details, touch, onPick }: { items: StatusItem[]; details: Details; touch: boolean; onPick?: (() => void) | undefined }) {
  return (
    <RowList>
      {items.map((i) => {
        const d = details[i.key];
        return (
          <ListRow key={i.key} bare>
            <Link
              to="/settings/connections"
              onClick={onPick}
              className={cx("grid grid-cols-[6px_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-0.5 px-3 py-row hover:bg-panel focus-visible:-outline-offset-2", touch && "px-4")}
            >
              <Marker tone={i.tone} />
              <span className={cx("truncate text-ui", i.tone === "need" || i.tone === "bad" ? TEXT[i.tone] : "text-fg")}>{i.harness === undefined ? i.name : <HarnessLabel kind={i.harness} />}</span>
              <span className={cx("font-mono text-meta", TEXT[i.tone])}>{i.state === CHECKING_STATE ? <SkeletonLine label={i.state} className="w-16" /> : i.state}</span>
              {d?.lines.map((l) => (
                <Meta key={l} small className={cx("col-start-2 col-end-4", touch ? "wrap-anywhere" : "truncate")}>
                  {l}
                </Meta>
              ))}
              {d?.error == null ? null : <InlineError className="col-start-2 col-end-4 line-clamp-2">{d.error}</InlineError>}
            </Link>
          </ListRow>
        );
      })}
    </RowList>
  );
}

/**
 * The Status section (settings menu, phone More sheet): a "Status" header with the item count and a Connections link,
 * then each item; from two machines up, a header per machine. `touch` sizes rows for the phone and wraps
 * their details instead of cutting them.
 */
export function StatusPanel({ row, details, touch = false, onPick }: { row: Row; details: Details; touch?: boolean; onPick?: () => void }) {
  const groups = statusGroups(row.items);
  const only = groups.length === 1 ? groups[0] : undefined;
  return (
    <section aria-label="Status">
      <PanelHeader
        title="Status"
        {...(touch ? { className: "px-4" } : {})}
        meta={row.items.length === 0 ? undefined : row.items.length}
        actions={
          <Link
            to="/settings/connections"
            onClick={onPick}
            className={cx(linkClass("muted"), "flex items-center gap-1 text-small", touch && "min-h-11")}
          >
            Connections
            <IconStep />
          </Link>
        }
      />
      {groups.length === 0 ? (
        <p className={cx("flex items-center gap-2 px-3 text-ui text-muted", touch ? "min-h-11 px-4" : "min-h-9")}>
          <Marker tone={row.tone} />
          {row.kind === "checking" ? <SkeletonLine label="Checking connections" className="w-40" /> : "No harness connected yet"}
        </p>
      ) : only !== undefined ? (
        <StatusItems items={only.items} details={details} touch={touch} onPick={onPick} />
      ) : (
        groups.map(({ group, items }) => (
          <section key={items[0]?.machineId ?? group} aria-label={group}>
            <PanelHeader as="h3" {...(touch ? { className: "px-4" } : {})} title={items[0]?.machine === group ? <MachineName name={group} look={items[0].machineLook} /> : group} meta={items.length} />
            <StatusItems items={items} details={details} touch={touch} onPick={onPick} />
          </section>
        ))
      )}
    </section>
  );
}

/** The phone More tab's marker tone: only when something needs attention. */
export function useStatusAlert(): StatusTone | null {
  const { row } = useStatus();
  return row.tone === "need" || row.tone === "bad" ? row.tone : null;
}

