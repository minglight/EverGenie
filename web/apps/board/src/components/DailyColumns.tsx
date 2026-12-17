import { cn, Segmented } from "@evergenie/ui";
import type { ReactNode } from "react";
import { t } from "../i18n/zh-TW";
import type { DailyColumnKey } from "../lib/daily";
import { Slot, useSlotPages } from "../pkg/Slot";

// 「習慣｜每日｜待辦」三欄（DEV-180，主人 2026-12-17：要跟 Habitica 一樣完全分開、平行放）：今天頁的「今天的日常」與待辦頁共用。
// 放得下（容器寬 ≥ 42rem，三欄；只有兩欄時 ≥ 36rem）就平行排；放不下（手機、桌機窄版、今天頁右欄不夠寬）頂上三顆切換鈕、一次一欄。
// 用容器寬度判斷、不用視窗寬度：同一個元件放在今天頁右欄（左邊有清單）與待辦頁整頁，可用寬度不一樣。
// 兩種排法同時在 DOM 裡、用 CSS 切（切換鈕在寬的時候藏起來、沒選的欄在窄的時候藏起來），所以習慣欄的套件元件只掛一次。

/** 習慣欄的 slot：習慣套件（或任何套件）掛上來才有習慣欄（核心不知道習慣怎麼算，法律第 3 條）。 */
export const DAILY_HABITS_SLOT = "core.daily.habits";

/**
 * 有沒有套件掛在習慣欄：沒有（習慣套件沒裝或停用）就不畫習慣欄、也不給那顆切換鈕。
 * 頁面清單還沒讀到時看 `want`（上次看的或網址指定的欄）：要看的是習慣就先當有，不先閃一下別欄再跳過去。
 */
export function useHasHabitsColumn(want?: DailyColumnKey): boolean {
  const pages = useSlotPages(DAILY_HABITS_SLOT);
  return pages === undefined ? want === "habits" : pages.length > 0;
}

export interface DailyColumnItem {
  key: DailyColumnKey;
  /** 欄的內容（DailyColumnFrame 或習慣欄的 slot）。 */
  node: ReactNode;
  /** 切換鈕上名字後面的小字（例：每日「2/4」、待辦「3」；習慣欄的數字核心不知道，不寫）。 */
  badge?: string;
}

const labelKeys = {
  habits: "daily.col.habits",
  daily: "daily.col.daily",
  todo: "daily.col.todo",
} as const satisfies Record<DailyColumnKey, string>;

export function DailyColumns({
  columns,
  value,
  onChange,
  className,
}: {
  columns: DailyColumnItem[];
  value: DailyColumnKey;
  onChange: (col: DailyColumnKey) => void;
  className?: string;
}) {
  const three = columns.length >= 3;
  // 習慣欄的名字用掛上來的套件頁面的 title（核心不寫死是哪個套件；還沒讀到才先用一般的字）。
  const habitsTitle = useSlotPages(DAILY_HABITS_SLOT)?.[0]?.title;
  const labelOf = (key: DailyColumnKey) =>
    key === "habits" && habitsTitle ? habitsTitle : t(labelKeys[key]);
  return (
    <div data-testid="daily-columns" className={cn("@container min-w-0", className)}>
      <Segmented
        options={columns.map((c) => ({
          value: c.key,
          label: c.badge ? `${labelOf(c.key)} ${c.badge}` : labelOf(c.key),
        }))}
        value={value}
        onChange={onChange}
        ariaLabel={t("daily.cols")}
        className={cn("mb-3", three ? "@2xl:hidden" : "@xl:hidden")}
      />
      <div
        className={cn(
          "grid min-w-0 items-start gap-4",
          three ? "@2xl:grid-cols-3" : "@xl:grid-cols-2",
        )}
      >
        {columns.map((c) => (
          <div
            key={c.key}
            data-testid={`daily-col-${c.key}`}
            data-on={c.key === value || undefined}
            className={cn(
              "min-w-0 flex-col",
              c.key === value ? "flex" : "hidden",
              three ? "@2xl:flex" : "@xl:flex",
            )}
          >
            {c.node}
          </div>
        ))}
      </div>
    </div>
  );
}

/**
 * 習慣欄：整欄由掛在 slot 的套件畫（標題、今天幾個、列、「約一個新習慣」）。
 * 交給套件的 props：`variant`（home＝今天頁，精簡、欄底連到待辦頁的習慣欄；page＝待辦頁，多一行說明）、
 * `showAgent`（秘書篩選選了人時才有：這個職位 id 的習慣要不要列；沒有＝全部列）。
 */
export function HabitsColumn({
  variant,
  showAgent,
}: {
  variant: "home" | "page";
  showAgent?: (agent: string) => boolean;
}) {
  return (
    <Slot id={DAILY_HABITS_SLOT} className="flex min-w-0 flex-col" props={{ variant, showAgent }} />
  );
}
