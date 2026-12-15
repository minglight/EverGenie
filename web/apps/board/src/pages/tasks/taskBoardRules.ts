import type { TaskStatus as Status, Task } from "@evergenie/sdk-web";
import { OWNER_CLOSE, OWNER_OPEN } from "../../data/taskStatusChange";

/**
 * 任務看板（DEV-174，作者 2026-12-15「任務清單在電腦上可以類似 active sprint 的介面，可以拖拉，看跟改變卡片狀態」）：
 * 桌機任務單頁可以切成看板，一種狀態一欄，卡片拖到別欄就改狀態。這裡只放不碰畫面的規則（WEB-195）。
 */

/** 清單或看板；看板只有桌機有。 */
export type TaskLayout = "list" | "board";

/**
 * 看板的欄：待做 → 進行中 → 等你，最後一欄是結束了、等主人按「Close」收走的（完成與不做了）。
 * 「等外部」也是在做，只是在等別人：放「進行中」那欄、卡片上掛「等外部」標籤（作者 2026-12-15「都是在進行中，只是有不同的 label」）。
 */
export type BoardColumn = "idea" | "doing" | "waiting_user" | "closed";
export const boardColumns: readonly BoardColumn[] = ["idea", "doing", "waiting_user", "closed"];

/** 一張單在哪一欄；不認得的狀態（別台新版）不放。 */
export function columnOf(task: Pick<Task, "status">): BoardColumn | null {
  switch (task.status) {
    case "idea":
    case "doing":
    case "waiting_user":
      return task.status;
    case "waiting_external":
      return "doing";
    case "done":
    case "cancelled":
      return "closed";
    default:
      return null;
  }
}

/** 結束的單在最後一欄：還沒按「Close」收走（封存）的都在；結束的單不會自己收走（TSK-18）。 */
export function awaitingClose(task: Pick<Task, "status" | "archived">): boolean {
  const s = task.status as Status | undefined;
  return !!s && OWNER_CLOSE.includes(s) && !task.archived;
}

/** 卡片拖不拖得動：結束的單不能再改（TSK-19），其他都可以拖。 */
export function canDrag(task: Pick<Task, "status">): boolean {
  const s = task.status as Status | undefined;
  return !!s && !OWNER_CLOSE.includes(s);
}

/**
 * 改成某個狀態行不行（「⋯」選單用）：主人只能改成待做、進行中、等外部，或結成完成、不做了（TSK-19）；
 * 「等你」要秘書問你或送驗收才會到，不能改進去；跟現在一樣也不送。不行回 null。
 */
export function nextStatus(task: Pick<Task, "status">, to: Status): Status | null {
  if (!canDrag(task) || task.status === to) return null;
  if (OWNER_OPEN.includes(to) || OWNER_CLOSE.includes(to)) return to;
  return null;
}

/** 拖到某個狀態要不要改：同 nextStatus，但拖回自己那欄不算移（等外部的卡在「進行中」欄放手不會變進行中，換標籤用「⋯」）。 */
export function dropStatus(task: Pick<Task, "status">, to: Status): Status | null {
  if (columnOf(task) === columnOf({ status: to })) return null;
  return nextStatus(task, to);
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
