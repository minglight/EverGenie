// 看板登入的分頁鑰匙（DEV-178）：登入導回來的 #eg-claim= 兌換碼從網址拿掉、換成鑰匙收進這個分頁；只對這台自己的請求帶。
import { afterEach, expect, test, vi } from "vitest";
import { captureLoginTab, loginTabHeaders, loginTabReady } from "./loginTab";
import { call } from "./transport";

const KEY = "a".repeat(43);

afterEach(() => {
  vi.unstubAllGlobals();
  window.sessionStorage.clear();
  window.history.replaceState(null, "", "/");
});

test("兌換碼從網址拿掉、換到鑰匙才送請求", async () => {
  window.history.replaceState(null, "", `/tasks/DEV-1?x=1#eg-claim=${KEY}`);
  const fetchMock = vi.fn(async (url: string) =>
    url === "/auth/claim"
      ? new Response(JSON.stringify({ tab: "t".repeat(43) }), { status: 200 })
      : new Response("{}", { status: 200, headers: { "Content-Type": "application/json" } }),
  );
  vi.stubGlobal("fetch", fetchMock);
  captureLoginTab();
  expect(window.location.pathname + window.location.search + window.location.hash).toBe(
    "/tasks/DEV-1?x=1",
  );
  await call("/api/tasks/list", {});
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][];
  expect(calls.map((c) => c[0])).toEqual(["/auth/claim", "/api/tasks/list"]);
  expect(JSON.parse(String(calls[0]?.[1].body))).toEqual({ code: KEY });
  expect((calls[1]?.[1].headers as Record<string, string>)["X-EG-Tab"]).toBe("t".repeat(43));
});

test("換不到（用過、過期）：不收鑰匙，請求照送（伺服器回 401 再到登入頁）", async () => {
  window.history.replaceState(null, "", `/tasks#eg-claim=${KEY}`);
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("{}", { status: 401 })),
  );
  captureLoginTab();
  await loginTabReady();
  expect(window.location.hash).toBe("");
  expect(loginTabHeaders("/api/tasks/list")).toEqual({});
});

test("沒有兌換碼、格式不對：什麼都不動", () => {
  window.history.replaceState(null, "", "/tasks#eg-claim=short");
  captureLoginTab();
  expect(window.location.hash).toBe("#eg-claim=short");
  expect(loginTabHeaders("/api/tasks/list")).toEqual({});
});

test("別台看板、// 開頭的網址不帶鑰匙", () => {
  window.sessionStorage.setItem("eg.login.tab", KEY);
  expect(loginTabHeaders("https://other.example.ts.net/api/tasks/list")).toEqual({});
  expect(loginTabHeaders("//other.example.ts.net/api/tasks/list")).toEqual({});
  expect(loginTabHeaders("/api/tasks/list")).toEqual({ "X-EG-Tab": KEY });
  // 看板連的電腦裡「這台」用完整網址：來源一樣就帶。
  expect(loginTabHeaders(`${window.location.origin}/api/tasks/list`)).toEqual({ "X-EG-Tab": KEY });
});

test("看板打 /api 會帶這個分頁的鑰匙", async () => {
  window.sessionStorage.setItem("eg.login.tab", KEY);
  const fetchMock = vi.fn(
    async () =>
      new Response("{}", { status: 200, headers: { "Content-Type": "application/json" } }),
  );
  vi.stubGlobal("fetch", fetchMock);
  await call("/api/tasks/list", {});
  const init = (fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1];
  expect((init.headers as Record<string, string>)["X-EG-Tab"]).toBe(KEY);
});
