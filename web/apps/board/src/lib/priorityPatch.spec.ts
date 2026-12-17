import { describe, expect, test } from "vitest";
import { priorityPatch, taskDraftOf } from "./editPatch";

// 重要與「什麼時候要好？」送出去的欄位（DEV-179）：只送改過的；清掉送空字串；到期送日期字讓伺服器照家的時區算。
describe("任務單表單", () => {
  const base = taskDraftOf({ title: "報稅", agent: "life", type: "task", body: "", criteria: "" });
  test("沒改不送", () => {
    expect(priorityPatch(base, base)).toEqual({});
  });
  test("設重要、選這週內：送 importance 與到期日", () => {
    const after = {
      ...base,
      importance: "high" as const,
      due: { date: "2026-12-20", time: "", urgency: "" },
    };
    expect(priorityPatch(base, after)).toEqual({ importance: "high", due_at: "2026-12-20" });
  });
  test("指定時間；清掉重要送空字串", () => {
    const before = { ...base, importance: "high" as const };
    const after = {
      ...base,
      importance: "" as const,
      due: { date: "2026-12-20", time: "18:00", urgency: "" },
    };
    expect(priorityPatch(before, after)).toEqual({ importance: "", due_at: "2026-12-20 18:00" });
  });
  test("不急：清掉到期、緊急設低", () => {
    const before = taskDraftOf({
      title: "x",
      agent: "",
      type: "task",
      body: "",
      criteria: "",
      due_at: new Date(2026, 11, 20, 23, 59).toISOString(),
    });
    const after = { ...before, due: { date: "", time: "", urgency: "low" } };
    expect(priorityPatch(before, after)).toEqual({ due_at: "", urgency: "low" });
  });
});
