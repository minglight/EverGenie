import type { WaitingReason } from "@evergenie/sdk-web";
import { Avatar, Card, cn } from "@evergenie/ui";
import { Link } from "@tanstack/react-router";
import { Bell, ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { SiteRefTag } from "../../components/SiteTag";
import { homeSearch } from "../../data/sites";
import { t } from "../../i18n/zh-TW";
import { preview, waitedFor } from "../../lib/format";
import { toneBadge } from "../../lib/statusTone";
import { type SitedThread, useSiteViews } from "./merged";

export function SectionHeading({
  title,
  count,
  action,
}: {
  title: string;
  count?: number;
  action?: ReactNode;
}) {
  return (
    <div className="flex items-baseline justify-between">
      <h2 className="font-display text-lg font-bold">
        {title}
        {count !== undefined ? (
          <span className="ml-1.5 font-medium text-muted">{count}</span>
        ) : null}
      </h2>
      {action}
    </div>
  );
}

const reasonKeys = {
  permission: "waiting.permission",
  question: "waiting.question",
  approval: "waiting.approval",
  reminder: "waiting.reminder",
  work_queue: "waiting.workQueue",
} as const satisfies Record<WaitingReason, string>;

// 等你處理的討論串：點了到 /chat/$session（別台的帶 ?home=）。看多台時每列標台名。
export function WaitingThreads({ threads, now }: { threads: SitedThread[]; now: Date }) {
  const viewOf = useSiteViews();
  if (threads.length === 0) return null;
  return (
    <section className="flex flex-col gap-2.5">
      <SectionHeading title={t("today.threads")} count={threads.length} />
      <Card className="divide-y divide-border overflow-hidden">
        {threads.map(({ site, key, thread }) => {
          const agent = viewOf(site, thread.agent);
          const reason = thread.waiting?.[0];
          const line = [reason ? t(reasonKeys[reason]) : "", preview(thread.last_preview, 40)]
            .filter(Boolean)
            .join(" · ");
          return (
            <Link
              key={key}
              to="/chat/$session"
              params={{ session: thread.name ?? "" }}
              search={homeSearch(site)}
              className="flex min-h-16 items-center gap-3 px-3.5 py-2.5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus"
            >
              <Avatar
                name={agent.name}
                color={agent.color}
                colorDark={agent.colorDark}
                src={agent.avatarUrl}
                size={40}
                waiting
              />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate text-[15px] font-semibold">
                    {thread.title || agent.name}
                  </span>
                  <SiteRefTag site={site} />
                </span>
                {line ? <span className="truncate text-[13px] text-muted">{line}</span> : null}
              </span>
              <span className="shrink-0 text-xs text-muted">
                {waitedFor(thread.status_since, now)}
              </span>
            </Link>
          );
        })}
      </Card>
    </section>
  );
}

// 有新訊息的對話（DEV-153）：秘書說了、你還沒看的（例：新家第一位秘書上班後的招呼）。已經在「要你回答的討論串」的不重複。
// 點了到 /chat/$session（別台的帶 ?home=），看過就不列了。看多台時每列標台名。
export function NewMessageThreads({ threads }: { threads: SitedThread[] }) {
  const viewOf = useSiteViews();
  if (threads.length === 0) return null;
  return (
    <section data-testid="today-new-messages" className="flex flex-col gap-2.5">
      <SectionHeading title={t("today.newMessages")} count={threads.length} />
      <Card className="divide-y divide-border overflow-hidden">
        {threads.map(({ site, key, thread }) => {
          const agent = viewOf(site, thread.agent);
          const line = preview(thread.last_preview, 40);
          return (
            <Link
              key={key}
              to="/chat/$session"
              params={{ session: thread.name ?? "" }}
              search={homeSearch(site)}
              className="flex min-h-16 items-center gap-3 px-3.5 py-2.5 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus"
            >
              <Avatar
                name={agent.name}
                color={agent.color}
                colorDark={agent.colorDark}
                src={agent.avatarUrl}
                size={40}
              />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate text-[15px] font-semibold">
                    {thread.title || agent.name}
                  </span>
                  <SiteRefTag site={site} />
                </span>
                {line ? <span className="truncate text-[13px] text-muted">{line}</span> : null}
              </span>
              <span
                role="img"
                aria-label={t("chat.row.unread", { n: thread.unread })}
                className={cn(
                  "box-border flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full px-1.5 text-xs font-semibold",
                  toneBadge.fresh,
                )}
              >
                {thread.unread}
              </span>
            </Link>
          );
        })}
      </Card>
    </section>
  );
}

// 「等你處理」與「新訊息」（DEV-180）：放得下（容器寬 ≥ 48rem）就並排、等你處理在左；放不下上下疊。
// 其中一邊是空的就不分欄，另一邊用滿整寬。
export function SideBySide({ left, right }: { left: ReactNode; right: ReactNode }) {
  if (!left || !right) return <>{left || right}</>;
  return (
    <div data-testid="today-side-by-side" className="@container">
      <div className="grid items-start gap-[22px] @3xl:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-[22px]">{left}</div>
        <div className="flex min-w-0 flex-col gap-[22px]">{right}</div>
      </div>
    </div>
  );
}

// 未讀訊息 N 則：一列，連到 /messages。
export function UnreadRow({ unread }: { unread: number }) {
  return (
    <Link
      to="/messages"
      className="block rounded-[18px] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
    >
      <Card className="flex min-h-[52px] items-center gap-3 px-4">
        <Bell className="size-[18px] text-accent" strokeWidth={1.8} aria-hidden="true" />
        <span
          className={
            unread > 0 ? "flex-1 text-[15px] font-medium" : "flex-1 text-[15px] text-muted"
          }
        >
          {unread > 0 ? t("today.unread", { n: unread }) : t("today.unread.none")}
        </span>
        <ChevronRight className="size-[18px] text-muted" aria-hidden="true" />
      </Card>
    </Link>
  );
}
