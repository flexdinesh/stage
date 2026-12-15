import assert from "node:assert/strict";
import { test } from "node:test";
import { createApi } from "../src/api/client.ts";
import { hostAccessScope } from "../src/lib/host.ts";
import {
  canRunProjectActions, connectionMachines, connectionName, distinctLabel, duplicateHints, duplicateHintText, groupDuplicateFacts, groupWorkspaceBlocked, groupWorkspaceSummary, isCurrentGroup,
  recentFirst, renamedTitle, requestGroupEdit, sidebarProjectFacts, workspaceMachines,
} from "../src/lib/projectGroups.ts";
import { createSharedSession } from "../src/lib/sharedSession.ts";
import { connectionAccessLine, fullMachine } from "../src/lib/sharing.ts";

const facts = (id, over = {}) => ({ id, title: "stage", machines: [machines[2]], connections: ["laptop"], harnesses: ["t3"], path: "/home/me/src/stage", live: true, ...over });
const hintsOf = (projects) => Object.fromEntries(duplicateHints(projects));
const groupMember = (connectionId, path, catalogState = "listed", machineId = 1) => ({ connectionId, path, catalogState, machineId });
const machines = [{ id: 2, label: "controlbox", kind: "remote" }, { id: 3, label: "attic", kind: "remote" }, { id: 1, label: "studio", kind: "local" }];

test("same-title current groups remain distinct from each other and from project history", () => {
  const first = { id: 1, title: "Build", state: "current", archivedAt: null };
  const second = { id: 2, title: "build", state: "current", archivedAt: null };
  const emptied = { ...first, id: 3, state: "empty" };
  const retired = { ...first, id: 4, state: "retired" };
  const archived = { ...first, id: 5, archivedAt: "2026-11-27" };
  const current = [first, second, emptied, retired, archived].filter(isCurrentGroup);
  assert.deepEqual(current.map(({ id }) => id), [1, 2]);
  assert.deepEqual(hintsOf(current.map((g) => facts(g.id, { title: g.title }))), {
    1: { kind: "id", text: "#1" },
    2: { kind: "id", text: "#2" },
  });
});

test("a unique title gets no hint; titles differing only in case are copies", () => {
  assert.deepEqual(hintsOf([facts(1, { title: "main" }), facts(2, { title: "Main", connections: ["worker"] }), facts(3, { title: "dotfiles" })]), {
    1: { kind: "connection", text: "laptop" },
    2: { kind: "connection", text: "worker" },
  });
});

test("copies on different machines rely on their meta line's machines", () => {
  assert.deepEqual(hintsOf([facts(1), facts(2, { machines: [machines[0]], connections: ["worker"] })]), {
    1: { kind: "machine", text: "studio" },
    2: { kind: "machine", text: "controlbox" },
  });
  // Machine sets, not lists: the same machines in another order tie, so the next factor decides.
  assert.deepEqual(hintsOf([facts(1, { machines: [machines[2], machines[1]] }), facts(2, { machines: [machines[1], machines[2]], connections: ["worker"] })]), {
    1: { kind: "connection", text: "laptop" },
    2: { kind: "connection", text: "worker" },
  });
  assert.equal(duplicateHintText({ kind: "machine", text: "studio, attic" }, []), "studio, attic");
});

test("a workspace's machines read this machine first, then by label; an unlisted one by its id", () => {
  assert.deepEqual(workspaceMachines([{ machineId: 2 }, { machineId: 3 }, { machineId: 1 }, { machineId: 2 }], machines), [machines[2], machines[1], machines[0]]);
  assert.deepEqual(workspaceMachines([{ machineId: 9 }], machines), [{ id: 9, label: "Machine #9", kind: "remote" }]);
  assert.deepEqual(workspaceMachines([], machines), []);
});

const machineOf = (id) => ({ 4: 2, 5: 1, 6: 2 })[id];

test("connections name their machines once, this machine first; unknown connections drop out", () => {
  assert.deepEqual(connectionMachines([4, 5, 6, 99], machineOf, machines), [machines[2], machines[0]]);
  assert.deepEqual(connectionMachines([], machineOf, machines), []);
});

test("machine colors follow ids across duplicate labels, reordering and a rename", () => {
  const workers = [{ id: 2, label: "desk", kind: "remote", color: "violet" }, { id: 3, label: "desk", kind: "remote", color: "copper" }];
  const ids = [2, 3, 2];
  const on = (list) => connectionMachines(ids, (id) => id, list).map(({ id, color }) => [id, color]);
  assert.deepEqual(on(workers), [[2, "violet"], [3, "copper"]]);
  assert.deepEqual(on([{ ...workers[1], label: "airbox" }, workers[0]]), [[3, "copper"], [2, "violet"]]);
});

