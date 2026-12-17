import { afterEach, describe, expect, test } from "vitest";
import {
  columnOf,
  dailyTabOf,
  inDailyTab,
  readTodayColumn,
  routineDoneToday,
  routineDueToday,
  shownColumn,
  splitDaily,
  TODAY_COLUMN_KEY,
  writeTodayColumn,
} from "./daily";

// 本地時間 2026-12-17 14:00（瀏覽器的日曆）。
const now = new Date(2026, 11, 17, 14, 0);
const local = (d: number, h = 9) => new Date(2026, 11, d, h, 0).toISOString();

describe("習慣｜每日｜待辦三欄（DEV-180）", () => {
  test("網址的 ?col= 只認得三種，其他當沒寫", () => {
    expect(columnOf("habits")).toBe("habits");
    expect(columnOf("daily")).toBe("daily");
    expect(columnOf("todo")).toBe("todo");
    expect(columnOf("routine")).toBeUndefined();
    expect(columnOf(undefined)).toBeUndefined();
  });

  test("要看的欄不存在（沒有習慣套件）或沒指定就用預設那欄", () => {
    expect(shownColumn("habits", true, "todo")).toBe("habits");
    expect(shownColumn("habits", false, "todo")).toBe("todo");
    expect(shownColumn("daily", false, "todo")).toBe("daily");
    expect(shownColumn(undefined, true, "daily")).toBe("daily");
  });

  test("今天頁記住上次看哪一欄；存的值看不懂就當沒存", () => {
    writeTodayColumn("habits");
    expect(window.localStorage.getItem(TODAY_COLUMN_KEY)).toBe("habits");
    expect(readTodayColumn()).toBe("habits");
    window.localStorage.setItem(TODAY_COLUMN_KEY, "壞掉的值");
    expect(readTodayColumn()).toBeUndefined();
  });
  afterEach(() => window.localStorage.clear());
});

describe("每日欄：今天要做與今天做過（DEV-180）", () => {
  test("今天做過＝重複的待辦、done_at 是今天；昨天做的、一次性的不算", () => {
    expect(routineDoneToday({ cycle: "daily", done_at: local(17, 8) }, now)).toBe(true);
    expect(routineDoneToday({ cycle: "daily", done_at: local(16, 23) }, now)).toBe(false);
    expect(routineDoneToday({ cycle: "daily" }, now)).toBe(false);
    expect(routineDoneToday({ cycle: "once", done_at: local(17, 8) }, now)).toBe(false);
  });

  test("今天該做＝下一次在明天以前（含之前就到了的）；明天的、一次性的不算", () => {
    expect(routineDueToday({ cycle: "daily", at: local(17, 23) }, now)).toBe(true);
    expect(routineDueToday({ cycle: "weekly", at: local(10) }, now)).toBe(true);
    expect(routineDueToday({ cycle: "daily", at: local(18, 0) }, now)).toBe(false);
    expect(routineDueToday({ cycle: "once", at: local(17) }, now)).toBe(false);
  });

  test("小分頁：今天要做＝該做或今天做過；不是今天＝其他；全部都有", () => {
    const due = { cycle: "daily", at: local(17, 21) };
    const doneNow = { cycle: "daily", at: local(18, 21), done_at: local(17, 8) };
    const later = { cycle: "weekly", at: local(20) };
    expect([due, doneNow, later].map((r) => inDailyTab(r, "today", now))).toEqual([
      true,
      true,
      false,
    ]);
    expect([due, doneNow, later].map((r) => inDailyTab(r, "later", now))).toEqual([
      false,
      false,
      true,
    ]);
    expect([due, doneNow, later].every((r) => inDailyTab(r, "all", now))).toBe(true);
    expect(dailyTabOf("later")).toBe("later");
    expect(dailyTabOf("nope")).toBe("today");
  });

  test("今天頁的每日欄：剛按做完的打勾留著，今天做過、已經不在今天清單的也列在做完那邊", () => {
    const due = [{ k: "a" }, { k: "b" }, { k: "e" }];
    const open = [{ k: "a" }, { k: "b" }, { k: "c" }, { k: "d" }, { k: "e" }];
    const { todo, done } = splitDaily(
      due,
      open,
      (r) => r.k,
      (r) => r.k === "b",
      (r) => r.k === "c" || r.k === "e",
    );
    // e：今天做過、下一次還在今天（補做昨天漏的）也算做完。
    expect(todo.map((r) => r.k)).toEqual(["a"]);
    expect(done.map((r) => r.k)).toEqual(["b", "e", "c"]);
  });
});
