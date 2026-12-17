import { ApiError, type FocusItem, type FocusKind } from "@evergenie/sdk-web";
import { showToast } from "@evergenie/ui";
import type { QueryClient } from "@tanstack/react-query";
import { t } from "../i18n/zh-TW";
import { refreshAll } from "./live";
import { apiFor, type Site, siteUsable } from "./sites";

// 今天三件的動作（DEV-180，規則在 modules/tasks.md 的 TSK-35）：名單是伺服器當天固定的，
// 看板只送「放進來」「拿掉／換一件」「再挑一件」，送完重抓那台的總覽（focus 跟著更新）。
// 看板的身分由伺服器補成主人（前端不送 by）；每個動作送到那筆所在的台，送之前先看那台能不能用
// （`siteUsable`：主伺服器或 ok 的別台，FEN-28；不能用的不送、不退回主伺服器）。

/** 動作要的台：`useSites()`、總覽的 parts 來的 `Site`（要知道能不能用）。 */
export type FocusSite = Pick<Site, "key" | "base" | "primary" | "state" | "label">;

/** 那台現在不能用：不送，跟別的寫入一樣說「〈台〉現在連不上，沒有送出」。 */
function unusable(site: FocusSite) {
  showToast(t("sitePart.unavailable", { site: site.label || site.key }));
}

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
  site: FocusSite,
): Promise<boolean> {
  if (!siteUsable(site)) {
    unusable(site);
    return false;
  }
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
 * 再挑一件：今天三件沒有沒做完的（全部做完，或名單是空的）時，照排序補一件不在名單上的。幾台時照給的順序
 * 一台一台問，第一台補到就停；不能用的台跳過、那台還有沒做完的（conflict）或那台出錯都問下一台。
 * 都沒得挑就說一聲（不算錯）；有台出錯而且沒有一台補到，才說沒送出去（講第一個錯）。
 */
export async function moreFocus(
  client: QueryClient,
  sites: readonly FocusSite[],
): Promise<boolean> {
  let firstErr: unknown;
  for (const site of sites) {
    if (!siteUsable(site)) continue;
    try {
      const res = await apiFor(site).focus.more({});
      if (!res.added) continue;
      showToast(t("focus.more.added", { title: res.added.title ?? res.added.id ?? "" }));
      await refreshAll(client, site).catch(() => undefined);
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.code === "conflict") continue;
      firstErr ??= err;
    }
  }
  if (firstErr !== undefined) failed(firstErr);
  else showToast(t("focus.more.none"));
  return false;
}

/** 詳情頁的「放進今天三件／從今天三件拿掉」：in 是現在在不在名單上。 */
export async function toggleFocus(
  client: QueryClient,
  kind: FocusKind,
  id: string,
  inList: boolean,
  site: FocusSite,
): Promise<boolean> {
  if (!siteUsable(site)) {
    unusable(site);
    return false;
  }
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
