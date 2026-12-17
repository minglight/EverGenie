import { describe, expect, test } from "vitest";
import { CLEAR_AT, reminderDraftOf, reminderPatch } from "../../lib/editPatch";
import { reminderDuePatch } from "./reminderText";

// 待辦的「什麼時候要好？」（DEV-179）：四顆是時間欄位的快捷鍵；不急在能沒有時間的待辦拿掉時間。
const now = new Date(2026, 11, 17, 10);

describe("待辦", () => {
  const r = {
    content: "繳費",
    at: "2026-12-18T01:00:00Z",
    owner: "life",
    follow: "none" as const,
    cycle: "once" as const,
    difficulty: "normal" as const,
  };
  test("今天＝時間設成今天 23:59", () => {
    expect(reminderDuePatch(r, "today", now)).toEqual({
      at: new Date(2026, 11, 17, 23, 59).toISOString(),
    });
    expect(reminderDuePatch({ ...r, urgency: "high" }, "week", now)).toEqual({
      at: new Date(2026, 11, 20, 23, 59).toISOString(),
      urgency: "",
    });
  });
  test("不急：能沒有時間的拿掉時間；有跟進方式或週期的只設緊急低", () => {
    expect(reminderDuePatch(r, "none", now)).toEqual({ urgency: "low", at: CLEAR_AT });
    expect(reminderDuePatch({ ...r, follow: "remind" }, "none", now)).toEqual({ urgency: "low" });
    expect(reminderDuePatch({ ...r, cycle: "weekly" as never }, "none", now)).toEqual({
      urgency: "low",
    });
  });
  test("表單：設重要、按不急", () => {
    const before = reminderDraftOf(r);
    const after = {
      ...before,
      importance: "high" as const,
      urgency: "low",
      at: null,
      clearAt: true,
    };
    expect(reminderPatch(before, after)).toMatchObject({
      importance: "high",
      urgency: "low",
      at: CLEAR_AT,
    });
  });
});

describe("有跟進方式的待辦", () => {
  test("選這週內：換到週日、保留原本的幾點", () => {
    const r = {
      at: new Date(2026, 11, 18, 9, 30).toISOString(),
      follow: "remind" as const,
      cycle: "once" as const,
    };
    expect(reminderDuePatch(r, "week", now)).toEqual({
      at: new Date(2026, 11, 20, 9, 30).toISOString(),
    });
  });
});

describe("會重複的待辦", () => {
  test("四顆只改緊急、不動時間", () => {
    const r = {
      at: new Date(2026, 11, 18, 8).toISOString(),
      follow: "remind" as const,
      cycle: "daily" as const,
    };
    expect(reminderDuePatch(r, "today", now)).toEqual({ urgency: "high" });
    expect(reminderDuePatch(r, "none", now)).toEqual({ urgency: "low" });
    expect(reminderDuePatch({ ...r, urgency: "high" }, "month", now)).toEqual({ urgency: "" });
    expect(reminderDuePatch({ ...r, urgency: "high" }, "today", now)).toEqual({});
  });
});
