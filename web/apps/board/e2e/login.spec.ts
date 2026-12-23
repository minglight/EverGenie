import { readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import type { Page } from "@playwright/test";
import { expect, test } from "./fixtures";

// 看板登入（DEV-178）：home.toml 的 [web] login 開了之後，名單外的瀏覽器開頁導到 /login、/api 回 401；
// 打對密碼回到原頁，只對這個分頁有效：新開分頁要再登、cookie 關掉瀏覽器就沒（伺服器那邊 24 小時失效由 Go 測試驗）；連續打錯被擋。
// 信任裝置（WhoIs）要真的 Tailscale，由 Go 測試（board/login_test.go）與開發家真機驗。
// 會改家的 home.toml：結束一定還原，設過的密碼也刪掉（同一個 worker 的下一個 spec 不受影響：
// 沒開登入時設定頁照樣看有沒有設過密碼，留著的話「設密碼」會變成「換密碼」）。
// 限速以來源位址算，e2e 全從 127.0.0.1 來：打錯太多次那段放最後。

const PASSWORD = "e2e-moon-light";

test.describe.configure({ mode: "serial" });

let homeToml = "";
test.beforeAll(({ hgServer }) => {
  homeToml = readFileSync(path.join(hgServer.home, "home.toml"), "utf8");
});
test.afterAll(({ hgServer }) => {
  writeFileSync(path.join(hgServer.home, "home.toml"), homeToml);
  rmSync(path.join(hgServer.home, "secrets", "web-login.json"), { force: true });
});

function setLogin(home: string, on: boolean) {
  const file = path.join(home, "home.toml");
  const base = homeToml;
  if (!/^\[web\]$/m.test(base)) throw new Error("測試家的 home.toml 沒有 [web]");
  writeFileSync(file, on ? base.replace(/^\[web\]$/m, "[web]\nlogin = true") : base);
}

// 這個分頁自己打 /api（帶 sessionStorage 裡的分頁鑰匙，跟看板一樣）。
async function apiStatus(p: Page): Promise<number> {
  return p.evaluate(async () => {
    const tab = sessionStorage.getItem("eg.login.tab");
    const res = await fetch("/api/tasks/list", {
      method: "POST",
      headers: { "Content-Type": "application/json", ...(tab ? { "X-EG-Tab": tab } : {}) },
      body: "{}",
    });
    return res.status;
  });
}

test("TestLoginGateAndPerTab", async ({ page, browser, hgServer, baseURL }) => {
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
  // 回到原頁，網址上的分頁鑰匙已經收掉。
  await expect(p).toHaveURL(/\/tasks$/);
  await expect.poll(() => apiStatus(p)).toBe(200);
  // 只有 cookie、沒有分頁鑰匙（例：從網址列直接打）不算。
  expect((await p.request.post("/api/tasks/list", { data: {} })).status()).toBe(401);

  // cookie 是瀏覽器關掉就沒的那種。
  const login = (await fresh.cookies()).find((c) => c.name.startsWith("eg_login_"));
  expect(login?.httpOnly).toBe(true);
  expect(login?.expires).toBe(-1);

  // 同一個瀏覽器新開分頁：要再打密碼。
  // 先讓第一個分頁停在不開即時連線的頁面（還是同一個分頁、鑰匙還在）：本機 http 同一個網站最多 6 條連線，
  // 兩個看板分頁的長連線會把第二個分頁的請求卡住排隊（經 Tailscale 的 https 不會）。
  await p.goto("/manifest.webmanifest");
  const tab2 = await fresh.newPage();
  await tab2.goto("/settings/machine");
  await expect(tab2).toHaveURL(/\/login\?next=/);
  await tab2.getByLabel("密碼").fill(PASSWORD);
  // 登入回的 303 導回去的網址（帶一次性兌換碼）：之後拿來試「從瀏覽紀錄再開一次」。
  const [posted] = await Promise.all([
    tab2.waitForResponse(
      (r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/login",
    ),
    tab2.getByRole("button", { name: "登入" }).click(),
  ]);
  const claimedURL = posted.headers().location ?? "";
  expect(claimedURL).toMatch(/^\/settings\/machine#eg-claim=/);
  await expect(tab2).toHaveURL(/\/settings\/machine$/);
  await expect(tab2.getByText("看板要登入")).toBeVisible();
  await expect(tab2.getByTestId("login-state")).toHaveText("這個瀏覽器用密碼登入");
  await expect(tab2.getByTestId("login-sessions")).toContainText("就是這個");
  // 登入導回來的網址（瀏覽紀錄裡那個）在新分頁再開一次：兌換碼已經用過，還是要打密碼。
  const replay = await fresh.newPage();
  await replay.goto(claimedURL);
  await expect(replay).toHaveURL(/\/login\?next=/);
  await replay.close();
  // 第二個分頁登入不影響第一個。
  expect(await apiStatus(p)).toBe(200);

  // 登出之後回到登入頁，兩個分頁都不能再用。
  await tab2.getByRole("button", { name: "登出" }).click();
  await expect(tab2).toHaveURL(/\/login/);
  expect(await apiStatus(p)).toBe(401);
  await fresh.close();
});

// DEV-184：停在登入頁的分頁，等到不用登入了要自己回原頁（信任的裝置走同一段，e2e 沒有 Tailscale，用關掉登入代替）。
test("TestLoginPageLeavesByItself", async ({ browser, hgServer, baseURL }) => {
  setLogin(hgServer.home, true);
  const fresh = await browser.newContext({ baseURL });
  const p = await fresh.newPage();
  await expect
    .poll(async () => (await p.request.post("/api/tasks/list", { data: {} })).status())
    .toBe(401);
  await p.goto("/tasks");
  await expect(p.getByTestId("login-page")).toBeVisible();
  setLogin(hgServer.home, false);
  await expect
    .poll(async () => (await p.request.post("/api/tasks/list", { data: {} })).status())
    .toBe(200);
  await p.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(p).toHaveURL(/\/tasks$/);
  await fresh.close();
});

// 原本要開的是下載檔案時，畫面會留在登入頁：只下載一次，不會每次回到分頁又下載。
test("TestLoginPageDownloadsOnce", async ({ page, browser, hgServer, baseURL }) => {
  setLogin(hgServer.home, false);
  const up = await page.request.post("/api/web/upload", {
    headers: {
      "X-Requested-With": "evergenie",
      "X-Filename": "report.zip",
      "Content-Type": "application/octet-stream",
    },
    data: Buffer.from("not really a zip"),
  });
  expect(up.status()).toBe(200);
  const { url } = (await up.json()) as { url: string };
  setLogin(hgServer.home, true);
  const fresh = await browser.newContext({ baseURL });
  const p = await fresh.newPage();
  await expect
    .poll(async () => (await p.request.post("/api/tasks/list", { data: {} })).status())
    .toBe(401);
  await p.goto(url);
  await expect(p.getByTestId("login-page")).toBeVisible();
  let downloads = 0;
  let asks = 0;
  p.on("download", () => downloads++);
  p.on("request", (r) => {
    if (r.url().endsWith("/auth/status")) asks++;
  });
  setLogin(hgServer.home, false);
  await expect
    .poll(async () => (await p.request.post("/api/tasks/list", { data: {} })).status())
    .toBe(200);
  await p.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(() => downloads).toBe(1);
  const asked = asks;
  for (let i = 0; i < 3; i++) await p.evaluate(() => window.dispatchEvent(new Event("focus")));
  await p.waitForTimeout(1000);
  expect(asks).toBe(asked);
  expect(downloads).toBe(1);
  await fresh.close();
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
