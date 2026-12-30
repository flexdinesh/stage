import assert from "node:assert/strict";
import { test } from "node:test";
import { KEY_EXPIRIES, SUGGESTED_EXPIRY, keyBootCommand, keyExpiresAt, keyExpiry, keyInput, keyUsage } from "../src/lib/enrollmentKeys.ts";

const NOW = Date.parse("2026-12-13T10:00:00Z");
const DAY = 86_400_000;

test("expiry choices: a year is suggested, never is offered", () => {
  assert.equal(SUGGESTED_EXPIRY, "1y");
  assert.deepEqual(KEY_EXPIRIES.map((e) => e.value), ["1y", "90d", "30d", "never"]);
  assert.equal(keyExpiresAt("never", NOW), undefined);
  assert.equal(keyExpiresAt("30d", NOW), new Date(NOW + 30 * DAY).toISOString());
  assert.equal(keyExpiresAt("1y", NOW), new Date(NOW + 365 * DAY).toISOString());
});

test("key input: defaults are omitted; the machine limit is a whole number", () => {
  assert.deepEqual(keyInput({ label: " ", expiry: "never", maxUses: "", policy: "default" }, NOW), {});
  assert.deepEqual(keyInput({ label: " fleet ", expiry: "90d", maxUses: " 3 ", policy: "off" }, NOW), {
    label: "fleet",
    expiresAt: new Date(NOW + 90 * DAY).toISOString(),
    maxUses: 3,
    updatePolicy: "off",
  });
  for (const bad of ["0", "-1", "1.5", "two"]) {
    assert.equal(typeof keyInput({ label: "", expiry: "never", maxUses: bad, policy: "default" }, NOW), "string", bad);
  }
});

test("usage counts the machines a key added", () => {
  assert.equal(keyUsage({ uses: 0, maxUses: null }), "0 machines");
  assert.equal(keyUsage({ uses: 1, maxUses: null }), "1 machine");
  assert.equal(keyUsage({ uses: 1, maxUses: 3 }), "1 of 3 machines");
  assert.equal(keyUsage({ uses: 1, maxUses: 1 }), "1 of 1 machine");
});

test("expiry reads never, in time, expired, or used up", () => {
  const key = { expiresAt: null, expired: false, uses: 0, maxUses: null };
  assert.deepEqual(keyExpiry(key, NOW), { text: "never expires", usable: true });
  assert.deepEqual(keyExpiry({ ...key, expiresAt: new Date(NOW + 3 * DAY).toISOString() }, NOW), { text: "expires in 3d", usable: true });
  assert.deepEqual(keyExpiry({ ...key, expiresAt: new Date(NOW - DAY).toISOString() }, NOW), { text: "expired", usable: false });
  assert.deepEqual(keyExpiry({ ...key, expired: true }, NOW), { text: "expired", usable: false });
  assert.deepEqual(keyExpiry({ ...key, uses: 2, maxUses: 2 }, NOW), { text: "never expires · used up (re-joins still work)", usable: true });
});

test("the boot command joins, then runs the worker", () => {
  assert.equal(
    keyBootCommand({ command: "stage worker join https://stage.example --key-file /run/secrets/stage-enrollment-key", cli: "stage" }),
    "stage worker join https://stage.example --key-file /run/secrets/stage-enrollment-key && stage worker run",
  );
});
