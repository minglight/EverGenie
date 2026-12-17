import { ApiError, type TaskStatus as Status, type Task } from "@evergenie/sdk-web";
import { Button, buttonVariants, cn, LoadFailed, MoreMenu, showToast } from "@evergenie/ui";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Target } from "lucide-react";
import { type DragEvent, useEffect, useRef, useState } from "react";
import { Pill } from "../../components/Pill";
import { RowCode } from "../../components/RowCode";
import { ItemSiteTag } from "../../components/SiteTag";
import { itemKey, type OnSite } from "../../data/acrossSites";
import { deferAction, hasDeferred } from "../../data/deferred";
import { refreshAll } from "../../data/live";
import type { TaskRow } from "../../data/queries";
import { apiFor, homeSearch, type Site } from "../../data/sites";
import { changeTaskStatus, OWNER_CLOSE, OWNER_OPEN } from "../../data/taskStatusChange";
import { type TextKey, t } from "../../i18n/zh-TW";
import { relativeAgo, waitedFor } from "../../lib/format";
import { isPlainClick, peekTarget } from "../../lib/taskPeekSearch";
import { statusKey, statusText, statusTone } from "../../lib/taskText";
import { TaskPriorityLine } from "./TaskPriorityLine";
import {
  type BoardColumn,
  boardColumns,
  canDrag,
  columnOf,
  dropStatus,
  needsConfirm,
  nextStatus,
} from "./taskBoardRules";

type Row = OnSite<TaskRow>;

const columnLabel = {
  idea: "tasks.view.idea",
  doing: "tasks.view.active",
  waiting_user: "tasks.view.waiting",
  closed: "tasks.board.closed",
} as const satisfies Record<BoardColumn, TextKey>;

const keyOf = (r: Row) => itemKey(r.site, r.item.task.id ?? "");

// 拖的時候分成格子的欄（作者 2026-12-15「移到 in progress 時有其他狀態的話要跟 Jira 一樣，有不同的框框可以放進去」）。
const zonesOf: Partial<Record<BoardColumn, readonly Status[]>> = {
  doing: ["doing", "waiting_external"],
  closed: OWNER_CLOSE,
};

/**
 * 桌機任務看板（DEV-174、WEB-195）：一種狀態一欄，卡片拖到別欄就改狀態（跟詳情頁「改狀態」同一條路，TSK-19）。
 * 「等你」不能拖進去（要秘書問你或送驗收）；拖到最後一欄的「完成」「不做了」要再按一次確定，結了就不能改回來。
 * 「等外部」放在「進行中」欄、卡片掛標籤（作者 2026-12-15）；在兩個標籤間換用「⋯」。
 * 結束的單不會自己收走：最後一欄每張有「Close」，主人按了才封存（TSK-18；作者 2026-12-15「關單我會希望由我來關」）。
 * 拖不動的人（鍵盤、觸控板不順）每張卡右上「⋯」也能移。放手後卡片先移過去，失敗就退回原欄並說原因。
 * 點卡片不換頁，從右邊滑出詳情面板（TaskPeek，作者 2026-12-15「跟 Jira 一樣，點一下可以看細節」）；⌘／Ctrl＋點、中鍵照樣開新分頁去詳情頁。
 */
