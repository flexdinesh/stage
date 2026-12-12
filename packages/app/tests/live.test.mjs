// Only the running status pulses, and never under reduced motion.
// Feature code derives `live` from a task's status (`isLive`) or a group's `live` flag, never a literal, so another
// run-tone state (a connecting host, an updating machine) stays still.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { test } from "node:test";
import { syncLive } from "../src/components/ui/live.ts";

test("newly visible markers join the existing pulse without restarting other animations", () => {
  const pulse = { animationName: "live-breathe", startTime: 4200 };
  const other = { animationName: "spinner", startTime: 250 };
  const currentTarget = {
    getAnimations: ({ subtree }) => (subtree ? [pulse, other] : []),
  };
  syncLive({ animationName: other.animationName, currentTarget });
  assert.equal(pulse.startTime, 4200);
  syncLive({ animationName: pulse.animationName, currentTarget });
  assert.equal(pulse.startTime, 0);
  assert.equal(other.startTime, 250);
});

test("a browser without getAnimations can still use the CSS pulse", () => {
  assert.doesNotThrow(() => syncLive({ animationName: "live-breathe", currentTarget: {} }));
});

const src = new URL("../src/", import.meta.url).pathname;
const UI = join("components", "ui") + "/";

function files(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name)) : /\.(ts|tsx)$/.test(e.name) ? [join(dir, e.name)] : [],
  );
}

/** The `@media` block (or top-level rule) each line of a stylesheet sits in, by brace depth. */
function mediaOf(css, needle) {
  const at = [];
  const stack = [];
  for (const line of css.split("\n")) {
    if (line.includes(needle)) at.push(stack.findLast((s) => s.startsWith("@media")) ?? "(none)");
    for (const ch of line) {
      if (ch === "{") stack.push(line.trim());
      else if (ch === "}") stack.pop();
    }
  }
  return at;
}

test("the breathe runs only when motion is allowed", () => {
  const css = readFileSync(join(src, "index.css"), "utf8");
  const uses = mediaOf(css, "animation: live-breathe");
  assert.ok(uses.length > 0, "the live markers breathe");
  assert.deepEqual(
    uses.filter((m) => !m.includes("prefers-reduced-motion: no-preference")),
    [],
    "every live-breathe animation sits in a prefers-reduced-motion: no-preference block",
  );
});

test("feature code never sets live to a literal", () => {
  const found = [];
  for (const file of files(src)) {
    const rel = relative(src, file);
    if (rel.startsWith(UI)) continue;
    readFileSync(file, "utf8")
      .split("\n")
      .forEach((line, i) => {
        // A `live` prop on a marker-drawing element must read isLive(...) or a derived `live` value, never a literal.
        for (const m of line.matchAll(/<(Marker|Chip|StatCount|StateLead)\b[^>]*?\slive(=\{([^}]*)\})?(?=[\s/>])/g)) {
          const value = m[3] ?? "true";
          if (!/^(isLive\(|[\w.]*\blive\b)/.test(value.trim()))
            found.push(`${rel}:${i + 1}: derive live from isLive(status) or a group's live flag: ${line.trim()}`);
        }
      });
  }
  assert.deepEqual(found, []);
});
