import type { FocusKind } from "@evergenie/sdk-web";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { inFocus, toggleFocus } from "../data/focusActions";
import { overviewQuery } from "../data/queries";
import { PRIMARY, type SiteRef, siteUsable, useSite } from "../data/sites";
import { t } from "../i18n/zh-TW";
import { ActionButton } from "./ActionButton";

/**
 * 任務單、待辦詳情的「放進今天三件／從今天三件拿掉」（DEV-180，TSK-35）。在不在名單上看那台總覽的 focus
 * （做完的也算在）；滿了、會重複的這類伺服器的說明用 toast 講。總覽還沒讀到就先不畫（不知道該寫哪一個）；
 * 那台現在不能用（`siteUsable`）也不畫。
 */
export function FocusToggle({
  kind,
  id,
  site = PRIMARY,
  size = "page",
}: {
  kind: FocusKind;
  id: string;
  site?: SiteRef;
  size?: "page" | "pane";
}) {
  const client = useQueryClient();
  const found = useSite(site.key);
  const overview = useQuery(overviewQuery(site));
  const [busy, setBusy] = useState(false);
  if (!overview.data || !id || !found || !siteUsable(found)) return null;
  const inList = inFocus(overview.data.focus, kind, id);
  return (
    <ActionButton
      size={size}
      tone="outline"
      busy={busy}
      data-testid="focus-toggle"
      onClick={async () => {
        setBusy(true);
        try {
          await toggleFocus(client, kind, id, inList, found);
        } finally {
          setBusy(false);
        }
      }}
    >
      {inList ? t("focus.remove") : t("focus.add")}
    </ActionButton>
  );
}
