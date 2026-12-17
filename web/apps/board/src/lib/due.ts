import { t } from "../i18n/zh-TW";
import { parseIso } from "./format";

// 「什麼時候要好？」（DEV-179，主人 2026-12-17 定）：看板不讓主人選緊急的高中低，改成四個按鈕
// 「今天／這週內／這個月內／不急」，另有選填的「指定日期」。這裡只做純日曆換算（今天結束、這週日、這個月最後一天），
// 緊急怎麼算、排第幾都是伺服器照到期時間算的（FEN-N3）。週一是一週的第一天（跟伺服器的「這週」一樣）。
// 用瀏覽器的時區（跟時間欄位 when.ts 一樣，FEN-15）；任務單只送日期（YYYY-MM-DD），伺服器照家的時區算到當天 23:59。

export type DueChoice = "today" | "week" | "month" | "none";
export const dueChoices: readonly DueChoice[] = ["today", "week", "month", "none"];

/** 按鈕現在亮哪一顆；`date`＝有到期但不在這個月（或已經過了），顯示日期。 */
export type DueShown = DueChoice | "date" | null;

const endOfDay = (y: number, m: number, d: number) => new Date(y, m, d, 23, 59, 0, 0);

/** 選了「今天／這週內／這個月內」對應的到期時間（那一天 23:59）；「不急」沒有到期時間。 */
export function dueFor(choice: Exclude<DueChoice, "none">, now: Date): Date {
  const y = now.getFullYear();
  const m = now.getMonth();
  const d = now.getDate();
  switch (choice) {
    case "today":
      return endOfDay(y, m, d);
    case "week": {
      // 週一＝0 … 週日＝6；今天是週日就是今天。
      const fromMonday = (now.getDay() + 6) % 7;
      return endOfDay(y, m, d + (6 - fromMonday));
    }
    case "month":
      // 下個月的第 0 天＝這個月最後一天（Date 會自己進位到下個月、下一年）。
      return endOfDay(y, m + 1, 0);
  }
}

const pad2 = (n: number) => String(n).padStart(2, "0");

/** 任務單 due_at 送的日期字（YYYY-MM-DD）：伺服器照家的時區當天 23:59。 */
export function dateOnly(d: Date): string {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

/** 指定日期＋選填時間 → 任務單 due_at 送的字（YYYY-MM-DD 或 YYYY-MM-DD HH:MM）；日期空的回空字串。 */
export function dueText(date: string, time: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return "";
  return /^\d{2}:\d{2}$/.test(time) ? `${date} ${time}` : date;
}

/** <input type="date">／<input type="time"> 的值（本地時間）；到期時間是當天 23:59 的不填時間。 */
export function dueInputs(due: Date | null): { date: string; time: string } {
  if (!due) return { date: "", time: "" };
  const endOfDayTime = due.getHours() === 23 && due.getMinutes() === 59;
  return {
    date: dateOnly(due),
    time: endOfDayTime ? "" : `${pad2(due.getHours())}:${pad2(due.getMinutes())}`,
  };
}

/**
 * 照現有到期時間反推現在亮哪一顆（主人 2026-12-17）：今天以內→今天；落在這週→這週內；落在這個月→這個月內；
 * 其他有值（已經過了、下個月以後）→顯示日期；沒值而且緊急設成低→不急；沒值→都不亮。
 * `keepsTime`：有跟進方式或週期的待辦時間不能拿掉，按「不急」只設緊急低、時間留著——緊急是低就算「不急」。
 */
export function dueShown(
  due: Date | null,
  urgency: string | undefined,
  now: Date,
  keepsTime = false,
): DueShown {
  if (urgency === "low" && (!due || keepsTime)) return "none";
  if (!due) return null;
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const at = due.getTime();
  if (at < start) return "date";
  if (at <= dueFor("today", now).getTime()) return "today";
  if (at <= dueFor("week", now).getTime()) return "week";
  if (at <= dueFor("month", now).getTime()) return "month";
  return "date";
}

/**
 * 過了期限還沒做（小標寫「超過了」）：任務單的到期是一個時刻，過了就算；
 * 待辦的時間常常是「幾點提醒」，跟今天頁一樣只算前幾天就到期還沒做的（RMD-18）。
 */
export function isOverdue(
  dueIso: string | undefined,
  now: Date,
  kind: "task" | "reminder",
): boolean {
  const due = parseIso(dueIso);
  if (!due) return false;
  if (kind === "task") return due.getTime() < now.getTime();
  return due.getTime() < new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
}

const weekday = new Intl.DateTimeFormat("zh-TW", { weekday: "narrow" });

/** 到期的白話：「今天」「明天」「12/20（日）」，有指定時間的再加「18:00」；跨年的寫年份。 */
export function dueLabel(dueIso: string | undefined, now: Date): string {
  const due = parseIso(dueIso);
  if (!due) return "";
  const day = new Date(due.getFullYear(), due.getMonth(), due.getDate()).getTime();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const diff = Math.round((day - today) / 86_400_000);
  const year = due.getFullYear() === now.getFullYear() ? "" : `${due.getFullYear()}/`;
  const date =
    diff === 0
      ? t("time.today")
      : diff === 1
        ? t("time.tomorrow")
        : `${year}${due.getMonth() + 1}/${due.getDate()}（${weekday.format(due)}）`;
  const { time } = dueInputs(due);
  return time ? `${date} ${time}` : date;
}

/** 表單裡的期限草稿（任務單）：指定日期、幾點（空＝當天結束）、手動的緊急（看板只會清掉或設成低）。 */
export interface DueDraft {
  date: string;
  time: string;
  urgency: string;
}

export function dueDraftOf(dueIso: string | undefined, urgency: string | undefined): DueDraft {
  return { ...dueInputs(parseIso(dueIso)), urgency: urgency ?? "" };
}

/** 草稿的到期時間（本地）；沒有日期回 null。 */
export function dueDraftDate(d: Pick<DueDraft, "date" | "time">): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(d.date);
  if (!m) return null;
  const [h, min] = /^\d{2}:\d{2}$/.test(d.time) ? d.time.split(":").map(Number) : [23, 59];
  return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), h ?? 23, min ?? 59);
}

