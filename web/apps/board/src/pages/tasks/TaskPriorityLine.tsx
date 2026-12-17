import type { Task } from "@evergenie/sdk-web";
import { cn } from "@evergenie/ui";
import { PriorityBadge } from "../../components/PriorityBadge";
import { t } from "../../i18n/zh-TW";
import { dueLabel, isOverdue } from "../../lib/due";

/** 清單與看板卡片的重要緊急小標＋到期日（DEV-179）；兩個都沒有就不畫這一行。 */
export function TaskPriorityLine({ task, now }: { task: Task; now: Date }) {
  const late = isOverdue(task.due_at, now, "task");
  const due = dueLabel(task.due_at, now);
  if (!due && !task.priority_tier && !(task.stale_days > 0)) return null;
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      <PriorityBadge tier={task.priority_tier} staleDays={task.stale_days} overdue={late} />
      {due ? (
        <span
          data-testid="task-due"
          className={cn("text-xs", late ? "font-semibold text-danger" : "text-muted")}
        >
          {t("priority.due.at", { when: due })}
        </span>
      ) : null}
    </span>
  );
}
