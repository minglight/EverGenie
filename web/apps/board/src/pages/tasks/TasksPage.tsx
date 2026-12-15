import type { Task } from "@evergenie/sdk-web";
import { Card, cn, EmptyState, Segmented } from "@evergenie/ui";
import { Link, useNavigate, useRouter, useSearch } from "@tanstack/react-router";
import { Target } from "lucide-react";
import { useMemo, useState } from "react";
import { FilterEmpty } from "../../components/FilterEmpty";
import { NewTask } from "../../components/NewTask";
import { Pill } from "../../components/Pill";
import { RowCode } from "../../components/RowCode";
import { SearchBox } from "../../components/SearchBox";
import { SiteProblems } from "../../components/SiteNotice";
import { ItemSiteTag } from "../../components/SiteTag";
import { LoadFailed, LoadingBlock } from "../../components/StateViews";
import { TasksSection } from "../../components/TasksSection";
import {
  failedSites,
  flattenParts,
  itemKey,
  type OnSite,
  useAcrossSites,
} from "../../data/acrossSites";
import { countByAgent, matchAgent, useAgentFilter } from "../../data/agentFilter";
import { useSiteAgents } from "../../data/agents";
import { flushDeferred } from "../../data/deferred";
import { usePublishPageCounts } from "../../data/pageCounts";
import { goalsListQuery, openStatuses, type TaskRow, tasksQuery } from "../../data/queries";
import { homeSearch, type Site } from "../../data/sites";
import { type TextKey, t } from "../../i18n/zh-TW";
import { relativeAgo, waitedFor } from "../../lib/format";
import { HIT_44 } from "../../lib/hit";
import { useIsDesktop } from "../../lib/media";
import { useNow } from "../../lib/now";
import { statusText, statusTone } from "../../lib/taskText";
import { TaskBoard } from "./TaskBoard";
import { type TaskChatSlot, TaskPeek } from "./TaskPeek";
import { awaitingClose, readTaskLayout, type TaskLayout, writeTaskLayout } from "./taskBoardRules";
import { type PeekSearch, type PeekTab, peekSearch, withoutPeek } from "./taskPeekSearch";
import {
  compareClosed,
  compareOpen,
  inStatuses,
  matchesQuery,
  type OpenStatus,
  parseStatuses,
  type TaskPageView,
  taskPageViews,
  toggleStatus,
} from "./taskViews";
import { filteredViewCount } from "./viewCounts";

const viewKeys = {
  open: "tasks.view.open",
  closed: "tasks.view.closed",
} as const satisfies Record<TaskPageView, TextKey>;

const emptyKeys = {
  open: "tasks.empty.open",
  closed: "tasks.empty.closed",
} as const satisfies Record<TaskPageView, TextKey>;

// 狀態標籤（篩選列與每一列左邊的小標籤共用）。
const statusLabel = {
  waiting_user: "tasks.view.waiting",
  doing: "tasks.view.active",
  waiting_external: "tasks.view.external",
  idea: "tasks.view.idea",
} as const satisfies Record<OpenStatus, TextKey>;

const pillButton =
  "flex min-h-11 items-center rounded-full bg-surface px-4 text-sm font-medium text-accent focus-visible:outline-2 focus-visible:outline-focus";

