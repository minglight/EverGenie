import type { Cycle, Difficulty, Reminder } from "@evergenie/sdk-web";
import {
  Card,
  DailyColumn,
  DailyItem,
  DailyMark,
  dailyAddClass,
  dailyCheckClass,
  EmptyState,
  Segmented,
} from "@evergenie/ui";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useState } from "react";
import { CollapsibleGroup } from "../../components/CollapsibleGroup";
import { CycleTag } from "../../components/CycleTag";
import {
  type DailyColumnItem,
  DailyColumns,
  HabitsColumn,
  useHasHabitsColumn,
} from "../../components/DailyColumns";
import { FilterEmpty } from "../../components/FilterEmpty";
import { Pill, type PillTone } from "../../components/Pill";
import { PriorityBadge } from "../../components/PriorityBadge";
import { QuickInput } from "../../components/QuickInput";
import { SearchBox } from "../../components/SearchBox";
import { SiteProblems } from "../../components/SiteNotice";
import { ItemSiteTag } from "../../components/SiteTag";
import { LoadFailed, LoadingBlock } from "../../components/StateViews";
import {
  failedSites,
  flattenParts,
  itemKey,
  type OnSite,
  useAcrossSites,
} from "../../data/acrossSites";
import { countByAgent, matchAgent, useAgentFilter } from "../../data/agentFilter";
import { useAgents } from "../../data/agents";
import { useDeferredIds } from "../../data/deferred";
import { usePublishPageCounts } from "../../data/pageCounts";
import { useShowCodes } from "../../data/queries";
import { markDone } from "../../data/reminderActions";
import { type ReminderView, remindersQuery, reminderViews } from "../../data/reminders";
import { homeSearch, type Site } from "../../data/sites";
import { type TextKey, t } from "../../i18n/zh-TW";
import { isRoutine } from "../../lib/cycle";
import {
  columnOf,
  type DailyTab,
  dailyTabOf,
  dailyTabs,
  inDailyTab,
  routineDoneToday,
  shownColumn,
} from "../../lib/daily";
import { isOverdue, reminderDue } from "../../lib/due";
import { clockText, parseIso, timeLabel } from "../../lib/format";
import { useIsDesktop } from "../../lib/media";
import { useNow } from "../../lib/now";
import { byRank, readSortMode, type SortMode, writeSortMode } from "../../lib/priority";
import { Slot } from "../../pkg/Slot";
import { ReminderMenu } from "./ReminderMenu";
import {
  groupKeyOf,
  matchesText,
  pageViewOf,
  type ReminderGroupKey,
  recentlyDone,
  reminderGroupOrder,
} from "./reminderGroups";
import { collectsPoints, difficultyOf, followText } from "./reminderText";

const viewKeys = {
  open: "reminders.view.open",
  waiting: "reminders.view.waiting",
  done: "reminders.view.done",
} as const satisfies Record<ReminderView, TextKey>;

const emptyKeys = {
  open: "reminders.empty.open",
  waiting: "reminders.empty.waiting",
  done: "reminders.empty.done",
} as const satisfies Record<ReminderView, TextKey>;

const groupKeys = {
  late: "reminders.group.late",
  today: "reminders.group.today",
  week: "reminders.group.week",
  later: "reminders.group.later",
  none: "reminders.group.none",
} as const satisfies Record<ReminderGroupKey, TextKey>;

const groupTone: Record<ReminderGroupKey, PillTone> = {
  late: "danger",
  today: "accent",
  week: "busy",
  later: "muted",
  none: "muted",
};

// 每筆記得自己在哪台（S3-7b）：好幾台的待辦合成一份。
type Row = OnSite<Reminder>;

const stamp = (iso: string | undefined) => parseIso(iso)?.getTime() ?? 0;

// dayed：這列在「哪一天」的分組標題底下（今天、逾期、這週、之後）：右邊只寫幾點，日子標題已經寫了（RMD-21）。
// 每列標難度與做完可得幾點（WEB-162、RMD-26）：只有會集點的跟進方式才標；沒寫難度的、別台回來看板不認得的都算普通，已完成的不標；
// 點數是伺服器算的（難度＋過期每滿一週 1），今天給過或舊版伺服器沒帶就只寫難度。顏色只分輕重，attention 留給「等你處理」（WEB-70）。
const difficultyTone: Record<Difficulty, PillTone> = {
  easy: "ok",
  normal: "muted",
  hard: "accent",
};

