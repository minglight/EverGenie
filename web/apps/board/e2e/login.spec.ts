import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { expect, test } from "./fixtures";

// 看板登入（DEV-178）：home.toml 的 [web] login 開了之後，名單外的瀏覽器開頁導到 /login、/api 回 401；
// 打對密碼回到原頁，cookie 長效（關掉瀏覽器重開不用再登）；連續打錯被擋。
// 信任裝置（WhoIs）要真的 Tailscale，由 Go 測試（board/login_test.go）與開發家真機驗。
// 會改家的 home.toml：結束一定還原（同一個 worker 的下一個 spec 不受影響；密碼檔留著沒關係，沒開登入時不看它）。
// 限速以來源位址算，e2e 全從 127.0.0.1 來：打錯太多次那段放最後。

const PASSWORD = "e2e-moon-light";

test.describe.configure({ mode: "serial" });

let homeToml = "";
test.beforeAll(({ hgServer }) => {
  homeToml = readFileSync(path.join(hgServer.home, "home.toml"), "utf8");
});
test.afterAll(({ hgServer }) => {
  writeFileSync(path.join(hgServer.home, "home.toml"), homeToml);
});

function setLogin(home: string, on: boolean) {
  const file = path.join(home, "home.toml");
  const base = homeToml;
  if (!/^\[web\]$/m.test(base)) throw new Error("測試家的 home.toml 沒有 [web]");
  writeFileSync(file, on ? base.replace(/^\[web\]$/m, "[web]\nlogin = true") : base);
}

test("TestLoginGateAndRememberedBrowser", async ({ page, browser, hgServer, baseURL }) => {
  // 沒開登入：跟平常一樣，順便先把密碼設好（沒開登入＝連得到就是主人）。
  const set = await page.request.post("/auth/set_password", { data: { password: PASSWORD } });
  expect(set.status()).toBe(200);
  await page.goto("/tasks");
  await expect(page).toHaveURL(/\/tasks$/);

  setLogin(hgServer.home, true);
  const fresh = await browser.newContext({ baseURL });
  const p = await fresh.newPage();
  // /api 沒登入回 401；開頁導到登入頁、帶著原本的路徑。
  await expect
    .poll(async () => (await p.request.post("/api/tasks/list", { data: {} })).status())
    .toBe(401);
  await p.goto("/tasks");
  await expect(p).toHaveURL(/\/login\?next=%2Ftasks$/);
  await expect(p.getByTestId("login-page")).toBeVisible();

  await p.getByLabel("密碼").fill("not-the-password");
  await p.getByRole("button", { name: "登入" }).click();
  await expect(p.getByTestId("login-error")).toContainText("密碼不對");

  await p.getByLabel("密碼").fill(PASSWORD);
  await p.getByRole("button", { name: "登入" }).click();
  await expect(p).toHaveURL(/\/tasks$/);
  expect((await p.request.post("/api/tasks/list", { data: {} })).status()).toBe(200);

  // cookie 是長效的（半年左右），不是關掉瀏覽器就沒的那種。
  const cookies = await fresh.cookies();
  const login = cookies.find((c) => c.name.startsWith("eg_login_"));
  expect(login?.httpOnly).toBe(true);
  expect(login?.expires ?? 0).toBeGreaterThan(Date.now() / 1000 + 170 * 24 * 3600);

  // 「關掉瀏覽器再開」：帶著存下來的 cookie 開新的瀏覽器，直接進得去。
  const state = await fresh.storageState();
  await fresh.close();
  const again = await browser.newContext({ baseURL, storageState: state });
  const q = await again.newPage();
  await q.goto("/settings/machine");
  await expect(q).toHaveURL(/\/settings\/machine$/);
  await expect(q.getByText("看板要登入")).toBeVisible();
  await expect(q.getByTestId("login-state")).toHaveText("這個瀏覽器用密碼登入");
  await expect(q.getByTestId("login-sessions")).toContainText("就是這個");

  // 登出之後回到登入頁，同一個 cookie 不能再用。
  await q.getByRole("button", { name: "登出" }).click();
  await expect(q).toHaveURL(/\/login/);
  expect((await q.request.post("/api/tasks/list", { data: {} })).status()).toBe(401);
  await again.close();
});

test("TestLoginRateLimited", async ({ browser, hgServer, baseURL }) => {
  setLogin(hgServer.home, true);
  const ctx = await browser.newContext({ baseURL });
  const p = await ctx.newPage();
  await p.goto("/login");
  for (let i = 0; i < 5; i++) {
    await p.getByLabel("密碼").fill(`wrong-${i}-password`);
    await p.getByRole("button", { name: "登入" }).click();
    await expect(p.getByTestId("login-error")).toContainText("密碼不對");
  }
  // 打錯 5 次之後，連對的也先擋（要等一陣子）。
  await p.getByLabel("密碼").fill(PASSWORD);
  await p.getByRole("button", { name: "登入" }).click();
  await expect(p.getByTestId("login-error")).toContainText("打錯太多次");
  await expect(p).toHaveURL(/\/login/);
  await ctx.close();
});