test("copies on different connections show their connection labels", () => {
  assert.deepEqual(hintsOf([facts(1), facts(2, { connections: ["worker", "worker", "laptop"] })]), {
    1: { kind: "connection", text: "laptop" },
    2: { kind: "connection", text: "worker, laptop" },
  });
});

test("copies on one connection with different harnesses rely on their marks", () => {
  assert.deepEqual(hintsOf([facts(1), facts(2, { harnesses: ["codex"] })]), { 1: { kind: "harness" }, 2: { kind: "harness" } });
});

test("copies on one connection and harness show the shortest folder that differs", () => {
  assert.deepEqual(hintsOf([facts(1), facts(2, { path: "/home/me/old/stage" })]), {
    1: { kind: "folder", text: "src/" },
    2: { kind: "folder", text: "old/" },
  });
  assert.deepEqual(hintsOf([facts(1, { path: "/a/stage" }), facts(2, { path: "/a/stage-old" })]), {
    1: { kind: "folder", text: "stage/" },
    2: { kind: "folder", text: "stage-old/" },
  });
  // Parents tie, so the chain grows a level.
  assert.deepEqual(hintsOf([facts(1, { path: "/work/src/stage" }), facts(2, { path: "/play/src/stage" })]), {
    1: { kind: "folder", text: "work/src/" },
    2: { kind: "folder", text: "play/src/" },
  });
});

test("a copy with no live workspace is empty when nothing else differs; the live copy stays clean", () => {
  assert.deepEqual(hintsOf([facts(1, { harnesses: [], live: false }), facts(2)]), { 1: { kind: "empty" } });
});

test("copies alike in every way show their ids", () => {
  assert.deepEqual(hintsOf([facts(20), facts(75923)]), { 20: { kind: "id", text: "#20" }, 75923: { kind: "id", text: "#75923" } });
});

test("three copies need a factor that sets every one apart", () => {
  // Two share a connection, so connection loses; harnesses all differ.
  assert.deepEqual(hintsOf([facts(1), facts(2, { harnesses: ["codex"] }), facts(3, { connections: ["worker"], harnesses: ["claude"] })]), {
    1: { kind: "harness" }, 2: { kind: "harness" }, 3: { kind: "harness" },
  });
  // Unknown connection labels never count as different.
  assert.deepEqual(hintsOf([
    facts(1, { connections: [] }),
    facts(2, { connections: ["worker"], path: "/home/me/old/stage" }),
    facts(3, { connections: ["laptop"], path: "/x/stage" }),
  ])[1], { kind: "folder", text: "src/" });
});

test("facts come from live members, else from replaced ones", () => {
  const connection = { label: (id) => (id === 7 ? "worker" : "laptop"), active: (id) => id === 7 };
  assert.deepEqual(groupDuplicateFacts({ id: 3, title: "stage", members: [groupMember(4, "/old", "listed", 1), groupMember(7, "/new", "listed", 2)] }, connection, ["t3"], machines), {
    id: 3, title: "stage", machines: [machines[0]], connections: ["worker"], harnesses: ["t3"], path: "/new", live: true,
  });
  const gone = groupDuplicateFacts({ id: 4, title: "stage", members: [groupMember(7, "/gone", "retired", 3)] }, connection, [], machines);
  assert.equal(gone.live, false);
  assert.deepEqual(gone.machines, [machines[1]]);
});

test("a hint reads as words for accessible names", () => {
  assert.equal(duplicateHintText({ kind: "connection", text: "worker" }, []), "worker");
  assert.equal(duplicateHintText({ kind: "harness" }, ["T3 Code", "Codex"]), "T3 Code, Codex");
  assert.equal(duplicateHintText({ kind: "empty" }, []), "no workspace");
  assert.equal(duplicateHintText({ kind: "id", text: "#20" }, []), "#20");
});

// The reported split: the old copy keeps a live legacy binding but no workspace; the new copy holds the workspace.
const sidebarConnection = { label: (id) => (id === 4 ? "controlbox" : ""), active: (id) => id === 4, harness: (id) => (id === 4 ? "t3" : null) };
const splitProjects = [
  { id: 39815, title: "stage", bindings: [{ connectionActive: true, connectionLabel: "controlbox", harness: "t3", workspace: "/home/dee/workspace/stage", primary: true }] },
  { id: 75914, title: "stage", bindings: [] },
];

