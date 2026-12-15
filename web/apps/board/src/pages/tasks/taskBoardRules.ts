import type { TaskStatus as Status, Task } from "@evergenie/sdk-web";
import { OWNER_CLOSE, OWNER_OPEN } from "../../data/taskStatusChange";

/**
 * 任務看板（DEV-174，作者 2026-12-15「任務清單在電腦上可以類似 active sprint 的介面，可以拖拉，看跟改變卡片狀態」）：
 * 桌機任務單頁可以切成看板，一種狀態一欄，卡片拖到別欄就改狀態。這裡只放不碰畫面的規則（WEB-195）。
 */

/** 清單或看板；看板只有桌機有。 */
export type TaskLayout = "list" | "board";

/** 看板的欄：未結四種照工作流程排（待做 → 進行中 → 等你 → 等外部），最後一欄是最近結束的（完成與不做了）。 */
export type BoardColumn = "idea" | "doing" | "waiting_user" | "waiting_external" | "closed";
export const boardColumns: readonly BoardColumn[] = [
  "idea",
  "doing",
  "waiting_user",
  "waiting_external",
  "closed",
];

/** 最後一欄只放最近幾天結束的單，舊的到「已結束」清單找。 */
export const RECENT_CLOSED_DAYS = 14;

/** 一張單在哪一欄；不認得的狀態（別台新版）不放。 */
export function columnOf(task: Pick<Task, "status">): BoardColumn | null {
  switch (task.status) {
    case "idea":
    case "doing":
    case "waiting_user":
    case "waiting_external":
      return task.status;
    case "done":
    case "cancelled":
      return "closed";
    default:
      return null;
  }
}

/** 結束的單在最後一欄要不要出現：結束（沒有 closed_at 用 updated_at）在最近 RECENT_CLOSED_DAYS 天內。 */
export function isRecentClosed(task: Pick<Task, "closed_at" | "updated_at">, now: Date): boolean {
  const at = Date.parse(
    task.closed_at && !task.closed_at.startsWith("0001") ? task.closed_at : (task.updated_at ?? ""),
  );
  if (Number.isNaN(at)) return false;
  return now.getTime() - at <= RECENT_CLOSED_DAYS * 24 * 60 * 60 * 1000;
}

/** 卡片拖不拖得動：結束的單不能再改（TSK-19），其他都可以拖。 */
export function canDrag(task: Pick<Task, "status">): boolean {
  const s = task.status as Status | undefined;
  return !!s && !OWNER_CLOSE.includes(s);
}

/**
 * 拖到某個狀態要不要改：主人只能改成待做、進行中、等外部，或結成完成、不做了（TSK-19）；
 * 「等你」要秘書問你或送驗收才會到，不能拖進去；跟現在一樣也不送。不行回 null。
 */
export function dropStatus(task: Pick<Task, "status">, to: Status): Status | null {
  if (!canDrag(task) || task.status === to) return null;
  if (OWNER_OPEN.includes(to) || OWNER_CLOSE.includes(to)) return to;
  return null;
}

/** 結單（完成、不做了）一結就不能改回來，放手之後要再確認一次。 */
export const needsConfirm = (to: Status) => OWNER_CLOSE.includes(to);

const LAYOUT_KEY = "eg.tasksLayout";

/** 上次選的清單／看板；沒選過是看板（作者 2026-12-15「預設看板模式」）。localStorage 只是方便（FEN-5），讀不到也當看板。 */
export function readTaskLayout(): TaskLayout {
  try {
    return window.localStorage.getItem(LAYOUT_KEY) === "list" ? "list" : "board";
  } catch {
    return "board";
  }
}

export function writeTaskLayout(layout: TaskLayout) {
  try {
    window.localStorage.setItem(LAYOUT_KEY, layout);
  } catch {
    // 存不了就算了。
  }
}

/** 網址 ?layout= 認得的值；沒帶就看上次選的。 */
export function parseLayout(raw: unknown): TaskLayout | undefined {
  return raw === "board" || raw === "list" ? raw : undefined;
}
