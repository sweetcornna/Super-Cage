// The sidebar's 更多 group: folded for a new user, remembered once opened, and
// the open page keeps its row while the group is folded.
import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

const { browser, page, errors } = await createWorkbench({ sidebarMore: false,
  beforeNavigate: (_page, state) => { state.status.ready = state.status.vm_running = true; } });
try {
  const nav = page.getByRole("navigation", { name: "主导航" });
  const more = nav.getByRole("button", { name: "更多", exact: true });
  const science = nav.getByRole("button", { name: "Claude Science", exact: true });
  assert.equal(await more.getAttribute("aria-expanded"), "false");
  assert.equal(await science.count(), 0);
  await more.click();
  await science.click();
  await more.click();
  assert.equal(await science.getAttribute("aria-current"), "page", "the open page keeps its row");
  assert.equal(await nav.getByRole("button", { name: "Claude Desktop", exact: true }).count(), 0);
  await more.click();
  await page.reload();
  await science.waitFor();
  assert.equal(await more.getAttribute("aria-expanded"), "true", "the choice is remembered");
  assert.deepEqual(errors, []);
} finally { await browser.close(); }
console.log("sidebar 更多: folded by default, remembered, the open page stays visible");
