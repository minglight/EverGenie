import {
  cn,
  DailyColumn,
  DailyItem,
  DailyMark,
  dailyAddClass,
  dailyCheckClass,
} from "@evergenie/ui";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import {
  type DailyColumnItem,
  DailyColumns,
  HabitsColumn,
  useHasHabitsColumn,
} from "../../components/DailyColumns";
import { PriorityBadge } from "../../components/PriorityBadge";
import { SiteRefTag } from "../../components/SiteTag";
import { flattenParts, itemKey, useAcrossSites } from "../../data/acrossSites";
import { matchAgent } from "../../data/agentFilter";
import { useDeferredIds } from "../../data/deferred";
import { markDone } from "../../data/reminderActions";
import { remindersQuery } from "../../data/reminders";
import { canLinkDetail } from "../../data/siteLinks";
import { homeSearch } from "../../data/sites";
import { t } from "../../i18n/zh-TW";
import { cycleText, isRoutine } from "../../lib/cycle";
import {
  type DailyColumnKey,
  readTodayColumn,
  shownColumn,
  splitDaily,
  todayDefaultColumn,
  writeTodayColumn,
} from "../../lib/daily";
import { isOverdue, reminderDue } from "../../lib/due";
import { clockText, parseIso, timeLabel } from "../../lib/format";
import { type SitedReminder, useSiteViews } from "./merged";
import { SectionHeading } from "./Sections";

const followKeys = {
  none: "follow.none",
  remind: "follow.remind",
  confirm: "follow.confirm",
  check: "follow.check",
  discuss: "follow.discuss",
} as const;

// 今天頁的「今天的日常」（DEV-180，主人 2026-12-17：像 Habitica 一樣「習慣｜每日｜待辦」平行三欄）：
// - 習慣：習慣套件掛在 core.daily.habits 畫整欄；沒裝或停用就只有兩欄。
// - 每日：會重複的待辦，今天該做（含過期）的，加上今天已經做完的（打勾、劃線留著，做完明天重來；
//   「今天做完」是伺服器照家的時區算的 done_today，RMD-28）。
// - 待辦：一次性的，今天與過期的；做完就不見。
// 打勾用跟待辦頁同一個「做了」（5 秒內可以復原）。放得下就三欄並排，放不下（手機、桌機右欄窄）一次一欄、上面三顆切換鈕，記住上次看哪欄。
// `reminders` 是總覽給的今天的待辦（已經照秘書篩選過）；今天做完的每日從「未完成」清單找（伺服器做完就把時間推到下一次）。
// 三欄長得一樣（主人 2026-12-17「要像同一套東西」）：欄頂右邊「＋ 新增」、每列左邊一格、標題、一行灰字，點本體進詳情。
// 每日、待辦的「＋ 新增」：到待辦頁那一欄、萬用輸入框先設好每天或一次（/reminders?col=&add=；今天頁的輸入框不收重複方式）。
export function TodayDaily({
  reminders,
  picked,
  now,
  className,
}: {
  reminders: SitedReminder[];
  picked: readonly string[];
  now: Date;
  className?: string;
}) {
  const hidden = useDeferredIds();
  const viewOf = useSiteViews();
  const openParts = useAcrossSites((site) => remindersQuery("open", site));
  const pending = (r: SitedReminder) => hidden.has(r.key);
  const { todo: dailyTodo, done: dailyDone } = useMemo(() => {
    const open: SitedReminder[] = flattenParts(openParts)
      .filter((r) => isRoutine(r.item) && matchAgent(picked, r.item.owner, r.site.key))
      .map((r) => ({ site: r.site, key: itemKey(r.site, r.item.id ?? ""), reminder: r.item }));
    return splitDaily(
      reminders.filter((r) => isRoutine(r.reminder)),
      open,
      (r) => r.key,
      (r) => hidden.has(r.key),
      // 今天做完是伺服器照家的時區算的（RMD-28）：補做昨天漏的、下一次還在今天的不算，照樣列在要做。
      (r) => !!r.reminder.done_today,
    );
  }, [openParts, reminders, picked, hidden]);
  const todos = reminders.filter((r) => !isRoutine(r.reminder) && !pending(r));
  const dailyAll = dailyTodo.length + dailyDone.length;

  const [want, setWant] = useState<DailyColumnKey | undefined>(readTodayColumn);
  const hasHabits = useHasHabitsColumn(want);
  const col = shownColumn(want, hasHabits, todayDefaultColumn(dailyTodo.length, todos.length));
  const choose = (next: DailyColumnKey) => {
    writeTodayColumn(next);
    setWant(next);
  };
  // 秘書篩選選了人：習慣也只列她們約的（套件拿這個判斷，核心不知道習慣怎麼算）。
  const showAgent =
    picked.length > 0 ? (agent: string) => matchAgent(picked, agent, "") : undefined;

  const columns: DailyColumnItem[] = [];
  if (hasHabits)
    columns.push({
      key: "habits",
      node: <HabitsColumn variant="home" showAgent={showAgent} />,
    });
  columns.push(
    {
      key: "daily",
      badge: `${dailyDone.length}/${dailyAll}`,
      node: (
        <DailyColumn
          data-testid="today-daily"
          title={t("daily.col.daily")}
          count={t("daily.count.today", { done: dailyDone.length, all: dailyAll })}
          action={<AddLink col="daily" label={t("daily.add.daily")} />}
          footer={<AllLink col="daily" label={t("daily.all.daily")} />}
        >
          {dailyAll === 0 ? (
            <p className="m-0 px-4 py-3 text-sm text-muted">{t("daily.empty.daily")}</p>
          ) : (
            <ul className="m-0 list-none divide-y divide-border p-0">
              {dailyTodo.map((r) => (
                <TodayRow key={r.key} row={r} done={false} now={now} viewOf={viewOf} />
              ))}
              {dailyDone.map((r) => (
                <TodayRow key={r.key} row={r} done now={now} viewOf={viewOf} />
              ))}
            </ul>
          )}
        </DailyColumn>
      ),
    },
    {
      key: "todo",
      badge: String(todos.length),
      node: (
        <DailyColumn
          data-testid="today-todo"
          title={t("daily.col.todo")}
          count={t("daily.count.todo", { n: todos.length })}
          action={<AddLink col="todo" label={t("daily.add.todo")} />}
          footer={<AllLink col="todo" label={t("daily.all.todo")} />}
        >
          {todos.length === 0 ? (
            <p className="m-0 px-4 py-3 text-sm text-muted">{t("daily.empty.todo")}</p>
          ) : (
            <ul className="m-0 list-none divide-y divide-border p-0">
              {todos.map((r) => (
                <TodayRow key={r.key} row={r} done={false} now={now} viewOf={viewOf} />
              ))}
            </ul>
          )}
        </DailyColumn>
      ),
    },
  );

  return (
    <section
      data-testid="today-daily-section"
      aria-label={t("daily.title")}
      className={cn("flex flex-col gap-2.5", className)}
    >
      <SectionHeading
        title={t("daily.title")}
        action={
          <Link
            to="/reminders"
            className="flex h-11 items-center text-sm font-medium text-accent focus-visible:outline-2 focus-visible:outline-focus"
          >
            {t("daily.all")}
          </Link>
        }
      />
      <DailyColumns columns={columns} value={col} onChange={choose} />
    </section>
  );
}

