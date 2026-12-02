import { Pill } from "../../components/Pill";
import { t } from "../../i18n/zh-TW";
import { cycleText } from "./reminderText";

// 週期待辦列上的小牌子（每天／每週／隔週／每月）；一次性的不畫（作者 2026-12-02）。
export function CycleTag({ r }: { r: { cycle?: string } }) {
  const text = cycleText(r);
  if (!text) return null;
  return (
    <Pill tone="accent" className="py-0 font-medium whitespace-nowrap">
      <span className="sr-only">{t("reminder.field.cycle")}：</span>
      <span data-testid="reminder-cycle">{text}</span>
    </Pill>
  );
}
