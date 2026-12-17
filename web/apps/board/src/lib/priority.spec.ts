import { afterEach, describe, expect, test } from "vitest";
import { byRank, knownTier, rankOf, readSortMode, writeSortMode } from "./priority";

afterEach(() => window.localStorage.clear());

describe("byRank：照伺服器的 priority_rank 穩定排（FEN-N3：前端不自己算分）", () => {
  const rows = [
    { id: "a", r: { priority_rank: 3 }, t: 2 },
    { id: "b", r: { priority_rank: 1 }, t: 9 },
    { id: "c", r: { priority_rank: 3 }, t: 1 },
    { id: "d", r: {}, t: 0 },
    { id: "e", r: { priority_rank: 1 }, t: 5 },
  ];
  test("同 rank 照原本的順序；沒帶 rank 的排最後；不改原陣列", () => {
    expect(byRank(rows, (x) => x.r).map((x) => x.id)).toEqual(["b", "e", "a", "c", "d"]);
    expect(rows[0]?.id).toBe("a");
  });
  test("同 rank 用 tie（例：待辦照時間）", () => {
    expect(
      byRank(
        rows,
        (x) => x.r,
        (a, b) => a.t - b.t,
      ).map((x) => x.id),
    ).toEqual(["e", "b", "c", "a", "d"]);
  });
  test("rankOf 與 knownTier", () => {
    expect(rankOf(undefined)).toBe(Number.MAX_SAFE_INTEGER);
    expect(rankOf({ priority_rank: 0 })).toBe(0);
    expect(knownTier("first")).toBe("first");
    expect(knownTier("whatever")).toBeUndefined();
  });
});

describe("排序切換記在瀏覽器", () => {
  test("沒選過是重要緊急；選了時間記得住；兩頁分開記", () => {
    expect(readSortMode("tasks")).toBe("priority");
    writeSortMode("tasks", "time");
    expect(readSortMode("tasks")).toBe("time");
    expect(readSortMode("reminders")).toBe("priority");
    expect(window.localStorage.getItem("eg.sort.tasks")).toBe("time");
  });
});
