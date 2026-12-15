import { Dialog } from "@base-ui/react/dialog";
import type { Task } from "@evergenie/sdk-web";
import { Segmented, showToast } from "@evergenie/ui";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useRouter, useSearch } from "@tanstack/react-router";
import { Maximize2, X } from "lucide-react";
import {
  type ComponentType,
  createContext,
  type RefObject,
  useCallback,
  useContext,
  useRef,
} from "react";
import { useAgents } from "../data/agents";
import { flushDeferred } from "../data/deferred";
import { taskQuery } from "../data/queries";
import {
  homePending,
  PRIMARY,
  resolveHome,
  type Site,
  type SiteRef,
  siteUsable,
  useSites,
} from "../data/sites";
import { t } from "../i18n/zh-TW";
import {
  type PeekSearch,
  type PeekTab,
  peekSearch,
  peekTarget,
  withoutPeek,
} from "../lib/taskPeekSearch";
import { LoadingBlock, NotFoundBlock } from "./StateViews";
import { TaskView } from "./TaskView";

/**
 * 面板「討論」分頁的畫面（這張單的專屬工作對話）。任務頁不能 import 聊天頁（FEN-27），
 * 所以畫面組在外殼（`shell/TaskChat.tsx`）、由 router 交進來，跟 Goal 頁的聊天欄同一個做法（WEB-82）。
 * 聊天頁開的面板不給這個（本來就在聊天）：只有細節、沒有分頁切換。
 */
export interface TaskChatSlot {
  Panel: ComponentType<{ task: Task; site: Site }>;
}

/**
 * 點開面板的元素（卡片、任務橫幅…）沒了的話（卡片換欄重畫、重新整理），照 `data-peek-target` 找同一張單的。
 * 面板「討論」分頁裡的任務橫幅也掛這個標記，但它跟著面板一起消失，跳過。
 */
function openerOf(id: string, siteKey: string): HTMLElement | null {
  const sel = `[data-peek-target="${CSS.escape(peekTarget(siteKey, id))}"]`;
  for (const el of document.querySelectorAll<HTMLElement>(sel)) {
    if (!el.closest('[data-testid="task-peek"]')) return el;
  }
  return null;
}

// 點卡片推出來的那筆網址：歷史紀錄的 state 記 peekPushed（見 useTaskPeek）。
const PEEK_PUSHED = { peekPushed: true };

/**
 * 開、關面板與換分頁（任務看板、聊天頁共用）：面板開哪張記在網址（`?peek=`，lib/taskPeekSearch.ts），
 * 只改 search、路徑不變（聊天頁還在同一串）。
 * - 開：推一筆網址（上一頁就關掉），那筆的歷史 state 記 peekPushed；先把等 5 秒的移動送出（面板讀伺服器的狀態、
 *   也能在面板再改狀態，FEN-20）。
 * - 關：推出來的那筆退回去（`history.back`）；不是推出來的（書籤、新分頁直接開到 ?peek=）replace 拿掉參數、不多留一筆。
 *   記在歷史紀錄而不是元件裡：從面板換頁再上一頁回來、重新整理，都還認得，不會多出一次按了沒反應的上一頁。
 * - 換分頁：replace，state 照留。
 * `opener` 是點開它的元素，關了焦點回那裡。
 */
