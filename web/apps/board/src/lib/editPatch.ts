import type {
  Cycle,
  Difficulty,
  Follow,
  PriorityLevel,
  Reminder,
  RemindersUpdateRequest,
  Task,
  TasksUpdateRequest,
  TaskType,
} from "@evergenie/sdk-web";
import type { TextKey } from "../i18n/zh-TW";
import { type DueDraft, dueDraftOf, dueText } from "./due";
import { parseIso } from "./format";

/** 重要、緊急清掉（回到沒設）送空字串；型別上 PriorityLevel 沒有空字串，在這裡轉一次。 */
export function levelOrClear(v: string): PriorityLevel {
  return v as PriorityLevel;
}

/** 待辦時間「拿掉」送的值：零時間（伺服器的 at 是零值＝刪掉，只有沒跟進方式、不重複的待辦會真的沒有時間）。 */
export const CLEAR_AT = "0001-01-01T00:00:00Z";

// 「編輯」整張表單（WEB-161）：打開時把現值抄成一份草稿，儲存時跟這份比，只送改過的欄位。
// 跟打開那一刻比（不是跟最新的資料比）：這段時間別人改了沒碰的欄位，也不會被表單蓋回去。

export interface ReminderDraft {
  content: string;
  at: Date | null;
  owner: string;
  follow: Follow;
  cycle: Cycle;
  difficulty: Difficulty;
  check: string;
  body: string;
  /** 重要（DEV-179）：空字串＝沒設。 */
  importance: PriorityLevel | "";
  /** 手動的緊急：看板只會清掉（選了期限）或設成低（不急）。 */
  urgency: string;
  /** 按了「不急」：時間拿掉（只有能沒有時間的待辦）。 */
  clearAt: boolean;
}

export type ReminderPatch = Omit<RemindersUpdateRequest, "id" | "by">;

export function reminderDraftOf(
  r: Pick<
    Reminder,
    "content" | "at" | "owner" | "follow" | "cycle" | "difficulty" | "check" | "body"
  > &
    Partial<Pick<Reminder, "importance" | "urgency">>,
): ReminderDraft {
  return {
    content: r.content ?? "",
    at: parseIso(r.at),
    owner: r.owner ?? "",
    follow: r.follow ?? "none",
    cycle: r.cycle ?? "once",
    difficulty: r.difficulty ?? "normal",
    check: r.check ?? "",
    body: r.body ?? "",
    importance: r.importance ?? "",
    urgency: r.urgency ?? "",
    clearAt: false,
  };
}

/** 待辦的時間能不能拿掉：有跟進方式或週期的要有時間（伺服器會補預設時間、週期的不收），「不急」只設緊急低。跟伺服器 `reminder/schema.go` 的 `at` 必填條件對應，那邊改這裡跟著改。 */
export function reminderKeepsTime(r: { follow?: string; cycle?: string }): boolean {
  return (r.follow ?? "none") !== "none" || (r.cycle ?? "once") !== "once";
}

/**
 * 待辦表單要送的欄位。時間清掉（null）不送：沒給＝不動；只有按了「不急」（clearAt）而且這個待辦能沒有時間，才送零時間拿掉。
 * 「要確認什麼」只在跟進方式是「確認」時才有意義（照詳情頁顯示它的條件），其他跟進方式不送。
 */
export function reminderPatch(before: ReminderDraft, after: ReminderDraft): ReminderPatch {
  const patch: ReminderPatch = {};
  const content = after.content.trim();
  if (content !== before.content.trim()) patch.content = content;
  if (after.at && after.at.getTime() !== before.at?.getTime()) patch.at = after.at.toISOString();
  else if (after.clearAt && !after.at && before.at && !reminderKeepsTime(after))
    patch.at = CLEAR_AT;
  if (after.importance !== before.importance) patch.importance = levelOrClear(after.importance);
  if (after.urgency !== before.urgency) patch.urgency = levelOrClear(after.urgency);
  if (after.owner !== before.owner) patch.owner = after.owner;
  if (after.follow !== before.follow) patch.follow = after.follow;
  if (after.cycle !== before.cycle) patch.cycle = after.cycle;
  if (after.difficulty !== before.difficulty) patch.difficulty = after.difficulty;
  const check = after.check.trim();
  if (after.follow === "check" && check !== before.check.trim()) patch.check = check;
  const body = after.body.trim();
  if (body !== before.body.trim()) patch.body = body;
  return patch;
}

