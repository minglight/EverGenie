import { describe, expect, test } from "vitest";
import { goalOptionText, periodKindOf, periodLabel, periodOf, periodShort } from "./period";

// 期間目標的期間字（DEV-179）：表單用「這一期／下一期」，跨年要對。
describe("periodOf", () => {
  const dec = new Date(2026, 11, 17);
  test("這一期", () => {
    expect(periodOf("month", dec)).toBe("2026-12");
    expect(periodOf("quarter", dec)).toBe("2026-Q4");
    expect(periodOf("year", dec)).toBe("2026");
  });
  test("下一期跨年", () => {
    expect(periodOf("month", dec, 1)).toBe("2027-01");
    expect(periodOf("quarter", dec, 1)).toBe("2027-Q1");
    expect(periodOf("year", dec, 1)).toBe("2027");
    expect(periodOf("quarter", new Date(2027, 4, 2), 1)).toBe("2027-Q3");
  });
});

describe("期間的白話", () => {
  test("periodKindOf 認得三種，其他不認", () => {
    expect(periodKindOf("2027")).toBe("year");
    expect(periodKindOf("2027-Q2")).toBe("quarter");
    expect(periodKindOf("2027-01")).toBe("month");
    expect(periodKindOf("2027-13")).toBeUndefined();
    expect(periodKindOf(undefined)).toBeUndefined();
  });
  test("periodLabel 與 periodShort", () => {
    const now = new Date(2026, 11, 17);
    expect(periodLabel("2027-01")).toBe("2027 年 1 月");
    expect(periodLabel("2027-Q1")).toBe("2027 年第 1 季");
    expect(periodShort("2026-12", now)).toBe("12 月");
    expect(periodShort("2027-01", now)).toBe("2027 年 1 月");
    expect(periodShort("2026-Q4", now)).toBe("第 4 季");
  });
  test("選 Goal 的選項：期間目標補期間", () => {
    expect(goalOptionText({ id: "GOAL-1", title: "整理房間", period: "2027-01" })).toBe(
      "GOAL-1 整理房間（2027 年 1 月）",
    );
    expect(goalOptionText({ id: "GOAL-2", title: "大事" })).toBe("GOAL-2 大事");
  });
});
