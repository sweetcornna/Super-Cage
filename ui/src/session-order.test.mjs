import assert from "node:assert/strict";
import { test } from "node:test";
import { projectRows, projectSessionRows, sessionKey } from "./session-order.mjs";

test("project rows preserve cross-folder order and shared folders without rescanning each session", () => {
  let reads = 0;
  const sessions = ["b", "a", "b"].map(path => ({ get workspace() { reads++; return path; } }));
  const term = { kind: "terminal", workspace: "b" };
  const rows = projectRows([{ workspace: "all", folders: ["a", "b", "b"] }, { path: "b", folders: [] }],
    sessions, [term, { kind: "web", workspace: "a" }]);
  assert.equal(reads, sessions.length);
  assert.deepEqual(rows.get("all").sessions, sessions);
  assert.deepEqual(rows.get("b").sessions, [sessions[0], sessions[2]]);
  assert.deepEqual(rows.get("all").terminals, [term]);
});

const sessions = [
  { id: "one", title: "第一段", pinned: true },
  { id: "two", title: "第二段", active: true },
  { id: "three", title: "第三段" },
];
const keys = rows => rows.map(sessionKey);
test("会话列表晚于终端到达时立即匹配进程，保留其他项目的同名会话", () => {
  const tab = { id: "terminal:1", workspace: "a", herdr_backed: true, terminal_sid: 18 };
  const session = { id: "session-a", workspace: "a", running: true, terminal_sid: 18 };
  const rows = projectSessionRows([tab], [session], {}, undefined, new Map());
  assert.equal(rows.length, 1);
  assert.equal(rows[0].id, tab.id);
  assert.equal(rows[0].sessionRunningElsewhere, false);
  assert.equal(projectSessionRows([tab], [{ ...session, workspace: "b" }], {}, undefined, new Map()).length, 2);
});
test("Herdr 只合并同一个会话，保留同项目的独立终端", () => {
  const history = [{ id: "a", running: true }, { id: "b", running: true }];
  const tab = { id: "terminal:1", herdr_session_id: "a", title: "当前标题" };
  for (const state of [{}, { closed: true, herdr_live: true }]) {
    const rows = projectSessionRows([{ ...tab, ...state }], history, {}, undefined, new Map());
    assert.equal(rows.length, 2);
    const live = rows.find(row => row.id === tab.id);
    assert.equal(live.title, "当前标题");
    assert.equal(live.sessionRunningElsewhere, false);
    assert.equal(rows.find(row => row.cli_session_id === "b").sessionRunningElsewhere, true);
  }
});
test("external running state blocks only history without an owned live terminal", () => {
  const running = [{id:"external",running:true}, {id:"owned",running:true,claude_desktop:true}, {id:"stopped",running:false,claude_desktop:true}, {id:"desktop",running:true,claude_desktop:true}];
  const tabs = [{id:"terminal:owned",cli_session_id:"owned"}, {id:"terminal:old",cli_session_id:"external",closed:true}];
  const rows = projectSessionRows(tabs, running, {}, undefined, new Map());
  assert.equal(rows.find(row=>row.cli_session_id==="external").sessionRunningElsewhere,true);
  assert.equal(rows.find(row=>row.cli_session_id==="owned").sessionRunningElsewhere,false);
  assert.equal(rows.find(row=>row.cli_session_id==="stopped").sessionRunningElsewhere,false);
  assert.equal(rows.find(row=>row.cli_session_id==="desktop").sessionClaudeDesktop,true);
  assert.equal(rows.filter(row=>row.sessionClaudeDesktop).length,1,"only confirmed live Desktop history gets a desktop indicator");
  const exited = projectSessionRows(tabs, running.map(session=>({...session,running:false})), {}, undefined, new Map());
  assert.equal(exited.some(row=>row.sessionRunningElsewhere),false);
  assert.equal(exited.some(row=>row.sessionClaudeDesktop),false);
});
test("default activity, stable clicks and terminal attachment", () => {
  const baseline = new Map();
  const initial = projectSessionRows([], sessions, {}, undefined, baseline);
  assert.deepEqual(keys(initial), ["session:two", "session:one", "session:three"]);
  const open = [{ id: "terminal:new", cli_session_id: "three", kind: "terminal" }];
  assert.deepEqual(keys(projectSessionRows(open, [...sessions].reverse(), {}, undefined, baseline)), keys(initial));
  const ended = [{ ...open[0], closed: true }];
  assert.equal(projectSessionRows(ended, sessions, {}, undefined, baseline).length, 3);
});
test("manual order overrides activity and pinning, survives terminal ID changes", () => {
  const manual = ["session:three", "session:one", "session:two"];
  for (const id of ["terminal:first", "terminal:second"]) {
    const rows = projectSessionRows([{ id, cli_session_id: "three" }], sessions, {}, manual, new Map());
    assert.deepEqual(keys(rows), manual);
  }
  const rows = projectSessionRows([], [...sessions, { id: "new", active: true }], {}, manual, new Map());
  assert.deepEqual(keys(rows), [...manual, "session:new"]);
});
