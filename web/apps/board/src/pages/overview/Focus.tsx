import type { Reminder } from "@evergenie/sdk-web";
import { Card, cn } from "@evergenie/ui";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Check, ChevronRight } from "lucide-react";
import { type ReactNode, useState } from "react";
import { ActionButton } from "../../components/ActionButton";
import { PriorityBadge } from "../../components/PriorityBadge";
import { SiteRefTag } from "../../components/SiteTag";
import { useAgentFilter } from "../../data/agentFilter";
import { useDeferredIds } from "../../data/deferred";
import { moreFocus, swapFocus } from "../../data/focusActions";
import { markDone } from "../../data/reminderActions";
import { canLinkDetail } from "../../data/siteLinks";
import { homeSearch, type Site, type SiteRef, useSites } from "../../data/sites";
import { itemKey } from "../../data/waiting";
import { t } from "../../i18n/zh-TW";
import { dueLabel, isOverdue } from "../../lib/due";
import type { SitedFocus, SitePeriodGoals } from "./merged";
import { SectionHeading } from "./Sections";

// 今天頁最上面（DEV-179、DEV-180）：現在這一期的目標（月是主線，季、年小字）＋「今天三件」。
// 今天三件是伺服器每天固定的名單（TSK-35）：做完的留在原位打勾、劃掉、變淡，不自動補；
// 沒做完的可以「換一件」（伺服器補下一件）；沒有沒做完的（都做完了，或名單是空的）才出現「再挑一件」。
// 挑哪幾件、分級、放了幾天都是伺服器算的（FEN-N3）；幾台時各台的名單照 rank 合起來（merged.ts 的 mergeFocus）。

const kindWord = { task: "focus.kind.task", reminder: "focus.kind.reminder" } as const;

/** 結束了的那件寫什麼：取消、擱置照實說，其他（做完、復原期內）寫「做完了」。 */
function endedWord(status: string | undefined) {
  if (status === "cancelled") return "focus.cancelled" as const;
  if (status === "shelved") return "focus.shelved" as const;
  return "focus.done" as const;
}

/** 「今天三件」：標題旁寫做完幾件；沒有就寫一行說明（篩選秘書時不寫，交給「沒有符合」）。 */
export function FocusSection({ items, now }: { items: SitedFocus[]; now: Date }) {
  const client = useQueryClient();
  const deferred = useDeferredIds();
  const { picked } = useAgentFilter();
  const [busy, setBusy] = useState("");
  // 剛按了圓圈、還在 5 秒復原期的待辦（FEN-21）先畫成做完。
  const doneOf = ({ site, item }: SitedFocus) =>
    item.done || (item.kind === "reminder" && deferred.has(itemKey(site, item.id ?? "")));
  const done = items.filter(doneOf).length;
  // 「再挑一件」：沒有沒做完的就給（全部做完，或名單是空的——空的也要能補一件進來）。只看伺服器說的做完
  // （復原期內伺服器還沒收到，按了會被擋）；篩選秘書時不畫（畫面上看不到別位的，那台可能還有沒做完的，
  // 補上的也可能不是這位的）。
  const canMore = picked.length === 0 && items.every(({ item }) => item.done);
  const allSites = useSites();
  if (items.length === 0 && picked.length > 0) return null;
  const run = async (key: string, act: () => Promise<unknown>) => {
    setBusy(key);
    try {
      await act();
    } finally {
      setBusy("");
    }
  };
  // 問哪幾台：先照畫面上名單的順序，再補名單上沒有東西的台（台清單的順序）；不能用的台 moreFocus 會跳過。
  const sites: Site[] = [];
  for (const site of [...items.map((i) => i.site), ...allSites])
    if (!sites.some((s) => s.key === site.key)) sites.push(site);
  const more = (
    <ActionButton
      size="pane"
      tone="secondary"
      busy={busy === "more"}
      onClick={() => void run("more", () => moreFocus(client, sites))}
    >
      {t("focus.more")}
    </ActionButton>
  );
  return (
    <section data-testid="today-focus" className="flex flex-col gap-2.5">
      <SectionHeading
        title={t("focus.title")}
        action={
          items.length > 0 ? (
            <span data-testid="focus-progress" className="text-[13px] text-muted">
              {t("focus.progress", { done, total: items.length })}
            </span>
          ) : undefined
        }
      />
      {items.length === 0 ? (
        <div data-testid="focus-empty" className="flex flex-col items-start gap-1 px-1">
          <p className="text-[15px] text-muted">{t("focus.empty")}</p>
          <p className="text-[13px] text-muted">{t("focus.empty.hint")}</p>
          {canMore ? <div className="mt-1">{more}</div> : null}
        </div>
      ) : (
        <Card className="divide-y divide-border overflow-hidden">
          {items.map((row) => (
            <FocusRow
              key={row.key}
              row={row}
              now={now}
              done={doneOf(row)}
              busy={busy === row.key}
              onCheck={() =>
                markDone(client, { id: row.item.id, content: row.item.title } as Reminder, row.site)
              }
              onSwap={() => void run(row.key, () => swapFocus(client, row.item, row.site))}
            />
          ))}
          {canMore ? (
            <div
              data-testid="focus-all-done"
              className="flex min-h-[60px] flex-wrap items-center justify-between gap-2 px-4 py-2.5"
            >
              <span className="text-[15px] font-semibold text-ok">{t("focus.allDone")}</span>
              {more}
            </div>
          ) : null}
        </Card>
      )}
    </section>
  );
}

