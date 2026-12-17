import type { Difficulty, Follow, Reminder, ReminderStatus } from "@evergenie/sdk-web";
import type { PillTone } from "../../components/Pill";
import { t } from "../../i18n/zh-TW";
import { cycleUrgency, type DueChoice, reminderDueAt } from "../../lib/due";
import { CLEAR_AT, levelOrClear, type ReminderPatch, reminderKeepsTime } from "../../lib/editPatch";
import { parseIso } from "../../lib/format";

const followKeys = {
  none: "follow.none",
  remind: "follow.remind",
  confirm: "follow.confirm",
  check: "follow.check",
  discuss: "follow.discuss",
} as const satisfies Record<Follow, string>;

/** 清單與詳細頁的說明字（第三人稱）：「秘書會提醒」。 */
export function followText(f: Follow): string {
  return t(followKeys[f]);
}

export const reminderStatusKey = {
  todo: "reminder.status.todo",
  doing: "reminder.status.doing",
  asking: "reminder.status.asking",
  shelved: "reminder.status.shelved",
  done: "reminder.status.done",
  cancelled: "reminder.status.cancelled",
} as const satisfies Record<ReminderStatus, string>;

export const reminderStatusTone: Record<ReminderStatus, PillTone> = {
  todo: "muted",
  doing: "accent",
  asking: "attention",
  shelved: "muted",
  done: "ok",
  cancelled: "muted",
};

/** 難度：沒寫或看板不認得（別台較新的版本）都當普通（WEB-162）。 */
export function difficultyOf(r: { difficulty?: string }): Difficulty {
  return r.difficulty === "easy" || r.difficulty === "hard" ? r.difficulty : "normal";
}

/** 會集點的跟進方式（RMD-26，DEV-149）：只有「問我做了沒」「秘書幫我確認」；其他的不標難度、不給點。 */
export function collectsPoints(r: { follow?: string }): boolean {
  return r.follow === "confirm" || r.follow === "check";
}

/** 時間已經過了、還沒做完也沒擱置：詳細頁的狀態寫「過期了」（DEV-156 U-17）。沒設時間的不算。
 * 這裡看的是時刻（今天早上的、中午看就過期了）；清單的「逾期」那組是照日子分的（reminderGroups：今天以前），兩個問的不是同一件事。 */
export function isLate(status: string, at: string | undefined, now: Date): boolean {
  if (status !== "todo" && status !== "doing" && status !== "asking") return false;
  const when = parseIso(at);
  return !!when && when.getTime() < now.getTime();
}

/**
 * 待辦詳情的時間欄位按了「什麼時候要好？」的按鈕（DEV-179），要送的欄位：今天／這週內／這個月內＝時間設成那天 23:59
 * （有跟進方式的保留原本的幾點，不在半夜提醒）、
 * 手動的緊急清掉（伺服器照時間算）；不急＝緊急設低，能沒有時間的（沒跟進方式、不重複）順便把時間拿掉。
 * 會重複的待辦不動時間、只改緊急（cycleUrgency）。
 */
export function reminderDuePatch(
  r: Pick<Reminder, "at" | "urgency" | "follow" | "cycle">,
  choice: DueChoice,
  now: Date,
): ReminderPatch {
  if ((r.cycle ?? "once") !== "once") {
    const u = cycleUrgency(choice);
    return u === (r.urgency ?? "") ? {} : { urgency: levelOrClear(u) };
  }
  if (choice === "none") {
    const patch: ReminderPatch = { urgency: levelOrClear("low") };
    if (r.at && !reminderKeepsTime(r)) patch.at = CLEAR_AT;
    return patch;
  }
  const keep = (r.follow ?? "none") !== "none" ? parseIso(r.at) : null;
  return {
    at: reminderDueAt(choice, now, keep).toISOString(),
    ...(r.urgency ? { urgency: levelOrClear("") } : {}),
  };
}
