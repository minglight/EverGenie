// 「記這組」下面的對話（FIT-21）：這次訓練每組跟秘書說的話（靠右）與她的回覆（靠左），還沒回時「…」思考中。
import { useEffect, useRef, useState } from "react";
import { HELPER_FALLBACK, LATE_LINE, type Talk, talkState } from "./talk";

/** 預設只列最近幾則，其他收在「看更早的」：練了二十組也不會把教練說、挑器材擠下去（FIT-19）。 */
export const TALK_SHOWN = 3;

const bubble =
  "min-w-0 max-w-full whitespace-pre-wrap px-3 py-2 text-sm leading-relaxed [overflow-wrap:anywhere]";

export function TalkThread({ talks, names }: { talks: Talk[]; names: Record<string, string> }) {
  // 「…」最多轉 10 分鐘：有思考中的就每 30 秒重畫一次，時間到了自己換成「她還在忙」。
  const [, setTick] = useState(0);
  const now = new Date();
  const anyThinking = talks.some((t) => talkState(t, now) === "thinking");
  useEffect(() => {
    if (!anyThinking) return;
    const h = setInterval(() => setTick((n) => n + 1), 30_000);
    return () => clearInterval(h);
  }, [anyThinking]);

  const [all, setAll] = useState(false);
  const hidden = all ? 0 : Math.max(0, talks.length - TALK_SHOWN);
  const shown = talks.slice(hidden);

  // 新增一則時捲到最新那則；收到回覆時只有對話就在畫面附近才捲（他捲到下面挑器材時不把頁面拉走）。
  // 第一次畫出來不捲（不要一進頁面就跳）。
  const lastRef = useRef<HTMLLIElement>(null);
  const count = talks.length;
  const replied = talks.filter((t) => t.reply).length;
  const prev = useRef<{ count: number; replied: number } | null>(null);
  useEffect(() => {
    const p = prev.current;
    prev.current = { count, replied };
    const el = lastRef.current;
    if (!p || !el) return;
    const added = count > p.count;
    const r = el.getBoundingClientRect?.();
    const near = !!r && r.bottom > -200 && r.top < window.innerHeight + 200;
    if (added || (replied > p.replied && near)) {
      el.scrollIntoView?.({ block: "nearest", behavior: "smooth" });
    }
  }, [count, replied]);

  if (talks.length === 0) return null;
  return (
    <div className="flex flex-col gap-3">
      {hidden > 0 ? (
        <button
          type="button"
          onClick={() => setAll(true)}
          className="min-h-11 self-center rounded-lg px-3 text-sm font-medium text-accent hover:bg-hover"
        >
          看更早的（{hidden} 則）
        </button>
      ) : null}
      <ol data-testid="set-talks" aria-label="這次跟秘書說的" className="flex flex-col gap-3">
        {shown.map((t, i) => {
          const name = names[t.reply_by || t.agent] || HELPER_FALLBACK;
          const state = talkState(t, now);
          return (
            <li
              key={t.id}
              ref={i === shown.length - 1 ? lastRef : undefined}
              data-testid="set-talk"
              data-state={state}
              className="flex min-w-0 flex-col gap-2 scroll-mb-4"
            >
              <div className="flex min-w-0 flex-col items-end gap-1 pl-8">
                {t.summary ? <span className="text-xs text-muted">{t.summary}</span> : null}
                <p
                  data-testid="talk-mine"
                  className={`${bubble} rounded-[18px_18px_6px_18px] bg-accent text-accent-fg`}
                >
                  {t.text}
                </p>
              </div>
              <div className="flex min-w-0 flex-col items-start gap-1 pr-8">
                <span className="text-xs text-muted">{name}</span>
                {state === "replied" ? (
                  <p
                    data-testid="talk-reply"
                    className={`${bubble} rounded-[18px_18px_18px_6px] border border-border bg-bg text-fg`}
                  >
                    {t.reply}
                  </p>
                ) : state === "thinking" ? (
                  <span
                    role="status"
                    aria-label={`${name}思考中`}
                    data-testid="talk-thinking"
                    className="flex gap-1 rounded-[18px_18px_18px_6px] border border-border bg-bg px-3 py-3"
                  >
                    <span className="hg-dot size-[7px] rounded-full bg-muted" />
                    <span className="hg-dot size-[7px] rounded-full bg-muted" />
                    <span className="hg-dot size-[7px] rounded-full bg-muted" />
                  </span>
                ) : (
                  <p data-testid="talk-note" className="text-xs text-muted">
                    {state === "late" ? LATE_LINE : t.send_error}
                  </p>
                )}
              </div>
            </li>
          );
        })}
      </ol>
    </div>
  );
}
