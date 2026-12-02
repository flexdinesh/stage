import assert from "node:assert/strict";
import { test } from "node:test";
import { groupHarnesses, harnessSet, projectHarnesses, taskHarnesses } from "../src/lib/harnessSets.ts";

const ORDER = ["alpha", "bravo", "charlie"];

test("a harness set is distinct, in server order, with unknown kinds after it alphabetically", () => {
  assert.deepEqual(harnessSet(["charlie", "zulu", "alpha", "charlie", "yankee", "alpha"], ORDER), ["alpha", "charlie", "yankee", "zulu"]);
  assert.deepEqual(harnessSet([], ORDER), []);
  // Before descriptors load, every kind is unknown: still a stable, sorted row.
  assert.deepEqual(harnessSet(["bravo", "alpha"], []), ["alpha", "bravo"]);
});

test("a project's harnesses come from bindings on live connections only", () => {
  const bindings = [
    { harness: "charlie", connectionActive: true },
    { harness: "alpha", connectionActive: true },
    { harness: "bravo", connectionActive: false },
    { harness: "alpha", connectionActive: true },
  ];
  assert.deepEqual(projectHarnesses(bindings, ORDER), ["alpha", "charlie"]);
  assert.deepEqual(projectHarnesses([{ harness: "bravo", connectionActive: false }], ORDER), []);
});

test("a project group's harnesses come from listed workspaces on known, active connections", () => {
  const kinds = new Map([[1, "bravo"], [2, "alpha"], [3, "charlie"]]);
  const harnessOf = (id) => kinds.get(id) ?? null;
  const members = [
    { connectionId: 1, catalogState: "listed" },
    { connectionId: 2, catalogState: "retired" },
    { connectionId: 3, catalogState: "missing" },
    { connectionId: 9, catalogState: "listed" },
    { connectionId: 1, catalogState: "listed" },
  ];
  assert.deepEqual(groupHarnesses(members, harnessOf, ORDER), ["bravo"]);
});

test("a tree's harnesses are its tasks' harnesses", () => {
  assert.deepEqual(taskHarnesses([{ harness: "charlie" }, { harness: "alpha" }, { harness: "charlie" }], ORDER), ["alpha", "charlie"]);
});