// 任務單（頁內分頁「任務單｜Goal｜排程」的第一個）：?view= 分頁 未結（預設）／已結束；未結上面一排狀態標籤可複選（?status=）；
// 再上面一個搜尋框（DEV-107；作者 2026-11-03 18:22 把六個分頁收成兩個＋標籤）。
// 桌機預設是看板（DEV-174，WEB-195：一種狀態一欄、拖卡片改狀態），搜尋框右邊「清單｜看板」切換；上面這些是清單的樣子。
// 看板點卡片從右邊滑出詳情面板（?peek=，TaskPeek）；面板「討論」分頁的聊天畫面由 router 交進來（chat，FEN-27）。
export function TasksPage({ chat }: { chat?: TaskChatSlot } = {}) {
  const desktop = useIsDesktop();
  const now = useNow();
  const navigate = useNavigate();
  const router = useRouter();
  const search = useSearch({ strict: false }) as {
    view?: "closed";
    status?: string;
    new?: boolean;
    layout?: TaskLayout;
  } & PeekSearch;
  // 桌機可以切成看板（DEV-174、WEB-195）：網址 ?layout= 優先；網址帶了清單的篩選（?view=closed、?status=，
  // 例：舊網址 ?view=waiting、書籤）就開清單，篩選才看得到；都沒帶看上次選的。手機一律清單。
  const listLink = search.view === "closed" || !!search.status;
  const board =
    desktop &&
    (search.layout ? search.layout === "board" : !listLink && readTaskLayout() === "board");
  const view: TaskPageView = !board && search.view === "closed" ? "closed" : "open";
  // 看板的欄就是狀態，不套狀態標籤（畫面上也沒有標籤可以清）。
  const statuses = useMemo(
    () => (view === "open" && !board ? parseStatuses(search.status) : []),
    [view, board, search.status],
  );
  const [query, setQuery] = useState("");
  // 每台各抓一份、合成一張清單，每列標台名（S3-7b）；只有一台時就是主伺服器那一份。
  const siteAgents = useSiteAgents();
  const agentsOf = useMemo(
    () => new Map(siteAgents.map((a) => [a.site.key, a.view])),
    [siteAgents],
  );
  // 「未結」一次抓四種狀態（等了幾天前端用 waiting_since 算，不再另外叫 tasks.waiting）；已結束另一份。
  const parts = useAcrossSites((site) => tasksQuery(view === "closed" ? "closed" : "all", site));
  const openParts = useAcrossSites((site) => tasksQuery("all", site));
  // 看板最後一欄放結束了、還沒按 Close 收走的：只有看板才讀已結束那份。
  const closedParts = useAcrossSites((site) => ({
    ...tasksQuery("closed", site),
    enabled: board,
  }));
  const primary = parts[0];
  const { picked } = useAgentFilter();
  // 分頁與狀態標籤上的數字：加總每台，跟清單同一個秘書篩選與搜尋（WEB-96）；0 張也寫。
  const openCount = filteredViewCount(openParts, picked, (r) => matchesQuery(r.task, query));
  const statusCounts = Object.fromEntries(
    openStatuses.map((s) => [
      s,
      filteredViewCount(
        openParts,
        picked,
        (r) => r.task.status === s && matchesQuery(r.task, query),
      ),
    ]),
  ) as Record<OpenStatus, number | undefined>;
  // 每一列標出掛在哪個 Goal（REQ-232；2026-10-28 起不看模式）；Goal 跟單在同一台。
  const goalParts = useAcrossSites((site) => goalsListQuery(site));
  const goalTitle = useMemo(
    () =>
      new Map(
        goalParts.flatMap((p) =>
          (p.data ?? []).map((g) => [itemKey(p.site, g.id ?? ""), g.title ?? ""] as const),
        ),
      ),
    [goalParts],
  );
  const all = useMemo(() => {
    const rows = flattenParts(parts).filter(({ item }) => inStatuses(statuses, item.task));
    const cmp = view === "closed" ? compareClosed : compareOpen;
    return rows.sort((a, b) => cmp(a.item.task, b.item.task));
  }, [parts, view, statuses]);
  const rows = useMemo(
    () =>
      all.filter(
        ({ site, item }) =>
          matchAgent(picked, item.task.agent, site.key) && matchesQuery(item.task, query),
      ),
    [all, picked, query],
  );
  const awaitingClosed = useMemo(
    () =>
      board
        ? flattenParts(closedParts)
            .filter(
              ({ site, item }) =>
                awaitingClose(item.task) &&
                matchAgent(picked, item.task.agent, site.key) &&
                matchesQuery(item.task, query),
            )
            .sort((a, b) => compareClosed(a.item.task, b.item.task))
        : [],
    [board, closedParts, picked, query],
  );
  // 徽章＝目前看的（分頁＋狀態標籤＋搜尋字）裡這位的筆數，跟清單一致（WEB-96）；「全部」下面是總筆數（不受秘書篩選影響）。
  const counts = useMemo(() => {
    const out: Record<string, number> = {};
    for (const p of parts)
      Object.assign(
        out,
        countByAgent(
          (p.data ?? []).filter((r) => inStatuses(statuses, r.task) && matchesQuery(r.task, query)),
          (r) => r.task.agent,
          p.site.key,
        ),
      );
    return out;
  }, [parts, statuses, query]);
  const loaded = primary?.data !== undefined;
  usePublishPageCounts(loaded ? { counts, total: all.length } : null);

  const go = (next: { view?: "closed"; status?: OpenStatus[]; layout?: TaskLayout }) =>
    void navigate({
      to: "/tasks",
      search: {
        view: next.view,
        status: next.status && next.status.length > 0 ? next.status.join(",") : undefined,
        // 桌機把現在的版面寫進網址：因為帶篩選才開成清單的，清掉篩選也還是清單，不會跳回看板。
        layout: next.layout ?? search.layout ?? (desktop ? (board ? "board" : "list") : undefined),
      },
      replace: true,
    });
  const goLayout = (next: TaskLayout) => {
    // 換版面只改網址參數、不算換頁：看板上還在等 5 秒的移動先送出去，不然重建後畫面跟伺服器對不上。
    flushDeferred();
    writeTaskLayout(next);
    go({ layout: next });
  };
  // 詳情面板：點卡片推一筆網址（上一頁就關掉）。推出來的那筆在歷史紀錄的 state 記 peekPushed，關的時候退回那一筆；
  // 不是推出來的（書籤、新分頁直接開到 ?peek=）就把參數拿掉（replace）、不多留一筆。記在歷史紀錄裡而不是元件裡：
  // 從面板換頁（開整頁、去聊）再按上一頁回來、重新整理，都還認得，關掉後不會多出一次按了沒反應的上一頁。
  const openPeek = (r: OnSite<TaskRow>) => {
    // 卡片還在等 5 秒才送的移動先送出去：面板讀的是伺服器的狀態，也可能在面板裡再改狀態（FEN-20）。
    flushDeferred();
    void navigate({
      from: "/tasks",
      to: "/tasks",
      search: (prev) => ({ ...prev, ...peekSearch(r.site.key, r.item.task.id ?? "") }),
      state: (prev) => ({ ...prev, ...PEEK_PUSHED }),
    });
  };
  const closePeek = () => {
    if ((router.state.location.state as { peekPushed?: boolean }).peekPushed) {
      router.history.back();
      return;
    }
    void navigate({
      from: "/tasks",
      to: "/tasks",
      search: (prev) => withoutPeek(prev),
      replace: true,
    });
  };
  // 換分頁用 replace，state 照留（關的時候還認得是推出來的）。
  const peekTab = (tab: PeekTab) =>
    void navigate({
      from: "/tasks",
      to: "/tasks",
      search: (prev) => ({ ...prev, peekTab: tab === "chat" ? ("chat" as const) : undefined }),
      state: (prev) => prev,
      replace: true,
    });
  const goView = (next: TaskPageView) =>
    go(next === "closed" ? { view: "closed" } : { status: statuses });
  const clearFilters = () => {
    setQuery("");
    go({});
  };
  const renderRow = ({ site, item: { task, waitingDays } }: OnSite<TaskRow>) => (
    <TaskListRow
      key={itemKey(site, task.id ?? "")}
      site={site}
      task={task}
      waitingDays={waitingDays}
      view={view}
      now={now}
      agentName={
        task.agent ? (agentsOf.get(site.key) ?? agentsOf.get(""))?.(task.agent).name : undefined
      }
      goalName={task.goal ? goalTitle.get(itemKey(site, task.goal)) : undefined}
    />
  );
  const filtering = query.trim() !== "" || statuses.length > 0;

  return (
    <TasksSection tab="tasks" wide={board}>
      <NewTask
        autoFocus={fresh(search)}
        onCreated={() => {
          // 新單是待做：開完一定看得到剛開的那張（WEB-30）——清掉搜尋字；在已結束、或標籤篩掉了待做，
          // 回到「未結」全部；網址的 ?new=true 也一起拿掉，重新整理不會再自動聚焦開單框。
          setQuery("");
          if (view === "closed" || !inStatuses(statuses, { status: "idea" })) go({});
          else if (fresh(search)) go({ status: statuses });
        }}
      />
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <SearchBox
            value={query}
            onChange={setQuery}
            placeholder={t("tasks.search.placeholder")}
            label={t("tasks.search")}
          />
        </div>
        {desktop ? (
          <Segmented
            options={(["list", "board"] as const).map((v) => ({
              value: v,
              label: t(v === "board" ? "tasks.layout.board" : "tasks.layout.list"),
            }))}
            value={board ? "board" : "list"}
            onChange={goLayout}
            ariaLabel={t("tasks.layout")}
            compact
          />
        ) : null}
      </div>
      {board ? null : (
        <Segmented
          options={taskPageViews.map((v) => ({
            value: v,
            label: t(viewKeys[v]),
            count: v === "open" ? openCount : undefined,
          }))}
          value={view}
          onChange={goView}
          ariaLabel={t("tasks.views")}
          compact={desktop}
        />
      )}
      {!board && view === "open" ? (
        <fieldset
          aria-label={t("tasks.filter.status")}
          data-testid="tasks-status-filter"
          className="m-0 flex min-w-0 flex-wrap gap-2 border-0 p-0"
        >
          {openStatuses.map((s) => {
            const on = statuses.includes(s);
            const n = statusCounts[s];
            return (
              <button
                key={s}
                type="button"
                aria-pressed={on}
                onClick={() => go({ status: toggleStatus(statuses, s) })}
                className={cn(
                  HIT_44,
                  "flex min-h-9 items-center gap-1.5 rounded-full border px-3 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus",
                  on
                    ? "border-accent bg-accent-soft text-accent"
                    : "border-border bg-surface text-fg hover:bg-hover",
                )}
              >
                {t(statusLabel[s])}
                <span className={cn("tabular-nums", on ? "text-accent" : "text-muted")}>
                  {n ?? "…"}
                </span>
              </button>
            );
          })}
        </fieldset>
      ) : null}
      <SiteProblems
        what={t("page.tasks")}
        failed={failedSites(board ? [...parts, ...closedParts] : parts)}
      />
      {!loaded ? (
        primary?.isError ? (
          <LoadFailed what={t("page.tasks")} onRetry={() => primary.refetch()} />
        ) : (
          <LoadingBlock />
        )
      ) : board &&
        query.trim() !== "" &&
        rows.length === 0 &&
        awaitingClosed.length === 0 &&
        closedParts[0]?.data !== undefined ? (
        <div className="flex flex-col items-center gap-3">
          <EmptyState
            className="self-stretch"
            title={t("tasks.search.empty", { q: query.trim() })}
          />
          <button
            type="button"
            data-testid="tasks-clear-filters"
            onClick={clearFilters}
            className={pillButton}
          >
            {t("tasks.filter.clear")}
          </button>
        </div>
      ) : board ? (
        <TaskBoard
          open={rows}
          closed={awaitingClosed}
          now={now}
          agentName={(site, agent) => (agentsOf.get(site.key) ?? agentsOf.get(""))?.(agent).name}
          goalName={(site, goal) => goalTitle.get(itemKey(site, goal))}
          closedLoad={{
            loading: closedParts[0]?.data === undefined && !closedParts[0]?.isError,
            failed: closedParts[0]?.data === undefined && !!closedParts[0]?.isError,
            retry: () => closedParts[0]?.refetch(),
          }}
          onPeek={openPeek}
        />
      ) : filtering && rows.length === 0 ? (
        <div className="flex flex-col items-center gap-3">
          <EmptyState
            className="self-stretch"
            title={
              query.trim() ? t("tasks.search.empty", { q: query.trim() }) : t("tasks.filter.empty")
            }
          />
          <div className="flex flex-wrap justify-center gap-2">
            <button
              type="button"
              data-testid="tasks-clear-filters"
              onClick={clearFilters}
              className={pillButton}
            >
              {t("tasks.filter.clear")}
            </button>
            {query.trim() && view !== "closed" ? (
              <button
                type="button"
                data-testid="tasks-search-closed"
                onClick={() => goView("closed")}
                className={pillButton}
              >
                {t("tasks.search.closed")}
              </button>
            ) : null}
          </div>
        </div>
      ) : picked.length > 0 && rows.length === 0 ? (
        <FilterEmpty />
      ) : rows.length === 0 ? (
        <EmptyState title={t(emptyKeys[view])} hint={t("tasks.empty.hint")} />
      ) : (
        <Card className="overflow-hidden">
          <ul aria-label={t("tasks.list")} className="m-0 list-none p-0">
            {rows.map(renderRow)}
          </ul>
        </Card>
      )}
      {/* 詳情面板只在看板（桌機）；清單照舊換頁到詳情頁。 */}
      {board ? (
        <TaskPeek
          peek={{ peek: search.peek, peekHome: search.peekHome, peekTab: search.peekTab }}
          chat={chat}
          onClose={closePeek}
          onTab={peekTab}
        />
      ) : null}
    </TasksSection>
  );
}

