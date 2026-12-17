import { describe, expect, test } from "vitest";
import { taskDuePatch } from "./PriorityFacts";

// 任務單詳情就地改「什麼時候要好？」要送的欄位（DEV-179）。
const now = new Date(2026, 11, 17, 10);

describe("任務單詳情就地改期限", () => {
  test("選這個月內：到期月底；手動的緊急有設才清", () => {
    expect(taskDuePatch({ urgency: "high" }, "month", now)).toEqual({
      due_at: "2026-12-31",
      urgency: "",
    });
    expect(taskDuePatch({}, "today", now)).toEqual({ due_at: "2026-12-17" });
  });
  test("不急、清掉、指定日期", () => {
    expect(taskDuePatch({ due_at: "2026-12-20T15:59:00Z" }, "none", now)).toEqual({
      due_at: "",
      urgency: "low",
    });
    expect(taskDuePatch({}, "none", now)).toEqual({ urgency: "low" });
    expect(taskDuePatch({ due_at: "x" }, "clear", now)).toEqual({ due_at: "" });
    expect(taskDuePatch({}, "date:2027-01-05 09:00", now)).toEqual({ due_at: "2027-01-05 09:00" });
  });
});