test("sidebar facts follow group workspaces, not legacy bindings", () => {
  const groups = [
    { id: 39815, members: [] },
    { id: 75914, members: [{ connectionId: 4, path: "/home/dee/workspace/stage", catalogState: "listed", machineId: 2 }] },
  ];
  const { kinds, machines: places, hints, ready } = sidebarProjectFacts(splitProjects, groups, sidebarConnection, ["t3"], machines);
  assert.equal(ready, true);
  assert.deepEqual(Object.fromEntries(kinds), { 39815: [], 75914: ["t3"] });
  assert.deepEqual(Object.fromEntries(places), { 39815: [], 75914: [machines[0]] });
  assert.deepEqual(Object.fromEntries(hints), { 39815: { kind: "empty" } });
});

test("sidebar facts are empty until groups and machines load; a project missing from them has no workspace", () => {
  const groups = [{ id: 75914, members: [{ connectionId: 4, path: "/home/dee/workspace/stage", catalogState: "listed", machineId: 2 }] }];
  for (const loading of [
    sidebarProjectFacts(splitProjects, undefined, sidebarConnection, ["t3"], machines),
    sidebarProjectFacts(splitProjects, groups, sidebarConnection, ["t3"], undefined),
  ]) {
    assert.equal(loading.ready, false);
    assert.equal(loading.kinds.size, 0);
    assert.equal(loading.machines.size, 0);
    assert.equal(loading.hints.size, 0);
  }
  const loaded = sidebarProjectFacts(splitProjects, groups, sidebarConnection, ["t3"], machines);
  assert.deepEqual(Object.fromEntries(loaded.hints), { 39815: { kind: "empty" } });
  assert.deepEqual(loaded.machines.get(39815), []);
});

test("sidebar machines name every machine a project's live workspaces are on", () => {
  const groups = [{ id: 75914, members: [
    { connectionId: 4, path: "/a/stage", catalogState: "listed", machineId: 2 },
    { connectionId: 4, path: "/b/stage", catalogState: "listed", machineId: 1 },
    { connectionId: 9, path: "/c/stage", catalogState: "listed", machineId: 3 },
  ] }];
  // Connection 9 is not live, so its workspace on attic does not count while live ones exist.
  assert.deepEqual(sidebarProjectFacts(splitProjects, groups, sidebarConnection, ["t3"], machines).machines.get(75914), [machines[2], machines[0]]);
});

test("the machine active last leads; machines without activity keep this machine first, then label order", () => {
  const [controlbox, attic, studio] = machines;
  const listed = [studio, attic, controlbox];
  assert.deepEqual(recentFirst(listed, []), listed);
  assert.deepEqual(recentFirst(listed, [2]), [controlbox, studio, attic]);
  // An id the project is no longer on (its connection was replaced) changes nothing.
  assert.deepEqual(recentFirst(listed, [9, 3, 2]), [attic, controlbox, studio]);

  const members = [
    { connectionId: 4, path: "/a/stage", catalogState: "listed", machineId: 1 },
    { connectionId: 4, path: "/b/stage", catalogState: "listed", machineId: 2 },
  ];
  const named = (recentMachineIds) =>
    sidebarProjectFacts(splitProjects, [{ id: 75914, members, recentMachineIds }], sidebarConnection, ["t3"], machines).machines.get(75914);
  assert.deepEqual(named([2, 1]), [controlbox, studio]);
  // An older server sends no activity order.
  assert.deepEqual(named(undefined), [studio, controlbox]);
});

test("a rename saves the trimmed title and only closes when it is blank or unchanged", () => {
  assert.equal(renamedTitle("  scribbler  ", "main"), "scribbler");
  assert.equal(renamedTitle("main", "main"), null);
  assert.equal(renamedTitle(" main ", "main"), null);
  assert.equal(renamedTitle("   ", "main"), null);
  assert.equal(renamedTitle("Main", "main"), "Main");
});

test("project actions require a current, listed workspace in that exact group", () => {
  const workspace = { workspaceId: "ws_lab", connectionId: 5, catalogState: "listed", path: "/lab", title: "Lab" };
  const row = { ...workspace, available: true, projectId: 7, groupProjectId: 8 };
  assert.equal(canRunProjectActions(8, workspace, [row]), true);
  assert.equal(canRunProjectActions(7, workspace, [row]), false);
  assert.equal(canRunProjectActions(8, workspace, [{ ...row, connectionId: 9 }]), false);
  assert.equal(canRunProjectActions(8, workspace, [{ ...row, workspaceId: "ws_other" }]), false);
  assert.equal(canRunProjectActions(8, workspace, [{ ...row, available: false }]), false);
  assert.equal(canRunProjectActions(8, { ...workspace, catalogState: "missing" }, [row]), false);
  assert.equal(canRunProjectActions(8, { ...workspace, catalogState: "retired" }, [row]), false);
  assert.equal(canRunProjectActions(8, workspace, undefined), false);
});

