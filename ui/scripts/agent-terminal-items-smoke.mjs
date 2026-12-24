import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

// Accounts of other vendors' agent CLIs in the "new terminal" menu.
const { page, state, browser, errors } = await createWorkbench();
let reply = { json: [] };
let lists = 0;
await page.route("**/api/agent-accounts", route => { lists++; return route.fulfill(reply); });
const menu = page.getByRole("menu", { name: "新建终端", exact: true });
const items = () => menu.getByRole("menuitem");
const open = async () => {
  const before = lists;
  const listed = page.waitForResponse("**/api/agent-accounts");
  await page.getByRole("button", { name: /^在 .* 新建终端$/ }).click();
  await menu.waitFor();
  await (await listed).finished();
  assert.equal(lists, before + 1, "the menu lists accounts once each time it opens");
};
const close = async () => { await page.keyboard.press("Escape"); await menu.waitFor({ state: "detached" }); };
const names = async () => (await items().allTextContents()).map(name => name.trim());
const upstream = ["普通终端", "Claude 终端"];
try {
  state.status.ready = state.status.vm_running = true;
  await page.reload();
  for (const quiet of [{ json: [] }, { json: {} }, { status: 400, body: "unavailable" }]) {
    reply = quiet;
    await open();
    await page.waitForTimeout(100);
    assert.deepEqual(await names(), upstream, "without accounts the menu is unchanged");
    await close();
  }

  reply = { json: [
    { id: "codex/work", provider_name: "Codex", label: "work", ready: true },
    { id: "codex/personal", provider_name: "Codex", label: "Büro <b>2</b>", ready: true },
  ] };
  await open();
  await items().nth(3).waitFor();
  assert.deepEqual(await names(), [...upstream, "Codex · work", "Codex · Büro <b>2</b>"]);
  if (process.env.CAGE_SCREENSHOT) await page.screenshot({ path: process.env.CAGE_SCREENSHOT });

  // The new items take part in the menu's keyboard navigation.
  await page.keyboard.press("End");
  await page.keyboard.press("ArrowUp");
  state.requests.length = 0;
  await page.keyboard.press("Enter");
  await menu.waitFor({ state: "detached" });
  await page.getByRole("tab", { name: /终端 1/ }).first().waitFor();
  const created = state.requests.filter(request => request.path === "/terminals" && request.method === "POST");
  assert.deepEqual(created.map(request => request.body),
    [{ workspace: state.settings.workspace, kind: "shell", agent_account_id: "codex/work" }]);

  // An ordinary terminal still sends exactly what it did before.
  await open();
  state.requests.length = 0;
  await items().first().click();
  await menu.waitFor({ state: "detached" });
  await page.getByRole("tab", { name: /终端 2/ }).first().waitFor();
  assert.deepEqual(state.requests.find(request => request.path === "/terminals" && request.method === "POST").body,
    { workspace: state.settings.workspace, kind: "shell" });

  // Its tab keeps the menu's icon; an ordinary terminal's doesn't change.
  state.terminals.push({ id: "agent-tab", title: "Codex · work", kind: "shell",
    workspace: state.settings.workspace, agent_account_id: "codex/work" });
  const tab = page.locator(".workspace-sidebar").getByRole("tab", { name: /Codex · work/ });
  await tab.waitFor();
  assert.equal(await tab.locator("svg.agent-icon").count(), 1);
  assert.equal(await page.locator(".workspace-sidebar").getByRole("tab", { name: /终端 2/ }).locator("svg.agent-icon").count(), 0);
  if (process.env.CAGE_SCREENSHOT) await page.screenshot({ path: process.env.CAGE_SCREENSHOT + ".tabs.png" });

  assert.deepEqual(errors, []);
  console.log("agent terminal items: hidden without accounts, listed, keyboard, launch and tab icon passed");
} finally {
  await browser.close();
}