function FocusRow({
  row: { site, item },
  now,
  done,
  busy,
  onCheck,
  onSwap,
}: {
  row: SitedFocus;
  now: Date;
  done: boolean;
  busy: boolean;
  onCheck: () => void;
  onSwap: () => void;
}) {
  const reminder = item.kind === "reminder";
  const to = reminder ? "/reminders/$id" : "/tasks/$id";
  const due = dueLabel(item.due_at, now);
  const late = !done && isOverdue(item.due_at, now, reminder ? "reminder" : "task");
  const title = item.title ?? item.id ?? "";
  const body = (
    <>
      {item.priority_tier === "first" && !done ? (
        <span
          aria-hidden="true"
          className="absolute top-2.5 bottom-2.5 left-0 w-[3px] rounded-r-full bg-danger"
        />
      ) : null}
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span
          className={cn(
            "text-[15px] leading-[1.45] font-semibold break-words",
            done && "font-medium text-muted line-through",
          )}
        >
          {title}
        </span>
        <span className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted">
          {done ? (
            <span>{t(endedWord(item.status))}</span>
          ) : (
            <PriorityBadge tier={item.priority_tier} staleDays={item.stale_days} overdue={late} />
          )}
          <span>{item.kind ? t(kindWord[item.kind]) : ""}</span>
          {due && !done ? (
            <span className={late ? "font-semibold text-danger" : undefined}>
              {t("priority.due.at", { when: due })}
            </span>
          ) : null}
          {item.goal_title ? <span className="truncate">{item.goal_title}</span> : null}
          <SiteRefTag site={site} />
        </span>
      </span>
    </>
  );
  const link = "relative flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-lg py-1";
  // 左邊一格：待辦是圓圈（跟今天的待辦同一個「做完」，可以復原）；做完的打勾；任務單要照它的流程結，只留位置。
  const lead = done ? (
    <span
      data-testid="focus-check"
      className="flex size-11 shrink-0 items-center justify-center"
      aria-hidden="true"
    >
      <span className="flex size-[22px] items-center justify-center rounded-full bg-ok-soft text-ok">
        <Check className="size-3.5" strokeWidth={3} />
      </span>
    </span>
  ) : reminder ? (
    <button
      type="button"
      aria-label={t("reminder.markDone.named", { content: title })}
      onClick={onCheck}
      className="flex size-11 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-focus"
    >
      <span className="box-border size-[22px] rounded-full border-2 border-border-strong" />
    </button>
  ) : (
    <span className="size-11 shrink-0" aria-hidden="true" />
  );
  return (
    <div
      data-testid="focus-row"
      data-tier={item.priority_tier ?? ""}
      data-done={done || undefined}
      className={cn("flex min-h-[60px] items-center gap-1 py-1 pr-2 pl-1", done && "opacity-60")}
    >
      {lead}
      {canLinkDetail(site, to) ? (
        <Link
          to={to}
          params={{ id: item.id ?? "" }}
          search={homeSearch(site)}
          className={cn(
            link,
            "text-fg hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
          )}
        >
          {body}
          {done ? null : <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden="true" />}
        </Link>
      ) : (
        <div className={link}>{body}</div>
      )}
      {done ? null : (
        <ActionButton
          size="pane"
          tone="quiet"
          busy={busy}
          aria-label={t("focus.swap.named", { title })}
          data-testid="focus-swap"
          onClick={onSwap}
          className="px-2.5"
        >
          {t("focus.swap")}
        </ActionButton>
      )}
    </div>
  );
}