export function TaskBoard({
  open,
  closed,
  now,
  agentName,
  goalName,
  closedLoad,
  onPeek,
}: {
  /** 未結的單（已照秘書篩選與搜尋過濾、照 compareOpen 排好）。 */
  open: readonly Row[];
  /** 結束了、還沒按 Close 收走的單（同樣過濾、照 compareClosed 排好）。 */
  closed: readonly Row[];
  now: Date;
  agentName: (site: Site, agent: string) => string | undefined;
  goalName: (site: Site, goal: string) => string | undefined;
  /** 主伺服器已結束那份的讀取狀態：讀取中欄頭寫「…」，讀不到就說並給重試，不畫成 0（UXC-7）。 */
  closedLoad: { loading: boolean; failed: boolean; retry: () => void };
  /** 點了卡片：開右邊的詳情面板。 */
  onPeek: (row: Row, el: HTMLElement) => void;
}) {
  const client = useQueryClient();
  // 放手後、伺服器回來前先畫在新的欄（樂觀更新）；重抓完就拿掉，以伺服器為準。
  const [moved, setMoved] = useState<ReadonlyMap<string, Status>>(new Map());
  const [dragging, setDragging] = useState<Row | null>(null);
  const [over, setOver] = useState<Status | null>(null);
  const [confirm, setConfirm] = useState<{ row: Row; to: Status } | null>(null);
  // 按了 Close、5 秒內還能復原的卡：先藏起來，復原就回來，送完重抓以伺服器為準。
  const [closing, setClosing] = useState<ReadonlySet<string>>(new Set());
  // 確認列一出來就把焦點放到「確定」上：拖完頁面捲在下面、或用鍵盤從「⋯」選的，都看得到、按得到。
  const confirmButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (confirm) confirmButton.current?.focus();
  }, [confirm]);

  const statusOf = (r: Row): Status | undefined =>
    moved.get(keyOf(r)) ?? (r.item.task.status as Status | undefined);
  const rowsIn = (col: BoardColumn) =>
    [...open, ...closed].filter(
      (r) => columnOf({ status: statusOf(r) }) === col && !closing.has(keyOf(r)),
    );

  const markClosing = (keys: readonly string[], on: boolean) =>
    setClosing((c) => {
      const next = new Set(c);
      for (const k of keys) {
        if (on) next.add(k);
        else next.delete(k);
      }
      return next;
    });

  // Close：收走（封存）結束的單。toast 帶「復原」，5 秒內沒按才送（FEN-21）；幾張一起收只跳一則。
  const closeOut = (rows: readonly Row[]) => {
    // 送出中的卡（剛拖到完成、結單還沒回來）不收：結單失敗的話，伺服器會把沒結的單記成不做了再收走（TSK-18）。
    const keys = rows.map(keyOf).filter((k) => !closing.has(k) && !moved.has(k));
    if (keys.length === 0) return;
    const picked = rows.filter((r) => keys.includes(keyOf(r)));
    const bySite = new Map<string, { site: Site; ids: string[] }>();
    for (const r of picked) {
      const g = bySite.get(r.site.key) ?? { site: r.site, ids: [] };
      g.ids.push(r.item.task.id ?? "");
      bySite.set(r.site.key, g);
    }
    markClosing(keys, true);
    deferAction({
      key: `task-board-close:${keys.join(",")}`,
      message:
        picked.length === 1 && picked[0]
          ? t("tasks.board.closedOne", { title: label(picked[0].item.task) })
          : t("tasks.board.closedMany", { count: picked.length }),
      // 兩台一起收：一台失敗不影響另一台；都重抓完再說失敗，成功那台的卡不會跑回來。
      run: async () => {
        const groups = [...bySite.values()];
        const results = await Promise.allSettled(
          groups.map((g) => apiFor(g.site).tasks.archive({ ids: g.ids })),
        );
        await Promise.all(groups.map((g) => refreshAll(client, g.site)));
        const failed = results.find((r) => r.status === "rejected");
        if (failed) throw failed.reason;
      },
      settled: async () => {},
      onUndo: () => markClosing(keys, false),
      done: () => markClosing(keys, false),
    });
  };

  const setMove = (key: string, to: Status | undefined) =>
    setMoved((m) => {
      const next = new Map(m);
      if (to) next.set(key, to);
      else next.delete(key);
      return next;
    });

  const label = (task: Task) => task.title || task.id || "";

  // 結單：使用者已在確認列按過確定，立刻送；送完重抓再拿掉暫時的位置。
  const close = async (row: Row, to: Status) => {
    const key = keyOf(row);
    setMove(key, to);
    try {
      await changeTaskStatus(row.site, row.item.task, to);
      showToast(t("tasks.board.moved", { title: label(row.item.task), status: t(statusKey[to]) }));
      await refreshAll(client, row.site);
    } catch (err) {
      showToast(
        t("task.status.changeFailed", {
          reason: err instanceof ApiError ? err.message : String(err),
        }),
      );
    } finally {
      setMove(key, undefined);
    }
  };

  // 待做／進行中／等外部之間移：先畫在新欄，toast 帶「復原」，5 秒內沒按才真的送（FEN-21）。
  // 改成進行中會叫秘書開工（TSK-22），所以一定要等這 5 秒；離開頁面或換頁時立刻送（deferred.ts）。
  const move = (row: Row, to: Status) => {
    const key = keyOf(row);
    setMove(key, to);
    deferAction({
      key: `task-board:${key}`,
      message: t("tasks.board.moved", { title: label(row.item.task), status: t(statusKey[to]) }),
      run: () => changeTaskStatus(row.site, row.item.task, to),
      settled: () => refreshAll(client, row.site),
      onUndo: () => setMove(key, undefined),
      done: () => setMove(key, undefined),
    });
  };

  const request = (row: Row, to: Status) => {
    // 還在等送出或送出中的卡不再動（FEN-20）；卡片那邊也拖不動、沒有「⋯」。
    // 確認列開著的那張也不動，不然結單跟延後的移動會打架。
    const key = keyOf(row);
    if (moved.has(key) || hasDeferred(`task-board:${key}`)) return;
    if (confirm && keyOf(confirm.row) === key) return;
    // 拖拉那邊已用 dropStatus 擋掉同一欄；「⋯」可以在進行中、等外部之間換標籤。
    const next = nextStatus(row.item.task, to);
    if (!next) return;
    if (needsConfirm(next)) setConfirm({ row, to: next });
    else move(row, next);
  };

  // 拖拉：放得下的地方才 preventDefault（瀏覽器才會顯示可以放）。
  // 整欄（待做）照 dropStatus（同一欄不算）；欄裡分好的格子（進行中／等外部、完成／不做了）指名狀態，照 nextStatus。
  const dropProps = (to: Status, zone = false) => {
    const from = dragging ? { status: statusOf(dragging) } : null;
    const ok = !!from && (zone ? nextStatus(from, to) : dropStatus(from, to)) !== null;
    return {
      onDragOver: (e: DragEvent) => {
        if (!ok) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
        if (over !== to) setOver(to);
      },
      onDragLeave: (e: DragEvent) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null) && over === to) setOver(null);
      },
      onDrop: (e: DragEvent) => {
        e.preventDefault();
        setOver(null);
        const row = dragging;
        setDragging(null);
        if (row && ok) request(row, to);
      },
      "data-drop": ok ? "ok" : undefined,
      "data-over": over === to ? "true" : undefined,
    };
  };

  return (
    <div className="flex flex-col gap-3">
      {confirm ? (
        <fieldset
          aria-label={t("tasks.board.confirmLabel")}
          data-testid="task-board-confirm"
          className="sticky top-2 z-10 m-0 flex min-w-0 flex-wrap items-center gap-3 rounded-[12px] border border-border bg-surface px-4 py-3"
        >
          <span className="min-w-0 flex-1 text-sm">
            {t("tasks.board.confirm", {
              title: confirm.row.item.task.title ?? confirm.row.item.task.id ?? "",
              status: t(statusKey[confirm.to]),
            })}
          </span>
          <button
            type="button"
            ref={confirmButton}
            className={buttonVariants({ variant: confirm.to === "done" ? "primary" : "danger" })}
            onClick={() => {
              const c = confirm;
              setConfirm(null);
              void close(c.row, c.to);
            }}
          >
            {t("task.status.confirm", { status: t(statusKey[confirm.to]) })}
          </button>
          <Button variant="ghost" onClick={() => setConfirm(null)}>
            {t("tasks.board.cancel")}
          </Button>
        </fieldset>
      ) : null}
      <section
        className="grid auto-cols-[minmax(176px,1fr)] grid-flow-col gap-3 overflow-x-auto pb-2"
        aria-label={t("tasks.board")}
      >
        {boardColumns.map((col) => {
          const rows = rowsIn(col);
          // 進行中、已結束兩欄拖的時候分成格子（像 Jira）：放進哪一格就是哪個狀態；其他欄整欄就是那個狀態。
          const zones = zonesOf[col];
          const lane = zones ? undefined : (col as Status);
          const blocked = !!dragging && col === "waiting_user";
          return (
            <section
              key={col}
              aria-label={t(columnLabel[col])}
              data-testid={`task-board-col-${col}`}
              {...(lane ? dropProps(lane) : {})}
              className={cn(
                "flex min-h-[60vh] min-w-0 flex-col gap-2 rounded-[14px] bg-surface-2 p-2 transition-colors",
                lane && over === lane && "outline-2 outline-accent bg-accent-soft",
                // 不能放的那欄：虛線框＋說明，不用半透明（字會淡到看不清，FEN-7）。
                blocked && "outline-2 outline-dashed outline-border",
              )}
            >
              <h2 className="flex items-center gap-2 px-1.5 pt-1 text-[13px] font-semibold text-muted">
                {t(columnLabel[col])}
                <span className="tabular-nums">
                  {col === "closed" && closedLoad.loading ? "…" : rows.length}
                </span>
                {col === "closed" && rows.length > 1 ? (
                  <button
                    type="button"
                    data-testid="task-board-close-all"
                    onClick={() => closeOut(rows)}
                    className="ml-auto inline-flex min-h-11 items-center rounded-full px-3 text-[13px] font-semibold text-accent hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    {t("tasks.board.closeAll")}
                  </button>
                ) : null}
              </h2>
              {col === "closed" && closedLoad.failed ? (
                <LoadFailed
                  what={t("tasks.board.closed")}
                  onRetry={closedLoad.retry}
                  variant="inline"
                />
              ) : null}
              {blocked ? (
                <p className="m-0 px-1.5 text-xs text-muted">{t("tasks.board.waitingHint")}</p>
              ) : null}
              {zones && dragging && canDrag({ status: statusOf(dragging) }) ? (
                <div className="flex flex-col gap-2">
                  {zones.map((to) => (
                    <div
                      key={to}
                      data-testid={`task-board-drop-${to}`}
                      {...dropProps(to, true)}
                      className={cn(
                        "flex min-h-24 items-center justify-center rounded-[12px] border-2 border-dashed border-border text-sm font-medium text-muted",
                        over === to && "border-accent bg-accent-soft text-accent",
                      )}
                    >
                      {t("tasks.board.dropTo", { status: t(statusKey[to]) })}
                    </div>
                  ))}
                </div>
              ) : null}
              <ul className="m-0 flex list-none flex-col gap-2 p-0">
                {rows.map((r) => (
                  <BoardCard
                    key={keyOf(r)}
                    row={r}
                    status={statusOf(r)}
                    now={now}
                    agentName={r.item.task.agent ? agentName(r.site, r.item.task.agent) : undefined}
                    goalName={r.item.task.goal ? goalName(r.site, r.item.task.goal) : undefined}
                    dragging={!!dragging && keyOf(dragging) === keyOf(r)}
                    busy={moved.has(keyOf(r))}
                    onDragStart={() => setDragging(r)}
                    onDragEnd={() => {
                      setDragging(null);
                      setOver(null);
                    }}
                    onMove={(to) => request(r, to)}
                    onClose={() => closeOut([r])}
                    onPeek={(el) => onPeek(r, el)}
                  />
                ))}
              </ul>
            </section>
          );
        })}
      </section>
    </div>
  );
}

