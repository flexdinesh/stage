// Shared instructions: text typed on Agent setup is never lost to someone else's save or to one that is still under way.
import assert from "node:assert/strict";
import { test } from "node:test";
import { afterSave, followSaved, unsaved } from "../src/lib/instructions.ts";

const one = { text: "one", revision: 1 };
const two = { text: "two", revision: 2 };

test("a newer save never replaces typed text, and keeps the revision a save names", () => {
  assert.deepEqual(followSaved({ base: one, text: "one" }, two), { base: two, text: "two" });
  const typed = { base: one, text: "one, and more" };
  assert.equal(followSaved(typed, two), typed);
  // An older read that arrives late changes nothing.
  const now = { base: two, text: "two" };
  assert.equal(followSaved(now, one), now);
});

test("what is typed during a save stays as an unsaved change", () => {
  assert.deepEqual(afterSave({ base: one, text: "two\n" }, "two\n", two), { base: two, text: "two" });
  const more = afterSave({ base: one, text: "two, and more" }, "two", two);
  assert.deepEqual(more, { base: two, text: "two, and more" });
  assert.equal(unsaved(more), true);
  assert.equal(unsaved({ base: two, text: "two \n\n" }), false);
});
