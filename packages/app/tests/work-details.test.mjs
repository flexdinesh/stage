import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import test from "node:test";
import { prLabel } from "../src/lib/result.ts";
import { showsWork, workDraft, workRequest, workView } from "../src/lib/workDetails.ts";

const PR = "https://github.com/o/r/pull/9";
const work = {
  pullRequests: [{ url: PR, state: "open" }], branch: "feat/x", worktree: "/w", links: [{ label: "CI", url: "https://ci.example/1" }],
  updatedAt: "2026-12-28T00:00:00Z", updatedBy: "agent",
};

test("Work shows once a task has run or something was recorded, and drops what is not a web link", () => {
  assert.equal(showsWork({ state: "backlog", launchAttempt: 0 }), false);
  assert.equal(showsWork({ state: "backlog", launchAttempt: 0, work }), true);
  assert.equal(showsWork({ state: "backlog", launchAttempt: 1 }), true);
  assert.equal(showsWork({ state: "running", launchAttempt: 0 }), true);
  assert.equal(workView(undefined), null);
  assert.equal(workView({ ...work, branch: undefined, worktree: undefined, pullRequests: [{ url: "javascript:alert(1)" }], links: [] }), null);
  assert.equal(prLabel(PR), "o/r#9");
  assert.equal(prLabel("https://gitlab.example/g/p/-/merge_requests/3"), "g/p#3");
  assert.equal(prLabel("https://review.example/c/77"), "review.example/c/77");
});

test("an edit sends only what changed, so an agent's update to another field stays", () => {
  const draft = workDraft(work);
  assert.equal(workRequest(work, draft), null);
  assert.deepEqual(workRequest(work, { ...draft, branch: " " }), { branch: "", replace: true });
  assert.deepEqual(workRequest(work, { ...draft, pullRequests: [{ key: 0, url: PR, state: "" }, { key: 1, url: " ", state: "open" }] }), { pullRequests: [{ url: PR }], replace: true });
  assert.deepEqual(workRequest(work, { ...draft, links: [] }), { links: [], replace: true });
  assert.deepEqual(workRequest(undefined, { ...workDraft(undefined), links: [{ key: 0, label: "", url: "https://docs.example/x" }] }),
    { links: [{ label: "docs.example/x", url: "https://docs.example/x" }], replace: true });
});

test("task lists show no work details", () => {
  const dir = new URL("../src/", import.meta.url);
  const users = readdirSync(dir, { recursive: true }).filter((f) => f.endsWith(".tsx") && /WorkDetails\.tsx"/.test(readFileSync(new URL(f, dir), "utf8")));
  assert.deepEqual(users.toSorted(), ["components/trees/TreeNodePanel.tsx", "pages/DevUiPage.tsx", "pages/TaskDetailPage.tsx"]);
});
