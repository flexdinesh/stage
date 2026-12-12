import assert from "node:assert/strict";
import { test } from "node:test";
import { FAVICON_IDLE, FAVICON_NEED, browserAttention, faviconHref } from "../src/platform/attention.ts";

test("favicon is idle while the count is unknown or zero", () => {
  assert.equal(faviconHref(undefined), FAVICON_IDLE);
  assert.equal(faviconHref(0), FAVICON_IDLE);
});

test("favicon shows the yellow step while anything needs input", () => {
  assert.equal(faviconHref(1), FAVICON_NEED);
  assert.equal(faviconHref(12), FAVICON_NEED);
});

test("favicon follows the server's icon version", () => {
  assert.equal(faviconHref(0, "abc123"), `${FAVICON_IDLE}?v=abc123`);
  assert.equal(faviconHref(2, "abc123"), `${FAVICON_NEED}?v=abc123`);
  assert.equal(faviconHref(2, ""), FAVICON_NEED);
});

test("a new icon version swaps the favicon in the current attention state", () => {
  const hrefs = [];
  const a = browserAttention({ setFavicon: (h) => hrefs.push(h), badge: null });
  a.setNeedsInput(3);
  a.set({ iconVersion: "v1", name: "stage · studio" });
  a.set({ iconVersion: "v1", name: "stage · studio" });
  a.setNeedsInput(0);
  assert.deepEqual(hrefs, [FAVICON_NEED, `${FAVICON_NEED}?v=v1`, `${FAVICON_IDLE}?v=v1`]);
});