function ReminderRow({
  r,
  site,
  now,
  dayed = false,
  doneToday = false,
}: {
  r: Reminder;
  site: Site;
  now: Date;
  dayed?: boolean;
  /** 每日欄：今天做過了（綠勾、劃線留著，明天重來；DEV-180）。 */
  doneToday?: boolean;
}) {
  const client = useQueryClient();
  const { view } = useAgents(site);
  const ended = r.status === "done" || r.status === "cancelled";
  const checked = ended || doneToday;
  const owner = view(r.owner).name;
  // 簡單模式的清單列不露編號（DEV-156 U-22）；詳情頁、搜尋照舊。
  const showCode = useShowCodes();
  const meta = [showCode ? r.id : "", owner, r.follow ? followText(r.follow) : ""]
    .filter(Boolean)
    .join(" · ");
  const time = dayed ? clockText(r.at) : timeLabel(r.at, now);
  // 三欄同一個樣子（DailyItem，DEV-180）：左邊一格、內容、一行灰字（時間、標籤、編號・秘書・跟進），右邊「⋯」。
  return (
    <DailyItem
      data-done-today={doneToday || undefined}
      done={doneToday}
      className="border-b border-border last:border-b-0"
      title={r.content}
      check={
        <button
          type="button"
          aria-label={
            doneToday
              ? t("daily.doneToday.named", { content: r.content ?? "" })
              : r.content
                ? t("reminder.markDone.named", { content: r.content })
                : t("reminder.markDone")
          }
          disabled={checked}
          onClick={() => markDone(client, r, site)}
          className={dailyCheckClass}
        >
          <DailyMark done={checked} />
        </button>
      }
      meta={
        <>
          <span className="font-mono whitespace-nowrap">{time || t("reminders.row.noTime")}</span>
          <ItemSiteTag site={site} />
          {ended ? null : (
            <PriorityBadge
              tier={r.priority_tier}
              staleDays={r.stale_days}
              overdue={isOverdue(reminderDue(r), now, "reminder")}
            />
          )}
          <CycleTag r={r} />
          {ended || !collectsPoints(r) ? null : (
            <Pill
              tone={difficultyTone[difficultyOf(r)]}
              className="py-0 font-medium whitespace-nowrap"
            >
              <span className="sr-only">{t("reminder.field.difficulty")}：</span>
              <span data-testid="reminder-difficulty">{t(`difficulty.${difficultyOf(r)}`)}</span>
              {r.points ? (
                <span data-testid="reminder-points" className="ml-1">
                  <span className="sr-only">{t("reminder.points.sr")}</span>
                  {t("reminder.points", { n: r.points })}
                </span>
              ) : null}
            </Pill>
          )}
          {/* 標籤多時換行（DEV-179）：名字至少留 4rem，擠不下就整個換到下一行，不被壓成一個字。 */}
          <span className="block min-w-16 flex-1 truncate">{meta}</span>
        </>
      }
      link={(body, className) => (
        <Link
          to="/reminders/$id"
          params={{ id: r.id ?? "" }}
          search={homeSearch(site)}
          className={className}
        >
          {body}
        </Link>
      )}
      trailing={ended ? undefined : <ReminderMenu reminder={r} site={site} />}
    />
  );
}

/** 待辦排序：重要緊急＝照 priority_rank、同 rank 用 tie（時間）；時間＝只用 tie（原本的排法）。 */
function ranked<T extends { item: { priority_rank?: number } }>(
  sort: SortMode,
  rows: readonly T[],
  tie: (a: T, b: T) => number,
): T[] {
  return sort === "priority" ? byRank(rows, (r) => r.item, tie) : [...rows].sort(tie);
}

const dailyTabKeys = {
  today: "daily.tab.today",
  all: "daily.tab.all",
  later: "daily.tab.later",
} as const satisfies Record<DailyTab, TextKey>;

const dailyEmptyKeys = {
  today: "daily.tab.empty.today",
  all: "daily.tab.empty.all",
  later: "daily.tab.empty.later",
} as const satisfies Record<DailyTab, TextKey>;

/** 待辦欄列不列這筆：一次性的才列；「要你回答」例外，等主人回話的重複待辦也列（每日欄看不出在等你，DEV-180）。 */
function inTodo(r: { item: Reminder }, v: ReminderView): boolean {
  return v === "waiting" || !isRoutine(r.item);
}

interface RemindersSearch {
  view?: string;
  col?: string;
  daily?: string;
  add?: true;
}

