import { beforeEach, describe, expect, test, vi } from "vitest";
import { atStr } from "./dates";

// 假的 vault：記憶體裡的紀錄＋revision，記下每次 patch；patch 照 expected_revision 檢查（對不上丟 conflict）；
// fail 裡的動作會丟錯；beforePatch 模擬「讀完到寫回之間別人改了」。
const h = vi.hoisted(() => {
  interface Rec {
    kind: string;
    id: string;
    fields: Record<string, unknown>;
    revision: number;
  }
  const state = {
    db: new Map<string, Rec>(),
    patches: [] as { id?: string; set?: Record<string, unknown>; expected?: string }[],
    fail: new Set<string>(),
    beforePatch: undefined as undefined | (() => void),
  };
  const err = (code: string, message = code) => Object.assign(new Error(message), { code });
  const api = {
    vault: {
      list: async (req: { kind?: string }) => {
        if (state.fail.has(`list ${req.kind}`)) throw new Error("list 壞了");
        return {
          records: [...state.db.values()]
            .filter((r) => r.kind === req.kind)
            .map((r) => ({
              id: r.id,
              fields: structuredClone(r.fields),
              revision: String(r.revision),
            })),
        };
      },
      patch: async (req: {
        kind?: string;
        id?: string;
        set?: Record<string, unknown>;
        expected_revision?: string;
      }) => {
        state.beforePatch?.();
        state.patches.push({ id: req.id, set: req.set, expected: req.expected_revision });
        if (state.fail.has("patch")) throw new Error("patch 壞了");
        const r = state.db.get(`${req.kind}/${req.id}`);
        if (!r) throw err("not_found");
        if (req.expected_revision !== undefined && req.expected_revision !== String(r.revision)) {
          throw err("conflict", "資料已更新");
        }
        Object.assign(r.fields, req.set ?? {});
        r.revision += 1;
        return { record: {} };
      },
    },
  };
  return { state, api };
});

vi.mock("@evergenie/sdk-web", () => ({ api: h.api }));

import { EQUIPMENT, loadWorkouts, WORKOUT } from "./store";

const put = (kind: string, id: string, fields: Record<string, unknown>) =>
  h.state.db.set(`${kind}/${id}`, { kind, id, fields, revision: 1 });
const hoursAgo = (n: number) => atStr(new Date(Date.now() - n * 3600 * 1000));

beforeEach(() => {
  h.state.db.clear();
  h.state.patches.length = 0;
  h.state.fail.clear();
  h.state.beforePatch = undefined;
  put(EQUIPMENT, "E-1", { name: "啞鈴彎舉", primary: ["二頭肌"] });
  put(WORKOUT, "W-1", {
    type: "重訓",
    date: "2026-10-20",
    started: "2026-10-20 09:00",
    status: "完成",
  });
});

// 讀訓練資料時自動收操（FIT-22）：超過 8 小時沒動的進行中重訓寫回完成、回傳收好的清單。
describe("讀訓練時自動收操（FIT-22）", () => {
  test("TestLoadWorkoutsAutoClosesStale", async () => {
    // 10 小時前開的（一組都沒記）：寫回一次，回傳的那筆已經是完成、note「自動收操」
    put(WORKOUT, "W-2", {
      type: "重訓",
      date: hoursAgo(10).slice(0, 10),
      started: hoursAgo(10),
      status: "進行中",
    });
    const ws = await loadWorkouts();
    expect(h.state.patches).toHaveLength(1);
    expect(h.state.patches[0]).toMatchObject({
      id: "W-2",
      set: { status: "完成", note: "自動收操", review_by: "規則" },
    });
    expect(ws.find((x) => x.id === "W-2")).toMatchObject({ status: "完成", note: "自動收操" });
    // 寫回去以後再讀：已經是完成，不再收（不會一直重讀）
    const again = await loadWorkouts();
    expect(h.state.patches).toHaveLength(1);
    expect(again.find((x) => x.id === "W-2")).toMatchObject({ status: "完成", note: "自動收操" });
  });

  test("TestLoadWorkoutsKeepsFreshWorkout", async () => {
    put(WORKOUT, "W-2", {
      type: "重訓",
      date: hoursAgo(2).slice(0, 10),
      started: hoursAgo(2),
      status: "進行中",
    });
    const ws = await loadWorkouts();
    expect(h.state.patches).toHaveLength(0);
    expect(ws.find((x) => x.id === "W-2")?.status).toBe("進行中");
  });

  test("TestLoadWorkoutsAutoCloseFailureKeepsList", async () => {
    put(WORKOUT, "W-2", {
      type: "重訓",
      date: hoursAgo(10).slice(0, 10),
      started: hoursAgo(10),
      status: "進行中",
    });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    // 寫不回去：照樣回傳原本的清單（畫面照舊提示還沒收操），不讓讀取失敗
    h.state.fail.add("patch");
    expect((await loadWorkouts()).find((x) => x.id === "W-2")?.status).toBe("進行中");
    // 器材讀不到也一樣
    h.state.fail.clear();
    h.state.fail.add(`list ${EQUIPMENT}`);
    expect((await loadWorkouts()).find((x) => x.id === "W-2")?.status).toBe("進行中");
    expect(warn).toHaveBeenCalledTimes(2);
    warn.mockRestore();
  });
  test("TestLoadWorkoutsAutoCloseDoesNotOverwriteNewerChange", async () => {
    put(WORKOUT, "W-2", {
      type: "重訓",
      date: hoursAgo(10).slice(0, 10),
      started: hoursAgo(10),
      status: "進行中",
    });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    // 讀完到寫回之間他剛按了收操：寫回帶著讀到的版本，對不上就不蓋，回傳原本的清單
    h.state.beforePatch = () => {
      const r = h.state.db.get(`${WORKOUT}/W-2`);
      if (!r) return;
      Object.assign(r.fields, { status: "完成", feeling: "剛好", note: "自己收的" });
      r.revision += 1;
      h.state.beforePatch = undefined;
    };
    const ws = await loadWorkouts();
    expect(h.state.patches[0]?.expected).toBe("1");
    expect(ws.find((x) => x.id === "W-2")?.status).toBe("進行中");
    expect(h.state.db.get(`${WORKOUT}/W-2`)?.fields).toMatchObject({
      status: "完成",
      feeling: "剛好",
      note: "自己收的",
    });
    // 即時更新再讀一次：已經是完成，不再寫
    expect((await loadWorkouts()).find((x) => x.id === "W-2")?.note).toBe("自己收的");
    expect(h.state.patches).toHaveLength(1);
    warn.mockRestore();
  });
});
