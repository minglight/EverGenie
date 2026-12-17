import {
  Card,
  DailyColumn,
  DailyItem,
  DailyMark,
  dailyCheckClass,
  LoadFailed,
  Spinner,
} from "@evergenie/ui";
import { useEffect, useReducer, useState } from "react";
import {
  columnCount,
  columnHabits,
  columnState,
  dateStr,
  type Habit,
  type HabitStatus,
  habitBox,
  habitMeta,
  statusId,
} from "./lib/habits";
import { NewHabit, reloadAfterCheckin, useLoad, usePendingStatus } from "./lib/parts";
import {
  checkin,
  loadAgentNames,
  loadHabits,
  loadStatuses,
  reasonOf,
  undoCheckin,
} from "./lib/store";

// 「習慣｜每日｜待辦」三欄的習慣欄（slot core.daily.habits，DEV-180）：今天頁的「今天的日常」與待辦頁都畫這一欄。
// 主人 2026-12-17 要 Habitica 式平行三欄：列出全部進行中的習慣，每列一格今天打卡（再按撤銷）、一行小字；
// HAB-15 的「今天只有一件事」卡退休。不念不催照舊：沒做的不標紅、不提醒，只是一格空的。
// 三欄要像同一套東西（主人 2026-12-17）：列用看板給的 DailyItem（左邊一格打卡、名字、一行灰字，點本體進詳情），
// 「＋ 新增」在欄頂右邊、跟每日與待辦同一個位置；習慣頁的大卡片不搬進來。
// 看板給的 props：variant（home＝今天頁，白卡、欄底連到待辦頁的習慣欄；page＝待辦頁，多一行說明）、
// showAgent（秘書篩選選了人時才有：這個職位 id 的習慣要不要列）。
interface Props {
  variant?: "home" | "page";
  showAgent?: (agent: string) => boolean;
}

const HINT = "沒有截止日，打卡累積，連續幾週拿點數";

export default function Daily({ variant = "home", showAgent }: Props) {
  const habits = useLoad(loadHabits);
  const statuses = useLoad(loadStatuses);
  const names = useLoad(loadAgentNames);
  const state = columnState([habits, statuses]);
  // 手機從背景回來不會重新載入：回到前景重畫一次，過了午夜「今天」才會換日。
  const [, wake] = useReducer((n: number) => n + 1, 0);
  useEffect(() => {
    const onShow = () => {
      if (document.visibilityState === "visible") wake();
    };
    document.addEventListener("visibilitychange", onShow);
    return () => document.removeEventListener("visibilitychange", onShow);
  }, []);
  const today = dateStr(new Date());
  const list = columnHabits(habits.data ?? [], showAgent);
  const count = columnCount(list, statuses.data ?? {}, today);
  const page = variant === "page";

  const body =
    state === "error" ? (
      // 讀不到：一行白話提示＋「再試一次」；按了先回到載入中再重讀（HAB-12）。
      <LoadFailed
        what="習慣"
        onRetry={() => {
          habits.reload();
          statuses.reload();
        }}
        variant="inline"
        className={page ? "rounded-[18px] border border-border bg-surface p-4" : "p-4"}
      />
    ) : state === "loading" ? (
      <div className="flex justify-center p-4">
        <Spinner label="載入中" />
      </div>
    ) : list.length === 0 ? (
      <div
        data-testid="habits-daily-empty"
        className={
          page
            ? "flex flex-col items-start gap-2 rounded-[18px] border border-dashed border-border-strong p-4"
            : "flex flex-col items-start gap-1 px-4 py-3"
        }
      >
        <p className="m-0 text-sm text-muted">
          {showAgent ? "選的秘書還沒跟你約習慣" : "還沒有約定習慣，從一件很小的事開始就好。"}
        </p>
        <NewHabit names={names.data} look="link" />
      </div>
    ) : (
      <ul className="m-0 flex list-none flex-col p-0">
        {list.map((h) => (
          <HabitRow
            key={h.id}
            habit={h}
            status={statuses.data?.[statusId(h.id)]}
            today={today}
            onChanged={() => {
              statuses.reload();
              reloadAfterCheckin(statuses.reload);
            }}
          />
        ))}
      </ul>
    );

  const countText =
    state === "ready" && list.length > 0 ? `今天 ${count.done} / ${count.all}` : undefined;
  return (
    <DailyColumn
      data-testid="habits-daily"
      variant={page ? "page" : "card"}
      title="習慣"
      count={countText}
      hint={page ? HINT : undefined}
      action={<NewHabit names={names.data} look="link" label="＋ 新增" ariaLabel="約一個新習慣" />}
      footer={
        page ? undefined : (
          <a
            href="/reminders?col=habits"
            aria-label="看全部習慣"
            className="inline-flex min-h-11 items-center px-2 text-[13px] font-medium text-accent no-underline outline-none focus-visible:outline-2 focus-visible:outline-focus"
          >
            全部
          </a>
        )
      }
    >
      {page && state === "ready" && list.length > 0 ? (
        <Card className="overflow-hidden">{body}</Card>
      ) : (
        body
      )}
      {page && list.length > 0 ? (
        <a
          href="/p/habits/list"
          data-testid="habits-daily-manage"
          className="inline-flex min-h-11 items-center self-end px-2 text-[13px] font-medium text-accent no-underline outline-none focus-visible:outline-2 focus-visible:outline-focus"
        >
          看進度與點數
        </a>
      ) : null}
    </DailyColumn>
  );
}