/**
 * 按了四個按鈕之一：今天／這週內／這個月內＝到期設成那天結束、手動的緊急清掉（讓伺服器照到期算）；
 * 不急＝清掉到期、緊急設低。
 */
export function pickDue(choice: DueChoice, now: Date): DueDraft {
  if (choice === "none") return { date: "", time: "", urgency: "low" };
  return { date: dateOnly(dueFor(choice, now)), time: "", urgency: "" };
}

/**
 * 待辦拿來判斷「超過了」的時間：伺服器的 due_at（RMD-26，延後過的會有）；沒有就用它的時間 at。
 * 零值時間（0001-01-01，Go 的 omitempty 對時間不省略）當沒有。
 */
export function reminderDue(r: { due_at?: string; at?: string }): string | undefined {
  return parseIso(r.due_at) ? r.due_at : r.at;
}

/**
 * 待辦選「今天／這週內／這個月內」要設的時間：那天 23:59；有跟進方式的會在時間到時提醒，換日期、保留原本的幾點
 * （沒有原本的時間才用 23:59），免得半夜推一則通知。算出來早於現在（例如保留的幾點今天已經過了）就用今天 23:59，不設到過去。
 */
export function reminderDueAt(
  choice: Exclude<DueChoice, "none">,
  now: Date,
  keepClock: Date | null,
): Date {
  const d = dueFor(choice, now);
  if (keepClock) d.setHours(keepClock.getHours(), keepClock.getMinutes(), 0, 0);
  return d.getTime() < now.getTime() ? dueFor("today", now) : d;
}

/**
 * 會重複的待辦，時間照週期走：四顆只調整多急、不動時間（DEV-179）。
 * 今天＝緊急高、這週內＝中、不急＝低；這個月內＝不手動設（照它的時間由伺服器算）。
 */
export function cycleUrgency(choice: DueChoice): "" | "high" | "normal" | "low" {
  return choice === "today"
    ? "high"
    : choice === "week"
      ? "normal"
      : choice === "none"
        ? "low"
        : "";
}

/** 會重複的待辦亮哪一顆：照手動設的緊急反推；沒手動設就照時間（dueShown）。 */
export function cycleShown(due: Date | null, urgency: string | undefined, now: Date): DueShown {
  if (urgency === "high") return "today";
  if (urgency === "normal") return "week";
  if (urgency === "low") return "none";
  return dueShown(due, urgency, now, true);
}
