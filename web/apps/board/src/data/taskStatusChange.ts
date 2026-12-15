import type { TaskStatus as Status, Task } from "@evergenie/sdk-web";
import { t } from "../i18n/zh-TW";
import { apiFor, type SiteRef } from "./sites";

/** 主人能直接改到的未結狀態：等你要有問題或要秘書送驗收，不給手動選（TSK-19）。 */
export const OWNER_OPEN: readonly Status[] = ["idea", "doing", "waiting_external"];
/** 結單：一結就不能再改，畫面上要再確認一次。 */
export const OWNER_CLOSE: readonly Status[] = ["done", "cancelled"];

/**
 * 主人手動改一張單的狀態（TSK-19；詳情頁的「改狀態」與任務看板的拖拉共用）：
 * 未結的照 tasks.update；結單走 tasks.close，完成沒寫過結果就記成主人手動結單、無法驗證。
 */
export async function changeTaskStatus(site: SiteRef, task: Task, to: Status): Promise<void> {
  const api = apiFor(site);
  const id = task.id ?? "";
  if (OWNER_CLOSE.includes(to)) {
    const finish = to === "done" && task.type !== "ask";
    await api.tasks.close({
      id,
      status: to,
      result: task.result || (to === "done" ? t("task.manual.result") : ""),
      verify: finish ? task.verify || "unverifiable" : undefined,
      verify_how: finish ? task.verify_how || t("task.manual.verifyHow") : undefined,
    });
    return;
  }
  await api.tasks.update({ id, status: to });
}
