import { ApiError, api } from "@evergenie/sdk-web";
import { showToast } from "@evergenie/ui";
import { QueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, test, vi } from "vitest";
import { inFocus, moreFocus, swapFocus, toggleFocus } from "./focusActions";
import { apiFor, type Site } from "./sites";

vi.mock("@evergenie/ui", () => ({ showToast: vi.fn() }));
vi.mock("./live", () => ({ refreshAll: vi.fn(async () => {}) }));

// 今天三件的動作（DEV-180）：送到那筆所在的台；伺服器的說明（滿了…）原樣講給主人聽。
const site = (key: string, state: Site["state"] = "ok"): Site => ({
  key,
  base: key ? `https://${key}.example.ts.net` : "",
  primary: key === "",
  label: key || "amy-mini",
  machine: "",
  env: "prod",
  version: "",
  boardApi: 1,
  publicUrl: "",
  color: "",
  state,
  reason: "",
});
const PRIMARY = site("");
const B = site("amy-e2e-b");
const C = site("amy-e2e-c");
const toasts = () => vi.mocked(showToast).mock.calls.map((c) => c[0]);

afterEach(() => {
  vi.restoreAllMocks();
  vi.mocked(showToast).mockClear();
});

describe("今天三件的動作", () => {
  test("TestSwapFocusTellsWhatCameIn：換一件送那台，說補上了哪件", async () => {
    const there = vi
      .spyOn(apiFor(B).focus, "remove")
      .mockResolvedValue({ items: [], added: { id: "SEC-9", title: "整理文件" } } as never);
    const here = vi.spyOn(api.focus, "remove");
    const ok = await swapFocus(new QueryClient(), { kind: "task", id: "SEC-1" } as never, B);
    expect(ok).toBe(true);
    expect(there).toHaveBeenCalledWith({ kind: "task", id: "SEC-1" });
    expect(here).not.toHaveBeenCalled();
    expect(toasts()).toEqual(["換掉了，補上「整理文件」"]);
  });

  test("TestMoreFocusTriesSitesInOrder：第一台沒得挑就問下一台，都沒有就說沒有了", async () => {
    const a = vi.spyOn(apiFor(PRIMARY).focus, "more").mockResolvedValue({ items: [] } as never);
    const b = vi
      .spyOn(apiFor(B).focus, "more")
      .mockResolvedValue({ items: [], added: { id: "R-2", title: "繳費" } } as never);
    expect(await moreFocus(new QueryClient(), [PRIMARY, B])).toBe(true);
    expect(a).toHaveBeenCalled();
    expect(b).toHaveBeenCalled();
    expect(toasts()).toEqual(["加上「繳費」"]);

    // 第一台還有沒做完的（conflict）：跳過、問下一台，不中斷。
    vi.mocked(showToast).mockClear();
    a.mockRejectedValue(new ApiError("conflict", "今天三件還沒做完，先做完或換掉一件"));
    expect(await moreFocus(new QueryClient(), [PRIMARY, B])).toBe(true);
    expect(toasts()).toEqual(["加上「繳費」"]);

    vi.mocked(showToast).mockClear();
    b.mockResolvedValue({ items: [] } as never);
    expect(await moreFocus(new QueryClient(), [PRIMARY, B])).toBe(false);
    expect(toasts()).toEqual(["沒有其他標重要的事了"]);
  });

  test("TestMoreFocusSkipsUnusableAndErrors：不能用的台不送；一台出錯照樣問下一台，都沒補到才說沒送出去", async () => {
    const down = site("amy-e2e-down", "down");
    const old = vi.spyOn(apiFor(down).focus, "more");
    const a = vi
      .spyOn(apiFor(PRIMARY).focus, "more")
      .mockRejectedValue(new ApiError("unavailable", "存不下來"));
    const c = vi
      .spyOn(apiFor(C).focus, "more")
      .mockResolvedValue({ items: [], added: { id: "R-5", title: "回信" } } as never);
    expect(await moreFocus(new QueryClient(), [down, PRIMARY, C])).toBe(true);
    expect(old).not.toHaveBeenCalled();
    expect(a).toHaveBeenCalled();
    expect(toasts()).toEqual(["加上「回信」"]);

    vi.mocked(showToast).mockClear();
    c.mockResolvedValue({ items: [] } as never);
    expect(await moreFocus(new QueryClient(), [down, PRIMARY, C])).toBe(false);
    expect(toasts()).toEqual(["沒送出去：存不下來"]);
  });

  test("TestFocusActionsSkipUnusableSite：那台不能用就不送，說連不上", async () => {
    const down = site("amy-e2e-down2", "old");
    const remove = vi.spyOn(apiFor(down).focus, "remove");
    const add = vi.spyOn(apiFor(down).focus, "add");
    expect(await swapFocus(new QueryClient(), { kind: "task", id: "SEC-1" } as never, down)).toBe(
      false,
    );
    expect(await toggleFocus(new QueryClient(), "task", "SEC-1", false, down)).toBe(false);
    expect(remove).not.toHaveBeenCalled();
    expect(add).not.toHaveBeenCalled();
    expect(toasts()).toEqual([
      "amy-e2e-down2 現在連不上，沒有送出",
      "amy-e2e-down2 現在連不上，沒有送出",
    ]);
  });

  test("TestToggleFocusFullShowsServerReason：滿了照伺服器的話說，不寫成「沒送出去」", async () => {
    vi.spyOn(api.focus, "add").mockRejectedValue(
      new ApiError("conflict", "今天三件已經滿了，先換掉一件"),
    );
    expect(await toggleFocus(new QueryClient(), "reminder", "R-7", false, PRIMARY)).toBe(false);
    expect(toasts()).toEqual(["今天三件已經滿了，先換掉一件"]);

    vi.mocked(showToast).mockClear();
    const remove = vi.spyOn(api.focus, "remove").mockResolvedValue({ items: [] } as never);
    expect(await toggleFocus(new QueryClient(), "task", "SEC-1", true, PRIMARY)).toBe(true);
    expect(remove).toHaveBeenCalledWith({ kind: "task", id: "SEC-1" });
    expect(toasts()).toEqual(["從今天三件拿掉了"]);

    // 拿掉之後伺服器補了一件：說補上了哪件。
    vi.mocked(showToast).mockClear();
    remove.mockResolvedValue({ items: [], added: { id: "SEC-4", title: "報稅" } } as never);
    await toggleFocus(new QueryClient(), "task", "SEC-1", true, PRIMARY);
    expect(toasts()).toEqual(["從今天三件拿掉了，補上「報稅」"]);
  });

  test("TestInFocusMatchesKindAndID：同號不同種類不算", () => {
    const list = [
      { kind: "task", id: "SEC-1", done: true, priority_rank: 0, stale_days: 0 },
    ] as const;
    expect(inFocus([...list], "task", "SEC-1")).toBe(true);
    expect(inFocus([...list], "reminder", "SEC-1")).toBe(false);
    expect(inFocus(undefined, "task", "SEC-1")).toBe(false);
  });
});
