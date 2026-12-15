import assert from "node:assert/strict";
import { test } from "node:test";
import {
  backList,
  canGoBack,
  canGoForward,
  currentName,
  documentTitle,
  forwardList,
  historyIndex,
  labelCurrent,
  recordNavigation,
  routeKind,
  routeLabel,
  scopedPageName,
  startHistory,
} from "../src/lib/history.ts";
import { resolveEntry, teamBasename } from "../src/lib/teamScope.ts";

/** Dashboard -> Tasks -> task 12, as pushes from a fresh tab. */
function visited() {
  let h = startHistory(0, "/");
  h = recordNavigation(h, 1, "PUSH", "/tasks");
  h = recordNavigation(h, 2, "PUSH", "/tasks/12");
  return h;
}

test("a fresh tab can go neither back nor forward", () => {
  const h = startHistory(0, "/tasks/5");
  assert.equal(canGoBack(h), false);
  assert.equal(canGoForward(h), false);
  assert.deepEqual(backList(h), []);
});

test("pushes go back but not forward", () => {
  const h = visited();
  assert.equal(canGoBack(h), true);
  assert.equal(canGoForward(h), false);
  assert.deepEqual(
    backList(h).map((j) => [j.delta, j.label]),
    [
      [-1, "Tasks"],
      [-2, "Dashboard"],
    ],
  );
});

test("going back keeps the pages ahead", () => {
  let h = visited();
  h = recordNavigation(h, 0, "POP", "/");
  assert.equal(canGoBack(h), false);
  assert.equal(canGoForward(h), true);
  assert.deepEqual(
    forwardList(h).map((j) => [j.delta, j.path]),
    [
      [1, "/tasks"],
      [2, "/tasks/12"],
    ],
  );
  h = recordNavigation(h, 1, "POP", "/tasks");
  assert.equal(canGoBack(h), true);
  assert.equal(canGoForward(h), true);
});

test("a push after going back drops the pages ahead", () => {
  let h = visited();
  h = recordNavigation(h, 1, "POP", "/tasks");
  h = recordNavigation(h, 2, "PUSH", "/schedules");
  assert.equal(canGoForward(h), false);
  assert.deepEqual(
    backList(h).map((j) => j.path),
    ["/tasks", "/"],
  );
  h = recordNavigation(h, 1, "POP", "/tasks");
  assert.deepEqual(
    forwardList(h).map((j) => j.path),
    ["/schedules"],
  );
});

test("a replace swaps the current page and keeps what lies ahead", () => {
  let h = visited();
  h = recordNavigation(h, 1, "POP", "/tasks");
  h = recordNavigation(h, 1, "REPLACE", "/tasks?view=closed");
  assert.equal(canGoForward(h), true);
  assert.equal(h.entries.get(1)?.path, "/tasks?view=closed");
});

test("after a reload Back works from the index; unknown earlier pages stay out of the list", () => {
  const h = startHistory(3, "/tasks/12");
  assert.equal(canGoBack(h), true);
  assert.equal(canGoForward(h), false);
  assert.deepEqual(backList(h), []);
});

test("a page's own name replaces the fallback, and survives going back and forth", () => {
  let h = visited();
  h = labelCurrent(h, "/tasks/12", "Fix login");
  h = recordNavigation(h, 1, "POP", "/tasks");
  assert.deepEqual(forwardList(h)[0], { delta: 1, path: "/tasks/12", label: "Fix login", kind: "task" });
  h = recordNavigation(h, 2, "POP", "/tasks/12");
  assert.equal(h.entries.get(2)?.label, "Fix login");
});

test("labelling a page that is no longer current changes nothing", () => {
  const h = visited();
  assert.equal(labelCurrent(h, "/tasks", "Tasks"), h);
  assert.equal(labelCurrent(labelCurrent(h, "/tasks/12", "A"), "/tasks/12", "A").entries.get(2)?.label, "A");
});

test("the list stops at its limit", () => {
  let h = startHistory(0, "/");
  for (let i = 1; i <= 14; i++) h = recordNavigation(h, i, "PUSH", `/tasks/${i}`);
  assert.equal(backList(h).length, 10);
  assert.equal(backList(h)[9]?.path, "/tasks/4");
});