function AddLink({ col, label }: { col: "daily" | "todo"; label: string }) {
  return (
    <Link to="/reminders" search={{ col, add: true }} aria-label={label} className={dailyAddClass}>
      {t("daily.add")}
    </Link>
  );
}

function AllLink({ col, label }: { col: DailyColumnKey; label: string }) {
  return (
    <Link
      to="/reminders"
      search={{ col }}
      aria-label={label}
      className="flex h-11 items-center px-2 text-[13px] font-medium text-accent focus-visible:outline-2 focus-visible:outline-focus"
    >
      {t("daily.all")}
    </Link>
  );
}

// 一列（DailyItem，三欄同一個樣子）：左邊一格（做了）、內容、一行灰字（時間、重要緊急、負責的秘書 · 跟進方式、台名）。
// 今天做完的每日：綠勾、劃線，那一格不能再按（明天重來），灰字寫多久一次與負責的秘書。
function TodayRow({
  row,
  done,
  now,
  viewOf,
}: {
  row: SitedReminder;
  done: boolean;
  now: Date;
  viewOf: ReturnType<typeof useSiteViews>;
}) {
  const client = useQueryClient();
  const { site, reminder: r } = row;
  // 秘書的名字照那一台的名冊（兩台的職位 id 會撞，DEV-180 前的「今天的待辦」也是這樣寫）。
  const owner = r.owner ? viewOf(site, r.owner).name : "";
  const follow = r.follow ? t(followKeys[r.follow]) : "";
  const who = [owner, follow].filter(Boolean).join(" · ");
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  // 前幾天就到期還沒做的（RMD-18）：寫日期、標紅；今天的只寫時間。
  const at = parseIso(r.at);
  const overdue = !done && at !== null && at.getTime() < startOfToday;
  const time = done
    ? cycleText(r)
    : (overdue ? timeLabel(r.at, now) : clockText(r.at)) || t("today.todo.noTime");
  const meta = (
    <>
      <span
        data-overdue={overdue || undefined}
        className={cn("whitespace-nowrap", overdue ? "text-danger" : "text-muted")}
      >
        {time}
      </span>
      {done ? (
        owner ? (
          <span className="truncate">{owner}</span>
        ) : null
      ) : (
        <>
          <PriorityBadge
            tier={r.priority_tier}
            staleDays={r.stale_days}
            overdue={isOverdue(reminderDue(r), now, "reminder")}
          />
          {who ? <span className="truncate">{who}</span> : null}
          <SiteRefTag site={site} />
        </>
      )}
    </>
  );
  return (
    <DailyItem
      data-done={done || undefined}
      done={done}
      title={r.content}
      meta={meta}
      check={
        // 那一格就是「做完」：跟待辦頁同一個動作（可以復原的提示）。今天做完的不能再按。
        <button
          type="button"
          disabled={done}
          aria-label={
            done
              ? t("daily.doneToday.named", { content: r.content ?? "" })
              : r.content
                ? t("reminder.markDone.named", { content: r.content })
                : t("reminder.markDone")
          }
          onClick={() => markDone(client, r, site)}
          className={dailyCheckClass}
        >
          <DailyMark done={done} />
        </button>
      }
      link={
        // 別台的待辦詳情頁還不認 ?home（S3-7b 前）：只顯示、不連，免得打開這台同編號的那筆。
        canLinkDetail(site, "/reminders/$id")
          ? (body, className) => (
              <Link
                to="/reminders/$id"
                params={{ id: r.id ?? "" }}
                search={homeSearch(site)}
                className={className}
              >
                {body}
              </Link>
            )
          : undefined
      }
    />
  );
}
