import test from "node:test";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

const { CAGE_UI_URL, CAGE_BROWSER_TEST_PLAYWRIGHT, CAGE_BROWSER_TEST_CHROMIUM } = process.env;
const enabled = CAGE_UI_URL && CAGE_BROWSER_TEST_PLAYWRIGHT && CAGE_BROWSER_TEST_CHROMIUM;

(enabled ? test : test.skip)("phone preserves unaccepted files, shows send errors and resizes the terminal after a font change", async t => {
  const { chromium } = await import(pathToFileURL(CAGE_BROWSER_TEST_PLAYWRIGHT));
  const browser = await chromium.launch({ executablePath: CAGE_BROWSER_TEST_CHROMIUM });
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const errors = [], messages = [];
  page.on("pageerror", error => errors.push(error.message));
  const session = { id: "chat", title: "chat", workspace: "/a", revision: 1, can_send: true, turns: [] };
  await page.route("**/api/**", route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname;
    const json = body => route.fulfill({ json: body });
    const reject = body => route.fulfill({ status: 400, contentType: "text/plain", body });
    if (path.endsWith("/projects")) return json({ ready:true, projects:[{path:"/a", name:"A"}] });
    if (path.endsWith("/sessions")) return request.method() === "POST" ? reject("创建失败") : json({ sessions:[session] });
    if (path.endsWith("/chat")) return url.searchParams.has("after") ? route.fulfill({status:204}) : json(session);
    if (path.endsWith("/account")) return json({ session, supported:false, candidates:[] });
    if (path.endsWith("/upload/start")) return json({id:"attachment"});
    if (path.endsWith("/upload/finish")) return json({path:"test.txt"});
    if (path.endsWith("/messages")) {
      const body = request.postDataJSON();
      messages.push(body.text);
      if (messages.length === 1) return reject("发送失败");
      return json({ ...session, revision:2, acknowledged_request_id:body.request_id });
    }
    if (path.endsWith("/terminals")) return json({terminals:[{id:"1234567890abcdef", kind:"shell", title:"test tty"}]});
    if (path.endsWith("/output")) return route.fulfill({ status:404 });
    if (path.endsWith("/input")) return reject("输入失败");
    return json({});
  });
  await page.route(CAGE_UI_URL + "/", async route => route.fulfill({ response: await route.fetch({ url: CAGE_UI_URL + "/mobile.html" }) }));
  await page.goto(CAGE_UI_URL + "/");
  const send = page.getByRole("button", { name:"发送", exact:true });
  await page.getByRole("textbox", { name:"消息" }).fill("test");
  await send.click();
  await page.locator(".home").getByText("创建失败").waitFor();
  await page.locator(".recent").getByRole("button", { name:"chat" }).click();
  await page.locator(".compose button[aria-label='添加照片或文件']:enabled").waitFor();
  await page.locator(".compose input[type=file]").setInputFiles({ name:"test.txt", mimeType:"text/plain", buffer:Buffer.from("ok") });
  await page.locator(".attachment.done").waitFor();
  await send.click();
  await page.getByText("发送失败").waitFor();
  assert.equal(await page.locator(".attachment.done").count(), 1);
  await send.click();
  await page.locator(".attachment").waitFor({state:"detached"});
  assert.match(messages[0], /test\.txt/);
  assert.equal(messages[1], messages[0]);

  await page.locator(".topbar").getByRole("button", { name:"新对话" }).click();
  await page.locator(".home-tools").getByRole("button", { name:"终端" }).click();
  const resize = () => page.waitForRequest("**/1234567890abcdef/resize").then(req => req.postDataJSON());
  const first = resize();
  await page.getByRole("button", { name:/test tty/ }).click();
  const size = await first;
  const next = resize();
  await page.getByRole("button", { name:"放大字号" }).click();
  assert.ok((await next).rows < size.rows);
  await page.getByRole("button", { name:"Esc", exact:true }).click();
  await page.getByText("输入失败").waitFor();
  assert.equal(await page.getByText("重连中").count(), 0);
  await page.getByText(/原终端已结束或不可用/).waitFor();
  assert.equal(await page.getByRole("toolbar", {name:"快捷按键"}).count(), 0);
  assert.deepEqual(errors, []);
});