// 一列：今天那一格（打卡，再按撤銷）、名字、一行小字，點本體進詳情；樣子跟每日、待辦欄的列一樣。
function HabitRow({
  habit,
  status: real,
  today,
  onChanged,
}: {
  habit: Habit;
  status: HabitStatus | undefined;
  today: string;
  onChanged: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const { status, mark } = usePendingStatus(habit, real, today);
  const box = habitBox(habit, status, today);
  const checked = box === "done" || box === "locked";
  const toggle = async () => {
    setBusy(true);
    setError("");
    try {
      if (box === "done") {
        await undoCheckin(habit.id, today);
        mark({ kind: "undo" });
      } else {
        await checkin(habit.id, today);
        mark({ kind: "checkin" });
      }
      onChanged();
    } catch (e) {
      setError(reasonOf(e));
    } finally {
      setBusy(false);
    }
  };
  const square = <DailyMark done={checked} />;
  return (
    <DailyItem
      data-testid="habit-row"
      data-habit={habit.id}
      data-done={checked || undefined}
      done={checked}
      className="border-b border-border last:border-b-0"
      title={habit.name}
      meta={<span data-testid="habit-meta">{habitMeta(habit, status)}</span>}
      check={
        box === "subs" ? (
          // 有子項目：一項一項勾在習慣頁。
          <a
            href="/p/habits/list"
            data-testid="habit-box"
            aria-label={`到習慣頁勾「${habit.name}」的項目`}
            className={dailyCheckClass}
          >
            {square}
          </a>
        ) : (
          <button
            type="button"
            data-testid="habit-box"
            aria-pressed={checked}
            disabled={busy || box === "locked"}
            // 名稱固定、打過沒打過看 aria-pressed（讀屏不唸兩次）；自動來源算到的停用、名稱寫清楚為什麼按不了。
            aria-label={box === "locked" ? `今天算到了：${habit.name}` : `今天打卡：${habit.name}`}
            onClick={() => void toggle()}
            className={dailyCheckClass}
          >
            {square}
          </button>
        )
      }
      link={(body, className) => (
        <a href={`/p/habits/detail?id=${habit.id}`} className={className}>
          {body}
        </a>
      )}
      below={
        error ? (
          <p role="alert" className="m-0 pb-1 pl-12 text-sm text-danger">
            {error}
          </p>
        ) : null
      }
    />
  );
}