test("a workspace its harness archived keeps its project actions, so it can be restored", () => {
  const workspace = { workspaceId: "ws_old", connectionId: 5, catalogState: "archived", path: "/old", title: "Old" };
  // Archived rows are never destinations; membership comes from the group itself.
  assert.equal(canRunProjectActions(8, workspace, []), true);
  assert.equal(canRunProjectActions(8, workspace, undefined), true);
  assert.equal(groupWorkspaceBlocked({ ...workspace, blockedReason: "x" }), null);
});

test("a listed workspace the harness won't start in carries its reason and keeps its project actions", () => {
  const reason = "Not trusted in Claude Code. Use Trust in Claude Code, or run claude in this folder once and accept the trust prompt.";
  const workspace = { workspaceId: "ws_lab", connectionId: 5, catalogState: "listed", path: "/lab", title: "Lab", blockedReason: reason };
  assert.equal(groupWorkspaceBlocked(workspace), reason);
  assert.equal(groupWorkspaceBlocked({ ...workspace, blockedReason: "" }), null);
  assert.equal(groupWorkspaceBlocked({ ...workspace, catalogState: "missing" }), null);
  const row = { ...workspace, available: false, reason, groupProjectId: 8 };
  assert.equal(canRunProjectActions(8, workspace, [row]), true);
  assert.equal(canRunProjectActions(7, workspace, [row]), false);
  assert.equal(canRunProjectActions(8, { ...workspace, catalogState: "missing" }, [row]), false);
});

test("project summaries describe the group workspace count when there are several", () => {
  const member = { path: "/lab", title: "Lab" };
  assert.equal(groupWorkspaceSummary({ members: [] }), "No workspaces");
  assert.equal(groupWorkspaceSummary({ members: [member] }), "/lab");
  assert.equal(groupWorkspaceSummary({ members: [{ ...member, path: "" }] }), "Lab");
  assert.equal(groupWorkspaceSummary({ members: [member, { ...member, path: "/other" }] }), "2 workspaces");
});

test("preview and confirmation use the exact workspace on its connection", async () => {
  const requests = [];
  const api = createApi({
    async request(path, init) {
      requests.push({ path, method: init.method, body: init.body === undefined ? undefined : JSON.parse(init.body), signal: init.signal });
      return Response.json({});
    },
  });
  const signal = new AbortController().signal;
  await api.projectGroups(signal);
  await api.projectGroup(41, signal);
  const input = { connectionId: 5, workspaceId: "ws_lab", targetProjectId: null };
  assert.deepEqual(requests.map(({ path }) => path), ["/project-groups?archived=all", "/project-groups/41"]);
  assert.ok(requests.every((request) => request.signal === signal));

  await requestGroupEdit(api, undefined, hostAccessScope(null), input, signal);
  await requestGroupEdit(api, undefined, hostAccessScope(null), input, signal, "reviewed");
  assert.deepEqual(requests.slice(2), [
    { path: "/project-groups/membership", method: "POST", body: { ...input, previewToken: "" }, signal },
    { path: "/project-groups/membership", method: "POST", body: { ...input, previewToken: "reviewed" }, signal },
  ]);
});

test("a desktop switch blocks an open preview before it can send a write for identical IDs", async () => {
  let state = { target: { id: "main", url: "https://stage-a.example.test" }, accountEpoch: 0 };
  const host = { current: () => state };
  const requests = [];
  const api = { editProjectGroup: (...args) => requests.push(args) };
  const scope = hostAccessScope(host.current());
  const input = { connectionId: 1, workspaceId: "ws_same", targetProjectId: 2 };
  const signal = new AbortController().signal;
  await requestGroupEdit(api, host, scope, input, signal);
  state = { ...state, target: { ...state.target, url: "https://stage-b.example.test" } };
  await assert.rejects(requestGroupEdit(api, host, scope, input, signal, "old-installation"), /changed/);
  state = { target: { id: "main", url: "https://stage-a.example.test" }, accountEpoch: 1 };
  await assert.rejects(requestGroupEdit(api, host, scope, input, signal, "old-account"), /changed/);
  assert.deepEqual(requests, [[input, signal, ""]]);
});

