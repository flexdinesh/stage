// A note's markdown with its checklist boxes tickable, only where the renderer and the server agree on an item.
import type { NoteItem } from "../api/types.ts";
import { markdownToHtml } from "./markdown.ts";

// Private-use characters around an item's number, right after its box: markdown leaves them alone.
const OPEN = "\uE000";
const CLOSE = "\uE001";
const MARKED_BOX = new RegExp(`<input ((?:checked="" )?)disabled="" type="checkbox">\\s*${OPEN}(\\d+)${CLOSE}\\s*`, "g");
const MARKERS = new RegExp(`${OPEN}\\d+${CLOSE} ?|[${OPEN}${CLOSE}]`, "g");

/** A note's HTML (not sanitized) with item `n`'s box enabled and carrying `data-n`. Other boxes stay disabled. */
export function noteHtml(body: string, items: readonly Pick<NoteItem, "n" | "line">[]): string {
  const numbers = new Map(items.map((it) => [it.line, it.n]));
  const text = body.replace(MARKERS, "").split("\n").map((line, i) => {
    const n = numbers.get(i + 1);
    return n === undefined ? line : line.replace(/\[[ xX]\][ \t]+/, (box) => `${box}${OPEN}${n}${CLOSE} `);
  });
  return markdownToHtml(text.join("\n"), { breaks: true })
    .replace(MARKED_BOX, (_box, checked: string, n: string) => `<input ${checked}type="checkbox" data-n="${n}"> `)
    .replace(MARKERS, "");
}
