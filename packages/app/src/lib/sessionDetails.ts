// The Session header's details: every fact a session's harness reports, in its own words, then what Stage fills in.
// Pure: no harness is named here; a harness that reports less shows less.
import type { HarnessFact, ReportedSession } from "../api/types.ts";
import type { LaunchPart } from "./capabilities.ts";
import { modelName } from "./format.ts";

export interface SessionDetail extends Pick<HarnessFact, "id" | "label" | "value" | "tone" | "link"> {
  /** Chosen at launch; the harness does not say what the session runs with. */
  chosen?: boolean;
}

/** Facts that say how a session runs; launch choices, branch and directory follow the last of them. */
const SETTINGS = new Set(["provider", "model", "executedModel", "effort", "variant", "permission", "approvals", "sandbox", "mode"]);

export function sessionDetails({ facts = [], reported, choices = [], modeLabel }: {
  facts?: readonly HarnessFact[] | undefined;
  reported?: ReportedSession | undefined;
  /** The current attempt's launch choices; a fact with the same ID replaces one. */
  choices?: readonly (LaunchPart & { id: string })[];
  modeLabel?: string | undefined;
}): SessionDetail[] {
  const settings: SessionDetail[] = facts.filter((f) => SETTINGS.has(f.id));
  const known = new Set(facts.map((f) => f.id));
  const add = (detail: SessionDetail) => {
    if (detail.value === "" || known.has(detail.id)) return;
    known.add(detail.id);
    settings.push(detail);
  };
  // An older worker, or a session last read before its harness sent facts: the settings it did report.
  add({ id: "model", label: "Model", value: modelName(reported?.model ?? "") ?? "" });
  add({ id: "permission", label: "Permission", value: reported?.permission ?? "" });
  add({ id: "mode", label: modeLabel || "Interaction mode", value: reported?.mode ?? "" });
  const branch = reported?.branch ?? "";
  for (const { id, label, value } of choices) {
    if (id === "branch" && branch !== "") continue;
    add({ id, label, value, chosen: true });
  }
  add({ id: "branch", label: "Branch", value: branch });
  add({ id: "directory", label: "Directory", value: reported?.directory ?? "" });
  return [...settings, ...facts.filter((f) => !SETTINGS.has(f.id))];
}
