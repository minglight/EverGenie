import { Lock } from "lucide-react";
import { t } from "../i18n/zh-TW";

/**
 * 家長鎖上時（DEV-182）設定頁、角色頁、排程頂端那一行：這個家由誰管理、秘書的設定要請他改。
 * 直接打網址進被鎖的頁面也只畫這一行（不壞、不轉圈）。
 */
export function ParentalNotice({ manager }: { manager: string }) {
  return (
    <p
      role="note"
      data-testid="parental-notice"
      className="flex items-start gap-2 rounded-xl bg-surface-2 px-3 py-2.5 text-[13px] leading-snug text-fg"
    >
      <Lock aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted" />
      <span>{t("parental.notice", { manager })}</span>
    </p>
  );
}
