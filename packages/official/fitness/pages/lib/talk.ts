// 記一組時跟秘書說的「這組的感覺」（FIT-21，DEV-181）：資料的形狀、傳話的內容、畫面的狀態。沒有 I/O。
// 頁面不呼叫 AI（FIT-N3）：頁面把他的話記成一筆 fitness.talk、傳話給健康秘書，她用 `evergenie data set` 把回覆寫回那筆。
import type { SetRec } from "./coach";
import { parseAt } from "./dates";
import type { RecordLike } from "./workout";

export const TALK = "fitness.talk";
/** 運動頁旁邊的聊天固定跟她（FIT-9 的 chat_agent）。 */
export const TALK_AGENT = "health";
/** 一句話最多幾個字（輸入框的 maxLength 與存檔前都照它）。 */
export const TALK_MAX = 200;
/** 送出後超過幾分鐘還沒回，就不再顯示「…」，改說她還在忙。 */
export const TALK_LATE_MIN = 10;
/** 名冊上找不到名字時畫面上的稱呼。 */
export const HELPER_FALLBACK = "秘書";
export const NO_HELPER = "家裡沒有啟用的健康秘書，這句先記下來";
export const LATE_LINE = "她還在忙，回了會出現在這裡";

export interface Talk {
  id: string;
  date: string;
  /** 他說的時間，YYYY-MM-DD HH:MM。 */
  at: string;
  workout: string;
  /** 這組在那次訓練 sets 裡的序號（從 1 起）。 */
  set: number;
  equipment: string;
  summary: string;
  text: string;
  agent: string;
  reply: string;
  reply_by: string;
  replied_at: string;
  send_error: string;
}

const str = (v: unknown): string => (typeof v === "string" ? v : v == null ? "" : String(v));

export function toTalk(r: RecordLike): Talk {
  const f = r.fields ?? {};
  const n = Number(f.set);
  return {
    id: r.id ?? "",
    date: str(f.date),
    at: str(f.at),
    workout: str(f.workout),
    set: Number.isFinite(n) ? n : 0,
    equipment: str(f.equipment),
    summary: str(f.summary),
    text: str(f.text),
    agent: str(f.agent),
    reply: str(f.reply).trim(),
    reply_by: str(f.reply_by),
    replied_at: str(f.replied_at),
    send_error: str(f.send_error).trim(),
  };
}

/** 輸入框的字整理成要存的話：去頭尾空白、最多 TALK_MAX 字；空的回空字串（＝不說）。 */
export function cleanTalk(input: string): string {
  return Array.from(input.trim()).slice(0, TALK_MAX).join("").trim();
}

/** 這組的摘要，例「坐姿划船 40 kg × 10（吃力）」；徒手「棒式 徒手 30 秒（吃力）」。 */
export function setSummary(s: SetRec, unit = ""): string {
  const amount =
    s.weight > 0 ? `${s.weight} kg × ${s.reps}` : `徒手 ${s.reps}${unit ? ` ${unit}` : ""}`;
  return `${s.equipment} ${amount}${s.feel ? `（${s.feel}）` : ""}`;
}

/** 記一句話要的東西（哪一組、什麼時候、說了什麼）。 */
export interface TalkInput {
  at: string;
  workout: string;
  set: number;
  equipment: string;
  summary: string;
  text: string;
}

/** 存進 vault 的欄位（傳話之前先記下來；沒有健康秘書時直接帶 send_error）。 */
export function talkFields(o: {
  at: string;
  workout: string;
  set: number;
  equipment: string;
  summary: string;
  text: string;
  agent: string;
  sendError?: string;
}): Record<string, unknown> {
  return {
    date: o.at.slice(0, 10),
    at: o.at,
    workout: o.workout,
    set: o.set,
    equipment: o.equipment,
    summary: o.summary,
    text: o.text,
    agent: o.agent,
    ...(o.sendError ? { send_error: o.sendError } : {}),
  };
}

/**
 * 傳給秘書的話（以主人的口吻，看板的聊天訊息就是主人在說）：編號、這組、這次做了幾組、他的原話，
 * 請她用一兩句像聊天一樣回、紅旗症狀照樣叫他停下來（FIT-N1），回覆只寫進那筆紀錄。
 */
export function talkMessage(o: {
  id: string;
  summary: string;
  /** 這次訓練到這組為止做了幾組。 */
  total: number;
  text: string;
  agent: string;
}): string {
  const json = `{"reply":"…","reply_by":"${o.agent}","replied_at":"YYYY-MM-DD HH:MM"}`;
  return (
    `我在運動頁記了一組，順便跟你說這組的感覺（fitness.talk/${o.id}）：` +
    `這組是「${o.summary}」，這次訓練已經做了 ${o.total} 組。我說：「${o.text}」。` +
    `請用一兩句像聊天一樣回我（照你的口吻，不用重講數字報表；` +
    `我說到紅旗症狀就照你職責裡的界線，叫我先停下來、去看醫生）。` +
    `回覆只寫進紀錄，運動頁會顯示：evergenie data set ${TALK} ${o.id} --json '${json}'` +
    `（replied_at 填現在的時間），聊天裡不用再說一次。`
  );
}

export type TalkState = "replied" | "thinking" | "late" | "failed";

/** 畫面上她那一側要顯示什麼：回了、思考中（「…」）、太久沒回、傳話失敗。 */
export function talkState(t: Talk, now: Date): TalkState {
  if (t.reply) return "replied";
  if (t.send_error) return "failed";
  const at = parseAt(t.at);
  if (!at) return "late"; // 不知道什麼時候說的：不讓「…」一直轉
  return now.getTime() - at.getTime() < TALK_LATE_MIN * 60_000 ? "thinking" : "late";
}

const seq = (id: string): number => Number.parseInt(id.split("-")[1] ?? "0", 10) || 0;

/** 這次訓練的對話，舊到新（時間一樣比編號）。沒有進行中的訓練就沒有。 */
export function talksOf(talks: readonly Talk[], workout: string | undefined): Talk[] {
  if (!workout) return [];
  return talks
    .filter((t) => t.workout === workout)
    .sort((a, b) => (a.at === b.at ? seq(a.id) - seq(b.id) : a.at < b.at ? -1 : 1));
}
