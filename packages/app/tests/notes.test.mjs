import assert from "node:assert/strict";
import { test } from "node:test";
import { noteHtml } from "../src/lib/noteHtml.ts";
import { DEFAULT_STEPS_FOLD, continueList, makeChecklistItem, newSteps, noteProgress, parseStepsFold, tickNote, toggleStepsFold } from "../src/lib/notes.ts";

const boxes = (html) => [...html.matchAll(/<input ([^>]*)>\s*([^<\n]*)/g)].map(([, attrs, text]) => [/data-n="(\d+)"/.exec(attrs)?.[1] ?? null, attrs.includes("checked"), text]);

test("each box ticks the item the server numbered, and one it did not number is not tickable", () => {
  const body = "- [ ] one\n  - [x] nested\n\ntext\n\n1. [ ] loose\n\n   details\n\n> - [ ] quoted\n\n```\n- [ ] code\n```";
  const items = [{ n: 1, line: 1 }, { n: 2, line: 2 }, { n: 3, line: 6 }];
  const html = noteHtml(body, items);
  assert.deepEqual(boxes(html), [["1", false, "one"], ["2", true, "nested"], ["3", false, "loose"], [null, false, "quoted"]]);
  assert.match(html, /- \[ \] code/);
  assert.doesNotMatch(html, /[\uE000\uE001]/);
  assert.doesNotMatch(noteHtml("- [ ] a <img src=x onerror=1>", [{ n: 1, line: 1 }]), /<img/);
  // A marker typed into a note never names an item.
  assert.deepEqual(boxes(noteHtml("- [ ] \uE0009\uE001 a", [])), [[null, false, "a"]]);
});

test("a tick changes only its own box", () => {
  const note = { body: "- [ ] a [ ] b\n- [x] c", items: [{ n: 1, line: 1, text: "a [ ] b", done: false }, { n: 2, line: 2, text: "c", done: true }], unticked: 1 };
  const ticked = tickNote(note, 1, true);
  assert.equal(ticked.body, "- [x] a [ ] b\n- [x] c");
  assert.equal(noteProgress(note), "1 left");
  assert.equal(noteProgress(ticked), "all done");
  assert.equal(tickNote(ticked, 1, false).body, note.body);
});

const enter = (text) => continueList(text, text.length)?.text ?? null;

test("Enter continues a list and leaves it on an empty item", () => {
  assert.equal(enter("- [x] done"), "- [x] done\n- [ ] ");
  assert.equal(enter("  9. nine"), "  9. nine\n  10. ");
  assert.equal(enter("- a\n- "), "- a\n");
  assert.equal(enter("plain"), null);
  assert.deepEqual(makeChecklistItem("a\n- b", 5), { text: "a\n- [ ] b", caret: 9 });
  assert.deepEqual(makeChecklistItem("", 0), { text: "- [ ] ", caret: 6 });
  assert.deepEqual(makeChecklistItem("- [x] b", 7), { text: "- [x] b", caret: 7 });
});

const stepsNote = (id, done) => ({ id, items: done.map((d, i) => ({ n: i + 1, line: i + 1, text: `step ${i + 1}`, done: d })), unticked: done.filter((d) => !d).length });
const storeFold = (fold) => parseStepsFold(JSON.stringify(fold));
const freshOf = (fold, notes) => notes.map((n) => newSteps(fold, n));

test("a folded Steps for you counts the open steps added since, and opening it keeps the marks until it folds again", () => {
  const folded = storeFold(toggleStepsFold(DEFAULT_STEPS_FOLD, [stepsNote(1, [false, false]), stepsNote(2, [false]), stepsNote(3, [false])]));
  assert.equal(folded.folded, true);
  // Ticking is not new; a step added to a listed note is, and so is every open step of a note first listed since.
  const now = [stepsNote(1, [true, false]), stepsNote(2, [true, false]), stepsNote(4, [true, false, false])];
  assert.deepEqual(freshOf(folded, now), [0, 1, 2]);

  const opened = storeFold(toggleStepsFold(folded, now));
  assert.equal(opened.folded, false);
  assert.deepEqual(freshOf(opened, now), [0, 1, 2]);
  // Ticked off, a new step is no longer marked; one added while open never is.
  assert.deepEqual(freshOf(opened, [stepsNote(1, [true, false, false]), stepsNote(2, [true, true])]), [0, 0]);
  assert.deepEqual(freshOf(toggleStepsFold(opened, now), now), [0, 0, 0]);

  for (const raw of [null, "", "{", "null", "[]", '{"folded":1}']) assert.deepEqual(parseStepsFold(raw), DEFAULT_STEPS_FOLD, String(raw));
  assert.deepEqual(parseStepsFold('{"folded":true,"seen":{"1":2,"2":"x"}}'), { folded: true, seen: { 1: 2 }, fresh: {} });
});
