import type { SessionDetail } from "../../lib/sessionDetails.ts";
import { factTone } from "../HarnessPresentation.tsx";
import { ExternalLink, cx } from "../ui.tsx";

/** Values longer than this (paths, session IDs) take two columns. */
const WIDE = 22;

/** What a session's harness reports about it, as labelled values: two columns on phone, as many as fit on laptop. */
export function SessionDetails({ details, harness }: { details: readonly SessionDetail[]; harness: string }) {
  if (details.length === 0) return null;
  return (
    <dl
      aria-label={`${harness} session details`}
      className="grid grid-cols-2 gap-x-5 gap-y-3 border-t border-line px-3 py-3 md:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))]"
    >
      {details.map((d) => (
        <div key={d.id} className={cx("min-w-0", d.value.length > WIDE && "col-span-2")}>
          <dt className="text-meta text-muted">{d.label}</dt>
          <dd className={cx("font-mono text-detail wrap-anywhere", factTone[d.tone ?? "neutral"])}>
            {d.link ? <ExternalLink href={d.link}>{d.value}</ExternalLink> : d.value}
            {d.chosen ? <span className="block font-sans text-meta text-muted">chosen at launch</span> : null}
          </dd>
        </div>
      ))}
    </dl>
  );
}
