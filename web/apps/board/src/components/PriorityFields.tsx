import type { PriorityLevel } from "@evergenie/sdk-web";
import { Segmented, type SegmentedOption } from "@evergenie/ui";
import { useId, useState } from "react";
import { t } from "../i18n/zh-TW";
import {
  type DueChoice,
  type DueDraft,
  type DueShown,
  dueChoices,
  dueDraftDate,
  dueShown,
  pickDue,
} from "../lib/due";
import { levelKeys } from "../lib/priority";
import { editInputClass } from "./EditForm";

// 設重要、「什麼時候要好？」的控制項（DEV-179）：任務單詳情（含看板右邊的面板）、新增任務（重要在輸入框下面、期限在「更多選項」）、
// 任務單與待辦的「編輯」表單、待辦詳情共用。值怎麼送由呼叫端決定（表單收進草稿、詳情頁直接存）。
// 緊急不讓主人選高中低（主人 2026-12-17）：用期限四個按鈕，伺服器照到期時間自動算；手動的高中低留在 CLI 與 API。

/** 「重要」高／中／低（FEN-17 分段按鈕）；再按一次同一個＝取消、回到沒設。下面一行灰字是規則。 */
export function ImportanceField({
  value,
  onChange,
  auto = false,
  disabled = false,
  inline = false,
}: {
  /** 一行版：名稱跟按鈕同一行、不寫規則（新增任務的輸入框下面，DEV-183）。 */
  inline?: boolean;
  /** 存檔的值；空字串＝沒設。 */
  value: PriorityLevel | "";
  onChange: (next: PriorityLevel | "") => void;
  /** 伺服器說「沒設，但掛在這一期的目標底下，自動算重要」（importance_auto）。 */
  auto?: boolean;
  disabled?: boolean;
}) {
  return (
    <div className={inline ? "flex items-center gap-2.5" : "flex flex-col gap-1.5"}>
      <span className={inline ? "shrink-0 text-[13px] text-muted" : "text-[13px] font-semibold"}>
        {t("priority.importance")}
      </span>
      <Segmented<PriorityLevel | "">
        ariaLabel={t("priority.importance")}
        className={inline ? "w-full max-w-60" : undefined}
        value={value}
        onChange={(next) => {
          if (disabled) return;
          onChange(next === value ? "" : next);
        }}
        options={levelKeys.map<SegmentedOption<PriorityLevel | "">>((k) => ({
          value: k,
          label: t(`priority.level.${k}`),
        }))}
      />
      {inline ? null : (
        <p className="text-xs leading-snug text-muted">
          {auto && value === "" ? (
            <span data-testid="importance-auto" className="block font-medium text-accent">
              {t("priority.importance.auto")}
            </span>
          ) : null}
          {t("priority.importance.rule")}
        </p>
      )}
    </div>
  );
}

/** 期限的四個按鈕（今天／這週內／這個月內／不急）；亮哪一顆由呼叫端照現有到期時間反推（lib/due.ts 的 dueShown）。 */
export function DueButtons({
  shown,
  onPick,
  disabled = false,
}: {
  shown: DueShown;
  onPick: (choice: DueChoice) => void;
  disabled?: boolean;
}) {
  const on = shown && shown !== "date" ? shown : "";
  return (
    <Segmented<DueChoice | "">
      ariaLabel={t("priority.due")}
      value={on}
      onChange={(next) => {
        if (!disabled && next) onPick(next);
      }}
      options={dueChoices.map<SegmentedOption<DueChoice | "">>((k) => ({
        value: k,
        label: t(`priority.due.${k}`),
      }))}
    />
  );
}

