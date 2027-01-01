// Notes (ADR 0043): markdown with checklists. The server numbers a note's checklist items (`items`) and every tick goes by
// that number. Rendering them is lib/noteHtml.ts, which loads with the markdown parser.
import type { Note, NoteSummary } from "../api/types.ts";

export const NEW_NOTE_PATH = "/notes/new";

/** A new note's page with its project or task filled in. */
export function newNotePath({ projectId, taskId }: { projectId?: number; taskId?: number }): string {
  const params = new URLSearchParams();
  if (projectId !== undefined) params.set("projectId", String(projectId));
  if (taskId !== undefined) params.set("taskId", String(taskId));
  return `${NEW_NOTE_PATH}?${params.toString()}`;
}

type Ticks = Pick<NoteSummary, "items" | "unticked">;

/** "3 left", "all done", or null for a note without a checklist. */
export const noteProgress = (n: Ticks): string | null => (n.items.length === 0 ? null : n.unticked === 0 ? "all done" : `${n.unticked} left`);

export const allTicked = (n: Ticks): boolean => n.items.length > 0 && n.unticked === 0;

/** The first open step's text, or null. */
export const nextStep = (n: Pick<NoteSummary, "items">): string | null => n.items.find((it) => !it.done)?.text ?? null;

/** The first line of a note's text without its block markers, or null. */
export function firstLine(body: string): string | null {
  for (const line of body.split("\n")) {
    const text = line.replace(/^\s*(?:(?:#{1,6}|[-*+]|\d{1,9}[.)])\s+|>\s*)+/, "").trim();
    if (text !== "" && !/^(?:`{3}|~{3}|[-*_]{3,}$)/.test(text)) return text;
  }
  return null;
}

/** What "Copy markdown" copies. */
export const noteMarkdown = (n: Pick<Note, "title" | "body">): string => (n.body === "" ? `# ${n.title}\n` : `# ${n.title}\n\n${n.body}\n`);

/** The note as it reads once item `n` is `done`, shown until the server answers. */
export function tickSummary<T extends Ticks>(note: T, n: number, done: boolean): T {
  const items = note.items.map((it) => (it.n === n ? { ...it, done } : it));
  return { ...note, items, unticked: items.filter((it) => !it.done).length };
}

export function tickNote(note: Note, n: number, done: boolean): Note {
  const line = note.items.find((it) => it.n === n)?.line;
  const body = note.body.split("\n").map((text, i) => (i + 1 === line ? text.replace(/\[[ xX]\]/, done ? "[x]" : "[ ]") : text)).join("\n");
  return { ...tickSummary(note, n, done), body };
}

export interface TextEdit {
  text: string;
  caret: number;
}

const LIST_LINE = /^(\s*)(?:([-*+])|(\d{1,9})([.)]))(\s+)(\[[ xX]\]\s+)?(.*)$/;

/** Enter inside a list: the next item, or the end of the list on an empty one. Null: a plain line break. */
export function continueList(text: string, caret: number): TextEdit | null {
  const start = text.lastIndexOf("\n", caret - 1) + 1;
  const m = LIST_LINE.exec(text.slice(start, caret));
  if (m === null) return null;
  const [, indent = "", bullet, number, delimiter = "", gap = " ", box, rest = ""] = m;
  if (rest === "") return { text: text.slice(0, start) + text.slice(caret), caret: start };
  const marker = bullet ?? `${Number(number) + 1}${delimiter}`;
  const next = `\n${indent}${marker}${gap}${box === undefined ? "" : "[ ] "}`;
  return { text: text.slice(0, caret) + next + text.slice(caret), caret: caret + next.length };
}

/** The caret's line as a checklist item; a list line keeps its marker, an item stays as it is. */
export function makeChecklistItem(text: string, caret: number): TextEdit {
  const start = text.lastIndexOf("\n", caret - 1) + 1;
  const found = text.indexOf("\n", start);
  const end = found === -1 ? text.length : found;
  const line = text.slice(start, end);
  const m = LIST_LINE.exec(line);
  if (m?.[6] !== undefined) return { text, caret };
  const [, indent = "", bullet, number, delimiter = "", gap = " ", , rest = line] = m ?? [];
  const marker = bullet ?? (number === undefined ? "-" : `${number}${delimiter}`);
  const next = `${indent}${marker}${gap}[ ] ${rest}`;
  return { text: text.slice(0, start) + next + text.slice(end), caret: caret + next.length - line.length };
}
