import type { HomeParental } from "@evergenie/sdk-web";
import { queryOptions, useQuery } from "@tanstack/react-query";
import { apiFor, PRIMARY, siteKey } from "./sites";

/** 家長鎖（home.toml [parental]，DEV-182）：鎖上時看板只給看、不給改秘書的設定。 */
export interface Parental {
  locked: boolean;
  /** 看板上寫「這個家由誰管理」；home.toml 沒填是「家長」。 */
  manager: string;
}

export const DEFAULT_MANAGER = "家長";

/** 伺服器回的 parental（可能沒有：沒鎖或舊版）換成畫面用的值；沒有＝沒鎖，跟以前一樣。 */
export function toParental(p: HomeParental | undefined): Parental {
  const manager = p?.manager?.trim() || DEFAULT_MANAGER;
  return { locked: p?.locked === true, manager };
}

// 只看自己這個家（主伺服器）：鎖的是這個看板所在的家；連到別台的資料照那台自己的伺服器擋。
// 外殼啟動時就讀一次（Shell），設定頁、角色頁、排程共用同一份快取。
export const parentalQuery = () =>
  queryOptions({
    queryKey: siteKey(PRIMARY, "system.get_mode", "parental"),
    queryFn: async () => toParental((await apiFor(PRIMARY).system.getMode({})).parental),
    staleTime: 60_000,
    retry: 1,
  });

/** 現在的家長鎖；還沒讀到或讀不到當成沒鎖（伺服器照樣擋，畫面頂多多一顆按了會被拒的鈕）。 */
export function useParental(): Parental {
  const { data } = useQuery(parentalQuery());
  return data ?? { locked: false, manager: DEFAULT_MANAGER };
}