function BoardCard({
  row: { site, item },
  status,
  now,
  agentName,
  goalName,
  dragging,
  busy,
  onDragStart,
  onDragEnd,
  onMove,
  onClose,
  onPeek,
}: {
  row: Row;
  status: Status | undefined;
  now: Date;
  agentName: string | undefined;
  goalName: string | undefined;
  dragging: boolean;
  /** 等著送出或送出中：拖不動、沒有「⋯」（FEN-20）。 */
  busy: boolean;
  onDragStart: () => void;
  onDragEnd: () => void;
  onMove: (to: Status) => void;
  /** 按 Close：收走這張結束的單。 */
  onClose: () => void;
  /** 一般左鍵點標題那塊：開詳情面板。 */
  onPeek: (el: HTMLElement) => void;
}) {
  const task: Task = { ...item.task, status };
  const movable = canDrag(task) && !busy;
  const time =
    status === "waiting_user"
      ? waitedFor(task.waiting_since, now, item.waitingDays)
      : relativeAgo(
          status === "done" || status === "cancelled"
            ? task.closed_at || task.updated_at
            : task.updated_at,
          now,
        );
  const ended = status === "done" || status === "cancelled";
  const targets = [...OWNER_OPEN, ...OWNER_CLOSE].filter((to) => nextStatus(task, to) !== null);
  return (
    <li
      data-testid="task-board-card"
      data-id={task.id}
      data-site={site.key}
      draggable={movable}
      onDragStart={(e) => {
        e.dataTransfer.effectAllowed = "move";
        // 自訂的資料型別：放到搜尋框之類的輸入框不會把單號打進去。
        e.dataTransfer.setData("application/x-evergenie-task", task.id ?? "");
        // 下一格才改畫面：dragstart 當下動到被拖的卡片或版面，Chrome 會直接把拖曳取消。
        setTimeout(onDragStart, 0);
      }}
      onDragEnd={onDragEnd}
      className={cn(
        "relative rounded-[12px] border border-border bg-surface shadow-xs",
        movable && "cursor-grab active:cursor-grabbing",
        dragging && "opacity-50",
      )}
    >
      <Link
        to="/tasks/$id"
        params={{ id: task.id ?? "" }}
        search={homeSearch(site)}
        draggable={false}
        data-peek-target={peekTarget(site.key, task.id ?? "")}
        // 連結照舊指向詳情頁（⌘／Ctrl＋點、中鍵開新分頁）；一般左鍵攔下來開面板。
        onClick={(e) => {
          if (!isPlainClick(e)) return;
          e.preventDefault();
          onPeek(e.currentTarget);
        }}
        className="flex flex-col gap-1.5 rounded-[12px] px-3 py-2.5 pr-11 hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus"
      >
        <span className="text-[14px] leading-[1.45] font-semibold break-words">
          <RowCode id={task.id} />
          {task.title}
        </span>
        {ended ? null : <TaskPriorityLine task={task} now={now} />}
        <span className="flex flex-wrap items-center gap-1.5 text-[12px] text-muted">
          {status === "waiting_user" || status === "waiting_external" || ended ? (
            <Pill tone={statusTone[status]}>{statusText(task)}</Pill>
          ) : null}
          <ItemSiteTag site={site} />
          <span className="shrink-0">{task.agent ? agentName : t("tasks.row.noAgent")}</span>
          {task.goal ? (
            <span
              title={`${task.goal} ${goalName ?? ""}`.trim()}
              className="flex min-w-0 items-center gap-1 truncate"
            >
              <Target className="size-3 shrink-0" aria-hidden="true" />
              <span className="truncate">{goalName || task.goal}</span>
            </span>
          ) : null}
          <span className="ml-auto shrink-0">{time}</span>
        </span>
      </Link>
      {movable ? (
        <MoreMenu
          label={t("tasks.board.moveMenu", { id: task.id ?? "" })}
          title={t("tasks.board.moveTitle")}
          className="absolute top-0 right-0 text-muted hover:text-fg"
          testId="task-board-move"
          items={targets.map((to) => ({
            key: to,
            label: t("task.status.to", { status: t(statusKey[to]) }),
            onSelect: () => onMove(to),
          }))}
        />
      ) : null}
      {ended && !busy ? (
        <div className="flex justify-end px-2 pb-2">
          <button
            type="button"
            data-testid="task-board-close"
            aria-label={t("tasks.board.closeLabel", { id: task.id ?? "" })}
            onClick={onClose}
            className={buttonVariants({ variant: "secondary", className: "text-sm" })}
          >
            {t("tasks.board.close")}
          </button>
        </div>
      ) : null}
    </li>
  );
}
