import { Check } from "lucide-react";
import type { ReactNode } from "react";
import { cn } from "../lib/cn";
import { Card } from "./Card";

// 「習慣｜每日｜待辦」三欄的一欄（DEV-180）：看板的每日、待辦欄與習慣套件畫的習慣欄用同一個樣子，三欄才對得齊。
// 字都由呼叫的人給（這裡不放文字）。

export interface DailyColumnProps {
  title: string;
  /**
   * card：今天頁「今天的日常」（白卡、淡灰標題列、h3、欄底連結）；
   * page：待辦頁（不包卡、大一點的 h2，下面的清單自己決定要不要包卡）。
   */
  variant?: "card" | "page";
  /** 標題右邊的灰字（例「今天 2 / 4」）。 */
  count?: ReactNode;
  /** 標題列最右邊（例「＋ 新增」）。 */
  action?: ReactNode;
  /** 標題下面一行灰字說明這欄是什麼。 */
  hint?: string;
  /** 卡片底部（只有 card 用，例「全部」連結）。 */
  footer?: ReactNode;
  className?: string;
  "data-testid"?: string;
  children: ReactNode;
}

export function DailyColumn({
  title,
  variant = "card",
  count,
  action,
  hint,
  footer,
  className,
  "data-testid": testId,
  children,
}: DailyColumnProps) {
  const countEl =
    count !== undefined && count !== null ? (
      <span className="text-[13px] font-medium whitespace-nowrap text-muted tabular-nums">
        {count}
      </span>
    ) : null;
  if (variant === "page") {
    return (
      <section data-testid={testId} className={cn("flex min-w-0 flex-col gap-3", className)}>
        <div className="flex flex-col gap-0.5">
          <div className="flex min-h-11 items-center justify-between gap-2">
            <h2 className="font-display flex min-w-0 items-baseline gap-2 text-xl font-bold">
              {title}
              {countEl}
            </h2>
            {action}
          </div>
          {hint ? <p className="m-0 text-xs text-muted">{hint}</p> : null}
        </div>
        {children}
      </section>
    );
  }
  return (
    <Card data-testid={testId} className={cn("flex min-w-0 flex-col overflow-hidden", className)}>
      <div className="flex min-h-11 items-center justify-between gap-2 bg-surface-2 px-4 py-1.5">
        <h3 className="flex min-w-0 items-baseline gap-2 text-[15px] font-bold">
          {title}
          {countEl}
        </h3>
        {action}
      </div>
      {hint ? <p className="m-0 px-4 pt-2.5 text-xs text-muted">{hint}</p> : null}
      <div className="flex min-w-0 flex-1 flex-col">{children}</div>
      {footer ? <div className="flex justify-end border-t border-border px-2">{footer}</div> : null}
    </Card>
  );
}

/** 列前面那一格（三欄同一個樣子，DEV-180 主人 2026-12-17「要像同一套東西」）：沒做是空心方框、做了是綠底白勾。 */
export function DailyMark({ done }: { done: boolean }) {
  return done ? (
    <span
      aria-hidden="true"
      className="flex size-[22px] items-center justify-center rounded-md bg-ok text-accent-fg"
    >
      <Check className="size-3.5" strokeWidth={3} />
    </span>
  ) : (
    <span
      aria-hidden="true"
      className="box-border size-[22px] rounded-md border-2 border-border-strong"
    />
  );
}

/** 欄頂「＋ 新增」的樣子（三欄同一個位置、同一個樣子）。 */
export const dailyAddClass =
  "inline-flex min-h-11 shrink-0 items-center rounded-lg px-2 text-sm font-medium text-accent no-underline outline-none focus-visible:outline-2 focus-visible:outline-focus";

/** 那一格外面的按鈕（或連結）的樣子：熱區 44px。 */
export const dailyCheckClass =
  "flex size-11 shrink-0 items-center justify-center rounded-lg outline-none focus-visible:outline-2 focus-visible:outline-focus disabled:cursor-default";

export interface DailyItemProps {
  /** 左邊那一格：按鈕或連結，裡面放 DailyMark、外面用 dailyCheckClass（習慣是打卡、每日與待辦是做完）。 */
  check: ReactNode;
  /** 標題。 */
  title: ReactNode;
  /** 標題下面一行灰字小資訊（時間、多久一次、連續幾週、負責的秘書…）。 */
  meta?: ReactNode;
  /** 做完了：標題劃線變灰。 */
  done?: boolean;
  /**
   * 點卡片本體（標題＋小字）進詳情：拿到內容與 className 自己包連結（看板用路由的 Link、套件用 <a href>）。
   * 沒給就不連。
   */
  link?: (body: ReactNode, className: string) => ReactNode;
  /** 最右邊（例：待辦的「⋯」）。 */
  trailing?: ReactNode;
  /** 整列下面（例：打卡失敗的原因）。 */
  below?: ReactNode;
  className?: string;
  "data-testid"?: string;
  [data: `data-${string}`]: string | boolean | undefined;
}

/** 三欄裡的一列：左邊一格、標題、一行灰字，點本體進詳情。習慣欄（套件畫的）與每日、待辦欄用同一個。 */
export function DailyItem({
  check,
  title,
  meta,
  done = false,
  link,
  trailing,
  below,
  className,
  ...rest
}: DailyItemProps) {
  const body = (
    <span className="min-w-0 flex-1">
      <span className={cn("block truncate text-[15px] text-fg", done && "text-muted line-through")}>
        {title}
      </span>
      {meta ? (
        <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-xs text-muted">
          {meta}
        </span>
      ) : null}
    </span>
  );
  const bodyClass =
    "flex min-h-11 min-w-0 flex-1 items-center rounded-lg py-1 text-fg no-underline outline-none focus-visible:outline-2 focus-visible:outline-focus";
  return (
    <li {...rest} className={cn("flex min-h-[56px] flex-col py-0.5 pr-1 pl-1", className)}>
      <div className="flex items-center gap-1">
        {check}
        {link ? link(body, bodyClass) : <div className={bodyClass}>{body}</div>}
        {trailing ?? <span className="w-2.5 shrink-0" />}
      </div>
      {below}
    </li>
  );
}
