import type { Reminder } from "@evergenie/sdk-web";
import { Link } from "@tanstack/react-router";
import { MessageCircle } from "lucide-react";
import { actionButtonClass } from "../../components/ActionButton";
import { primaryOf, useAgents } from "../../data/agents";
import { homeSearch, PRIMARY, type SiteRef } from "../../data/sites";
import { t } from "../../i18n/zh-TW";
import { chatDraftKey, seedDraft } from "../../lib/draft";

// 待辦「跟秘書討論」（DEV-180，主人 2026-12-17：「待辦有時候也會需要跟秘書討論」）：
// 到負責這筆的秘書的主要討論串，輸入框先起好頭「我想聊一下待辦「內容」（R-n）：」（那串已經有草稿就不蓋，FEN-23）。
// 跟習慣的「跟秘書討論修改」、任務單的「跟 X 討論」同一個做法。沒有負責的秘書、或那位停用了就不給這顆。

/** 起頭那一句。 */
function reminderChatDraft(r: Pick<Reminder, "id" | "content">): string {
  return t("reminder.chat.draft", { content: r.content ?? "", id: r.id ?? "" });
}

/** 要開哪一串、草稿存哪、按鈕寫誰；沒有能討論的秘書回 undefined。 */
function useReminderChat(r: Reminder, site: SiteRef) {
  const agents = useAgents(site);
  const owner = r.owner ?? "";
  if (!owner || !agents.all.some((a) => a.id === owner && a.enabled)) return undefined;
  const session = primaryOf(owner, site.key);
  return {
    session,
    name: agents.view(owner).name,
    seed: () =>
      seedDraft(
        chatDraftKey(site.key === "" ? session : `${site.key}/${session}`),
        reminderChatDraft(r),
      ),
  };
}

/**
 * 「跟 〈名字〉 討論」：look=button 是詳情頁頁首的按鈕；look=item 是清單「⋯」裡的一項（className 由選單給）。
 * onOpened：選單要先關起來。
 */
export function ReminderChatLink({
  reminder,
  site = PRIMARY,
  look = "button",
  className,
  onOpened,
}: {
  reminder: Reminder;
  site?: SiteRef;
  look?: "button" | "item";
  className?: string;
  onOpened?: () => void;
}) {
  const chat = useReminderChat(reminder, site);
  if (!chat) return null;
  return (
    <Link
      to="/chat/$session"
      params={{ session: chat.session }}
      search={homeSearch(site)}
      data-testid="reminder-chat"
      onClick={() => {
        chat.seed();
        onOpened?.();
      }}
      className={
        look === "button" ? actionButtonClass("outline", "page", "gap-1.5 px-4") : className
      }
    >
      {look === "button" ? <MessageCircle className="size-4" aria-hidden="true" /> : null}
      {t("reminder.chat", { name: chat.name })}
    </Link>
  );
}