const kindLabel = {
  month: "period.kind.month",
  quarter: "period.kind.quarter",
  year: "period.kind.year",
} as const;

/**
 * 現在這一期的目標：月一個一行大字（同一個月可以有好幾個，DEV-183）、季與年一行小字；點了到那個目標。一台都沒設這個月的，
 * 寫一行低調的「還沒設這個月的目標」連到新增（/goals?new=month）。幾台時各台一份、標台名（不合併）。
 * 秘書篩選時（`filtered`）只有標了她的；一個都沒有就整塊不畫——沒標她不等於還沒設。
 */
export function PeriodGoalsLine({
  sites,
  filtered,
}: {
  sites: SitePeriodGoals[];
  filtered: boolean;
}) {
  const loaded = sites.filter((s) => s.loaded);
  if (loaded.length === 0) return null;
  const anyMonth = loaded.some((s) => s.goals.some((g) => g.kind === "month"));
  const withGoals = loaded.filter((s) => s.goals.length > 0);
  if (filtered && withGoals.length === 0) return null;
  return (
    <section
      data-testid="today-period-goals"
      aria-label={t("period.title")}
      className="flex flex-col gap-1"
    >
      {withGoals.map(({ site, goals }) => {
        const months = goals.filter((g) => g.kind === "month");
        const small = goals.filter((g) => g.kind !== "month");
        return (
          <div key={site.key} className="flex flex-col">
            {months.map(({ goal }, i) => (
              <GoalLink
                key={goal.goal?.id}
                site={site}
                id={goal.goal?.id ?? ""}
                className="text-[15px] font-semibold text-fg"
              >
                {t("period.line", { kind: t(kindLabel.month), title: goal.goal?.title ?? "" })}
                {i === 0 ? <SiteRefTag site={site} className="ml-1.5" /> : null}
              </GoalLink>
            ))}
            {small.length > 0 ? (
              <span className="flex flex-wrap items-center gap-x-3 text-[13px] text-muted">
                {small.map(({ kind, goal }) => (
                  <GoalLink
                    key={goal.goal?.id}
                    site={site}
                    id={goal.goal?.id ?? ""}
                    className="text-muted"
                  >
                    {t("period.line", { kind: t(kindLabel[kind]), title: goal.goal?.title ?? "" })}
                  </GoalLink>
                ))}
                {months.length > 0 ? null : <SiteRefTag site={site} />}
              </span>
            ) : null}
          </div>
        );
      })}
      {anyMonth || filtered ? null : (
        <Link
          to="/goals"
          search={{ new: "month" }}
          data-testid="period-none"
          className="flex min-h-11 items-center self-start text-[13px] text-muted underline-offset-2 hover:text-fg hover:underline focus-visible:outline-2 focus-visible:outline-focus"
        >
          {t("period.none")}
        </Link>
      )}
    </section>
  );
}

function GoalLink({
  site,
  id,
  className,
  children,
}: {
  site: SiteRef;
  id: string;
  className?: string;
  children: ReactNode;
}) {
  if (!id || !canLinkDetail(site, "/goals/$id"))
    return <span className={cn("flex min-h-11 items-center", className)}>{children}</span>;
  return (
    <Link
      to="/goals/$id"
      params={{ id }}
      search={homeSearch(site)}
      className={cn(
        "inline-flex min-h-11 items-center self-start hover:underline focus-visible:outline-2 focus-visible:outline-focus",
        className,
      )}
    >
      {children}
    </Link>
  );
}