const fresh = (s: { new?: boolean }) => s.new === true;

// 點卡片推出來的那筆網址（見 openPeek）。
const PEEK_PUSHED = { peekPushed: true };

function TaskListRow({
  site,
  task,
  waitingDays,
  view,
  now,
  agentName,
  goalName,
}: {
  site: Site;
  task: Task;
  waitingDays: number;
  view: TaskPageView;
  now: Date;
  agentName: string | undefined;
  goalName: string | undefined;
}) {
  const status = task.status ?? "doing";
  const time =
    status === "waiting_user"
      ? waitedFor(task.waiting_since, now, waitingDays)
      : relativeAgo(view === "closed" ? task.closed_at || task.updated_at : task.updated_at, now);
  return (
    <li className="border-b border-border last:border-b-0">
      <Link
        to="/tasks/$id"
        params={{ id: task.id ?? "" }}
        search={homeSearch(site)}
        className="flex min-h-[64px] flex-col justify-center gap-[3px] px-4 py-3.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus"
      >
        <span className="flex items-center gap-1.5">
          {view === "open" && isOpenStatus(status) ? (
            <span className="flex shrink-0 items-center gap-1" data-testid="task-status">
              {/* 等你處理的單直接寫是哪一種（要你驗收／要你回答，DEV-156 U-10），不再「等你」＋「驗收」兩段。 */}
              <Pill tone={status === "waiting_user" ? "attention" : "muted"}>
                {status === "waiting_user" ? statusText(task) : t(statusLabel[status])}
              </Pill>
            </span>
          ) : (
            <Pill tone={statusTone[status]}>{statusText(task)}</Pill>
          )}
          <ItemSiteTag site={site} />
          <span className="shrink-0 text-[13px] text-muted">
            {task.agent ? agentName : t("tasks.row.noAgent")}
          </span>
          {task.goal ? (
            <span
              data-testid="task-goal"
              title={`${task.goal} ${goalName ?? ""}`.trim()}
              className="flex min-w-0 items-center gap-1 truncate text-[13px] text-muted"
            >
              <Target className="size-3.5 shrink-0" aria-hidden="true" />
              <span className="sr-only">{t("goal.field")}</span>
              <span className="truncate">{goalName || task.goal}</span>
            </span>
          ) : null}
          <span className="ml-auto shrink-0 text-xs text-muted">{time}</span>
        </span>
        <span className={cn("text-[15px] leading-[1.45] font-semibold break-words")}>
          <RowCode id={task.id} />
          {task.title}
        </span>
      </Link>
    </li>
  );
}

const isOpenStatus = (s: string): s is OpenStatus =>
  (openStatuses as readonly string[]).includes(s);
