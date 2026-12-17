import { Card, cn } from "@evergenie/ui";
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { PriorityBadge } from "../../components/PriorityBadge";
import { SiteRefTag } from "../../components/SiteTag";
import { canLinkDetail } from "../../data/siteLinks";
import { homeSearch, type SiteRef } from "../../data/sites";
import { t } from "../../i18n/zh-TW";
import { dueLabel, isOverdue } from "../../lib/due";
import type { SitedFocus, SitePeriodGoals } from "./merged";
import { SectionHeading } from "./Sections";

// 今天頁最上面（DEV-179）：現在這一期的目標（月是主線，季、年小字）＋「今天先做」（伺服器挑好的最多 3 件）。
// 挑哪幾件、分級、放了幾天都是伺服器算的（FEN-N3）；幾台時各台的 focus 照 rank 合起來取前 3（merged.ts 的 mergeFocus）。

const kindWord = { task: "focus.kind.task", reminder: "focus.kind.reminder" } as const;

/** 「今天先做」：沒有就整段不畫。分級是「先做」的左邊多一條紅線。 */
export function FocusSection({ items, now }: { items: SitedFocus[]; now: Date }) {
  if (items.length === 0) return null;
  return (
    <section data-testid="today-focus" className="flex flex-col gap-2.5">
      <SectionHeading title={t("focus.title")} />
      <Card className="divide-y divide-border overflow-hidden">
        {items.map(({ site, key, item }) => {
          const reminder = item.kind === "reminder";
          const to = reminder ? "/reminders/$id" : "/tasks/$id";
          const due = dueLabel(item.due_at, now);
          const late = isOverdue(item.due_at, now, reminder ? "reminder" : "task");
          const body = (
            <>
              {item.priority_tier === "first" ? (
                <span
                  aria-hidden="true"
                  className="absolute top-2.5 bottom-2.5 left-0 w-[3px] rounded-r-full bg-danger"
                />
              ) : null}
              <span className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="text-[15px] leading-[1.45] font-semibold break-words">
                  {item.title}
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted">
                  <PriorityBadge
                    tier={item.priority_tier}
                    staleDays={item.stale_days}
                    overdue={late}
                  />
                  <span>{item.kind ? t(kindWord[item.kind]) : ""}</span>
                  {due ? (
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
          const row = "relative flex min-h-11 items-center gap-2 px-4 py-3";
          return (
            <div key={key} data-testid="focus-row" data-tier={item.priority_tier ?? ""}>
              {canLinkDetail(site, to) ? (
                <Link
                  to={to}
                  params={{ id: item.id ?? "" }}
                  search={homeSearch(site)}
                  className={cn(
                    row,
                    "text-fg hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus",
                  )}
                >
                  {body}
                  <ChevronRight className="size-4 shrink-0 text-muted" aria-hidden="true" />
                </Link>
              ) : (
                <div className={row}>{body}</div>
              )}
            </div>
          );
        })}
      </Card>
    </section>
  );
}

const kindLabel = {
  month: "period.kind.month",
  quarter: "period.kind.quarter",
  year: "period.kind.year",
} as const;

/**
 * 現在這一期的目標：月一行大字、季與年一行小字；點了到那個目標。一台都沒設這個月的，
 * 寫一行低調的「還沒設這個月的目標」連到新增（/goals?new=month）。幾台時各台一份、標台名（不合併）。
 */
export function PeriodGoalsLine({ sites }: { sites: SitePeriodGoals[] }) {
  const loaded = sites.filter((s) => s.loaded);
  if (loaded.length === 0) return null;
  const anyMonth = loaded.some((s) => s.goals.some((g) => g.kind === "month"));
  const withGoals = loaded.filter((s) => s.goals.length > 0);
  return (
    <section
      data-testid="today-period-goals"
      aria-label={t("period.title")}
      className="flex flex-col gap-1"
    >
      {withGoals.map(({ site, goals }) => {
        const month = goals.find((g) => g.kind === "month");
        const small = goals.filter((g) => g.kind !== "month");
        return (
          <div key={site.key} className="flex flex-col">
            {month?.goal.goal ? (
              <GoalLink
                site={site}
                id={month.goal.goal.id ?? ""}
                className="text-[15px] font-semibold text-fg"
              >
                {t("period.line", { kind: t(kindLabel.month), title: month.goal.goal.title ?? "" })}
                <SiteRefTag site={site} className="ml-1.5" />
              </GoalLink>
            ) : null}
            {small.length > 0 ? (
              <span className="flex flex-wrap items-center gap-x-3 text-[13px] text-muted">
                {small.map(({ kind, goal }) => (
                  <GoalLink key={kind} site={site} id={goal.goal?.id ?? ""} className="text-muted">
                    {t("period.line", { kind: t(kindLabel[kind]), title: goal.goal?.title ?? "" })}
                  </GoalLink>
                ))}
                {month ? null : <SiteRefTag site={site} />}
              </span>
            ) : null}
          </div>
        );
      })}
      {anyMonth ? null : (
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
