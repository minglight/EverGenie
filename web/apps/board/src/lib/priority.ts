import type { PriorityLevel, PriorityTier } from "@evergenie/sdk-web";

// 重要／緊急（DEV-179，tasks 說明卡 TSK-31～34）：分數、分級、實際值都是伺服器算好的（priority_rank、priority_tier、
// importance_effective…，FEN-N3），前端只照它排、照它畫。這裡是兩頁（任務、待辦）與今天頁共用的排序工具。

/** 排序切換：「重要緊急」（預設）或「時間」（原本的排法）。 */
export type SortMode = "priority" | "time";

const KEYS = { tasks: "eg.sort.tasks", reminders: "eg.sort.reminders" } as const;

/** 上次選的排法；沒選過是重要緊急。localStorage 只是方便（FEN-5），讀不到也當重要緊急。 */
export function readSortMode(page: keyof typeof KEYS): SortMode {
  try {
    return window.localStorage.getItem(KEYS[page]) === "time" ? "time" : "priority";
  } catch {
    return "priority";
  }
}

export function writeSortMode(page: keyof typeof KEYS, mode: SortMode) {
  try {
    window.localStorage.setItem(KEYS[page], mode);
  } catch {
    // 存不了就算了。
  }
}

/** 伺服器的 priority_rank（越小越前）；舊版那台沒帶時當最後（不跑到前面）。 */
export function rankOf(x: { priority_rank?: number } | undefined): number {
  const r = x?.priority_rank;
  return typeof r === "number" && Number.isFinite(r) ? r : Number.MAX_SAFE_INTEGER;
}

/**
 * 照 priority_rank 穩定排序：同 rank 用 `tie`（沒給就照原本的順序）。不改原陣列。
 * 例：任務看板欄內同 rank 照原順序、待辦組內同 rank 照時間、今天頁各台合起來同 rank 照台的順序。
 */
export function byRank<T>(
  rows: readonly T[],
  of: (row: T) => { priority_rank?: number } | undefined,
  tie?: (a: T, b: T) => number,
): T[] {
  return rows
    .map((row, i) => ({ row, i }))
    .sort((a, b) => rankOf(of(a.row)) - rankOf(of(b.row)) || tie?.(a.row, b.row) || a.i - b.i)
    .map(({ row }) => row);
}

/** 畫面上的「高／中／低」用的 key（i18n `priority.level.*`）。 */
export const levelKeys = ["high", "normal", "low"] as const satisfies PriorityLevel[];

/** 分級認得的值；別台新版回了不認得的就當沒有（不畫小標）。 */
export function knownTier(tier: string | undefined): PriorityTier | undefined {
  return tier === "first" || tier === "important" || tier === "urgent" ? tier : undefined;
}
