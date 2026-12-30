import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import { inLinkTeam, journalEntryUrl, linkHome, parsePastedLink, parseStageRef, refPath, projectUrl, scheduleUrl, splitStageRefs, taskUrl, treeUrl } from "../src/lib/refs.ts";

const origin = "http://localhost:7380";
const link = (path) => origin + path;
const deep = (path) => `stage:/${path}`;

test("copied links are bare URLs", () => {
  assert.equal(taskUrl(link, 12), "http://localhost:7380/tasks/12");
  assert.equal(treeUrl(link, 4), "http://localhost:7380/trees/4");
  assert.equal(treeUrl(deep, 4), "stage://trees/4");
  assert.equal(scheduleUrl(link, 7), "http://localhost:7380/schedules/7");
  assert.equal(projectUrl(link, 3), "http://localhost:7380/projects/3");
  assert.equal(projectUrl(deep, 3), "stage://projects/3");
  assert.equal(journalEntryUrl(link, "task", 12, 45), "http://localhost:7380/tasks/12?entry=45");
  assert.equal(journalEntryUrl(deep, "tree", 4, 45), "stage://trees/4?entry=45");
});

test("stage links match by path on any host", () => {
  assert.deepEqual(parseStageRef("http://localhost:7380/tasks/12"), { kind: "task", id: 12 });
  assert.deepEqual(parseStageRef("https://stage.tail.ts.net/tasks/7?view=transcript#answer"), { kind: "task", id: 7 });
  assert.deepEqual(parseStageRef("http://10.0.0.2:7380/sessions/codex%3Aab%25c"), { kind: "session", id: "codex:ab%c" });
  assert.deepEqual(parseStageRef("https://proxy.lan/stage/tasks/9"), { kind: "task", id: 9 });
  assert.deepEqual(parseStageRef("http://x/trees/4?task=9"), { kind: "tree", id: 4 });
  assert.deepEqual(parseStageRef("http://x/schedules/7"), { kind: "schedule", id: 7 });
  assert.deepEqual(parseStageRef("https://phone.lan/projects/3?state=done"), { kind: "project", id: 3 });
  assert.deepEqual(parseStageRef("http://x/tasks/12?entry=45#journal-45"), { kind: "journal", owner: "task", ownerId: 12, entryId: 45 });
  assert.deepEqual(parseStageRef("http://x/trees/4?view=notes&entry=45"), { kind: "journal", owner: "tree", ownerId: 4, entryId: 45 });
  assert.deepEqual(parseStageRef("http://x/tasks/12?entry=0"), { kind: "task", id: 12 });
  assert.deepEqual(parseStageRef("http://x/schedules/7?entry=45"), { kind: "schedule", id: 7 });
  assert.deepEqual(parseStageRef("http://x/connections/2/sessions/t-1"), { kind: "session", id: "t-1", connectionId: 2 });
  for (const bad of [
    "http://x/tasks/abc",
    "http://x/tasks/0",
    "http://x/projects/0",
    "https://github.com/orgs/x/projects/3",
    "https://github.com/users/x/projects/3",
    "https://proxy.lan/stage/schedules/7",
    "http://x/schedules/x",
    "https://example.com/users/sam/notes/3",
    "http://x/connections/0/sessions/t",
    "http://x/",
    "/tasks/1",
    "t3code://threads/e/t",
    "nope",
    "http://x/sessions/%E0%A4%A",
    "stage://",
    "stage://tasks",
    "stage://projects/1/x",
    "stage://journal/1",
    "stage://localhost/tasks/1/x",
    "stagex://tasks/1",
    "mygo://localhost/tasks/1",
  ]) {
    assert.equal(parseStageRef(bad), null, bad);
  }
});

test("desktop deep links read as stage links", () => {
  assert.deepEqual(parseStageRef("stage://tasks/12"), { kind: "task", id: 12 });
  assert.deepEqual(parseStageRef("stage://localhost/tasks/12"), { kind: "task", id: 12 });
  assert.deepEqual(parseStageRef("stage-dev://sessions/codex%3Aab"), { kind: "session", id: "codex:ab" });
  assert.deepEqual(parseStageRef("Stage://Tasks/3?view=transcript"), { kind: "task", id: 3 });
  assert.deepEqual(parseStageRef("stage://trees/4"), { kind: "tree", id: 4 });
  assert.deepEqual(parseStageRef("stage-dev://schedules/7"), { kind: "schedule", id: 7 });
  assert.deepEqual(parseStageRef("stage://notes/8"), { kind: "note", id: 8 });
  assert.deepEqual(parseStageRef("stage://goals/8"), { kind: "note", id: 8 });
  assert.deepEqual(parseStageRef("stage://localhost/projects/3"), { kind: "project", id: 3 });
  assert.deepEqual(parseStageRef("stage://tasks/12?entry=45"), { kind: "journal", owner: "task", ownerId: 12, entryId: 45 });
  assert.deepEqual(parseStageRef("stage://connections/2/sessions/codex%3Aab"), { kind: "session", id: "codex:ab", connectionId: 2 });
  assert.equal(taskUrl(deep, 5), "stage://tasks/5");
  const md = "[stage task #5: Ship](stage://tasks/5)";
  assert.deepEqual(splitStageRefs(`see ${md} or stage-dev://sessions/t-1.`), [
    { kind: "text", text: "see " },
    { kind: "ref", ref: { kind: "task", id: 5 }, text: md, href: "stage://tasks/5" },
    { kind: "text", text: " or " },
    { kind: "ref", ref: { kind: "session", id: "t-1" }, text: "stage-dev://sessions/t-1", href: "stage-dev://sessions/t-1" },
    { kind: "text", text: "." },
  ]);
});

