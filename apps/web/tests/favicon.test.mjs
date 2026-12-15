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
  const a = browserAttention({ setFavicon: (h) => hrefs.push(h), setInstallIdentity: () => {}, badge: null });
  a.setNeedsInput(3);
  a.set({ iconVersion: "v1", name: "stage · studio" });
  a.set({ iconVersion: "v1", name: "stage · studio" });
  a.setNeedsInput(0);
  assert.deepEqual(hrefs, [FAVICON_NEED, `${FAVICON_NEED}?v=v1`, `${FAVICON_IDLE}?v=v1`]);
});

test("saved identity changes refresh the existing manifest and Home Screen metadata only once", (t) => {
  const touch = { getAttribute() { return this.href; } };
  const title = { content: "Stage" };
  const replacements = [];
  const manifest = {
    href: "/manifest.webmanifest",
    cloneNode() { return { ...this }; },
    replaceWith(link) { replacements.push(link.href); },
  };
  const tags = {
    'link[rel="manifest"]': manifest,
    'link[rel="apple-touch-icon"]': touch,
    'meta[name="apple-mobile-web-app-title"]': title,
  };
  globalThis.document = { querySelector: (selector) => tags[selector] ?? null };
  t.after(() => { delete globalThis.document; });
  const attention = browserAttention();
  attention.set({ iconVersion: "first", name: "Stage" });
  attention.setNeedsInput(1);
  assert.deepEqual(replacements, []);
  assert.equal(touch.href, "/icons/apple-touch-icon.png?v=first");
  assert.equal(attention.iconDownloadUrl("first"), "/icons/icon-512.png?v=first");

  const saved = { iconVersion: "second", name: "Stage · work" };
  attention.set(saved);
  attention.set(saved);
  attention.setNeedsInput(0);
  assert.deepEqual(replacements, ["/manifest.webmanifest"]);
  assert.equal(touch.href, "/icons/apple-touch-icon.png?v=second");
  assert.equal(attention.iconDownloadUrl(saved.iconVersion), "/icons/icon-512.png?v=second");
  assert.equal(title.content, saved.name);
});
