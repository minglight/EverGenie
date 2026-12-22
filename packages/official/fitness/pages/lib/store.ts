// 運動套件讀寫資料的地方：全部走 @evergenie/sdk-web 的 api.vault（D-28，沒有套件自己的 RPC）。
import { api } from "@evergenie/sdk-web";
import {
  NO_HELPER,
  TALK,
  TALK_AGENT,
  type Talk,
  type TalkInput,
  talkFields,
  talkMessage,
  toTalk,
} from "./talk";
import {
  activeWorkout,
  autoCloseStale,
  type Equip,
  eqMapOf,
  isStale,
  type Note,
  type RecordLike,
  toEquip,
  toNote,
  toWorkout,
  type Workout,
} from "./workout";

export const WORKOUT = "fitness.workout";
export const EQUIPMENT = "fitness.equipment";
export const NOTE = "fitness.note";

/**
 * 讀全部訓練；讀的時候順便自動收操（FIT-22）：進行中的重訓超過 8 小時沒動＝這次已經結束，
 * 標完成寫回去（note「自動收操」），回傳的清單裡那一筆換成收好的樣子。
 * 寫回時帶讀到的版本（expected_revision）：讀完到寫回之間別人剛改過（他按了收操、秘書補了檢討）就不蓋，
 * vault 回 conflict，照樣回傳原本的清單，即時更新會再讀一次重新判斷。
 * 寫不回去（離線、權限）不讓整個讀取失敗：回傳原本的清單（畫面照舊提示上次還沒收操，下次讀再試）。
 * 寫回去會觸發即時更新再讀一次，那時已經是完成，不會一直重讀。
 */
export async function loadWorkouts(): Promise<Workout[]> {
  const r = await api.vault.list({ kind: WORKOUT, include_archived: false });
  const ws = (r.records ?? []).map((x: RecordLike) => toWorkout(x));
  const now = new Date();
  const active = activeWorkout(ws);
  if (!active || !isStale(active, now)) return ws;
  try {
    const got = autoCloseStale(ws, eqMapOf(await loadEquipment()), now);
    if (!got.patch) return ws;
    await api.vault.patch({
      kind: WORKOUT,
      id: got.patch.id,
      set: got.patch.set,
      ...(got.patch.revision ? { expected_revision: got.patch.revision } : {}),
    });
    return got.workouts;
  } catch (e) {
    console.warn("自動收操沒寫成功，下次讀再試", e);
    return ws;
  }
}

export async function loadEquipment(): Promise<Equip[]> {
  const r = await api.vault.list({ kind: EQUIPMENT, include_archived: false });
  return (r.records ?? []).map((x: RecordLike) => toEquip(x));
}

export async function loadNotes(): Promise<Note[]> {
  const r = await api.vault.list({ kind: NOTE, include_archived: false });
  return (r.records ?? []).map((x: RecordLike) => toNote(x));
}

async function nextId(kind: string): Promise<string> {
  const { id } = await api.vault.nextId({ kind });
  if (!id) throw new Error("沒有拿到新的編號");
  return id;
}

/** 新增一筆訓練；欄位由編號算出來（跑步的檢討要知道自己的單號）。 */
export async function addWorkout(build: (id: string) => Record<string, unknown>): Promise<string> {
  const id = await nextId(WORKOUT);
  await api.vault.put({ record: { kind: WORKOUT, id, fields: build(id), archived: false } });
  return id;
}

export async function patchWorkout(id: string, set: Record<string, unknown>): Promise<void> {
  await api.vault.patch({ kind: WORKOUT, id, set });
}

export async function addEquipment(fields: Record<string, unknown>): Promise<string> {
  const id = await nextId(EQUIPMENT);
  await api.vault.put({ record: { kind: EQUIPMENT, id, fields, archived: false } });
  return id;
}

export async function patchEquipment(id: string, set: Record<string, unknown>): Promise<void> {
  await api.vault.patch({ kind: EQUIPMENT, id, set });
}

/** 一次訓練的對話（只讀那一筆的，不把歷史全讀進來）；沒有訓練回空的。 */
export async function loadTalks(workout: string | undefined): Promise<Talk[]> {
  if (!workout) return [];
  const r = await api.vault.list({ kind: TALK, where: { workout }, include_archived: false });
  return (r.records ?? []).map((x: RecordLike) => toTalk(x));
}

/** 名冊上啟用中的秘書：職位 id → 名字（畫面上的稱呼）；讀不到回空的（畫面寫「秘書」）。 */
export async function loadHelperNames(): Promise<Record<string, string>> {
  try {
    const r = await api.web.getRoster({});
    const out: Record<string, string> = {};
    for (const a of r.agents ?? []) if (a.id) out[a.id] = a.name || "";
    return out;
  } catch {
    return {};
  }
}

/**
 * 記好一組之後，把他想說的話記成一筆 fitness.talk 再傳話給健康秘書（FIT-21）。
 * 名冊上沒有啟用中的健康秘書：照樣記下、不傳話，send_error 寫原因；名冊讀不到就照樣試著傳。
 * 傳話失敗：那筆補上 send_error（畫面顯示原因，不顯示「…」）。記不下來才丟錯。
 */
export async function sendTalk(o: TalkInput): Promise<void> {
  let missing = false;
  try {
    const r = await api.web.getRoster({});
    missing = !(r.agents ?? []).some((a) => a.id === TALK_AGENT);
  } catch {
    missing = false; // 分不出來：照樣傳，傳不到再記原因
  }
  const id = await nextId(TALK);
  await api.vault.put({
    record: {
      kind: TALK,
      id,
      fields: talkFields({ ...o, agent: TALK_AGENT, ...(missing ? { sendError: NO_HELPER } : {}) }),
      archived: false,
    },
  });
  if (missing) return;
  try {
    await api.bus.send({
      to: TALK_AGENT,
      kind: "chat",
      body: talkMessage({ id, summary: o.summary, total: o.set, text: o.text, agent: TALK_AGENT }),
    });
  } catch (e) {
    // 原因也補不上（多半整個連不上）：那句已經記下來了，畫面過 10 分鐘會改說她還在忙，不再丟錯讓他重送一次。
    await api.vault
      .patch({
        kind: TALK,
        id,
        set: { send_error: `沒送到健康秘書（${reasonOf(e)}），這句先記下來` },
      })
      .catch((err: unknown) => console.warn("傳話失敗的原因沒記上", err));
  }
}

/** 刪除＝封存（檔案還在）。 */
export async function archiveRecord(kind: string, id: string): Promise<void> {
  await api.vault.archive({ kind, id });
}

export function reasonOf(e: unknown): string {
  return e instanceof Error && e.message ? e.message : "連不上看板服務，請稍後再試";
}