test("splitStageRefs pulls markdown and bare stage links out of text", () => {
  const md = "[stage task #12: Fix \\[login\\]](http://localhost:7380/tasks/12)";
  const text = `See ${md} and http://phone.lan:7380/sessions/t-1. Also https://github.com/o/r/pull/3 stays.`;
  assert.deepEqual(splitStageRefs(text), [
    { kind: "text", text: "See " },
    { kind: "ref", ref: { kind: "task", id: 12 }, text: md, href: "http://localhost:7380/tasks/12" },
    { kind: "text", text: " and " },
    { kind: "ref", ref: { kind: "session", id: "t-1" }, text: "http://phone.lan:7380/sessions/t-1", href: "http://phone.lan:7380/sessions/t-1" },
    { kind: "text", text: ". Also https://github.com/o/r/pull/3 stays." },
  ]);
  assert.deepEqual(splitStageRefs("no links"), [{ kind: "text", text: "no links" }]);
  const note = "[stage note #45 on tree #4](http://localhost:7380/trees/4?entry=45)";
  assert.deepEqual(splitStageRefs(`${note}, stage://schedules/7 and http://x/projects/3.`), [
    { kind: "ref", ref: { kind: "journal", owner: "tree", ownerId: 4, entryId: 45 }, text: note, href: "http://localhost:7380/trees/4?entry=45" },
    { kind: "text", text: ", " },
    { kind: "ref", ref: { kind: "schedule", id: 7 }, text: "stage://schedules/7", href: "stage://schedules/7" },
    { kind: "text", text: " and " },
    { kind: "ref", ref: { kind: "project", id: 3 }, text: "http://x/projects/3", href: "http://x/projects/3" },
    { kind: "text", text: "." },
  ]);
  assert.deepEqual(splitStageRefs("[docs](https://example.com/a)"), [{ kind: "text", text: "[docs](https://example.com/a)" }]);
  assert.deepEqual(splitStageRefs("board https://github.com/orgs/x/projects/3."), [{ kind: "text", text: "board https://github.com/orgs/x/projects/3." }]);
});

// Teams v1 (#897): a copied link keeps its team as /t/<id>/ before the kind, and a qualified link never resolves
// against another team's (or no team's) data.
const teamLink = (path) => `${origin}/t/5${path}`;
const teamDeep = (path) => `stage://t/5${path}`;

test("team-qualified links round-trip and keep their team", () => {
  assert.deepEqual(parseStageRef(taskUrl(teamLink, 12)), { kind: "task", id: 12, team: 5 });
  assert.deepEqual(parseStageRef(treeUrl(teamLink, 4)), { kind: "tree", id: 4, team: 5 });
  assert.deepEqual(parseStageRef(scheduleUrl(teamLink, 7)), { kind: "schedule", id: 7, team: 5 });
  assert.deepEqual(parseStageRef(projectUrl(teamLink, 3)), { kind: "project", id: 3, team: 5 });
  assert.deepEqual(parseStageRef(journalEntryUrl(teamLink, "task", 12, 45)), { kind: "journal", owner: "task", ownerId: 12, entryId: 45, team: 5 });
  assert.deepEqual(parseStageRef(taskUrl(teamDeep, 12)), { kind: "task", id: 12, team: 5 });
  assert.deepEqual(parseStageRef("stage://localhost/t/5/projects/3"), { kind: "project", id: 3, team: 5 });
  assert.deepEqual(parseStageRef("https://proxy.lan/stage/t/5/tasks/9"), { kind: "task", id: 9, team: 5 });
  assert.deepEqual(parseStageRef("http://x/t/5/connections/2/sessions/t-1"), { kind: "session", id: "t-1", connectionId: 2, team: 5 });
  const md = `[stage task #12: Ship](${taskUrl(teamLink, 12)})`;
  assert.deepEqual(splitStageRefs(`see ${md}.`), [
    { kind: "text", text: "see " },
    { kind: "ref", ref: { kind: "task", id: 12, team: 5 }, text: md, href: taskUrl(teamLink, 12) },
    { kind: "text", text: "." },
  ]);
  // Malformed qualifiers are not stage links: they stay plain text, never another team's record.
  for (const bad of ["http://x/t/0/tasks/1", "http://x/t/abc/tasks/1", "http://x/t//tasks/1x", "stage://t/x/tasks/1", "stage://t/5", "stage://t/5/tasks/1/x", "http://x/a/t/5/projects/3"]) {
    assert.equal(parseStageRef(bad), null, bad);
  }
});

