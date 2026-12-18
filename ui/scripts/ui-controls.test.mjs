import test from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath, pathToFileURL } from "node:url";
import { createServer } from "vite";

const { CAGE_BROWSER_TEST_PLAYWRIGHT, CAGE_BROWSER_TEST_CHROMIUM } = process.env;
const enabled = CAGE_BROWSER_TEST_PLAYWRIGHT && CAGE_BROWSER_TEST_CHROMIUM;

// Use the actual browser focus order, including disabled fieldsets and portal lists.
(enabled ? test : test.skip)("dialog focus, keyboard selection and concurrent agent refresh", async t => {
  const { chromium } = await import(pathToFileURL(CAGE_BROWSER_TEST_PLAYWRIGHT));
  const vite = await createServer({
    root: fileURLToPath(new URL("../", import.meta.url)), configFile: false, logLevel: "error",
    server: { host: "127.0.0.1", port: 0, hmr: false },
    plugins: [{ name: "controls", transformIndexHtml: { order: "pre", handler: () => `
      <main></main><script type="module">
        import React from "react";
        import {createRoot} from "react-dom/client";
        import {Modal} from "/src/modal.jsx";
        import {InlineSelect} from "/src/inline-select.jsx";
        import {InlineSelect as PhoneSelect} from "/src/mobile-cli/inline-select.jsx";
        import {useAgents} from "/src/use-agents.js";
        const root = createRoot(document.querySelector("main")), h = React.createElement;
        const choose = value => window.chosen = value;
        window.busy = () => root.render(h(Modal, {title:"busy"},
          h("fieldset", {disabled:true}, h("input")), h("button", {tabIndex:-1})));
        window.desktop = () => root.render(h(InlineSelect, {value:"a", onValueChange:choose},
          h("optgroup", {disabled:true, label:"group"}, h("option", {value:"a"}, "A")),
          h("option", {value:"b"}, "B")));
        window.phone = value => root.render(h(PhoneSelect, {label:"pick", value,
          options:[{value:"a",label:"A"},{value:"b",label:"B"}], onChange:choose}));
        window.calls = [];
        window.fetch = (path, options) => new Promise(resolve => {
          calls.push({path, answer:body => resolve(Response.json(body))});
        });
        function Agents(props) {
          window.agents = useAgents(props);
          return agents.data?.probed_at;
        }
        window.probe = ready => root.render(h(Agents, {ready, job:{kind:"agent-install:pi", id:"install", running:!ready}}));
      </script>` } }],
  });
  t.after(() => vite.close());
  await vite.listen();
  const browser = await chromium.launch({ executablePath: CAGE_BROWSER_TEST_CHROMIUM });
  t.after(() => browser.close());
  const page = await browser.newPage();
  await page.goto(vite.resolvedUrls.local[0]);
  await page.evaluate(() => window.busy());
  await page.locator('[role="dialog"]:focus').waitFor();
  await page.keyboard.press("Tab");
  assert.equal(await page.locator('[role="dialog"]:focus').count(), 1);
  await page.evaluate(() => window.desktop());
  const picker = page.getByRole("combobox");
  await picker.press("ArrowDown");
  await picker.press("Enter");
  assert.equal(await page.evaluate(() => window.chosen), "b");
  await page.evaluate(() => window.phone("a"));
  await page.getByRole("combobox", { name:"pick" }).click();
  await picker.press("Escape");
  await page.evaluate(() => window.phone("b"));
  await picker.filter({hasText:"B"}).click();
  assert.equal(await page.locator("[data-active]").textContent(), "B");

  await page.evaluate(() => window.probe(false));
  await page.waitForFunction(() => calls.length === 1);
  await page.evaluate(() => window.probe(true));
  await page.waitForFunction(() => calls.length > 1);
  assert.deepEqual(await page.evaluate(() => calls.map(c => c.path)), ["/api/agent-clis", "/api/agent-clis?force=1&refresh=1"]);
  await page.evaluate(async () => {
    const save = agents.saveConfig({});
    calls[2].answer({agents:[], probed_at:"new"});
    await save;
    calls[1].answer({agents:[], probed_at:"stale"});
    calls[0].answer({agents:[], probed_at:"old"});
  });
  await page.getByText("new", {exact:true}).waitFor();
  assert.equal(await page.evaluate(() => agents.loading), false);
});
