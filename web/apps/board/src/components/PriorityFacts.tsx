import type { PriorityLevel, Task, TasksUpdateRequest } from "@evergenie/sdk-web";
import { InlineEdit, type InlineEditControl } from "@evergenie/ui";
import { useState } from "react";
import { t } from "../i18n/zh-TW";
import {
  type DueChoice,
  dateOnly,
  dueFor,
  dueInputs,
  dueLabel,
  dueShown,
  dueText,
  isOverdue,
} from "../lib/due";
import { levelOrClear } from "../lib/editPatch";
import { parseIso } from "../lib/format";
import { ActionButton } from "./ActionButton";
import { DueButtons, DueDateInputs, DueHint, ImportanceField } from "./PriorityFields";

// 詳情頁的「重要」「什麼時候要好？」（DEV-179，FEN-13 先看再改）：閱讀版面寫現在的值，點了就地改、選了就存，
// 存完旁邊「已儲存」。任務單詳情（含看板右邊的面板）與待辦詳情共用「重要」；期限任務單用這裡的，待辦併在它的時間欄位。

/** 「重要」：寫高／中／低；沒設時寫「沒設（當中）」，掛在這一期目標底下自動算重要的寫出來。 */
export function ImportanceFact({
  value,
  auto,
  onSave,
}: {
  value: PriorityLevel | undefined;
  auto?: boolean;
  onSave: (next: PriorityLevel | "") => Promise<void>;
}) {
  const current = value ?? "";
  const display = current
    ? t(`priority.level.${current}`)
    : auto
      ? `${t("priority.level.high")}（${t("priority.importance.auto")}）`
      : t("priority.importance.unset");
  return (
    <InlineEdit
      label={t("priority.importance")}
      value={current}
      emptyText={display}
      savedText={t("ui.saved")}
      display={<span data-testid="importance-value">{display}</span>}
      onSave={(next) => onSave(next as PriorityLevel | "")}
      renderEditor={(control) => (
        <ImportanceEditor current={current} auto={auto} control={control} />
      )}
    />
  );
}

function ImportanceEditor({
  current,
  auto,
  control,
}: {
  current: PriorityLevel | "";
  auto?: boolean;
  control: InlineEditControl;
}) {
  return (
    <div className="flex flex-col gap-2">
      {/* 再按一次同一個＝取消（送空字串，回到沒設）。 */}
      <ImportanceField
        value={current}
        auto={auto}
        disabled={control.busy}
        onChange={(next) => void control.commit(next)}
      />
      <ActionButton size="card" tone="quiet" onClick={control.cancel} className="self-start">
        {t("ui.cancel")}
      </ActionButton>
    </div>
  );
}

type DuePatch = Pick<TasksUpdateRequest, "due_at" | "urgency">;

/** 任務單按了期限的按鈕或指定日期，要送的欄位（純函式，給測試）。 */
export function taskDuePatch(
  task: Pick<Task, "due_at" | "urgency">,
  token: string,
  now: Date,
): DuePatch {
  const clearUrgency = task.urgency ? { urgency: levelOrClear("") } : {};
  if (token === "none")
    return { ...(task.due_at ? { due_at: "" } : {}), urgency: levelOrClear("low") };
  if (token === "clear") return { due_at: "" };
  if (token.startsWith("date:")) return { due_at: token.slice(5), ...clearUrgency };
  const choice = token as Exclude<DueChoice, "none">;
  return { due_at: dateOnly(dueFor(choice, now)), ...clearUrgency };
}

/** 任務單的「什麼時候要好？」：寫到期日（過了寫「超過了」）、「不急」或「沒說」；點了出四個按鈕與指定日期。 */
export function TaskDueFact({
  task,
  now,
  onSave,
}: {
  task: Task;
  now: Date;
  onSave: (patch: DuePatch) => Promise<void>;
}) {
  const due = parseIso(task.due_at);
  const shown = dueShown(due, task.urgency, now);
  const late = isOverdue(task.due_at, now, "task");
  const display = due ? (
    <span className={late ? "text-danger" : undefined}>
      {dueLabel(task.due_at, now)}
      {late ? `（${t("priority.overdue")}）` : ""}
    </span>
  ) : (
    <span className={shown === "none" ? undefined : "text-muted"}>
      {shown === "none" ? t("priority.due.none") : t("priority.due.unset")}
    </span>
  );
  // InlineEdit 用字串比較「有沒有改」：現在的狀態寫成同一種記號。
  const value =
    shown === "date" && due
      ? `date:${dueText(dueInputs(due).date, dueInputs(due).time)}`
      : (shown ?? "");
  return (
    <InlineEdit
      label={t("priority.due")}
      value={value}
      emptyText=""
      savedText={t("ui.saved")}
      display={<span data-testid="due-value">{display}</span>}
      onSave={(token) => onSave(taskDuePatch(task, token, now))}
      renderEditor={(control) => <TaskDueEditor task={task} now={now} control={control} />}
    />
  );
}

function TaskDueEditor({
  task,
  now,
  control,
}: {
  task: Task;
  now: Date;
  control: InlineEditControl;
}) {
  const due = parseIso(task.due_at);
  const [inputs, setInputs] = useState(() => dueInputs(due));
  const text = dueText(inputs.date, inputs.time);
  return (
    <div className="flex flex-col gap-2">
      <DueButtons
        shown={dueShown(due, task.urgency, now)}
        disabled={control.busy}
        onPick={(choice) => void control.commit(choice)}
      />
      <DueDateInputs
        date={inputs.date}
        time={inputs.time}
        onDate={(date) => setInputs((x) => ({ date, time: date ? x.time : "" }))}
        onTime={(time) => setInputs((x) => ({ ...x, time }))}
      />
      <div className="flex flex-wrap gap-2">
        <ActionButton
          size="card"
          tone="primary"
          busy={control.busy}
          disabled={text === ""}
          onClick={() => void control.commit(`date:${text}`)}
        >
          {t("priority.due.apply")}
        </ActionButton>
        {task.due_at ? (
          <ActionButton
            size="card"
            tone="outline"
            disabled={control.busy}
            onClick={() => void control.commit("clear")}
          >
            {t("priority.due.clear")}
          </ActionButton>
        ) : null}
        <ActionButton size="card" tone="quiet" onClick={control.cancel}>
          {t("priority.due.cancel")}
        </ActionButton>
      </div>
      <DueHint auto={task.urgency_auto} />
    </div>
  );
}
