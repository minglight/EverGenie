import { afterEach, describe, expect, test } from "vitest";
import {
  columnOf,
  dailyTabOf,
  inDailyTab,
  readTodayColumn,
  shownColumn,
  splitDaily,
  TODAY_COLUMN_KEY,
  todayDefaultColumn,
  writeTodayColumn,
} from "./daily";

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

  test("今天頁沒選過欄：每日沒事、待辦有事就先看待辦，其他先看每日", () => {
    expect(todayDefaultColumn(0, 2)).toBe("todo");
    expect(todayDefaultColumn(1, 2)).toBe("daily");
    expect(todayDefaultColumn(0, 0)).toBe("daily");
    expect(shownColumn(undefined, true, todayDefaultColumn(0, 1))).toBe("todo");
    expect(shownColumn("daily", true, todayDefaultColumn(0, 1))).toBe("daily");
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
  test("小分頁照伺服器算好的 due_today、done_today：今天要做＝該做或今天做完；不是今天＝其他；全部都有", () => {
    const due = { due_today: true };
    const doneNow = { done_today: true };
    const later = {};
    expect([due, doneNow, later].map((r) => inDailyTab(r, "today"))).toEqual([true, true, false]);
    expect([due, doneNow, later].map((r) => inDailyTab(r, "later"))).toEqual([false, false, true]);
    expect([due, doneNow, later].every((r) => inDailyTab(r, "all"))).toBe(true);
    expect(dailyTabOf("later")).toBe("later");
    expect(dailyTabOf("nope")).toBe("today");
  });

  test("今天頁的每日欄：剛按做完的打勾留著，今天做完、已經不在今天清單的也列在做完那邊", () => {
    const due = [{ k: "a" }, { k: "b" }, { k: "e" }];
    const open = [{ k: "a" }, { k: "b" }, { k: "c" }, { k: "d" }, { k: "e" }];
    const { todo, done } = splitDaily(
      due,
      open,
      (r) => r.k,
      (r) => r.k === "b",
      (r) => r.k === "c",
    );
    // e：補做昨天漏的、下一次還在今天（伺服器的 done_today 是 false），照樣列在要做。
    expect(todo.map((r) => r.k)).toEqual(["a", "e"]);
    expect(done.map((r) => r.k)).toEqual(["b", "c"]);
  });
});
