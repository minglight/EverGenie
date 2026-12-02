import { describe, expect, test } from "vitest";
import { cycleText, difficultyOf, isLate, isRoutine } from "./reminderText";

describe("difficultyOf", () => {
  test("沒寫或不認得的難度都當普通（WEB-162）", () => {
    expect(difficultyOf({})).toBe("normal");
    expect(difficultyOf({ difficulty: "easy" })).toBe("easy");
    expect(difficultyOf({ difficulty: "hard" })).toBe("hard");
    expect(difficultyOf({ difficulty: "extreme" })).toBe("normal");
  });
});

describe("isLate", () => {
  // DEV-156 U-17：時間過了還沒做完的，詳細頁寫「過期了」而不是「等你回覆」。
  test("時間過了、還沒做完也沒擱置才算過期；沒設時間、結束的、擱置的不算", () => {
    const now = new Date("2026-11-14T12:00:00+08:00");
    const past = "2026-11-13T09:00:00+08:00";
    const future = "2026-11-15T09:00:00+08:00";
    for (const s of ["todo", "doing", "asking"]) expect(isLate(s, past, now)).toBe(true);
    for (const s of ["done", "cancelled", "shelved"]) expect(isLate(s, past, now)).toBe(false);
    expect(isLate("asking", future, now)).toBe(false);
    expect(isLate("todo", undefined, now)).toBe(false);
    expect(isLate("todo", "", now)).toBe(false);
  });
});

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