export function useTaskPeek() {
  const navigate = useNavigate();
  const router = useRouter();
  const search = useSearch({ strict: false }) as PeekSearch;
  const opener = useRef<HTMLElement | null>(null);
  // 網址參數用 search 函式改（保留其他參數）；路徑留在原地（"."）。各頁 search 的型別不同，這裡只碰面板的三個。
  const go = useCallback(
    (
      update: (prev: Record<string, unknown>) => Record<string, unknown>,
      opts: { replace?: boolean; pushed?: boolean },
    ) =>
      void navigate({
        to: ".",
        search: update as never,
        state: (prev) => (opts.pushed ? { ...prev, ...PEEK_PUSHED } : prev),
        replace: opts.replace,
      }),
    [navigate],
  );
  const open = useCallback(
    (site: Pick<SiteRef, "key">, id: string, el?: HTMLElement | null) => {
      flushDeferred();
      opener.current = el ?? null;
      go((prev) => ({ ...prev, ...peekSearch(site.key, id) }), { pushed: true });
    },
    [go],
  );
  const close = useCallback(() => {
    if ((router.state.location.state as { peekPushed?: boolean }).peekPushed) {
      router.history.back();
      return;
    }
    go((prev) => withoutPeek(prev), { replace: true });
  }, [router, go]);
  const setTab = useCallback(
    (tab: PeekTab) =>
      go((prev) => ({ ...prev, peekTab: tab === "chat" ? "chat" : undefined }), {
        replace: true,
      }),
    [go],
  );
  return {
    peek: { peek: search.peek, peekHome: search.peekHome, peekTab: search.peekTab },
    open,
    close,
    setTab,
    opener,
  };
}

/**
 * 頁面裡的任務連結（聊天頁的任務橫幅、角色欄「她手上的事」）開面板用：有開面板的頁面（桌機聊天頁）才提供，
 * 其他地方拿到 null 就照連結原本的樣子換頁（手機、Goal 頁旁邊的聊天、任務頁面板裡的聊天）。
 */
export const TaskPeekOpener = createContext<
  ((site: Pick<SiteRef, "key">, id: string, el: HTMLElement) => void) | null
>(null);
export const useTaskPeekOpener = () => useContext(TaskPeekOpener);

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
 * 任務的詳情面板（DEV-174、WEB-195）：任務看板點卡片、聊天頁點任務橫幅或角色欄的任務，從右邊滑出、浮在看板上（左邊淡淡的遮罩，看板還看得到）。
 * 開哪張由網址決定（`?peek=`，見 lib/taskPeekSearch.ts）：上一頁關掉、重新整理再打開。關：右上 X、Esc、點遮罩；
 * 關了焦點回到那張卡。兩個分頁：「細節」（跟今天頁右欄同一個 TaskView：改狀態、編輯、驗收退回、Close 都在裡面）、
 * 「跟〈秘書〉討論」（這張單的專屬對話）。單在哪台就對哪台（`peekHome`），那台用不了就說，不退回主伺服器（FEN-28）。
 */
export function TaskPeek({
  peek,
  chat,
  onClose,
  onTab,
  opener,
}: {
  /** 網址上的面板參數；沒有 `peek` 就是關著。 */
  peek: PeekSearch;
  /** 「討論」分頁的畫面；不給（聊天頁）就只有細節、不畫分頁切換。 */
  chat?: TaskChatSlot;
  onClose: () => void;
  onTab: (tab: PeekTab) => void;
  /** 點開面板的元素：關了焦點回這裡；不在畫面上了再照 `data-peek-target` 找。 */
  opener?: RefObject<HTMLElement | null>;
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
          finalFocus={() => {
            const el = opener?.current;
            if (el?.isConnected) return el;
            return shown.peek ? (openerOf(shown.peek, shown.peekHome ?? "") ?? true) : true;
          }}
          className="fixed inset-y-0 right-0 z-50 flex w-[min(640px,90vw)] flex-col rounded-l-[20px] bg-surface shadow-[var(--shadow-pop)] outline-none transition-transform duration-200 ease-out motion-reduce:transition-none data-[ending-style]:translate-x-full data-[starting-style]:translate-x-full"
        >
          {shown.peek ? (
            <PeekBody
              key={`${shown.peekHome ?? ""}/${shown.peek}`}
              id={shown.peek}
              home={shown.peekHome}
              tab={chat && shown.peekTab === "chat" ? "chat" : "detail"}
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
            // 任務頁回清單；聊天頁（沒有「討論」分頁）只關面板、留在這一串。
            {...(chat
              ? { backLabel: t("task.back"), to: "/tasks" as const }
              : { backLabel: t("tasks.peek.close"), onBack: onClose })}
          />
        )
      ) : (
        <>
          {chat ? (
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
          ) : null}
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
