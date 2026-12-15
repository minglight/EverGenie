import { buttonVariants, cn, showToast } from "@evergenie/ui";
import { useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { refreshAll } from "../data/live";
import { apiFor, PRIMARY, type SiteRef } from "../data/sites";
import { t } from "../i18n/zh-TW";

/**
 * 刪除任務單（封存，不刪檔）：兩段式確認，第一下變「確定刪除？」，3 秒內再按才刪。
 * `close`：結束了、還沒收走的單改成「Close」（同樣是封存，TSK-18；作者 2026-12-15 DEV-174「關單我會希望由我來關」）。
 * 收走了畫面上拿不回來，所以一樣兩段式：第一下變「確定 Close？」（FEN-21）；送出中按鈕停用，不重複送（FEN-20）。
 */
export function DeleteTask({
  id,
  onDeleted,
  site = PRIMARY,
  close = false,
}: {
  id: string;
  onDeleted: () => void;
  /** 那張單在哪台（預設主伺服器）。 */
  site?: SiteRef;
  /** 結束的單：按鈕是「Close」。 */
  close?: boolean;
}) {
  const client = useQueryClient();
  const [armed, setArmed] = useState(false);
  // 送出中：停用按鈕；也記住按下去時是哪一種，重抓後單變成已封存，不會在導頁前閃成「刪除」。
  const [sending, setSending] = useState<null | "close" | "delete">(null);
  const asClose = sending ? sending === "close" : close;
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const press = async () => {
    clearTimeout(timer.current);
    if (sending) return;
    if (!armed) {
      setArmed(true);
      timer.current = setTimeout(() => setArmed(false), 3000);
      return;
    }
    setArmed(false);
    setSending(asClose ? "close" : "delete");
    try {
      await apiFor(site).tasks.archive({ ids: [id] });
      showToast(asClose ? t("task.closedOut", { id }) : t("task.deleted", { id }));
      await refreshAll(client, site);
      onDeleted();
    } catch {
      showToast(asClose ? t("task.close.failed") : t("task.delete.failed"));
      setSending(null);
    }
  };

  if (asClose) {
    return (
      <button
        type="button"
        data-testid="task-close"
        onClick={() => void press()}
        disabled={!!sending}
        aria-label={armed ? t("task.close.confirm") : t("tasks.board.closeLabel", { id })}
        className={buttonVariants({ variant: "primary", className: "self-start" })}
      >
        {armed ? t("task.close.confirm") : t("tasks.board.close")}
      </button>
    );
  }

  return (
    <button
      type="button"
      onClick={() => void press()}
      disabled={!!sending}
      aria-label={armed ? t("messages.delete.confirm") : t("task.delete", { id })}
      className={cn(
        "inline-flex min-h-11 items-center gap-1.5 self-start rounded-full px-3.5 text-[13px] font-semibold transition-colors focus-visible:outline-2 focus-visible:outline-focus",
        armed ? "bg-danger text-accent-fg" : "text-muted hover:bg-danger-soft hover:text-danger",
      )}
    >
      {armed ? (
        t("messages.delete.confirm")
      ) : (
        <>
          <Trash2 className="size-[18px]" strokeWidth={1.8} aria-hidden="true" />
          {t("messages.delete")}
        </>
      )}
    </button>
  );
}
