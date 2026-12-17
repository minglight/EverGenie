import { cn } from "@evergenie/ui";
import { t } from "../i18n/zh-TW";
import { knownTier } from "../lib/priority";

// 重要緊急的小標（DEV-179）：分級（priority_tier）、放了幾天（stale_days）都是伺服器算的（FEN-N3）；
// 「超過了」看到期時間（lib/due.ts 的 isOverdue）。有字、不只靠顏色；顏色只用 token，深淺色都清楚（FEN-7）。
// 「先做」實心紅；「緊急」「超過了」淡紅；「重要」紫（accent）。橘色留給「等你處理」，這裡不用（UXC-12）。
// 首頁「今天三件」、等你處理的卡、今天的待辦、任務清單與看板、待辦清單、詳情頁共用。

const base =
  "inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-xs font-semibold whitespace-nowrap";

const tones = {
  first: "bg-danger text-on-danger",
  urgent: "bg-danger-soft text-danger",
  late: "border border-danger text-danger",
  important: "bg-accent-soft text-accent",
} as const;

export interface PriorityBadgeProps {
  /** 伺服器的 priority_tier；沒有＝不畫分級的字。 */
  tier?: string;
  /** 伺服器的 stale_days：重要的事放了幾天沒動（0＝沒有）。 */
  staleDays?: number;
  /** 過了期限還沒做。 */
  overdue?: boolean;
  className?: string;
}

/** 這一筆要畫的小標（字與顏色）；空陣列＝什麼都不畫。 */
export function priorityTags({
  tier,
  staleDays = 0,
  overdue = false,
}: Omit<PriorityBadgeProps, "className">): {
  key: string;
  text: string;
  tone: keyof typeof tones;
}[] {
  const known = knownTier(tier);
  const stale = staleDays > 0;
  const tags: { key: string; text: string; tone: keyof typeof tones }[] = [];
  if (known === "first") tags.push({ key: "first", text: t("priority.tier.first"), tone: "first" });
  if (known === "important" || (!known && stale))
    tags.push({
      key: "important",
      text: stale ? t("priority.stale", { n: staleDays }) : t("priority.tier.important"),
      tone: "important",
    });
  if (known === "urgent" && !overdue)
    tags.push({ key: "urgent", text: t("priority.tier.urgent"), tone: "urgent" });
  if (overdue) tags.push({ key: "late", text: t("priority.overdue"), tone: "late" });
  if (known === "first" && stale)
    tags.push({
      key: "stale",
      text: t("priority.staleShort", { n: staleDays }),
      tone: "important",
    });
  return tags;
}

export function PriorityBadge({ className, ...props }: PriorityBadgeProps) {
  const tags = priorityTags(props);
  if (tags.length === 0) return null;
  return (
    <span
      data-testid="priority-badge"
      className={cn("inline-flex shrink-0 items-center gap-1", className)}
    >
      {tags.map((tag) => (
        <span key={tag.key} data-tier={tag.key} className={cn(base, tones[tag.tone])}>
          {tag.text}
        </span>
      ))}
    </span>
  );
}
