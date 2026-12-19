import assert from "node:assert/strict";
import { test } from "node:test";
import { SheetDrag } from "../src/lib/sheet-drag.ts";

const at = (clientY, clientX = 0, identifier = 1) => ({ identifier, clientX, clientY });

/** Drags through `[y, ms]` points from 0 and lets go: whether the sheet closes. */
function closes(...points) {
  const drag = new SheetDrag();
  drag.start(at(0), 0);
  for (const [y, ms] of points) drag.move(at(y), ms);
  return drag.release();
}

test("a long drag or a flick closes the sheet; a short slow one, or one pulled back up, does not", () => {
  assert.equal(closes([60, 300], [130, 700]), true);
  assert.equal(closes([30, 20], [70, 60]), true);
  assert.equal(closes([30, 300], [60, 700]), false);
  assert.equal(closes([60, 300], [130, 700], [40, 1000]), false);
  assert.equal(closes(), false);
});

test("scrolling up, sideways moves and another finger never move the sheet", () => {
  for (const next of [at(-40), at(20, 60), at(200, 0, 2)]) {
    const drag = new SheetDrag();
    drag.start(at(0), 0);
    assert.equal(drag.move(next, 100), false);
    assert.equal(drag.move(at(300), 400), false);
    assert.equal(drag.release(), false);
  }
});
