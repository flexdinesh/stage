import assert from "node:assert/strict";
import { test } from "node:test";
import { connectionStatusItem } from "../src/lib/connections.ts";
import { ownState, statusGroups, statusRow } from "../src/lib/status.ts";

const now = Date.parse("2026-12-20T12:00:00Z");
const ago = (minutes) => new Date(now - minutes * 60_000).toISOString();
const main = { id: 1, kind: "local", status: "online", label: "devbox", lastSeenAt: null, os: "linux" };
const worker = { id: 2, kind: "remote", status: "online", label: "travelbook", lastSeenAt: ago(0), os: "darwin" };
const ok = { tone: "ok", state: "connected", label: "T3 connected" };
const expired = { tone: "need", state: "expired", label: "T3 pairing expired" };
const item = (machine, summary, grouped = true, connectionId = machine.id) =>
  connectionStatusItem({ connectionId, harness: "t3", machine }, "T3", summary, grouped, now);
const chip = (i) => ({ tone: i.machinePresence.tone, chip: i.machinePresence.chip });

test("an online machine's chip says online whatever its connections read, and each row keeps its own state", () => {
  for (const machine of [main, worker]) {
    for (const summary of [ok, expired]) {
      const i = item(machine, summary);
      assert.deepEqual(chip(i), { tone: "ok", chip: "online" });
      assert.equal(ownState(i), summary.state);
      assert.equal(i.tone, summary.tone);
    }
  }
  assert.equal(ownState(item(worker, undefined)), "checking");
});

test("a machine that cannot answer says why on its chip, and its connections show no state", () => {
  const cases = [
    [{ ...worker, status: "offline", lastSeenAt: ago(6) }, { tone: "idle", chip: "offline · 6m" }],
    [{ ...worker, status: "offline", lastSeenAt: ago(4 * 24 * 60) }, { tone: "need", chip: "offline · 4d" }],
    [{ ...worker, status: "offline", lastSeenAt: null }, { tone: "need", chip: "not connected yet" }],
    [{ ...worker, status: "negotiating" }, { tone: "idle", chip: "Negotiating" }],
    [{ ...worker, status: "needs_update" }, { tone: "bad", chip: "needs update" }],
  ];
  for (const [machine, expected] of cases) {
    const i = item(machine, undefined);
    assert.deepEqual(chip(i), expected);
    assert.equal(ownState(i), null);
    // Still counted: the sentence and the cog's badge read the connection's tone.
    assert.equal(i.tone, expected.tone);
  }
});

test("a single machine has no header to carry a chip; its rows keep their state", () => {
  const i = item(main, ok, false);
  assert.equal(i.machinePresence, undefined);
  assert.equal(ownState(i), "connected");
});

test("every connection of a machine falls under one header, even when only that machine has connections", () => {
  const away = { ...worker, status: "offline", lastSeenAt: ago(6) };
  const { items } = statusRow([item(away, undefined, true, 7), item(away, undefined, true, 8)], { checking: false, empty: "" });
  const groups = statusGroups(items);
  assert.deepEqual(groups.map((g) => [g.group, g.items.length, g.items[0].machinePresence.chip]), [["travelbook", 2, "offline · 6m"]]);
});
