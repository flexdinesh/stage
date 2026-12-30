import assert from "node:assert/strict";
import { test } from "node:test";
import { DESKTOP_OPEN_KEY, desktopOpener, isRecordPath, opensByItself, splitOpenCode } from "../src/lib/desktopOpen.ts";

/** An opener whose app answers after `answers` seconds (null: never), on a clock that only the opener moves. */
function setup({ stored = null, answers = null, fails = false } = {}) {
  const data = new Map(stored === null ? [] : [[DESKTOP_OPEN_KEY, stored]]);
  let now = 0;
  const seen = [];
  const opened = [];
  const opener = desktopOpener({
    storage: { get: (k) => data.get(k) ?? null, set: (k, v) => (v === null ? data.delete(k) : data.set(k, v)) },
    create: async (path) => {
      if (fails) throw new Error("offline");
      return { code: "CODE", link: `stage:/${path}?open=CODE` };
    },
    opened: async () => answers !== null && now >= answers * 1000,
    openApp: (link) => opened.push(link),
    wait: async (ms) => void (now += ms),
  });
  opener.subscribe(() => {
    const { card } = opener.state();
    if (card !== seen.at(-1)) seen.push(card);
  });
  return { opener, opened, seen: () => seen.filter((c) => c !== null), stored: () => data.get(DESKTOP_OPEN_KEY) ?? null };
}

test("a confirmed click makes this browser's links follow", async () => {
  const s = setup({ answers: 2 });
  await s.opener.open("/tasks/12", false);
  assert.deepEqual(s.opened, ["stage://tasks/12?open=CODE"]);
  assert.deepEqual(s.seen(), ["first"]);
  assert.equal(s.stored(), "on");
  await s.opener.open("/tasks/13", true);
  assert.equal(s.opener.state().card, "opened");
});

test("an app that never answers stops links going there; only a click says so", async () => {
  for (const [auto, cards] of [[true, []], [false, ["missed"]]]) {
    const s = setup({ stored: "on" });
    await s.opener.open("/tasks/12", auto);
    assert.deepEqual(s.seen(), cards);
    assert.equal(s.stored(), "off");
  }
});

test("a late answer still counts", async () => {
  const s = setup({ answers: 40 });
  await s.opener.open("/tasks/12", false);
  assert.deepEqual(s.seen(), ["missed", "first"]);
  assert.equal(s.stored(), "on");
});

test("keeping links in the browser wins over an answer on its way", async () => {
  const s = setup({ stored: "on", answers: 3 });
  const open = s.opener.open("/tasks/12", true);
  s.opener.keep();
  await open;
  assert.equal(s.stored(), "off");
});

test("a server that does not answer teaches nothing about the app", async () => {
  const s = setup({ stored: "on", fails: true });
  await s.opener.open("/tasks/12", true);
  assert.deepEqual([s.opened, s.seen(), s.stored()], [[], [], "on"]);
});

test("links go to the app by themselves once it opened, or on a first try while it is in use", () => {
  assert.deepEqual([["on", false], [null, true], [null, false], ["off", true]].map(([s, recent]) => opensByItself(s, recent)), [true, true, false, false]);
});

test("only record pages go to the app", () => {
  for (const path of ["/tasks/12", "/t/5/trees/3?entry=2", "/goals/1", "/schedules/1", "/projects/1"]) assert.equal(isRecordPath(path), true, path);
  for (const path of ["/", "/tasks", "/settings", "/tasks/12/session", "/connections/1/sessions/x", "/t/5"]) assert.equal(isRecordPath(path), false, path);
});

test("the app opens the path without the browser's code", () => {
  assert.deepEqual(splitOpenCode("/tasks/12?entry=4&open=ABC234"), { path: "/tasks/12?entry=4", code: "ABC234" });
  assert.deepEqual(splitOpenCode("/tasks/12?open=ABC234"), { path: "/tasks/12", code: "ABC234" });
  assert.deepEqual(splitOpenCode("/tasks/12?entry=4"), { path: "/tasks/12?entry=4", code: null });
});
