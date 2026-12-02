import type { Cycle } from "@evergenie/sdk-web";
import { t } from "../i18n/zh-TW";

const routineKeys = {
  daily: "cycle.daily",
  weekly: "cycle.weekly",
  biweekly: "cycle.biweekly",
  monthly: "cycle.monthly",
} as const satisfies Record<Exclude<Cycle, "once">, string>;

/** 週期待辦（每天、每週…）：清單上跟一次性的分開放，列上掛週期小牌子（作者 2026-12-02）。
 * 別台較新版本回了看板不認得的週期，也算週期（寧可分到週期那邊，也不要混進一次性的）。 */
export function isRoutine(r: { cycle?: string }): boolean {
  return !!r.cycle && r.cycle !== "once";
}

/** 週期小牌子的字：「每天」「每週」「隔週」「每月」；不認得的寫「週期」，一次性的是空字串。 */
export function cycleText(r: { cycle?: string }): string {
  if (!isRoutine(r)) return "";
  const key = routineKeys[r.cycle as keyof typeof routineKeys];
  return key ? t(key) : t("reminder.field.cycle");
}
