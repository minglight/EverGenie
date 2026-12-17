import type { PeriodKind } from "@evergenie/sdk-web";
import { t } from "../i18n/zh-TW";

// 期間目標（DEV-179，GOL-15～17）：年 `2027`、季 `2027-Q1`、月 `2027-01`。
// 「現在這一期」、「這一期過了」都是伺服器算的（period_current、period_over，FEN-N3）；
// 這裡只做表單要送的期間字（這一期／下一期，瀏覽器的日曆）與畫面上的白話。

export const periodKinds: readonly PeriodKind[] = ["month", "quarter", "year"];

const pad2 = (n: number) => String(n).padStart(2, "0");

/** 這一期（offset 0）或下一期（offset 1）的期間字。 */
export function periodOf(kind: PeriodKind, now: Date, offset = 0): string {
  const y = now.getFullYear();
  switch (kind) {
    case "year":
      return String(y + offset);
    case "quarter": {
      const q = Math.floor(now.getMonth() / 3) + offset; // 0 起算，可能跨年
      return `${y + Math.floor(q / 4)}-Q${(q % 4) + 1}`;
    }
    case "month": {
      const d = new Date(y, now.getMonth() + offset, 1);
      return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}`;
    }
  }
}

/** 期間字是哪一種；認不得回 undefined。 */
export function periodKindOf(period: string | undefined): PeriodKind | undefined {
  if (!period) return undefined;
  if (/^\d{4}$/.test(period)) return "year";
  if (/^\d{4}-Q[1-4]$/.test(period)) return "quarter";
  if (/^\d{4}-(0[1-9]|1[0-2])$/.test(period)) return "month";
  return undefined;
}

/** 期間的白話：「2027 年」「2027 年第 1 季」「2027 年 1 月」；認不得照原字。 */
export function periodLabel(period: string | undefined): string {
  const kind = periodKindOf(period);
  const p = period ?? "";
  if (kind === "year") return t("period.label.year", { y: p });
  if (kind === "quarter") return t("period.label.quarter", { y: p.slice(0, 4), q: p.slice(6) });
  if (kind === "month")
    return t("period.label.month", { y: p.slice(0, 4), m: Number(p.slice(5, 7)) });
  return p;
}

/** 選「這一期／下一期」按鈕上的字：月寫「12 月」、季寫「第 4 季」、年寫「2027 年」；跨年的月、季補上年份。 */
export function periodShort(period: string, now: Date): string {
  const kind = periodKindOf(period);
  const sameYear = period.slice(0, 4) === String(now.getFullYear());
  if (kind === "month")
    return sameYear
      ? t("period.short.month", { m: Number(period.slice(5, 7)) })
      : periodLabel(period);
  if (kind === "quarter")
    return sameYear ? t("period.short.quarter", { q: period.slice(6) }) : periodLabel(period);
  return periodLabel(period);
}

/** 選 Goal 的下拉選單每一項：期間目標在後面補「（2027 年 1 月）」，跟一般 Goal 分得出來。 */
export function goalOptionText(g: { id?: string; title?: string; period?: string }): string {
  const base = `${g.id ?? ""} ${g.title ?? ""}`.trim();
  return g.period ? `${base}（${periodLabel(g.period)}）` : base;
}