test("closing a shared account aborts a preview and rejects a queued confirmation", async () => {
  const requests = [];
  const session = createSharedSession({
    attention: { setNeedsInput() {} },
    transport: {
      request(path, init) {
        requests.push(path);
        return new Promise((_, reject) => {
          init.signal.addEventListener("abort", () => reject(init.signal.reason), { once: true });
        });
      },
    },
  }, () => {}, () => {});
  const api = createApi(session.platform.transport);
  const signal = new AbortController().signal;
  const input = { connectionId: 1, workspaceId: "ws_same", targetProjectId: 2 };
  const preview = requestGroupEdit(api, undefined, hostAccessScope(null), input, signal);
  session.close();
  await assert.rejects(preview, { name: "AbortError" });
  await assert.rejects(requestGroupEdit(api, undefined, hostAccessScope(null), input, signal, "old-account"), { name: "AbortError" });
  assert.deepEqual(requests, ["/project-groups/membership"]);
});

test("a connection's label follows its harness only when it names neither the harness nor the machine", () => {
  // The default label is the machine's name: "controlbox · T3 · controlbox" repeated the machine.
  assert.equal(connectionName("T3", "controlbox", "controlbox"), "T3");
  assert.equal(connectionName("T3", "T3", "controlbox"), "T3");
  assert.equal(connectionName("T3", "", "controlbox"), "T3");
  assert.equal(connectionName("T3", undefined, "controlbox"), "T3");
  assert.equal(connectionName("T3", "work", "controlbox"), "T3 · work");
});

test("a connection label shows beside harness and machine only when it names neither", () => {
  // Task Config read "T3 · controlbox controlbox": the default label repeats the machine.
  assert.equal(distinctLabel("controlbox", "T3", "controlbox"), undefined);
  assert.equal(distinctLabel("T3", "T3", "controlbox"), undefined);
  assert.equal(distinctLabel("", "T3", "controlbox"), undefined);
  assert.equal(distinctLabel(undefined, "T3", "controlbox"), undefined);
  assert.equal(distinctLabel("work", "T3", "controlbox"), "work");
  // Machine not loaded yet: only the harness name can repeat.
  assert.equal(distinctLabel("controlbox", "T3", undefined), "controlbox");
});

test("Teams: project reads carry the team, and a hidden or another team's project is a 404 the client never retries elsewhere", async () => {
  const requests = [];
  const platform = {
    transport: {
      request: async (path, init) => {
        requests.push({ path, team: new Headers(init.headers).get("Stage-Team-Id") });
        return path === "/project-groups/9" ? Response.json({ error: "not found" }, { status: 404 }) : Response.json({ groups: [] });
      },
      assetUrl: (path) => path,
      subscribe: () => ({ close() {} }),
    },
    links: { stageLink: (path) => path },
    storage: { get: () => null, set() {} },
    attention: { setNeedsInput() {} },
  };
  const session = createSharedSession(platform, () => {}, () => {}, { id: 2, onDenied() {} });
  const api = createApi(session.platform.transport);
  await api.projectGroups(new AbortController().signal);
  await assert.rejects(api.projectGroup(9, new AbortController().signal), (err) => err.status === 404);
  assert.deepEqual(requests, [{ path: "/project-groups?archived=all", team: "2" }, { path: "/project-groups/9", team: "2" }]);
  session.close();
});

test("Teams: a workspace on a connection-only machine names that machine and how the viewer reaches it", () => {
  const dana = { userId: 3, displayName: "Dana" };
  const studio = fullMachine({ id: 4, label: "studio", kind: "remote", online: false, status: "offline", connections: [{ id: 11, harness: "codex", label: "" }],
    access: { use: false, addConnections: false, share: false, sources: [], owner: dana } });
  assert.deepEqual(workspaceMachines([groupMember(11, "/src/stage", "listed", 4)], [studio]), [studio]);
  const viaConnection = { access: { use: true, configure: false, sources: ["connection_member"], owner: dana } };
  assert.equal(connectionAccessLine(viaConnection, studio), "owner Dana · this connection only");
  const viaMachine = { access: { use: true, configure: true, sources: ["machine_team"], owner: dana } };
  assert.equal(connectionAccessLine(viaMachine, { access: { use: true, addConnections: true, share: false, sources: ["machine_team"], owner: dana } }), "owner Dana · via machine");
  assert.equal(connectionAccessLine({}, { id: 1, label: "server" }), null, "no annotation before Teams");
});
