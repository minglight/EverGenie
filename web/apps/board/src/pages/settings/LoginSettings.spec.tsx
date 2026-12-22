import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { type AuthStatus, LoginSettings } from "./LoginSettings";

vi.mock("@evergenie/sdk-web", () => {
  class ApiError extends Error {
    readonly code: string;
    readonly field?: string;
    constructor(code: string, message: string, field?: string) {
      super(message);
      this.code = code;
      this.field = field;
    }
  }
  return {
    ApiError,
    goLoginOn401: vi.fn(),
    loginTabHeaders: () => ({ "X-EG-Tab": "tab-key" }),
    loginTabReady: () => Promise.resolve(),
  };
});

const base: AuthStatus = {
  enabled: true,
  via: "session",
  has_password: true,
  this_device: { id: "nLAPTOP", name: "work-laptop", os: "windows", trusted: false },
  devices: [{ id: "nPHONE", name: "amy-iphone", os: "iOS", trusted: true }],
  sessions: [
    {
      id: "abc",
      label: "Windows 的 Chrome",
      created_at: "2026-12-16T10:00:00Z",
      last_seen: "2026-12-16T10:00:00Z",
      current: true,
    },
  ],
};

let calls: { path: string; body: Record<string, unknown> }[] = [];
let reply: (path: string, body: Record<string, unknown>) => Response;

beforeEach(() => {
  calls = [];
  reply = () => new Response(JSON.stringify(base), { status: 200 });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init: RequestInit) => {
      const body = JSON.parse(String(init.body ?? "{}")) as Record<string, unknown>;
      calls.push({ path, body });
      return reply(path, body);
    }),
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function renderIt() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <LoginSettings />
    </QueryClientProvider>,
  );
}

test("顯示開著登入、這台不在名單、信任的裝置與登入紀錄", async () => {
  renderIt();
  expect(await screen.findByText("看板要登入")).toBeTruthy();
  expect(screen.getByText("這個瀏覽器用密碼登入")).toBeTruthy();
  expect(screen.getByTestId("login-devices").textContent).toContain("amy-iphone");
  expect(screen.getByTestId("login-sessions").textContent).toContain("就是這個");
});

test("用密碼登入的按「信任這台」要先打密碼，再送 trust_device", async () => {
  renderIt();
  fireEvent.click(await screen.findByTestId("login-trust-this"));
  const pw = await screen.findByTestId("login-trust-password");
  expect(calls.some((c) => c.path === "/auth/trust_device")).toBe(false);
  fireEvent.change(pw, { target: { value: "the-password" } });
  fireEvent.submit(pw.closest("form") as HTMLFormElement);
  await waitFor(() =>
    expect(calls.find((c) => c.path === "/auth/trust_device")?.body).toEqual({
      current: "the-password",
    }),
  );
});

test("信任的裝置（不是用密碼登入的）按「信任這台」直接送", async () => {
  reply = () => new Response(JSON.stringify({ ...base, via: "device" }), { status: 200 });
  renderIt();
  fireEvent.click(await screen.findByTestId("login-trust-this"));
  await waitFor(() => expect(calls.some((c) => c.path === "/auth/trust_device")).toBe(true));
  expect(screen.queryByTestId("login-trust-password")).toBeNull();
});

test("用密碼登入的換密碼要打舊密碼；兩次不一樣不送", async () => {
  renderIt();
  fireEvent.click(await screen.findByTestId("login-set-password"));
  expect(screen.getByLabelText("目前的密碼")).toBeTruthy();
  fireEvent.change(screen.getByLabelText("目前的密碼"), { target: { value: "old-password" } });
  fireEvent.change(screen.getByTestId("login-new-password"), {
    target: { value: "new-password-1" },
  });
  fireEvent.change(screen.getByTestId("login-again-password"), {
    target: { value: "new-password-2" },
  });
  fireEvent.click(screen.getByText("儲存"));
  expect(await screen.findByText("兩次打的新密碼不一樣。")).toBeTruthy();
  expect(calls.some((c) => c.path === "/auth/set_password")).toBe(false);

  fireEvent.change(screen.getByTestId("login-again-password"), {
    target: { value: "new-password-1" },
  });
  fireEvent.click(screen.getByText("儲存"));
  await waitFor(() =>
    expect(calls.find((c) => c.path === "/auth/set_password")?.body).toEqual({
      current: "old-password",
      password: "new-password-1",
    }),
  );
});

test("伺服器拒絕寫出白話原因", async () => {
  reply = (path) =>
    path === "/auth/trust_device"
      ? new Response(JSON.stringify({ code: "invalid", message: "認不出這是哪台裝置" }), {
          status: 400,
        })
      : new Response(JSON.stringify({ ...base, via: "device" }), { status: 200 });
  renderIt();
  fireEvent.click(await screen.findByTestId("login-trust-this"));
  expect(await screen.findByText("認不出這是哪台裝置")).toBeTruthy();
});

test("信任的裝置身上還留著密碼登入：說它是信任的裝置，換密碼不問舊密碼，那筆登入照樣標「就是這個」", async () => {
  const me = { ...base.devices[0], id: "nLAPTOP", name: "work-laptop", trusted: true };
  reply = () =>
    new Response(JSON.stringify({ ...base, via: "device", this_device: me, devices: [me] }), {
      status: 200,
    });
  renderIt();
  expect((await screen.findByTestId("login-state")).textContent).not.toContain("密碼");
  expect(screen.getByTestId("login-sessions").textContent).toContain("就是這個");
  fireEvent.click(screen.getByTestId("login-set-password"));
  expect(screen.queryByLabelText("目前的密碼")).toBeNull();
});
