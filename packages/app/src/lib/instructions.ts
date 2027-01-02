// Shared instructions (DESIGN.md "Agent setup", docs/adr/0052-shared-instructions.md): what the page's field keeps of unsaved
// text, and how a machine's files read.
import type { InstructionsFile, MachineInstructions, SharedInstructions } from "../api/types.ts";
import type { ChipTone } from "../components/ui/tone.tsx";

export const AGENT_SETUP_PATH = "/agent-setup";
export const AGENT_SETUP_META = "what every agent should know, on the machines you choose";

type Saved = Pick<SharedInstructions, "text" | "revision">;

/** The field's text, and the save it started from: saving names that one's revision. */
export interface InstructionsEdit {
  base: Saved;
  text: string;
}

/** As the server keeps it, so only a real change counts as one. */
const kept = (text: string) => text.replaceAll("\r\n", "\n").replace(/[ \t\n]+$/, "");

export const unsaved = (edit: InstructionsEdit): boolean => kept(edit.text) !== edit.base.text;

/** After a read: a newer save shows by itself only where no typed text would go. */
export function followSaved(edit: InstructionsEdit, saved: Saved): InstructionsEdit {
  return saved.revision > edit.base.revision && !unsaved(edit) ? { base: saved, text: saved.text } : edit;
}

/** After `sent` was saved: what was typed meanwhile stays, as a change to it. */
export function afterSave(edit: InstructionsEdit, sent: string, saved: Saved): InstructionsEdit {
  return { base: saved, text: edit.text === sent ? saved.text : edit.text };
}

export function saveLabel(machines: number): string {
  return machines === 0 ? "Save" : `Save and update ${machines} ${machines === 1 ? "machine" : "machines"}`;
}

/** A reason from the server as its own sentence. */
export const sentence = (text: string) => `${text.charAt(0).toUpperCase()}${text.slice(1)}${/[.!?]$/.test(text) ? "" : "."}`;

/** Why a machine didn't get the text; null when it did, or will by itself. */
export function missedReason(m: Pick<MachineInstructions, "status" | "reason" | "files">): string | null {
  if (m.status === "worker_outdated") return "Its Stage is too old. Update it there first.";
  if (m.status !== "failed") return null;
  const problems = m.files.flatMap((f) => (f.problem === undefined ? [] : [sentence(f.problem.message)]));
  return problems.length > 0 ? [...new Set(problems)].join(" ") : sentence(m.reason ?? "It did not say why");
}

export const fileName = (path: string): string => path.slice(path.lastIndexOf("/") + 1);

export interface FileView {
  tone: ChipTone;
  text: string;
  /** "Use shared" puts the shared text there. */
  use: boolean;
}

/** A file's state. `away`: as its machine last said. */
export function fileView(f: Pick<InstructionsFile, "status" | "hiddenBy" | "problem">, away: boolean): FileView {
  switch (f.status) {
    case "current":
      if (f.hiddenBy !== undefined) return { tone: "need", text: "hidden by an override file", use: false };
      return away ? { tone: "idle", text: "up to date when last seen", use: false } : { tone: "ok", text: "up to date", use: false };
    case "own":
      return { tone: "need", text: "your own file, left alone", use: true };
    case "edited":
      return { tone: "need", text: "changed on this machine", use: true };
    case "removed":
      return { tone: "need", text: "deleted on this machine", use: true };
    case "empty":
      return { tone: "idle", text: "no shared text yet", use: false };
    case "failed":
      return { tone: "bad", text: f.problem?.summary ?? "couldn’t write it", use: false };
    case "left":
      return { tone: "need", text: "changed here, so it stayed", use: false };
  }
}
