import assert from "node:assert/strict";
import { test } from "node:test";
import { PAGE_SIZE, pageCount, pageRows } from "../src/lib/pages.ts";
import { parseWorkView, recentlyCompletedStart } from "../src/lib/completed.ts";
import { fakeApi } from "./fake-transport.mjs";

test("pageRows keeps page order and shows a row that moved between pages once, where it was first seen", () => {
  const rows = pageRows([[{ id: 9 }, { id: 8 }], [{ id: 8 }, { id: 7 }], []]);
  assert.deepEqual(rows.map((r) => r.id), [9, 8, 7]);
  assert.deepEqual(pageRows([]), []);
});

test("pageCount reads loaded of total while rows remain, else the count", () => {
  assert.equal(pageCount(50, 669), "50 of 669");
  assert.equal(pageCount(669, 669), "669");
  assert.equal(pageCount(0, 0), "0");
});

test("the recently completed read starts an hour back, floored to the hour", () => {
  assert.equal(recentlyCompletedStart(Date.UTC(2026, 11, 7, 10, 42, 13)), "2026-12-07T09:00:00.000Z");
});

test("the view reads from the address; anything unknown is Open", () => {
  for (const view of ["open", "completed", "all"]) assert.equal(parseWorkView(view), view);
  for (const view of [null, "", "finished"]) assert.equal(parseWorkView(view), "open", String(view));
});

test("a task page sends its filters, sort, limit and cursor; the plain list sends no paging", async () => {
  const seen = [];
  const { api } = fakeApi(async (path) => {
    seen.push(path);
    return Response.json({ tasks: [], nextCursor: null, total: 0 });
  });
  await api.taskPage({ completed: true, completedBefore: "2026-11-30T10:00:00Z", sort: "completed", tree: "none", project: 3 }, PAGE_SIZE, "abc");
  await api.tasks({ state: ["done", "backlog"], completed: false });
  const page = new URL(`http://x${seen[0]}`);
  assert.equal(page.pathname, "/tasks");
  assert.deepEqual(Object.fromEntries(page.searchParams), {
    project: "3",
    completedBefore: "2026-11-30T10:00:00Z",
    completed: "true",
    tree: "none",
    sort: "completed",
    limit: "50",
    cursor: "abc",
  });
  assert.deepEqual(Object.fromEntries(new URL(`http://x${seen[1]}`).searchParams), { state: "done,backlog", completed: "false" });
});

test("a tree page sends its view, window, sort and limit; the first page has no cursor", async () => {
  let seen = "";
  const { api } = fakeApi(async (path) => {
    seen = path;
    return Response.json({ trees: [], nextCursor: null, total: 0 });
  });
  await api.treePage({ status: "completed", completedBefore: "2026-11-30T10:00:00Z", sort: "completed" }, PAGE_SIZE);
  const url = new URL(`http://x${seen}`);
  assert.equal(url.pathname, "/trees");
  assert.deepEqual(Object.fromEntries(url.searchParams), { status: "completed", completedBefore: "2026-11-30T10:00:00Z", sort: "completed", limit: "50" });
});
