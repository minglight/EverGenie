import { ApiError, type FocusItem, type FocusKind } from "@evergenie/sdk-web";
import { showToast } from "@evergenie/ui";
import type { QueryClient } from "@tanstack/react-query";
import { t } from "../i18n/zh-TW";
import { refreshAll } from "./live";
import { apiFor, PRIMARY, type SiteRef } from "./sites";

// 今天三件的動作（DEV-180，規則在 modules/tasks.md 的 TSK-35）：名單是伺服器當天固定的，
// 看板只送「放進來」「拿掉／換一件」「再挑一件」，送完重抓那台的總覽（focus 跟著更新）。
// 看板的身分由伺服器補成主人（前端不送 by）；每個動作送到那筆所在的台。

/** 伺服器的錯誤說給主人聽：狀態不允許（滿了、會重複的…）伺服器的話本身就是說明，其他的照「沒送出去」。 */
function failed(err: unknown) {
  if (err instanceof ApiError && err.code === "conflict" && err.message) {
    showToast(err.message);
    return;
  }
  showToast(t("ui.reasonFailed", { reason: err instanceof ApiError ? err.message : String(err) }));
}

/** 換一件：拿出今天三件（今天不再自動挑它），伺服器照排序補下一件。 */
export async function swapFocus(
  client: QueryClient,
  item: FocusItem,
  site: SiteRef = PRIMARY,
): Promise<boolean> {
  try {
    const res = await apiFor(site).focus.remove({ kind: item.kind, id: item.id ?? "" });
    showToast(
      res.added?.title ? t("focus.swapped", { title: res.added.title }) : t("focus.swapped.none"),
    );
  } catch (err) {
    failed(err);
    return false;
  }
  await refreshAll(client, site).catch(() => undefined);
  return true;
}

/**
 * 再挑一件：三件都做完之後，照排序補一件不在名單上的。幾台時照畫面上的順序一台一台問，第一台補到就停
 * （那台還有沒做完的〔conflict〕就跳過、問下一台）；都沒得挑就說一聲（不算錯）。
 */
export async function moreFocus(
  client: QueryClient,
  sites: readonly SiteRef[] = [PRIMARY],
): Promise<boolean> {
  for (const site of sites) {
    try {
      const res = await apiFor(site).focus.more({});
      if (!res.added) continue;
      showToast(t("focus.more.added", { title: res.added.title ?? res.added.id ?? "" }));
      await refreshAll(client, site).catch(() => undefined);
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.code === "conflict") continue;
      failed(err);
      return false;
    }
  }
  showToast(t("focus.more.none"));
  return false;
}

/** 詳情頁的「放進今天三件／從今天三件拿掉」：in 是現在在不在名單上。 */
export async function toggleFocus(
  client: QueryClient,
  kind: FocusKind,
  id: string,
  inList: boolean,
  site: SiteRef = PRIMARY,
): Promise<boolean> {
  try {
    if (inList) {
      // 拿掉之後沒做完的不到 3 件，伺服器會補下一件：說補上了哪件。
      const res = await apiFor(site).focus.remove({ kind, id });
      showToast(
        res.added?.title
          ? t("focus.removed.added", { title: res.added.title })
          : t("focus.removed"),
      );
    } else {
      await apiFor(site).focus.add({ kind, id });
      showToast(t("focus.added"));
    }
  } catch (err) {
    failed(err);
    return false;
  }
  await refreshAll(client, site).catch(() => undefined);
  return true;
}

/** 這筆在不在那台今天三件的名單上（總覽的 focus；做完的也算在）。 */
export function inFocus(
  focus: readonly FocusItem[] | undefined,
  kind: FocusKind,
  id: string,
): boolean {
  return (focus ?? []).some((f) => f.kind === kind && f.id === id);
}
