import test from "node:test";
import assert from "node:assert/strict";
import { mergeCatalog, groupBookmarks } from "./mobile-cli/catalog.mjs";
import { copyReply } from "./mobile-cli/copy.mjs";

test("a delayed phone catalog preserves fresher chat revisions and accepts a new generation", () => {
  const row = { id: "a", generation: "a", revision: 5, active: true };
  const old = { ready: true, sessions: [row] };
  const list = { sessions: [{ ...row, revision: 4 }] };
  const projects = { ready: true };
  assert.equal(mergeCatalog(old, projects, list), old);
  assert.equal(mergeCatalog(old, projects, { ...list, notice: "offline" }).sessions[0].active, false);
  list.sessions[0].generation = "b";
  assert.equal(mergeCatalog(old, projects, list).sessions[0].revision, 4);
});

test("phone bookmark grouping preserves order and keeps items from missing folders", () => {
  const items = [{ folder_id: "gone" }, { folder_id: "b" }, {}];
  const grouped = groupBookmarks({ folders: [{ id: "a" }, { id: "b" }], items });
  assert.deepEqual(grouped.get(""), [items[0], items[2]]);
  assert.deepEqual(grouped.get("a"), []);
  assert.deepEqual(grouped.get("b"), [items[1]]);
});

test("a refused copy is not reported as successful and leaves no temporary field", async t => {
  let removed = 0;
  globalThis.document = {
    body: { append() {} }, createElement: () => ({ style: {}, select() {}, remove() { removed++; } }),
    execCommand: () => false,
  };
  t.after(() => { delete globalThis.document; });
  assert.equal(await copyReply("one"), false);
  document.execCommand = () => { throw Error("unavailable"); };
  assert.equal(await copyReply("two"), false);
  assert.equal(removed, 2);
});
