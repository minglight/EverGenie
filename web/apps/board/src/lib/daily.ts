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

/**
 * 今天頁手機上主人還沒選過欄時先看哪一欄：每日有沒做的就看每日；每日沒事、待辦有事就看待辦，
 * 不讓手機首頁停在一欄空的、把今天要做的一次性待辦藏在切換按鈕後面（DEV-180 發版前 e2e 抓到）。
 */
export function todayDefaultColumn(dailyOpen: number, todoOpen: number): "daily" | "todo" {
  return dailyOpen === 0 && todoOpen > 0 ? "todo" : "daily";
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

/**
 * 每日欄的「今天」是伺服器照家的時區算好的（RMD-28，FEN-N3；不用瀏覽器的日曆）：
 * `due_today`＝下一次在明天以前（今天的、或之前就到了還沒做的）；`done_today`＝今天做過而且下一次在明天以後
 * （補做昨天漏的、下一次還在今天的不算做完）。一次性的兩個都沒有。
 */
interface RoutineLike {
  due_today?: boolean;
  done_today?: boolean;
}

/** 待辦頁每日欄的小分頁：今天要做（預設）／全部／不是今天。 */
export type DailyTab = "today" | "all" | "later";
export const dailyTabs: readonly DailyTab[] = ["today", "all", "later"];

export function dailyTabOf(v: unknown): DailyTab {
  return dailyTabs.includes(v as DailyTab) ? (v as DailyTab) : "today";
}

/** 這筆重複的待辦在哪個小分頁：今天要做＝今天該做或今天做完了；不是今天＝其他。全部都在「全部」。 */
export function inDailyTab(r: RoutineLike, tab: DailyTab): boolean {
  const today = !!r.due_today || !!r.done_today;
  return tab === "all" ? true : tab === "today" ? today : !today;
}

/**
 * 今天頁的每日欄：`due` 是總覽給的今天該做（含過期）的重複待辦（伺服器排好的順序），`open` 是全部還沒結束的待辦。
 * - 還沒做（todo）：`due` 裡今天還沒做過、也不是剛按做完（5 秒內還能復原，`pending`）的。
 * - 今天做完了（done，打勾留著，像 Habitica）：剛按做完的與今天做完的（伺服器的 `done_today`），
 *   加上 `open` 裡今天做完、已經不在 `due` 的。補做昨天漏的、下一次還在今天的伺服器不算做完，照樣列在要做。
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
