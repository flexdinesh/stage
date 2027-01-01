import assert from "node:assert/strict";
import { test } from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { runnerImport } from "vite";
import { fileURLToPath } from "node:url";
import { notificationPath } from "../src/lib/notification-events.ts";
import { reconcileToasts } from "../src/lib/notification-toasts.ts";
import { fakeApi } from "./fake-transport.mjs";

const review = {
  taskId: 12, attempt: 3, projectId: 5, teamId: 2, accountId: 8, machineId: 1, worker: false, vaultEnabled: true,
  session: { connectionId: 4, externalSessionId: "run" },
  state: "pending_input", expires: "2099-01-01T00:00:00Z", target: "check", key: "example",
  purpose: "<button>Allow</button>", command: { executable: "/opt/check", args: ["two words", "", "<script>", "x".repeat(700), "last"], dir: "/work" },
  ref: "eca07098-4484-4249-a0cd-465436c9eb34", reviewId: "44c1ff39-5260-4329-9b77-a0bc2d1fc1de",
  revision: "c02544c9-43af-4d51-8749-381d03673762", decision: "1d4d6065-72a7-462d-84a0-ceea1d2f0739",
};

test("the actual review renders literal argv, masks supply and refuses mismatched snapshots", async () => {
  const { module } = await runnerImport(fileURLToPath(new URL("../src/components/session/PrivateRequests.tsx", import.meta.url)), { configFile: false });
  const scope = { task: { id: 12, launchAttempt: 3, projectId: 5, session: review.session, reviewId: review.reviewId },
    accountId: 8, teamId: 2, machineId: 1 };
  const render = (changes) => renderToStaticMarkup(createElement(module.ReviewContent, { scope, review: { ...review, ...changes } }));
  const direct = render({});
  assert.match(direct, /type="password"/);
  assert.match(direct, /Allow once/);
  assert.match(direct, /Deny/);
  assert.match(direct, /&lt;button&gt;Allow/);
  assert.match(direct, /&quot;two words&quot;\nArgument 2  &quot;&quot;\nArgument 3  &quot;&lt;script&gt;/);
  assert.match(direct, /Argument 5  &quot;last&quot;\nDirectory/);
  assert.doesNotMatch(direct, /<script>|<form|name=|save/i);
  for (const id of [review.ref, review.revision, review.decision]) assert.ok(!direct.includes(id));
  const supply = render({ command: null });
  assert.match(supply, /Provide once/);
  assert.doesNotMatch(supply, /Allow once/);
  const approval = render({ state: "pending_approval" });
  assert.match(approval, /Allow once/);
  assert.doesNotMatch(approval, /<input/);
  const pin = { id: crypto.randomUUID(), name: review.key, version: 2 };
  const vault = { taskId: 12, attempt: 3, projectId: 5, teamId: 2, accountId: 8, machineId: 1,
    target: "check", revision: crypto.randomUUID(), entries: [pin], lastUsedAt: {} };
  const withVault = (changes, request = review) => renderToStaticMarkup(createElement(module.ReviewContent,
    { scope, review: request, vault: { ...vault, ...changes } }));
  const saved = withVault({});
  assert.match(saved, /Use saved.*example.*v2 once/);
  assert.match(saved, /type="password"/);
  assert.doesNotMatch(saved, / checked=""|in Vault|Allow saved/);
  for (const key of [pin.id, vault.revision]) assert.ok(!saved.includes(key));
  assert.match(withVault({ entries: [] }), /Save.*example.*in Vault/);
  assert.doesNotMatch(withVault({ entries: [{ ...pin, name: "foreign" }] }), /foreign|Use saved/);
  for (const change of [{ target: "other" }, { taskId: 13 }, { attempt: 4 }, { accountId: 7 }, { projectId: 4 },
    { teamId: 1 }, { machineId: 2 }, { entries: [pin, pin] }, { entries: [{ ...pin, version: 0 }] }]) {
    assert.doesNotMatch(withVault(change), /checkbox|Use saved|in Vault/);
  }
  for (const change of [{ command: null }, { state: "pending_approval" }, { worker: true },
    { worker: undefined }, { vaultEnabled: false }, { vaultEnabled: undefined }]) {
    assert.doesNotMatch(withVault({}, { ...review, ...change }), /checkbox|Use saved|in Vault/);
  }
  assert.match(withVault({}, { ...review, worker: true, vaultEnabled: false }), /type="password"/);
  for (const changes of [{ taskId: 11 }, { attempt: 2 }, { projectId: 7 }, { machineId: 2 }, { teamId: 9 }, { accountId: 9 },
    { session: { ...review.session, externalSessionId: "old" } }, { reviewId: review.ref }, { expires: "2000-01-01" },
    { state: "pending_approval", command: null }, { target: "" }, { command: { args: [] } }]) {
    assert.doesNotMatch(render(changes), /<input|<button|example/);
  }
});

