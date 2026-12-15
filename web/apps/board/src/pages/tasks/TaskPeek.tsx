import { Dialog } from "@base-ui/react/dialog";
import type { Task } from "@evergenie/sdk-web";
import { Segmented, showToast } from "@evergenie/ui";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Maximize2, X } from "lucide-react";
import { type ComponentType, useRef } from "react";
import { LoadingBlock, NotFoundBlock } from "../../components/StateViews";
import { TaskView } from "../../components/TaskView";
import { useAgents } from "../../data/agents";
import { taskQuery } from "../../data/queries";
import {
  homePending,
  PRIMARY,
  resolveHome,
  type Site,
  siteUsable,
  useSites,
} from "../../data/sites";
import { t } from "../../i18n/zh-TW";
import type { PeekSearch, PeekTab } from "./taskPeekSearch";

/**
 * 面板「討論」分頁的畫面（這張單的專屬工作對話）。任務頁不能 import 聊天頁（FEN-27），
 * 所以畫面組在外殼（`shell/TaskChat.tsx`）、由 router 交進來，跟 Goal 頁的聊天欄同一個做法（WEB-82）。
 */
export interface TaskChatSlot {
  Panel: ComponentType<{ task: Task; site: Site }>;
}

/** 看板上那張卡的連結：面板關掉時焦點回到這裡（卡片換了欄會重畫，所以關的時候才找）。 */
function cardLink(id: string, siteKey: string): HTMLElement | null {
  const sel = `[data-testid="task-board-card"][data-id="${CSS.escape(id)}"][data-site="${CSS.escape(siteKey)}"] a`;
  return document.querySelector<HTMLElement>(sel);
}

/** 焦點在可以打字的地方（輸入框、多行輸入、下拉、可編輯區）。 */
function isEditing(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return (
    target.isContentEditable ||
    target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement
  );
}

/**
 * 任務看板的詳情面板（DEV-174、WEB-195）：點卡片從右邊滑出、浮在看板上（左邊淡淡的遮罩，看板還看得到）。
 * 開哪張由網址決定（`?peek=`，見 taskPeekSearch.ts）：上一頁關掉、重新整理再打開。關：右上 X、Esc、點遮罩；
 * 關了焦點回到那張卡。兩個分頁：「細節」（跟今天頁右欄同一個 TaskView：改狀態、編輯、驗收退回、Close 都在裡面）、
 * 「跟〈秘書〉討論」（這張單的專屬對話）。單在哪台就對哪台（`peekHome`），那台用不了就說，不退回主伺服器（FEN-28）。
 */
