import type { Task } from "@evergenie/sdk-web";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { MessageCircle } from "lucide-react";
import { useState } from "react";
import { ActionButton } from "../components/ActionButton";
import { SiteNotice } from "../components/SiteNotice";
import { LoadFailed, LoadingBlock } from "../components/StateViews";
import { isTaskOpen, StartTaskButton } from "../components/TaskActions";
import { useAgents } from "../data/agents";
import { openTaskRoom } from "../data/answers";
import { refreshAll } from "../data/live";
import { threadsQuery } from "../data/queries";
import { homeSearch, type Site, siteUsable } from "../data/sites";
import { t } from "../i18n/zh-TW";
import { reasonOf } from "../lib/reason";
import { ThreadView } from "../pages/chat/ThreadView";
import type { TaskChatSlot } from "../pages/tasks/TaskPeek";

// 任務看板詳情面板的「跟〈秘書〉討論」分頁（DEV-174、WEB-195）：這張單的專屬工作對話直接在面板裡聊。
// 任務頁不能 import 聊天頁（FEN-27），所以畫面組在外殼這裡、由 router 交給任務頁（跟 GoalChat 同一個做法）。
// 找對話跟「去聊」同一條路（TaskActions 的 GoChatButton：threads 裡 task＝單號、kind＝work）。
// 沒有對話不自動開：session.open 會把整張單當第一句送給秘書、秘書就開工（TSK-22），所以要主人按「開專屬對話」。
// 待做的單不給「開專屬對話」（待做的單不留工作 session，SES-28、WEB-30）：說明＋「開始做」（改成進行中，伺服器開對話並送單）。
// 對話在單所在的那台（`site`）；那台用不了就說，不退回主伺服器（FEN-28）。

function TaskChatPanel({ task, site }: { task: Task; site: Site }) {
  const client = useQueryClient();
  const usable = siteUsable(site);
  const threads = useQuery({ ...threadsQuery(site), enabled: usable });
  const { view } = useAgents(site);
  const who = task.agent ? view(task.agent).name : "";
  const [opened, setOpened] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  if (!usable) return <SiteNotice site={site} className="m-6" />;

  const work = threads.data?.find((th) => th.task === task.id && th.kind === "work");
  const name = work?.name || opened;
  if (name) {
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <div className="flex justify-end px-4 pt-1">
          <Link
            to="/chat/$session"
            params={{ session: name }}
            search={homeSearch(site)}
            className="flex min-h-11 items-center rounded-lg px-3 text-[13px] font-semibold text-accent hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
          >
            {t("tasks.peek.chat.open")}
          </Link>
        </div>
        <div className="flex min-h-0 flex-1 flex-col" data-testid="task-peek-thread">
          <ThreadView
            key={`${site.key}/${name}`}
            name={name}
            home={site}
            summary={work ?? threads.data?.find((th) => th.name === name)}
            showBack={false}
            bare
          />
        </div>
      </div>
    );
  }
  if (threads.isPending) return <LoadingBlock />;
  if (threads.isError && !threads.data) {
    return (
      <div className="px-6 py-6">
        <LoadFailed what={t("tasks.peek.chatAny")} onRetry={() => void threads.refetch()} />
      </div>
    );
  }

  const start = async () => {
    setBusy(true);
    setError("");
    try {
      const session = await openTaskRoom(task, site);
      setOpened(session);
      // 開了對話秘書就照單開工：清單與這張單的狀態一起重抓。
      await Promise.all([
        client.invalidateQueries({ queryKey: threadsQuery(site).queryKey }),
        refreshAll(client, site),
      ]);
    } catch (err) {
      setError(t("tasks.peek.chat.failed", { reason: reasonOf(err) }));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col items-start gap-3 px-6 py-6 text-sm">
      {!isTaskOpen(task) ? (
        <p data-testid="task-peek-chat-ended">{t("tasks.peek.chat.ended")}</p>
      ) : !task.agent ? (
        <p>{t("tasks.peek.chat.noAgent")}</p>
      ) : task.status === "idea" ? (
        <>
          <p data-testid="task-peek-chat-idea">{t("tasks.peek.chat.idea", { name: who })}</p>
          <StartTaskButton task={task} size="page" site={site} />
        </>
      ) : (
        <>
          <p>{t("tasks.peek.chat.hint", { name: who })}</p>
          <ActionButton
            tone="primary"
            busy={busy}
            data-testid="task-peek-chat-start"
            onClick={() => void start()}
          >
            <MessageCircle className="size-[18px]" aria-hidden="true" />
            {t("task.openRoom")}
          </ActionButton>
          {error ? (
            <p role="alert" className="text-danger">
              {error}
            </p>
          ) : null}
        </>
      )}
    </div>
  );
}

export const taskChat: TaskChatSlot = { Panel: TaskChatPanel };