test("owner transport never follows redirects, queues or resends a decision, or includes input on denial or approval", async () => {
  let calls = 0;
  const { api } = fakeApi((path, init) => {
    calls++;
    assert.equal(init.cache, "no-store");
    assert.equal(init.redirect, "error");
    assert.equal(init.credentials, "same-origin");
    const base = "/tasks/12/attempts/3/secret-requests";
    if (calls === 1) {
      assert.equal(path, base + "/reviews");
      assert.equal(init.body, undefined);
      return Response.json({ reviews: [review], available: true });
    }
    assert.equal(path, base + "/" + review.ref + "/decision");
    assert.equal(init.method, "POST");
    const body = JSON.parse(init.body);
    assert.equal(body.allow, calls !== 2);
    assert.equal(body.revision, review.revision);
    assert.equal(body.decision, review.decision);
    assert.equal("value" in body, calls === 4);
    return Response.json({ code: "secret_uncertain", error: "private detail" }, { status: 503 });
  });
  const { reviews } = await api.secretReviews(12, 3, new AbortController().signal);
  for (const [r, allow] of [[reviews[0], false], [{ ...review, state: "pending_approval" }, true], [review, true]]) {
    await assert.rejects(api.decideSecret(r, allow, crypto.randomUUID()), (e) => e.status === 503 && !e.message.includes("private detail"));
  }
  assert.equal(calls, 4);
});

const notice = (id, taskId, marker) => ({ id, taskId, event: "needs_input", reviewPending: true,
    currentState: "running", url: `/tasks/${taskId}/session#review-${marker}` });

test("simultaneous alerts stay on their own tasks and stale links never follow replacements", () => {
  const first = notice(1, 12, review.reviewId);
  const other = notice(2, 13, "5bcf72e5-2e07-4928-93b1-a02242772b4c");
  const next = notice(3, 12, "70139f88-cc21-4716-aaea-ccc91de59bf9");
  assert.deepEqual(reconcileToasts([first, other], [next, other, first]), [other]);
  assert.equal(notificationPath(first), first.url);
  assert.equal(notificationPath({ ...first, url: other.url }), "/tasks/12/session");
  assert.deepEqual(reconcileToasts([first], [{ ...first, reviewPending: false }]), []);
});

test("saved actions use the private transport and distinguish new input from versioned approval", async () => {
  const entry = { id: crypto.randomUUID(), version: 2, name: review.key };
  const vault = { revision: crypto.randomUUID(), entries: [entry], target: review.target };
  const paths = [];
  const { api } = fakeApi((path, init) => {
    assert.equal(init.cache, "no-store");
    assert.equal(init.redirect, "error");
    assert.equal(init.credentials, "same-origin");
    paths.push([path, init.body && JSON.parse(init.body)]);
    return Response.json(vault);
  });
  const base = "/tasks/12/attempts/3/secret-requests";
  const decision = base + "/" + review.ref + "/decision";
  const { revision } = await api.secretVault(12, 3, new AbortController().signal);
  const change = { action: "delete", revision, entry };
  await api.changeSecretVault(12, 3, change);
  await api.approveVaultUse(review, { saved: entry });
  const value = crypto.randomUUID();
  await api.approveVaultUse(review, { save: revision, value });
  const allow = { revision: review.revision, decision: review.decision, allow: true };
  assert.deepEqual(paths, [
    [base + "/vault", undefined], [base + "/vault", change],
    [decision, { ...allow, saved: entry }], [decision, { ...allow, save: revision, value }],
  ]);
});
