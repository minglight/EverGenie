import { describe, expect, test } from "vitest";
import {
  cycleShown,
  cycleUrgency,
  dateOnly,
  dueFor,
  dueInputs,
  dueLabel,
  dueShown,
  dueText,
  isOverdue,
  pickDue,
  reminderDue,
  reminderDueAt,
} from "./due";

// 「什麼時候要好？」的日曆（DEV-179，主人 2026-12-17）：週一是一週的第一天；都是那一天 23:59（瀏覽器的時區）。
const at = (y: number, m: number, d: number, h = 10, min = 0) => new Date(y, m - 1, d, h, min);
const ymdhm = (x: Date) => `${dateOnly(x)} ${x.getHours()}:${x.getMinutes()}`;

describe("dueFor", () => {
  test("今天＝今天 23:59", () => {
    expect(ymdhm(dueFor("today", at(2026, 12, 17)))).toBe("2026-12-17 23:59");
  });
  test("這週內＝這週日 23:59；週日當天就是今天；週一算到同一週的週日", () => {
    expect(dateOnly(dueFor("week", at(2026, 12, 17)))).toBe("2026-12-20"); // 週四
    expect(dateOnly(dueFor("week", at(2026, 12, 20)))).toBe("2026-12-20"); // 週日
    expect(dateOnly(dueFor("week", at(2026, 12, 21)))).toBe("2026-12-27"); // 週一
  });
  test("這週內跨月、跨年", () => {
    expect(dateOnly(dueFor("week", at(2026, 12, 29)))).toBe("2027-01-03");
    expect(dateOnly(dueFor("week", at(2027, 1, 28)))).toBe("2027-01-31");
  });
  test("這個月內＝月底 23:59（大小月、二月、閏年、年底）", () => {
    expect(ymdhm(dueFor("month", at(2026, 12, 17)))).toBe("2026-12-31 23:59");
    expect(dateOnly(dueFor("month", at(2027, 2, 3)))).toBe("2027-02-28");
    expect(dateOnly(dueFor("month", at(2028, 2, 3)))).toBe("2028-02-29");
    expect(dateOnly(dueFor("month", at(2027, 4, 30)))).toBe("2027-04-30");
  });
});

describe("dueShown：照現有的到期時間反推亮哪一顆", () => {
  const now = at(2026, 12, 17);
  test("今天、這週、這個月、更晚、已經過了", () => {
    expect(dueShown(at(2026, 12, 17, 23, 59), "", now)).toBe("today");
    expect(dueShown(at(2026, 12, 17, 9), "", now)).toBe("today");
    expect(dueShown(at(2026, 12, 19, 23, 59), "", now)).toBe("week");
    expect(dueShown(at(2026, 12, 28, 23, 59), "", now)).toBe("month");
    expect(dueShown(at(2027, 1, 2, 23, 59), "", now)).toBe("date");
    expect(dueShown(at(2026, 12, 16, 23, 59), "", now)).toBe("date");
  });
  test("沒有到期：緊急低＝不急，其他都不亮", () => {
    expect(dueShown(null, "low", now)).toBe("none");
    expect(dueShown(null, "", now)).toBeNull();
    expect(dueShown(null, "high", now)).toBeNull();
  });
  test("有到期又是緊急低：一般照日期；時間拿不掉的待辦算不急", () => {
    expect(dueShown(at(2026, 12, 17, 23, 59), "low", now)).toBe("today");
    expect(dueShown(at(2026, 12, 17, 23, 59), "low", now, true)).toBe("none");
  });
});

describe("表單的字", () => {
  test("dueText：日期＋選填時間", () => {
    expect(dueText("2026-12-20", "")).toBe("2026-12-20");
    expect(dueText("2026-12-20", "18:30")).toBe("2026-12-20 18:30");
    expect(dueText("", "18:30")).toBe("");
  });
  test("dueInputs：23:59 不填時間", () => {
    expect(dueInputs(at(2026, 12, 20, 23, 59))).toEqual({ date: "2026-12-20", time: "" });
    expect(dueInputs(at(2026, 12, 20, 18, 5))).toEqual({ date: "2026-12-20", time: "18:05" });
    expect(dueInputs(null)).toEqual({ date: "", time: "" });
  });
  test("pickDue：前三顆清掉手動的緊急，不急清掉到期、緊急設低", () => {
    const now = at(2026, 12, 17);
    expect(pickDue("week", now)).toEqual({ date: "2026-12-20", time: "", urgency: "" });
    expect(pickDue("none", now)).toEqual({ date: "", time: "", urgency: "low" });
  });
});