/** 期限下面的灰字：規則一行；伺服器說「快到期，自動算緊急」（urgency_auto）時多一行。 */
export function DueHint({
  auto = false,
  keepsTime = false,
  cycle = false,
}: {
  auto?: boolean;
  keepsTime?: boolean;
  /** 會重複的待辦：按鈕只改緊急（DEV-179）。 */
  cycle?: boolean;
}) {
  return (
    <p className="text-xs leading-snug text-muted">
      {auto ? (
        <span data-testid="urgency-auto" className="block font-medium text-danger">
          {t("priority.due.auto")}
        </span>
      ) : null}
      {cycle ? (
        <span className="block">{t("priority.due.cycle")}</span>
      ) : keepsTime ? (
        <span className="block">{t("priority.due.keepsTime")}</span>
      ) : null}
      {t("priority.due.rule")}
    </p>
  );
}

/** 任務單「指定日期」：日期＋選填的幾點（沒填＝當天結束）。 */
export function DueDateInputs({
  date,
  time,
  onDate,
  onTime,
}: {
  date: string;
  time: string;
  onDate: (v: string) => void;
  onTime: (v: string) => void;
}) {
  const dateId = useId();
  const timeId = useId();
  return (
    <div className="flex flex-wrap gap-2">
      <label htmlFor={dateId} className="flex min-w-[9.5rem] flex-1 flex-col gap-1">
        <span className="text-xs text-muted">{t("priority.due.date")}</span>
        <input
          id={dateId}
          type="date"
          value={date}
          onChange={(e) => onDate(e.target.value)}
          className={editInputClass}
        />
      </label>
      <label htmlFor={timeId} className="flex min-w-[7.5rem] flex-1 flex-col gap-1">
        <span className="text-xs text-muted">{t("priority.due.time")}</span>
        <input
          id={timeId}
          type="time"
          value={time}
          disabled={date === ""}
          onChange={(e) => onTime(e.target.value)}
          className={editInputClass}
        />
      </label>
    </div>
  );
}

/**
 * 任務單表單的「什麼時候要好？」：四個按鈕，另有「指定日期」（日期＋選填的幾點，可清掉）。
 * 新增任務的「更多選項」與「編輯」表單用；值收在草稿，送出時才換成 due_at、urgency（lib/editPatch.ts）。
 */
export function TaskDueField({
  value,
  onChange,
  now,
  auto = false,
  error,
}: {
  value: DueDraft;
  onChange: (next: DueDraft) => void;
  now: Date;
  /** 伺服器說「快到期，自動算緊急」（urgency_auto）。 */
  auto?: boolean;
  /** 伺服器回的 due_at 欄位錯誤。 */
  error?: string;
}) {
  const shown = dueShown(dueDraftDate(value), value.urgency, now);
  const [picking, setPicking] = useState(shown === "date");
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-[13px] font-semibold">{t("priority.due")}</span>
      <DueButtons
        shown={shown}
        onPick={(choice) => {
          setPicking(false);
          onChange(pickDue(choice, now));
        }}
      />
      {picking || shown === "date" ? (
        <div className="flex flex-col gap-1.5">
          <DueDateInputs
            date={value.date}
            time={value.time}
            onDate={(date) =>
              onChange({ date, time: date ? value.time : "", urgency: date ? "" : value.urgency })
            }
            onTime={(time) => onChange({ ...value, time })}
          />
          {value.date ? (
            <button
              type="button"
              onClick={() => {
                setPicking(false);
                onChange({ date: "", time: "", urgency: value.urgency === "low" ? "low" : "" });
              }}
              className="flex min-h-11 items-center self-start rounded-lg px-1 text-sm font-semibold text-accent hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              {t("priority.due.clear")}
            </button>
          ) : null}
        </div>
      ) : (
        <button
          type="button"
          data-testid="due-pick-date"
          onClick={() => setPicking(true)}
          className="flex min-h-11 items-center self-start rounded-lg px-1 text-sm font-semibold text-accent hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
        >
          {t("priority.due.pick")}
        </button>
      )}
      {error ? (
        <p role="alert" className="text-xs text-danger">
          {error}
        </p>
      ) : null}
      <DueHint auto={auto} />
    </div>
  );
}
