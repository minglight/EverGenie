import type { SessionSummary } from "@evergenie/sdk-web";
import { t } from "../../i18n/zh-TW";

// 昨晚清掉這段對話之前，她自己寫的摘要（DEV-186）：排在訊息最上面，跟著對話一起滑。
// 日期寫的是摘要講的那天：凌晨清的算前一天。
export function YesterdayCard({ summary }: { summary: SessionSummary }) {
  if (!summary.text) return null;
  return (
    <section
      data-testid="yesterday-card"
      aria-label={t("chat.yesterday.label")}
      className="shrink-0 rounded-2xl border border-border bg-surface px-4 py-3"
    >
      <h2 className="text-[13px] font-semibold text-muted">
        {t("chat.yesterday.title", { date: summaryDay(summary.at) })}
      </h2>
      <p className="mt-1.5 text-sm leading-relaxed break-words whitespace-pre-line">
        {summary.text.replace(/^[-*] /gm, "・")}
      </p>
    </section>
  );
}

/** 摘要講的是哪天（M/D）：中午以前寫的算前一天。 */
export function summaryDay(at: string | undefined): string {
  if (!at) return "";
  const d = new Date(new Date(at).getTime() - 12 * 60 * 60 * 1000);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}