test("historyIndex reads the router's index and tolerates anything else", () => {
  assert.equal(historyIndex({ usr: null, key: "k", idx: 4 }), 4);
  assert.equal(historyIndex(null), 0);
  assert.equal(historyIndex({ idx: "2" }), 0);
  assert.equal(historyIndex({ idx: -1 }), 0);
  assert.equal(historyIndex(undefined), 0);
});

test("route names and kinds", () => {
  assert.equal(routeLabel("/"), "Dashboard");
  assert.equal(routeLabel("/tasks?project=2"), "Tasks");
  assert.equal(routeLabel("/tasks/12"), "task 12");
  assert.equal(routeLabel("/trees/3?task=9"), "tree 3");
  assert.equal(routeLabel("/projects/4"), "project 4");
  assert.equal(routeLabel("/schedules/7"), "schedule 7");
  assert.equal(routeLabel("/settings"), "Settings");
  assert.equal(routeLabel("/settings/connections"), "Connections");
  assert.equal(routeLabel("/nowhere"), "/nowhere");
  assert.equal(routeKind("/tasks/12"), "task");
  assert.equal(routeKind("/tasks"), null);
});

test("the current name falls back to the route until the page names itself", () => {
  let h = visited();
  assert.equal(currentName(h), "task 12");
  h = labelCurrent(h, "/tasks/12", "Fix login redirect");
  assert.equal(currentName(h), "Fix login redirect");
  assert.equal(documentTitle(currentName(h)), "Fix login redirect · Stage");
  assert.equal(documentTitle(null), "Stage");
  // A server's suffix ends the title, after the page name.
  assert.equal(documentTitle(currentName(h), "Stage · work"), "Fix login redirect · Stage · work");
  assert.equal(documentTitle(null, "Stage · work"), "Stage · work");
  assert.equal(documentTitle(null, ""), "Stage");
  // The active server's unread group count leads the title, omitted at zero.
  assert.equal(documentTitle(currentName(h), "Stage", 2), "(2) Fix login redirect · Stage");
  assert.equal(documentTitle(null, "Stage · work", 1), "(1) Stage · work");
  assert.equal(documentTitle(null, "Stage", 0), "Stage");
});

test("a push to a new page starts unnamed; a push to the URL already shown keeps its name", () => {
  let h = labelCurrent(visited(), "/tasks/12", "Fix login redirect");
  const again = recordNavigation(h, 3, "PUSH", "/tasks/12");
  assert.equal(currentName(again), "Fix login redirect");
  h = recordNavigation(h, 3, "PUSH", "/tasks/13");
  assert.equal(currentName(h), "task 13");
});

test("a scoped list names its project", () => {
  assert.equal(scopedPageName("Tasks", null), "Tasks");
  assert.equal(scopedPageName("Tasks", "stage-app"), "Tasks · stage-app");
});

test("a team switch starts a fresh in-app history, and browser Back into the old team asks before leaving", () => {
  const red = { id: 2, name: "Red", role: "admin" };
  const blue = { id: 5, name: "Blue", role: "member" };
  // Red's pages, as its router records them (paths inside the /t/2 basename).
  const redHistory = visited();
  assert.equal(canGoBack(redHistory), true);
  // Switching remounts the history with the new team's router: nothing of Red is offered in Blue's Back list.
  const blueHistory = startHistory(0, "/");
  assert.equal(canGoBack(blueHistory), false);
  assert.deepEqual(backList(blueHistory), []);
  // The browser still holds Red's entries: Back from Blue lands on one and is held for a decision.
  const back = `${teamBasename(red.id)}${backList(redHistory)[0].path}`;
  assert.deepEqual(resolveEntry({ path: back, teams: [red, blue], active: blue, hint: null }), { kind: "confirm", team: red, path: "/tasks" });
  // After losing Red, the same entry is refused without reading it.
  assert.deepEqual(resolveEntry({ path: back, teams: [blue], active: blue, hint: null }), { kind: "forbidden", path: "/tasks" });
});
