// 習慣頁面共用的小零件：載入用的 hook（可以定時刷新）、本週進度條、規則說明、「約一個新習慣」。
import { onLiveChange, seedChatDraft } from "@evergenie/sdk-web";
import { Button, dailyAddClass, Sheet } from "@evergenie/ui";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  type Habit,
  type HabitStatus,
  type PendingMark,
  type RuleSection,
  soleAgent,
  withPendingMarks,
} from "./habits";
import { reasonOf } from "./store";

export interface Loaded<T> {
  data: T | undefined;
  error: string;
  reload: () => void;
}

/** 載一次、之後可以 reload；pollMs > 0 時定時再載一次（程式算完約 2 秒後才更新 status，所以頁面每 3 秒看一次）。 */
export function useLoad<T>(fn: () => Promise<T>, pollMs = 0): Loaded<T> {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  useEffect(() => {
    let live = true;
    const run = () =>
      fnRef
        .current()
        .then((d) => {
          if (!live) return;
          setError("");
          setData(d);
        })
        .catch((e: unknown) => {
          if (!live) return;
          console.warn("讀取失敗", e);
          setError(reasonOf(e));
        });
    void run();
    const timer = pollMs > 0 ? setInterval(run, pollMs) : undefined;
    return () => {
      live = false;
      if (timer) clearInterval(timer);
    };
  }, [tick, pollMs]);
  // 重讀時先清掉錯誤：畫面回到「載入中」，再失敗才又顯示錯誤，不會按了「再試一次」像沒反應（HAB-12）。
  const reload = useCallback(() => {
    setError("");
    setTick((n) => n + 1);
  }, []);
  // 套件的程式算好進度、秘書幫你打了卡：今天頁的卡片（沒有輪詢）也跟著重讀（PKG-49）。
  // 部署前就開著的舊看板外殼沒有 onLiveChange（共用模組是外殼給的）：沒有就不接，頁面照常能用（PKG-49）。
  useEffect(
    () => (typeof onLiveChange === "function" ? onLiveChange("habits.", reload) : undefined),
    [reload],
  );
  return { data, error, reload };
}

// 先改掉的畫面最多留這麼久（程式約 2 秒重算、頁面每 3 秒讀一次）。
const PENDING_MS = 10_000;

/**
 * 打卡／撤銷送出後、程式重算好之前先改掉畫面（DEV-156 U-20）：習慣頁的卡片與習慣欄（DEV-180）共用。
 * base 是送出當下那份進度的時間，程式重算好（computedAt 變了）就自動換回真的；最多留 PENDING_MS，免得程式沒重算時一直顯示猜的。
 * 同一份進度底下連續按好幾下（勾了甲再勾乙）時，動作照順序都套上去，前一個不會彈回去。
 * 回傳要顯示的進度，跟送出成功後要呼叫的 `mark`。
 */
export function usePendingStatus(
  habit: Pick<Habit, "subtasks" | "allowMiss">,
  real: HabitStatus | undefined,
  today: string,
): { status: HabitStatus | undefined; mark: (m: PendingMark) => void } {
  const [pending, setPending] = useState<{ marks: PendingMark[]; base: string } | null>(null);
  const stamp = useRef(0);
  const status =
    real && pending && real.computedAt === pending.base
      ? withPendingMarks(habit, real, today, pending.marks)
      : real;
  const mark = (m: PendingMark) => {
    if (!real) return;
    const base = real.computedAt;
    setPending((p) => ({ marks: p && p.base === base ? [...p.marks, m] : [m], base }));
    // 最後一次動作之後 PENDING_MS 還沒重算好才收（中間又按了就重新算時間）。
    const mine = ++stamp.current;
    setTimeout(() => {
      if (stamp.current === mine) setPending(null);
    }, PENDING_MS);
  };
  return { status, mark };
}

/** 打卡之後：程式約 2 秒重算進度，2.5 秒與 5 秒各重讀一次（不用等下一次輪詢；今天頁、待辦頁的習慣欄沒有輪詢）。 */
export function reloadAfterCheckin(reload: () => void): void {
  for (const ms of [2500, 5000]) setTimeout(reload, ms);
}

/** 本週進度條：done / need。 */
export function WeekBar({ done, need, testId }: { done: number; need: number; testId?: string }) {
  const pct = need > 0 ? Math.min(100, Math.round((done / need) * 100)) : 0;
  return (
    <div
      role="progressbar"
      aria-label="本週進度"
      aria-valuemin={0}
      aria-valuemax={need}
      aria-valuenow={done}
      data-testid={testId}
      className="h-2.5 w-full overflow-hidden rounded-full bg-surface-2"
    >
      <div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} />
    </div>
  );
}

/** 規則說明的三段（怎樣算完成／怎樣拿點／現在進度），每一欄標題跟內容分開（DEV-142）。 */
export function RuleList({ sections }: { sections: RuleSection[] }) {
  return (
    <div className="flex flex-col gap-4">
      {sections.map((s) => (
        <section key={s.id} data-testid={`rules-${s.id}`} className="flex flex-col gap-2">
          <h3 className="text-base font-bold">{s.title}</h3>
          {/* 小標題與內容要一眼分得開：小標題主色、粗、帶左邊色條；內容一般字重、行距鬆一點，每項之間細線隔開。 */}
          <dl className="flex flex-col divide-y divide-border rounded-xl border border-border bg-surface px-3">
            {s.rows.map(([label, value]) => (
              <div key={label} className="flex flex-col gap-1 py-2.5">
                <dt className="border-l-2 border-accent pl-2 text-xs font-bold tracking-wide text-accent">
                  {label}
                </dt>
                <dd className="pl-2.5 text-sm leading-relaxed text-fg">{value}</dd>
              </div>
            ))}
          </dl>
        </section>
      ))}
    </div>
  );
}