describe("isOverdue 與 dueLabel", () => {
  const now = at(2026, 12, 17, 10);
  test("任務單過了那一刻就算；待辦只算前幾天的", () => {
    const nine = at(2026, 12, 17, 9).toISOString();
    expect(isOverdue(nine, now, "task")).toBe(true);
    expect(isOverdue(nine, now, "reminder")).toBe(false);
    expect(isOverdue(at(2026, 12, 16, 23, 59).toISOString(), now, "reminder")).toBe(true);
    expect(isOverdue(undefined, now, "task")).toBe(false);
  });
  test("今天、明天、日期與星期、跨年寫年份、有時間才寫時間", () => {
    expect(dueLabel(at(2026, 12, 17, 23, 59).toISOString(), now)).toBe("今天");
    expect(dueLabel(at(2026, 12, 18, 18, 0).toISOString(), now)).toBe("明天 18:00");
    expect(dueLabel(at(2026, 12, 20, 23, 59).toISOString(), now)).toMatch(/^12\/20（.）$/);
    expect(dueLabel(at(2027, 1, 3, 23, 59).toISOString(), now)).toMatch(/^2027\/1\/3/);
  });
});

describe("待辦的到期", () => {
  test("reminderDue：due_at 是零值時間（Go 不省略）就用 at", () => {
    const yesterday = new Date(2026, 11, 16, 9).toISOString();
    const r = { due_at: "0001-01-01T00:00:00Z", at: yesterday };
    expect(reminderDue(r)).toBe(yesterday);
    expect(isOverdue(reminderDue(r), new Date(2026, 11, 17, 10), "reminder")).toBe(true);
    expect(reminderDue({ due_at: "2026-12-15T01:00:00Z", at: yesterday })).toBe(
      "2026-12-15T01:00:00Z",
    );
  });
  test("reminderDueAt：有跟進方式的保留原本的幾點", () => {
    const now = new Date(2026, 11, 17, 10);
    expect(ymdhm(reminderDueAt("week", now, new Date(2026, 11, 18, 9, 30)))).toBe(
      "2026-12-20 9:30",
    );
    expect(ymdhm(reminderDueAt("today", now, null))).toBe("2026-12-17 23:59");
  });
});

describe("待辦的時間不設到過去、會重複的只改緊急", () => {
  test("保留的幾點今天已經過了：選今天改成今天 23:59", () => {
    const now = new Date(2026, 11, 17, 15);
    expect(ymdhm(reminderDueAt("today", now, new Date(2026, 11, 10, 9, 30)))).toBe(
      "2026-12-17 23:59",
    );
  });
  test("週日晚上選這週內：保留的幾點已過就用今天 23:59，沒過就照幾點", () => {
    const sunNight = new Date(2026, 11, 20, 22);
    expect(ymdhm(reminderDueAt("week", sunNight, new Date(2026, 11, 1, 9)))).toBe(
      "2026-12-20 23:59",
    );
    expect(ymdhm(reminderDueAt("week", sunNight, new Date(2026, 11, 1, 23, 30)))).toBe(
      "2026-12-20 23:30",
    );
    expect(ymdhm(reminderDueAt("week", sunNight, null))).toBe("2026-12-20 23:59");
  });
  test("會重複的待辦：按鈕對到緊急、亮哪一顆照手動的緊急", () => {
    expect(cycleUrgency("today")).toBe("high");
    expect(cycleUrgency("week")).toBe("normal");
    expect(cycleUrgency("month")).toBe("");
    expect(cycleUrgency("none")).toBe("low");
    const now = new Date(2026, 11, 17, 10);
    expect(cycleShown(new Date(2026, 11, 17, 9), "low", now)).toBe("none");
    expect(cycleShown(new Date(2026, 11, 17, 21), "", now)).toBe("today");
  });
});