// 主人待辦（DEV-180，主人 2026-12-17：像 Habitica 一樣「習慣｜每日｜待辦」平行三欄）：
// 頂端是套件的位置、萬用輸入框（新增）、搜尋與排序（兩欄都用）；下面三欄——
// - 習慣：習慣套件掛在 core.daily.habits 畫整欄；沒裝或停用就只有兩欄。
// - 每日：會重複的待辦，小分頁 今天要做（預設）／全部／不是今天（?daily=）；今天做過的打勾留著。
// - 待辦：一次性的，?view= 分段 未完成（依時間分組）／要你回答／已完成（DEV-107）。
// 放得下就三欄並排；手機一次一欄、頂上三顆切換鈕，?col= 記住在哪一欄（今天頁的「全部」帶過來）。
export function RemindersPage() {
  const desktop = useIsDesktop();
  const now = useNow();
  const navigate = useNavigate();
  const search = useSearch({ strict: false }) as RemindersSearch;
  const view = pageViewOf(search.view);
  const tab = dailyTabOf(search.daily);
  const hasHabits = useHasHabitsColumn(columnOf(search.col));
  const col = shownColumn(columnOf(search.col), hasHabits, "todo");
  const [query, setQuery] = useState("");
  // 欄位的「＋ 新增」：把萬用輸入框設成那一欄的重複方式（每日＝每天、待辦＝一次）。
  const [preset, setPreset] = useState<{ cycle: Cycle; nonce: number }>();
  // 排序（DEV-179）：「重要緊急」（預設：時間分組照舊，組內照 priority_rank、同 rank 照時間）或「時間」（原本的排法）。
  const [sort, setSortState] = useState<SortMode>(readSortMode("reminders"));
  const setSort = (next: SortMode) => {
    writeSortMode("reminders", next);
    setSortState(next);
  };
  const go = (patch: RemindersSearch) =>
    void navigate({
      to: "/reminders",
      search: (prev: RemindersSearch) => ({ ...prev, ...patch }) as never,
      replace: true,
    });
  // 今天頁欄頂的「＋ 新增」帶 ?add 過來：照那一欄設好輸入框（每日＝每天、其他＝一次），網址拿掉 add（重新整理不再套）。
  const adding = search.add === true;
  const addCycle: Cycle = col === "daily" ? "daily" : "once";
  // biome-ignore lint/correctness/useExhaustiveDependencies: 只在帶 ?add 進來那一下套一次；go 每次重畫都是新的
  useEffect(() => {
    if (!adding) return;
    setPreset({ cycle: addCycle, nonce: Date.now() });
    go({ add: undefined });
  }, [adding, addCycle]);
  // 每台各抓一份、合成一張清單，每列標台名（S3-7b）；三個分頁各一份，分段上的數字用。每日欄用「未完成」那份。
  const openParts = useAcrossSites((site) => remindersQuery("open", site));
  const waitingParts = useAcrossSites((site) => remindersQuery("waiting", site));
  const doneParts = useAcrossSites((site) => remindersQuery("done", site));
  const parts = view === "open" ? openParts : view === "waiting" ? waitingParts : doneParts;
  const primary = openParts[0];
  const hidden = useDeferredIds();
  const { picked } = useAgentFilter();
  const pending = useCallback((r: Row) => hidden.has(itemKey(r.site, r.item.id ?? "")), [hidden]);
  const shown = useCallback(
    (r: Row) =>
      matchAgent(picked, r.item.owner, r.site.key) &&
      matchesText(`${r.item.id ?? ""} ${r.item.content ?? ""} ${r.item.body ?? ""}`, query),
    [picked, query],
  );

  // 待辦欄：一次性的（週期的在每日欄）；「要你回答」例外，見 inTodo。
  const mine = (all: Row[], v: ReminderView) =>
    all.filter(
      (r) =>
        inTodo(r, v) &&
        !pending(r) &&
        matchAgent(picked, r.item.owner, r.site.key) &&
        (v !== "done" || recentlyDone(r.item, now)),
    );
  const items = useMemo(
    () =>
      flattenParts(parts).filter(
        (r) =>
          inTodo(r, view) &&
          !hidden.has(itemKey(r.site, r.item.id ?? "")) &&
          (view !== "done" || recentlyDone(r.item, now)),
      ),
    [parts, hidden, view, now],
  );
  const visible = useMemo(() => items.filter(shown), [items, shown]);
  const groups = useMemo(() => {
    if (view !== "open") return [];
    const by = new Map<ReminderGroupKey, Row[]>();
    for (const r of visible) {
      const key = groupKeyOf(parseIso(r.item.at), now);
      by.set(key, [...(by.get(key) ?? []), r]);
    }
    return reminderGroupOrder
      .filter((k) => by.has(k))
      .map((key) => ({
        key,
        items: ranked(sort, by.get(key) ?? [], (a, b) =>
          key === "none"
            ? stamp(b.item.created_at) - stamp(a.item.created_at)
            : stamp(a.item.at) - stamp(b.item.at),
        ),
      }));
  }, [visible, view, now, sort]);
  const flat = useMemo(
    () =>
      [...visible].sort((a, b) =>
        view === "done"
          ? stamp(b.item.closed_at) - stamp(a.item.closed_at)
          : stamp(b.item.created_at) - stamp(a.item.created_at),
      ),
    [visible, view],
  );
  const viewCounts: Record<ReminderView, number | undefined> = {
    open: openParts[0]?.data ? mine(flattenParts(openParts), "open").length : undefined,
    waiting: waitingParts[0]?.data ? mine(flattenParts(waitingParts), "waiting").length : undefined,
    done: doneParts[0]?.data ? mine(flattenParts(doneParts), "done").length : undefined,
  };

  // 每日欄：會重複的待辦，照小分頁篩；剛按做完（5 秒內可以復原）的跟今天做過的一樣打勾留著。
  const routines = useMemo(
    () => flattenParts(openParts).filter((r) => isRoutine(r.item)),
    [openParts],
  );
  const doneNow = useCallback(
    (r: Row) => pending(r) || routineDoneToday(r.item, now),
    [pending, now],
  );
  const dailyRows = useMemo(() => {
    const rows = routines.filter((r) => shown(r) && (pending(r) || inDailyTab(r.item, tab, now)));
    const byTime = (a: Row, b: Row) => stamp(a.item.at) - stamp(b.item.at);
    // 今天要做：還沒做的在上面、做完的沉到下面。
    return [
      ...ranked(
        sort,
        rows.filter((r) => !doneNow(r)),
        byTime,
      ),
      ...rows.filter(doneNow),
    ];
  }, [routines, shown, pending, tab, now, sort, doneNow]);
  const todayRoutines = routines.filter(
    (r) =>
      matchAgent(picked, r.item.owner, r.site.key) &&
      (pending(r) || inDailyTab(r.item, "today", now)),
  );
  const todayDone = todayRoutines.filter(doneNow).length;

  // 徽章＝這位的未完成筆數（兩欄合起來）；「全部」下面是總筆數（不受篩選影響）。
  const all = useMemo(
    () => flattenParts(openParts).filter((r) => !hidden.has(itemKey(r.site, r.item.id ?? ""))),
    [openParts, hidden],
  );
  const counts = useMemo(() => {
    const out: Record<string, number> = {};
    for (const p of openParts) {
      const here = all.filter((r) => r.site.key === p.site.key).map((r) => r.item);
      Object.assign(
        out,
        countByAgent(here, (r) => r.owner, p.site.key),
      );
    }
    return out;
  }, [openParts, all]);
  const loaded = primary?.data !== undefined;
  usePublishPageCounts(loaded ? { counts, total: all.length } : null);

  const renderRow = (r: Row, dayed: boolean, doneToday = false) => (
    <ReminderRow
      key={itemKey(r.site, r.item.id ?? "")}
      r={r.item}
      site={r.site}
      now={now}
      dayed={dayed}
      doneToday={doneToday}
    />
  );
  const addButton = (cycle: Cycle, label: string) => (
    <button
      type="button"
      aria-label={label}
      onClick={() => setPreset({ cycle, nonce: Date.now() })}
      className={dailyAddClass}
    >
      {t("daily.add")}
    </button>
  );

  const dailyColumn = (
    <DailyColumn
      variant="page"
      data-testid="reminders-col-daily"
      title={t("daily.col.daily")}
      count={t("daily.count.today", { done: todayDone, all: todayRoutines.length })}
      action={addButton("daily", t("daily.add.daily"))}
      hint={t("daily.hint.daily")}
    >
      <Segmented
        options={dailyTabs.map((v) => ({ value: v, label: t(dailyTabKeys[v]) }))}
        value={tab}
        onChange={(next) => go({ daily: next === "today" ? undefined : next })}
        ariaLabel={t("daily.tabs")}
        compact={desktop}
      />
      {dailyRows.length > 0 ? (
        <Card className="overflow-hidden">
          <ul className="m-0 list-none p-0">
            {dailyRows.map((r) => renderRow(r, false, doneNow(r)))}
          </ul>
        </Card>
      ) : query.trim() ? (
        <EmptyState title={t("reminders.search.empty", { q: query.trim() })} />
      ) : (
        // 秘書篩選之後是 0 也用這句（「誰在這裡沒有東西」只在待辦欄說一次，不重複兩個）。
        <EmptyState title={t(dailyEmptyKeys[tab])} hint={t("daily.tab.empty.hint")} />
      )}
    </DailyColumn>
  );

  const todoColumn = (
    <DailyColumn
      variant="page"
      data-testid="reminders-col-todo"
      title={t("daily.col.todo")}
      count={viewCounts[view]}
      action={addButton("once", t("daily.add.todo"))}
      hint={t("daily.hint.todo")}
    >
      <Segmented
        options={reminderViews.map((v) => ({
          value: v,
          label: t(viewKeys[v]),
          count: viewCounts[v],
        }))}
        value={view}
        onChange={(next) => go({ view: next === "open" ? undefined : next })}
        ariaLabel={t("reminders.views")}
        compact={desktop}
      />
      {query.trim() && visible.length === 0 ? (
        <EmptyState title={t("reminders.search.empty", { q: query.trim() })} />
      ) : picked.length > 0 && visible.length === 0 ? (
        <FilterEmpty />
      ) : items.length === 0 ? (
        <EmptyState title={t(emptyKeys[view])} hint={t("reminders.empty.hint")} />
      ) : view === "open" ? (
        <div className="flex flex-col gap-3">
          {groups.map((g) => (
            <CollapsibleGroup
              key={g.key}
              testId={`reminders-group-${g.key}`}
              title={t(groupKeys[g.key])}
              count={g.items.length}
              tone={groupTone[g.key]}
            >
              <ul className="m-0 list-none p-0">
                {g.items.map((r) => renderRow(r, g.key === "today"))}
              </ul>
            </CollapsibleGroup>
          ))}
        </div>
      ) : (
        <Card className="overflow-hidden">
          <ul className="m-0 list-none p-0">{flat.map((r) => renderRow(r, false))}</ul>
        </Card>
      )}
    </DailyColumn>
  );

  const columns: DailyColumnItem[] = [];
  if (hasHabits)
    columns.push({
      key: "habits",
      node: (
        <HabitsColumn
          variant="page"
          showAgent={
            picked.length > 0 ? (agent: string) => matchAgent(picked, agent, "") : undefined
          }
        />
      ),
    });
  columns.push(
    { key: "daily", node: dailyColumn, badge: `${todayDone}/${todayRoutines.length}` },
    { key: "todo", node: todoColumn, badge: viewCounts.open?.toString() },
  );

  return (
    <div className="mx-auto flex max-w-[1280px] flex-col gap-4 px-4 pt-3 pb-7">
      {desktop ? (
        <h1 className="pt-6 text-2xl font-bold tracking-[-0.01em]">{t("page.reminders")}</h1>
      ) : null}
      <Slot id="core.reminders.top" />
      <div className="flex flex-col gap-4 lg:grid lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)] lg:items-start">
        <QuickInput
          variant="reminders"
          preset={preset}
          onTodoCreated={(_at, cycle) => {
            // 新的待辦切到看得到它的那一欄、那一個分段（一次性的在「未完成」、重複的在每日欄）。
            if (cycle === "once")
              go({ col: col === "todo" ? search.col : "todo", view: undefined });
            else go({ col: col === "daily" ? search.col : "daily" });
          }}
        />
        <div className="flex flex-col gap-3">
          <SearchBox
            value={query}
            onChange={setQuery}
            placeholder={t("reminders.search.placeholder")}
            label={t("reminders.search")}
          />
          <div className="flex items-center gap-2">
            <span className="text-[13px] text-muted">{t("priority.sort")}</span>
            <Segmented
              options={(["priority", "time"] as const).map((v) => ({
                value: v,
                label: t(v === "priority" ? "priority.sort.priority" : "priority.sort.time"),
              }))}
              value={sort}
              onChange={setSort}
              ariaLabel={t("priority.sort")}
              compact={desktop}
              className="w-auto"
            />
          </div>
        </div>
      </div>
      <SiteProblems what={t("page.reminders")} failed={failedSites([...openParts, ...parts])} />
      {!loaded ? (
        primary?.isError ? (
          <LoadFailed what={t("page.reminders")} onRetry={() => primary.refetch()} />
        ) : (
          <LoadingBlock />
        )
      ) : (
        <DailyColumns
          columns={columns}
          value={col}
          onChange={(next) => go({ col: next })}
          className="pt-2"
        />
      )}
    </div>
  );
}
