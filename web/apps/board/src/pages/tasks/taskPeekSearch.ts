/**
 * 任務看板的詳情面板（DEV-174，作者 2026-12-15「任務清單要跟 Jira 一樣，點一下可以看細節，是有點 floating 的從右邊跳出來的視窗，
 * 可以看細節也可以跟 AI 討論，也可以調整狀態」）：網址記開著哪張，重新整理再打開、上一頁關掉（UXC-3）。這裡只放不碰畫面的規則（WEB-195）。
 *
 * 網址：`/tasks?peek=<單號>`；別台的單再帶 `peekHome=<台的 key>`（主伺服器不帶，跟詳情頁的 `?home=` 同一個寫法）；
 * 開在「討論」分頁帶 `peekTab=chat`（細節是預設，不寫）。不用 `?home=`：任務單頁是幾台合起來的清單，
 * `?home=` 在外殼會被當成「正在看哪一台」（在場回報，S3-8），面板開著不該改這件事。
 */

export type PeekTab = "detail" | "chat";

export interface PeekSearch {
  peek?: string;
  peekHome?: string;
  peekTab?: "chat";
}

const text = (v: unknown): string | undefined =>
  typeof v === "string" && v.trim() !== "" ? v.trim() : undefined;

/** router.tsx 的 `/tasks` validateSearch 用：沒有 `peek` 時另外兩個也不收（不會留下沒有意義的參數）。 */
export function parsePeekSearch(s: Record<string, unknown>): PeekSearch {
  const peek = text(s.peek);
  if (!peek) return {};
  return {
    peek,
    peekHome: text(s.peekHome),
    peekTab: s.peekTab === "chat" ? "chat" : undefined,
  };
}

/** 點了某台的某張卡：網址要帶的參數（主伺服器的 key 是 ""，不帶 peekHome）。 */
export function peekSearch(siteKey: string, id: string, tab: PeekTab = "detail"): PeekSearch {
  return {
    peek: id,
    peekHome: siteKey === "" ? undefined : siteKey,
    peekTab: tab === "chat" ? "chat" : undefined,
  };
}

/** 拿掉面板的參數（關面板）；其他參數（版面、篩選）照留。 */
export function withoutPeek<T extends PeekSearch>(s: T): Omit<T, keyof PeekSearch> & PeekSearch {
  return { ...s, peek: undefined, peekHome: undefined, peekTab: undefined };
}

/**
 * 一般的左鍵點擊才攔下來開面板；⌘／Ctrl／Shift／Alt＋點、中鍵照連結原本的樣子（開新分頁去 `/tasks/$id`）。
 */
export function isPlainClick(e: {
  button: number;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
  defaultPrevented: boolean;
}): boolean {
  return (
    !e.defaultPrevented && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey
  );
}
