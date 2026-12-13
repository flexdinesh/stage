import assert from "node:assert/strict";
import { test } from "node:test";
import { appName, badgeFontSize, cleanInitials, drawIcon, hasBadge, isLightTile, normalizeSuffix, withStyle } from "../src/lib/appIcon.ts";

const sw = (id, tile, fg) => ({ id, name: id[0].toUpperCase() + id.slice(1), tile, fg, step: fg, stepOpacity: 0.44 });
const palette = [
  sw("ink", "#0b0d14", "#ffffff"),
  sw("paper", "#f1f2f5", "#0b0d14"),
  sw("lemon", "#f8e05e", "#0b0d14"),
  sw("cobalt", "#1d4ed8", "#ffffff"),
  sw("teal", "#0f766e", "#ffffff"),
];
const icon = (defaultDrawn = { style: "tile", color: "ink", initials: "" }) => ({ palette, defaultDrawn, autoInitials: "CO" });

test("initials keep A-Z and 0-9, uppercased, at most three", () => {
  assert.equal(cleanInitials("c-b"), "CB");
  assert.equal(cleanInitials("nas1"), "NAS");
  assert.equal(cleanInitials("é "), "");
});

test("the default draws what the server resolves it to (Lemon with DEV on a dev server)", () => {
  const d = drawIcon(icon({ style: "tile_badge", color: "lemon", initials: "DEV" }), { style: "default", color: "teal", initials: "" });
  assert.equal(d.style, "tile_badge");
  assert.equal(d.tile.id, "lemon");
  assert.deepEqual(d.badge, { fill: "#0b0d14", text: "#f8e05e", initials: "DEV" });
  assert.equal(drawIcon(icon(), { style: "default", color: "teal", initials: "X" }).badge, null);
});

test("tile colors the tile; badge keeps ink and colors the badge; both invert the badge", () => {
  const tile = drawIcon(icon(), { style: "tile", color: "teal", initials: "XY" });
  assert.equal(tile.tile.id, "teal");
  assert.equal(tile.badge, null);
  const badge = drawIcon(icon(), { style: "badge", color: "cobalt", initials: "" });
  assert.equal(badge.tile.id, "ink");
  assert.deepEqual(badge.badge, { fill: "#1d4ed8", text: "#ffffff", initials: "CO" });
  // An ink badge on the ink tile would vanish: it draws on Paper.
  assert.deepEqual(drawIcon(icon(), { style: "badge", color: "ink", initials: "A" }).badge, { fill: "#f1f2f5", text: "#0b0d14", initials: "A" });
  const both = drawIcon(icon(), { style: "tile_badge", color: "teal", initials: "NAS" });
  assert.deepEqual(both.badge, { fill: "#ffffff", text: "#0f766e", initials: "NAS" });
  assert.ok(hasBadge("tile_badge") && !hasBadge("tile"));
});

test("leaving the default or badging the ink tile picks a color that shows", () => {
  const stock = { style: "default", color: "ink", initials: "" };
  assert.equal(withStyle(stock, "tile", palette).color, "cobalt");
  assert.equal(withStyle({ ...stock, style: "tile" }, "badge", palette).color, "cobalt");
  assert.equal(withStyle({ style: "tile", color: "ink", initials: "" }, "tile_badge", palette).color, "ink");
  assert.equal(withStyle({ style: "tile", color: "teal", initials: "" }, "default", palette).color, "teal");
});

test("badge text shrinks for three initials and light tiles are known", () => {
  assert.equal(badgeFontSize("C"), 92);
  assert.ok(badgeFontSize("DEV") < badgeFontSize("CB"));
  assert.ok(isLightTile(palette[2]) && isLightTile(palette[1]) && !isLightTile(palette[3]));
});

test("the app name is Stage, with a server's optional suffix as the server normalizes it", () => {
  assert.equal(appName(""), "Stage");
  assert.equal(appName("   "), "Stage");
  assert.equal(appName(" work "), "Stage · work");
  assert.equal(normalizeSuffix("  dee's   mac\tmini "), "dee's mac mini");
});
