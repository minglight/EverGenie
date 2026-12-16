// 看板開了登入（DEV-178）：自己這台的請求回 401 就整頁換到登入頁。
import { afterEach, expect, test, vi } from "vitest";
import { goLoginOn401 } from "./transport";

afterEach(() => {
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

function stubAssign() {
  const assign = vi.fn();
  vi.stubGlobal("location", {
    ...window.location,
    assign,
    pathname: window.location.pathname,
    search: window.location.search,
    hash: window.location.hash,
  });
  return assign;
}

test("自己這台回 401：帶著現在的路徑換到 /login", () => {
  window.history.replaceState(null, "", "/tasks/DEV-1?x=1");
  const assign = stubAssign();
  goLoginOn401("/api/tasks/list", new Response("{}", { status: 401 }));
  expect(assign).toHaveBeenCalledWith(`/login?next=${encodeURIComponent("/tasks/DEV-1?x=1")}`);
});

test("這台用完整網址打的 401 也換頁", () => {
  window.history.replaceState(null, "", "/settings/machine");
  const assign = stubAssign();
  goLoginOn401(`${window.location.origin}/api/web/get_health`, new Response("{}", { status: 401 }));
  expect(assign).toHaveBeenCalledWith(`/login?next=${encodeURIComponent("/settings/machine")}`);
});

test("別台看板的 401、其他狀態碼都不換頁", () => {
  const assign = stubAssign();
  goLoginOn401("https://other.example.ts.net/api/tasks/list", new Response("{}", { status: 401 }));
  goLoginOn401("/api/tasks/list", new Response("{}", { status: 403 }));
  goLoginOn401("/api/tasks/list", new Response("{}", { status: 503 }));
  expect(assign).not.toHaveBeenCalled();
});
