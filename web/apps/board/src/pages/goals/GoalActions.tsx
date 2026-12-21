import type { Goal } from "@evergenie/sdk-web";
import { Field } from "@evergenie/ui";
import { useState } from "react";
import { ActionButton } from "../../components/ActionButton";
import { editInputClass } from "../../components/EditForm";
import { t } from "../../i18n/zh-TW";

export type GoalAction = "done" | "withdraw" | "reopen";

/**
 * 主人改 Goal 狀態的按鈕（DEV-183）：進行中 → 標成完成／收回（各要再按一次確定）；已結束 → 重新打開（能再結束，直接做）。
 * 要你同意的草稿有自己的「確認／不要」，這裡不畫。
 */
export function GoalActions({
  goal,
  openTasks,
  busy,
  onAct,
}: {
  goal: Goal;
  /** 底下還沒結束的任務單數：標完成時先說一聲。 */
  openTasks: number;
  busy: GoalAction | null;
  /** 做完回 true（收起確認區）；失敗的原因由頁面顯示。 */
  onAct: (action: GoalAction, summary: string) => Promise<boolean>;
}) {
  const [asking, setAsking] = useState<"done" | "withdraw" | null>(null);
  const [summary, setSummary] = useState("");
  const state = goal.state ?? "active";
  if (state === "draft") return null;
  if (state !== "active") {
    return (
      <div>
        <ActionButton
          tone="outline"
          busy={busy === "reopen"}
          onClick={() => void onAct("reopen", "")}
        >
          {t("goal.reopen")}
        </ActionButton>
      </div>
    );
  }
  const act = async (action: "done" | "withdraw") => {
    if (await onAct(action, action === "done" ? summary.trim() : "")) setAsking(null);
  };
  const toggle = (next: "done" | "withdraw") => setAsking((cur) => (cur === next ? null : next));
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap gap-2">
        <ActionButton
          tone="primary"
          aria-expanded={asking === "done"}
          disabled={busy !== null}
          onClick={() => toggle("done")}
        >
          {t("goal.done")}
        </ActionButton>
        <ActionButton
          tone="outline"
          aria-expanded={asking === "withdraw"}
          disabled={busy !== null}
          onClick={() => toggle("withdraw")}
        >
          {t("goal.withdraw")}
        </ActionButton>
      </div>
      {asking ? (
        <section
          aria-label={t(asking === "done" ? "goal.done" : "goal.withdraw")}
          className="hg-rise flex flex-col gap-3 rounded-[14px] bg-attention-soft px-4 py-3"
        >
          <p className="text-[14px] leading-snug text-attention-fg">
            {t(asking === "done" ? "goal.done.ask" : "goal.withdraw.ask", {
              title: goal.title ?? "",
            })}
            {asking === "done" && openTasks > 0 ? t("goal.done.open", { n: openTasks }) : ""}
          </p>
          {asking === "done" ? (
            <Field label={t("goal.done.summary")}>
              {(control) => (
                <textarea
                  {...control}
                  value={summary}
                  onChange={(e) => setSummary(e.target.value)}
                  rows={2}
                  className={`${editInputClass} resize-y py-2.5`}
                />
              )}
            </Field>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <ActionButton
              tone={asking === "done" ? "primary" : "danger"}
              busy={busy === asking}
              onClick={() => void act(asking)}
            >
              {t(asking === "done" ? "goal.done.yes" : "goal.withdraw.yes")}
            </ActionButton>
            <ActionButton tone="outline" disabled={busy !== null} onClick={() => setAsking(null)}>
              {t("goal.withdraw.no")}
            </ActionButton>
          </div>
        </section>
      ) : null}
    </div>
  );
}