test("a qualified link resolves only in its own team", () => {
  const ref = parseStageRef(`${origin}/t/5/tasks/12`);
  assert.equal(inLinkTeam(ref, 5), true);
  assert.equal(inLinkTeam(ref, 6), false);
  assert.equal(inLinkTeam(ref, null), false);
  // A bare link names the bound team.
  assert.equal(inLinkTeam(parseStageRef(`${origin}/tasks/12`), 6), true);
  assert.equal(inLinkTeam(parseStageRef(`${origin}/tasks/12`), null), true);
});

test("chips gate every lookup on the link's team", () => {
  const src = readFileSync(new URL("../src/components/StageLinks.tsx", import.meta.url), "utf8");
  const hook = src.match(/function useResolved[\s\S]*?\n}\n/)?.[0] ?? "";
  assert.match(hook, /const inTeam = here && inLinkTeam\(ref, activeTeam\?\.team\.id \?\? null\);/);
  for (const id of ["taskId", "treeId", "scheduleId", "projectId", "sessionConnection"]) {
    assert.match(hook, new RegExp(`const ${id} = inTeam && `), id);
  }
  assert.ok(hook.indexOf("if (!inTeam) return { data: null, failed: false };") < hook.indexOf("switch (ref.kind)"), "no cached data for another team's link");
});

test("a session chip the caller may not read opens and names its task, never the session (Teams, #908)", () => {
  const src = readFileSync(new URL("../src/components/StageLinks.tsx", import.meta.url), "utf8");
  const hook = src.match(/function useResolved[\s\S]*?\n}\n/)?.[0] ?? "";
  assert.match(hook, /const readable = t === undefined \|\| t\.taskId === null \|\| canReadAttempt\(t, teams\);/);
  assert.match(hook, /title: readable \? t\.sessionTitle \|\| ref\.id : `Task #\$\{t\.taskId\}`/);
  assert.match(hook, /sessionRefPath\(\{ taskId: t\.taskId, attempt: t\.attempt, readable: t\.readable \}, teams\)/);
  const page = readFileSync(new URL("../src/pages/SessionRefPage.tsx", import.meta.url), "utf8");
  assert.match(page, /\.\.\.\(teams \? \{\} : \{ meta:/, "a Teams denial never echoes the session identifier");
});

test("a link to another server never resolves here", () => {
  const servers = [
    { id: "local", name: "This machine", kind: "local", url: "", active: true, needsInput: null, installation: "here", publicUrl: "https://me.example" },
    { id: "s-1", name: "Studio", kind: "remote", url: "http://studio.lan:7380", active: false, needsInput: null, installation: "studio", publicUrl: "https://studio.example" },
  ];
  const home = (href, installation = "here") => linkHome(parseStageRef(href), href, installation, servers);
  assert.deepEqual(home("stage://tasks/12?server=here"), { here: true });
  assert.deepEqual(home("stage://tasks/12"), { here: true });
  assert.deepEqual(home("stage://tasks/12?server=studio"), { here: false, name: "Studio" });
  assert.deepEqual(home("stage://tasks/12?server=other"), { here: false, name: null });
  // This server has not said who it is yet.
  assert.deepEqual(linkHome(parseStageRef("stage://tasks/12?server=here"), "stage://tasks/12?server=here", null, []), { here: false, name: null });
  for (const base of ["http://studio.lan:7380", "https://studio.example"]) assert.deepEqual(home(`${base}/tasks/12`), { here: false, name: "Studio" });
  // One server is reached at many addresses, so an unknown one stays here.
  for (const base of ["https://me.example", "http://10.0.0.2:7380"]) assert.deepEqual(home(`${base}/tasks/12`), { here: true });
});

const pastedPath = (text) => {
  const pasted = parsePastedLink(text);
  return pasted === null ? null : refPath(pasted.ref);
};

test("a pasted link gives the path it opens", () => {
  assert.equal(pastedPath(" https://stage.example/t/5/tasks/12?entry=4 "), "/t/5/tasks/12?entry=4");
  assert.equal(pastedPath("[task #12](stage://tasks/12?server=a)"), "/tasks/12");
  assert.equal(pastedPath("stage://connections/2/sessions/a%20b"), "/connections/2/sessions/a%20b");
  for (const text of ["", "12", "fix the login", "see https://stage.example/tasks/12", "https://stage.example/tasks/12 https://stage.example/tasks/13"]) assert.equal(pastedPath(text), null, text);
});
