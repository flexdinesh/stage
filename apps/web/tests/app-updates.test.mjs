import assert from "node:assert/strict";
import { test } from "node:test";
import { browserAppUpdates, buildOf } from "../src/platform/appUpdates.ts";

const page = (build) => `<!doctype html><head><script type="module" crossorigin src="/assets/main-${build}.js"></script>
<link rel="stylesheet" crossorigin href="/assets/main-${build}.css"></head>`;

function setup(first = page("a")) {
  const world = { served: first, stopped: 0, changes: 0 };
  let check = notWatching;
  const updates = browserAppUpdates({
    page: () => first,
    fetchPage: async () => world.served,
    watch(run) {
      check = run;
      return () => void world.stopped++;
    },
  });
  const unsubscribe = updates.subscribe(() => void world.changes++);
  const serve = async (html) => {
    world.served = html;
    check();
    await new Promise(setImmediate);
  };
  return { world, updates, unsubscribe, serve };
}

const notWatching = () => assert.fail("not watching");

test("a build is its hashed files, however the browser writes the page back", () => {
  assert.equal(buildOf(page("a")), buildOf('<link rel="stylesheet" crossorigin="" href="/assets/main-a.css"><script src="/assets/main-a.js" type="module"></script>'));
  assert.notEqual(buildOf(page("a")), buildOf(page("a").replace("main-a.css", "main-b.css")), "styles alone make a build");
  assert.equal(buildOf('<link rel="icon" href="/favicon.svg"><script type="module" src="/src/main.tsx"></script>'), null);
});

test("only a different build is an update, and a rollback ends it", async () => {
  const { updates, serve, world } = setup();
  await serve(page("a"));
  assert.equal(updates.ready(), false);
  await serve(page("b"));
  assert.equal(updates.ready(), true);
  await serve(page("a"));
  assert.equal(updates.ready(), false);
  assert.equal(world.changes, 2);
});

test("an error or a page that isn't the app changes nothing", async () => {
  const { updates, serve } = setup();
  await serve(null);
  await serve("<form>Sign in</form>");
  assert.equal(updates.ready(), false);
  await serve(page("b"));
  await serve("<form>Sign in</form>");
  assert.equal(updates.ready(), true);
});

test("later hides one build, not the next", async () => {
  const { updates, serve } = setup();
  await serve(page("b"));
  updates.dismiss();
  assert.equal(updates.ready(), false);
  await serve(page("b"));
  assert.equal(updates.ready(), false);
  await serve(page("c"));
  assert.equal(updates.ready(), true);
});

test("watching stops with the last subscriber, and an answer survives it", async () => {
  const { updates, unsubscribe, serve, world } = setup();
  await serve(page("b"));
  updates.dismiss();
  unsubscribe();
  assert.equal(world.stopped, 1);
  updates.subscribe(() => {});
  assert.equal(updates.ready(), false);
});