/** 送出前就擋得下的錯（欄位 → 說明的 i18n key）；空物件＝可以送。 */
export function reminderDraftErrors(
  d: ReminderDraft,
): Partial<Record<keyof ReminderDraft, TextKey>> {
  const errors: Partial<Record<keyof ReminderDraft, TextKey>> = {};
  if (d.content.trim() === "") errors.content = "reminder.edit.required";
  if (d.follow === "check" && d.check.trim() === "") errors.check = "quick.check.required";
  return errors;
}

export interface TaskDraft {
  title: string;
  agent: string;
  type: TaskType;
  body: string;
  criteria: string;
  /** 重要（DEV-179）：空字串＝沒設。 */
  importance: PriorityLevel | "";
  /** 什麼時候要好（到期＋手動的緊急）。 */
  due: DueDraft;
}

export type TaskPatch = Omit<TasksUpdateRequest, "id" | "by">;

export function taskDraftOf(
  task: Pick<Task, "title" | "agent" | "type" | "body" | "criteria"> &
    Partial<Pick<Task, "importance" | "urgency" | "due_at">>,
): TaskDraft {
  return {
    title: task.title ?? "",
    agent: task.agent ?? "",
    type: task.type ?? "task",
    body: task.body ?? "",
    criteria: task.criteria ?? "",
    importance: task.importance ?? "",
    due: dueDraftOf(task.due_at, task.urgency),
  };
}

/**
 * 任務單表單要送的欄位。驗收條件跟就地編輯同一個語意（TSK-24、TSK-29）：看板送的就是主人，
 * 改了就算主人的條件；沒改就不送，原本是秘書寫的還是秘書的。問答類沒有驗收條件，不送。
 */
export function taskPatch(before: TaskDraft, after: TaskDraft): TaskPatch {
  const patch: TaskPatch = {};
  const title = after.title.trim();
  if (title !== before.title.trim()) patch.title = title;
  if (after.agent !== before.agent) patch.agent = after.agent;
  if (after.type !== before.type) patch.type = after.type;
  const body = after.body.trim();
  if (body !== before.body.trim()) patch.body = body;
  const criteria = after.criteria.trim();
  if (after.type === "task" && criteria !== before.criteria.trim()) patch.criteria = criteria;
  Object.assign(patch, priorityPatch(before, after));
  return patch;
}

/**
 * 任務單的重要與期限要送的欄位（表單、新增任務共用）：到期送 YYYY-MM-DD（伺服器照家的時區算到當天 23:59）
 * 或 YYYY-MM-DD HH:MM，清掉送空字串；重要、緊急清掉也送空字串。
 */
export function priorityPatch(
  before: Pick<TaskDraft, "importance" | "due">,
  after: Pick<TaskDraft, "importance" | "due">,
): Pick<TaskPatch, "importance" | "urgency" | "due_at"> {
  const patch: Pick<TaskPatch, "importance" | "urgency" | "due_at"> = {};
  if (after.importance !== before.importance) patch.importance = levelOrClear(after.importance);
  const due = dueText(after.due.date, after.due.time);
  if (due !== dueText(before.due.date, before.due.time)) patch.due_at = due;
  if (after.due.urgency !== before.due.urgency) patch.urgency = levelOrClear(after.due.urgency);
  return patch;
}

export function taskDraftErrors(d: TaskDraft): Partial<Record<keyof TaskDraft, TextKey>> {
  return d.title.trim() === "" ? { title: "task.title.required" } : {};
}

export function isEmptyPatch(patch: object): boolean {
  return Object.keys(patch).length === 0;
}