/** 幫主人在聊天起個頭；舊外殼（部署前就開著的分頁）沒有這個函式就跳過，聊天照樣打得開（PKG-49）。 */
function seedDraft(session: string, text: string): void {
  if (typeof seedChatDraft === "function") seedChatDraft(session, text);
}

/** 跟約這個習慣的秘書聊怎麼改：打開她的聊天、先起好頭（DEV-142）。 */
export function DiscussLink({ habit }: { habit: Pick<Habit, "id" | "name" | "agent"> }) {
  return (
    <a
      href={`/chat/${habit.agent}`}
      data-testid="habit-discuss"
      onClick={() => seedDraft(habit.agent, `我想調整習慣「${habit.name}」（${habit.id}）：`)}
      className="inline-flex min-h-11 items-center justify-center rounded-full border border-border px-4 text-sm text-fg no-underline outline-none focus-visible:outline-2 focus-visible:outline-focus"
    >
      跟秘書討論修改
    </a>
  );
}

/** 卡片上的「怎麼算」按鈕（DEV-156 U-14，以前叫「規則」）：點了從底部跳出完整規則，最上面可以直接找秘書討論修改。 */
export function RuleButton({
  habit,
  sections,
}: {
  habit: Pick<Habit, "id" | "name" | "agent">;
  sections: RuleSection[];
}) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        data-testid="habit-rules"
        onClick={() => setOpen(true)}
        className="min-h-11 shrink-0 rounded-full border border-border px-3 text-sm text-fg"
      >
        怎麼算
      </button>
      <Sheet open={open} onOpenChange={setOpen} title={`${habit.name}怎麼算`}>
        <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto px-4 pb-2">
          {/* 討論鈕放最上面：抽屜打開時焦點會跳到第一個能按的東西，放下面會整個捲到底。 */}
          <DiscussLink habit={habit} />
          <RuleList sections={sections} />
        </div>
      </Sheet>
    </>
  );
}

const NEW_HABIT_DRAFT = "我想約一個新習慣：";

/**
 * 約新習慣：先選跟哪位秘書約，幫主人在那串聊天起個頭再打開（DEV-142）；聊出提示、兩分鐘版本後由秘書寫進來。
 * 只有一位秘書就不問，按了直接開她的聊天、起好頭（HAB-22，DEV-157）。
 * 習慣頁與習慣欄（今天頁、待辦頁，DEV-180）共用這一個（HAB-22）。names 是職位 id → 秘書名字（loadAgentNames）。
 */
export function NewHabit({
  names,
  look = "primary",
  label = "約一個新習慣",
  ariaLabel,
}: {
  names: Record<string, string> | undefined;
  /** primary：實心主色鈕（習慣頁）；link：主色字（習慣欄的「＋ 新增」與欄底，DEV-180）。 */
  look?: "primary" | "link";
  label?: string;
  ariaLabel?: string;
}) {
  const [open, setOpen] = useState(false);
  const sole = soleAgent(names);
  // 欄頂「＋ 新增」跟每日、待辦欄同一個樣子（看板的 dailyAddClass）。
  const linkCls = dailyAddClass;
  if (sole) {
    return (
      <a
        href={`/chat/${sole}`}
        data-testid="habit-new"
        data-agent={sole}
        aria-label={ariaLabel}
        onClick={() => seedDraft(sole, NEW_HABIT_DRAFT)}
        className={
          look === "link"
            ? linkCls
            : "inline-flex min-h-11 items-center justify-center self-start rounded-full bg-accent px-5 font-semibold text-accent-fg no-underline outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
        }
      >
        {label}
      </a>
    );
  }
  return (
    <>
      {look === "link" ? (
        <button
          type="button"
          data-testid="habit-new"
          aria-label={ariaLabel}
          onClick={() => setOpen(true)}
          className={linkCls}
        >
          {label}
        </button>
      ) : (
        <Button data-testid="habit-new" variant="primary" onClick={() => setOpen(true)}>
          {label}
        </Button>
      )}
      <NewHabitSheet open={open} onOpenChange={setOpen} names={names} />
    </>
  );
}

/** 「跟誰約？」的抽屜：選一位秘書，開那位的聊天並起好頭。 */
function NewHabitSheet({
  open,
  onOpenChange,
  names,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  names: Record<string, string> | undefined;
}) {
  const agents = Object.entries(names ?? {});
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title="跟誰約？">
      <div className="flex flex-col gap-2 px-4 pb-2">
        <p className="text-sm text-muted">
          選一位秘書，聊天會打開並幫你起好頭，說你想養成什麼就好。
        </p>
        {names === undefined ? (
          <p className="text-sm text-muted">載入中…</p>
        ) : agents.length === 0 ? (
          <p className="text-sm text-muted">
            還沒有秘書。
            <a href="/settings/agents" className="text-accent underline">
              先到設定加一位
            </a>
            ，再回來約。
          </p>
        ) : (
          <ul className="flex flex-col gap-2">
            {agents.map(([id, name]) => (
              <li key={id}>
                <a
                  href={`/chat/${id}`}
                  data-testid="habit-new-agent"
                  data-agent={id}
                  onClick={() => seedDraft(id, NEW_HABIT_DRAFT)}
                  className="flex min-h-11 items-center rounded-xl border border-border px-4 text-fg no-underline"
                >
                  {name}
                </a>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Sheet>
  );
}
