import { describe, expect, test } from "vitest";
import { cycleText, isRoutine } from "./cycle";

describe("週期待辦（作者 2026-12-02）", () => {
  test("每天、每週、隔週、每月算週期；一次性、沒寫的不算", () => {
    for (const c of ["daily", "weekly", "biweekly", "monthly"])
      expect(isRoutine({ cycle: c })).toBe(true);
    expect(isRoutine({ cycle: "once" })).toBe(false);
    expect(isRoutine({})).toBe(false);
  });
  test("小牌子寫白話；別台較新的週期寫「週期」；一次性的不寫", () => {
    expect(cycleText({ cycle: "daily" })).toBe("每天");
    expect(cycleText({ cycle: "weekly" })).toBe("每週");
    expect(cycleText({ cycle: "biweekly" })).toBe("隔週");
    expect(cycleText({ cycle: "monthly" })).toBe("每月");
    expect(cycleText({ cycle: "yearly" })).toBe("週期");
    expect(cycleText({ cycle: "once" })).toBe("");
  });
});
