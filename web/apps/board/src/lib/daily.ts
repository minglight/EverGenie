import { isRoutine } from "./cycle";
import { parseIso } from "./format";

// 「習慣｜每日｜待辦」三欄（DEV-180，主人 2026-12-17：要跟 Habitica 一樣完全分開、平行放）。
// 每日＝會重複的待辦（cycle 不是 once）；待辦＝一次性的；習慣由習慣套件畫（slot core.daily.habits）。
// 今天頁的「今天的日常」與待辦頁共用這裡的分欄、「今天要做」的判斷與欄位記憶（純函式，FEN-27：兩個頁面資料夾都用所以放 lib/）。

export type DailyColumnKey = "habits" | "daily" | "todo";
export const dailyColumns: readonly DailyColumnKey[] = ["habits", "daily", "todo"];

/** 網址 `?col=` 或存起來的值：認得的才算，其他當沒寫。 */
export function columnOf(v: unknown): DailyColumnKey | undefined {
  return dailyColumns.includes(v as DailyColumnKey) ? (v as DailyColumnKey) : undefined;
}

/**
 * 現在該顯示哪一欄（手機一次一欄）：要的那欄不存在（習慣套件沒裝或停用，沒有習慣欄）就用 fallback；
 * 沒要哪一欄也是 fallback。
 */
export function shownColumn(
  want: DailyColumnKey | undefined,
  hasHabits: boolean,
  fallback: Exclude<DailyColumnKey, "habits">,
): DailyColumnKey {
  if (want === undefined) return fallback;
  if (want === "habits" && !hasHabits) return fallback;
  return want;
}

/** 今天頁手機上記住上次看哪一欄（FEN-5 允許的「最後選的分頁」）。 */
export const TODAY_COLUMN_KEY = "eg.today.dailyCol";

export function readTodayColumn(): DailyColumnKey | undefined {
  try {
    return columnOf(window.localStorage.getItem(TODAY_COLUMN_KEY));
  } catch {
    return undefined;
  }
}

export function writeTodayColumn(col: DailyColumnKey) {
  try {
    window.localStorage.setItem(TODAY_COLUMN_KEY, col);
  } catch {
    // 存不了就只記這一次畫面。
  }
}

function startOfTomorrow(now: Date): number {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getTime();
}

function sameDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

interface RoutineLike {
  cycle?: string;
  at?: string;
  done_at?: string;
}

/**
 * 這筆重複的待辦今天做過了：伺服器在「做了」時寫 `done_at`（最近一次完成的時間）、把 `at` 推到下一次，
 * 所以看 `done_at` 是不是今天（瀏覽器的日曆，跟 DEV-179 的取捨一樣）。一次性的不算。
 */
export function routineDoneToday(r: RoutineLike, now: Date): boolean {
  if (!isRoutine(r)) return false;
  const done = parseIso(r.done_at);
  return done !== null && sameDay(done, now);
}

/** 這筆重複的待辦今天該做：下一次的時間在明天以前（今天的、或之前就到了還沒做的）。 */
export function routineDueToday(r: RoutineLike, now: Date): boolean {
  if (!isRoutine(r)) return false;
  const at = parseIso(r.at);
  return at !== null && at.getTime() < startOfTomorrow(now);
}

/** 待辦頁每日欄的小分頁：今天要做（預設）／全部／不是今天。 */
export type DailyTab = "today" | "all" | "later";
export const dailyTabs: readonly DailyTab[] = ["today", "all", "later"];

export function dailyTabOf(v: unknown): DailyTab {
  return dailyTabs.includes(v as DailyTab) ? (v as DailyTab) : "today";
}

/** 這筆重複的待辦在哪個小分頁：今天要做＝今天該做或今天做過了；不是今天＝其他。全部都在「全部」。 */
export function inDailyTab(r: RoutineLike, tab: DailyTab, now: Date): boolean {
  const today = routineDueToday(r, now) || routineDoneToday(r, now);
  return tab === "all" ? true : tab === "today" ? today : !today;
}

/**
 * 今天頁的每日欄：`due` 是總覽給的今天該做（含過期）的重複待辦（伺服器排好的順序），`open` 是全部還沒結束的待辦。
 * - 還沒做（todo）：`due` 裡今天還沒做過、也不是剛按做完（5 秒內還能復原，`pending`）的。
 * - 今天做完了（done，打勾留著，像 Habitica）：剛按做完的與今天做過的，加上 `open` 裡今天做過、已經不在 `due` 的。
 *   補做昨天漏的、下一次還在今天的（例：半夜做了昨晚 23:30 那次），今天也算做完，不再列成要做。
 * 計數「今天 做完/全部」＝done ／ todo＋done。
 */
export function splitDaily<T>(
  due: readonly T[],
  open: readonly T[],
  keyOf: (row: T) => string,
  pending: (row: T) => boolean,
  doneToday: (row: T) => boolean,
): { todo: T[]; done: T[] } {
  const dueKeys = new Set(due.map(keyOf));
  const isDone = (r: T) => pending(r) || doneToday(r);
  const todo = due.filter((r) => !isDone(r));
  const done = [...due.filter(isDone), ...open.filter((r) => !dueKeys.has(keyOf(r)) && isDone(r))];
  return { todo, done };
}