export function TaskPeek({
  peek,
  chat,
  onClose,
  onTab,
}: {
  /** 網址上的面板參數；沒有 `peek` 就是關著。 */
  peek: PeekSearch;
  chat?: TaskChatSlot;
  onClose: () => void;
  onTab: (tab: PeekTab) => void;
}) {
  const popup = useRef<HTMLDivElement>(null);
  // 關的動畫播完前內容照舊畫上一張（網址已經沒有 peek 了）。
  const last = useRef<PeekSearch>(peek);
  if (peek.peek) last.current = peek;
  const shown = last.current;
  return (
    <Dialog.Root
      open={Boolean(peek.peek)}
      onOpenChange={(open, details) => {
        if (open) return;
        // 正在打字（就地編輯、退回理由、聊天輸入框）按 Esc 是取消那一格，不是關面板。
        if (details.reason === "escape-key" && isEditing(details.event.target)) {
          details.cancel();
          return;
        }
        onClose();
      }}
    >
      <Dialog.Portal>
        {/* 淡淡的遮罩：看板還看得到；點了關面板。 */}
        <Dialog.Backdrop
          data-testid="task-peek-backdrop"
          className="fixed inset-0 z-40 bg-scrim/50 transition-opacity duration-200 motion-reduce:transition-none data-[ending-style]:opacity-0 data-[starting-style]:opacity-0"
        />
        <Dialog.Popup
          ref={popup}
          aria-modal="true"
          data-testid="task-peek"
          // 打開時焦點放在面板本身（讀屏先念標題）；關掉回到剛點的那張卡。
          initialFocus={popup}
          finalFocus={() =>
            shown.peek ? (cardLink(shown.peek, shown.peekHome ?? "") ?? true) : true
          }
          className="fixed inset-y-0 right-0 z-50 flex w-[min(640px,90vw)] flex-col rounded-l-[20px] bg-surface shadow-[var(--shadow-pop)] outline-none transition-transform duration-200 ease-out motion-reduce:transition-none data-[ending-style]:translate-x-full data-[starting-style]:translate-x-full"
        >
          {shown.peek ? (
            <PeekBody
              key={`${shown.peekHome ?? ""}/${shown.peek}`}
              id={shown.peek}
              home={shown.peekHome}
              tab={shown.peekTab === "chat" ? "chat" : "detail"}
              chat={chat}
              onTab={onTab}
              onClose={onClose}
            />
          ) : null}
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

function PeekBody({
  id,
  home,
  tab,
  chat,
  onTab,
  onClose,
}: {
  id: string;
  home: string | undefined;
  tab: PeekTab;
  chat?: TaskChatSlot;
  onTab: (tab: PeekTab) => void;
  onClose: () => void;
}) {
  const sites = useSites();
  const site = resolveHome(sites, home);
  const usable = !!site && siteUsable(site);
  const task = useQuery({ ...taskQuery(id, site ?? PRIMARY), enabled: usable }).data ?? undefined;
  const { view } = useAgents(site ?? PRIMARY);
  const agent = task?.agent ? view(task.agent).name : "";

  return (
    <>
      <div className="flex items-start gap-1 border-b border-border py-2 pr-2 pl-6">
        <Dialog.Title className="min-w-0 flex-1 py-2.5 text-[15px] leading-snug font-semibold break-words">
          <span className="mr-2 font-mono text-[13px] font-medium text-muted">{id}</span>
          {task?.title ?? ""}
        </Dialog.Title>
        <Link
          to="/tasks/$id"
          params={{ id }}
          search={home ? { home } : {}}
          data-testid="task-peek-open-page"
          className="flex min-h-11 shrink-0 items-center gap-1.5 rounded-lg px-3 text-sm font-semibold text-accent hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
        >
          <Maximize2 className="size-4" aria-hidden="true" />
          {t("tasks.peek.openPage")}
        </Link>
        <Dialog.Close
          aria-label={t("tasks.peek.close")}
          data-testid="task-peek-close"
          className="flex size-11 shrink-0 items-center justify-center rounded-full text-muted hover:bg-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-focus"
        >
          <X className="size-5" aria-hidden="true" />
        </Dialog.Close>
      </div>
      {!site ? (
        homePending(sites) ? (
          <LoadingBlock />
        ) : (
          <NotFoundBlock
            title={t("site.detail.unknown")}
            hint={t("site.detail.unknown.hint", { home: home ?? "" })}
            backLabel={t("task.back")}
            to="/tasks"
          />
        )
      ) : (
        <>
          <div className="px-6 pt-3">
            <Segmented
              options={[
                { value: "detail" as const, label: t("tasks.peek.detail") },
                {
                  value: "chat" as const,
                  label: agent ? t("tasks.peek.chat", { name: agent }) : t("tasks.peek.chatAny"),
                },
              ]}
              value={tab}
              onChange={onTab}
              ariaLabel={t("tasks.peek.tabs")}
            />
          </div>
          <div className="flex min-h-0 flex-1 flex-col">
            {tab === "detail" ? (
              // 細節：跟今天頁右欄同一個 TaskView（embedded）。這裡沒有 A／R 捷徑，不畫鍵帽。
              // 「開專屬對話」「去聊」照 TaskView 原本的做法開到聊天頁（換頁後面板跟著關；上一頁回來面板還在）。
              <TaskView
                id={id}
                site={site}
                embedded
                keycaps={false}
                onDone={(kind) => {
                  if (kind === "delete") onClose();
                  else if (kind === "accept" || kind === "reject")
                    showToast(
                      t(
                        kind === "accept"
                          ? "answer.task.toastAccepted"
                          : "answer.task.toastRejected",
                        { id },
                      ),
                    );
                }}
              />
            ) : task ? (
              chat ? (
                <chat.Panel task={task} site={site} />
              ) : null
            ) : (
              // 單還沒讀到：讀取中、那台用不了、找不到這張，照 TaskView 原本的說法。
              <TaskView id={id} site={site} embedded keycaps={false} />
            )}
          </div>
        </>
      )}
    </>
  );
}
