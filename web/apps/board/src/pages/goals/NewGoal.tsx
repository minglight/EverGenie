import { ApiError, type PeriodKind } from "@evergenie/sdk-web";
import { cn, Field, Segmented } from "@evergenie/ui";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { type FormEvent, useState } from "react";
import { ActionButton } from "../../components/ActionButton";
import { FormDialog } from "../../components/FormDialog";
import { SiteAgentPicker, type SiteTarget, useSiteTarget } from "../../components/SitePick";
import { SitePickChip, siteName } from "../../components/SiteTag";
import { splitAgentKey } from "../../data/agents";
import { homeSearch } from "../../data/sites";
import { t } from "../../i18n/zh-TW";
import { useDraft } from "../../lib/draft";
import { focusFirstInvalid } from "../../lib/focusInvalid";
import { useNow } from "../../lib/now";
import { periodKinds, periodLabel, periodOf, periodShort } from "../../lib/period";
import { createGoal } from "./goals";
import { toggleAgent } from "./goalText";

const inputClass =
  "min-h-11 w-full rounded-xl border border-border-strong bg-bg px-3 text-base text-fg outline-none placeholder:text-muted focus-visible:outline-2 focus-visible:outline-focus";

// 「新增 Goal」（D-39、REQ-203）：手機底部抽屜、桌機對話框（FEN-24）。上面先選哪一種（DEV-179）：
// - 期間目標（預設）：多久（月／季／年，預設月）、哪一期（這一期／下一期）、「這個月的目標」與「怎樣算達成」兩欄都必填（法律第 4 條，
//   主人 2026-12-17 定）。標題伺服器用原話第一行。負責秘書選填、可以好幾位（DEV-189）：只是標示，篩選她時看得到，不傳話、不限制派工。
// - 一件大事：原本四欄（2026-11-01）：標題、要做到什麼（完成的樣子）、驗收條件（必填）、負責秘書（選填、可以好幾位，再按一次取消）。
// 授權範圍的勾選 2026-11-01 拿掉（傳話不掛 Goal 後沒有作用，DEV-95）。
export function NewGoalDialog({
  open,
  onClose,
  kind,
}: {
  open: boolean;
  onClose: () => void;
  /** 從今天頁「還沒設這個月的目標」來的：直接是期間目標、選好多久。 */
  kind?: PeriodKind;
}) {
  return (
    <FormDialog open={open} title={t("goal.new.title")} body={t("goal.new.body")} onClose={onClose}>
      {open ? <NewGoalForm onClose={onClose} kind={kind} /> : null}
    </FormDialog>
  );
}

type Mode = "period" | "big";

/**
 * 負責秘書（agentKey，選填、可以好幾位，DEV-183）：第一位是 target.agent（決定建在哪台），其他的接在後面；
 * Goal 不跨台，選了別台的就從她重新選起。
 */
function useGoalAgents(target: SiteTarget) {
  const [more, setMore] = useState<string[]>([]);
  const picked = target.agent
    ? [target.agent, ...more.filter((k) => splitAgentKey(k).site === target.site.key)]
    : [];
  const pick = (key: string) => {
    const sameSite = splitAgentKey(key).site === target.site.key;
    const next = sameSite || picked.length === 0 ? toggleAgent(picked, key) : [key];
    target.setAgent(next[0] ?? "");
    setMore(next.slice(1));
  };
  return { picked, pick, ids: picked.map((key) => splitAgentKey(key).id) };
}

/** 兩種 Goal 共用的「負責秘書」與建在哪台。 */
function GoalAgentsField({
  target,
  picked,
  onPick,
  hint,
  error,
}: {
  target: SiteTarget;
  picked: readonly string[];
  onPick: (key: string) => void;
  hint: string;
  error: string;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-[13px] font-semibold">{t("goal.new.agent")}</span>
      <p className="text-xs leading-snug text-muted">{hint}</p>
      <SiteAgentPicker
        label={t("goal.new.agent")}
        value={picked}
        agents={target.agents}
        onChange={onPick}
      />
      <SitePickChip
        className="self-start"
        sites={target.sites}
        value={target.site.key}
        onChange={target.setSite}
      />
      {error ? (
        <p role="alert" className="text-xs text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}

function NewGoalForm({ onClose, kind }: { onClose: () => void; kind?: PeriodKind }) {
  const [mode, setMode] = useState<Mode>("period");
  return (
    <div className="flex flex-col">
      <div className="flex flex-col gap-1.5 px-5 pb-3">
        <Segmented<Mode>
          ariaLabel={t("goal.new.mode")}
          value={mode}
          onChange={setMode}
          options={[
            { value: "period", label: t("goal.new.mode.period") },
            { value: "big", label: t("goal.new.mode.big") },
          ]}
        />
        <p className="text-xs leading-snug text-muted">{t("goal.new.mode.hint")}</p>
      </div>
      {mode === "period" ? (
        <PeriodGoalForm onClose={onClose} kind={kind ?? "month"} />
      ) : (
        <BigGoalForm onClose={onClose} />
      )}
    </div>
  );
}

function PeriodGoalForm({ onClose, kind: initialKind }: { onClose: () => void; kind: PeriodKind }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const now = useNow();
  const [kind, setKind] = useState<PeriodKind>(initialKind);
  const [offset, setOffset] = useState<0 | 1>(0);
  // 草稿（FEN-23）：關掉再開還在，開成功才清掉。
  const [text, setText, clearText] = useDraft("eg.draft.goals.period.text");
  const [criteria, setCriteria, clearCriteria] = useDraft("eg.draft.goals.period.criteria");
  // 負責秘書與建在哪台（S3-7b）：選了秘書就建在她那台；沒選是主伺服器，膠囊可以改。
  const target = useSiteTarget("");
  const { picked, pick, ids } = useGoalAgents(target);
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const [server, setServer] = useState<{ field?: string; text: string } | null>(null);

  const period = periodOf(kind, now, offset);
  const when = offset === 0 ? t(`period.kind.${kind}`) : periodLabel(period);
  const errors = {
    text: text.trim() === "" ? t("goal.new.period.text.required") : "",
    criteria: criteria.trim() === "" ? t("goal.new.period.criteria.required") : "",
  };
  const serverFor = (field: string) => (server?.field === field ? server.text : "");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setTried(true);
    if (errors.text || errors.criteria) {
      const form = e.currentTarget as HTMLFormElement;
      requestAnimationFrame(() => focusFirstInvalid(form));
      return;
    }
    if (!target.ready) {
      setServer({ text: t("site.create.blocked", { name: siteName(target.site) }) });
      return;
    }
    setBusy(true);
    setServer(null);
    const site = target.site;
    try {
      await createGoal(
        client,
        { title: "", text, criteria, agents: ids, period },
        (id) => void navigate({ to: "/goals/$id", params: { id }, search: homeSearch(site) }),
        site,
      );
      clearText();
      clearCriteria();
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.code === "conflict") {
        // 同一期可以有好幾個，只有一字不差的才擋（GOL-15）；伺服器的字是給秘書看的，主人看白話。
        setServer({ text: t("goal.new.period.conflict", { period: periodLabel(period) }) });
        return;
      }
      const field = err instanceof ApiError ? err.field : undefined;
      const reason = err instanceof ApiError ? err.message : t("settings.error.generic");
      setServer(
        field && ["text", "criteria", "agent"].includes(field)
          ? { field, text: reason }
          : { text: t("goal.new.failed", { reason }) },
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={(e) => void submit(e)} noValidate className="flex flex-col">
      <div className="flex max-h-[calc(var(--hg-visible-h)*0.6)] flex-col gap-4 overflow-y-auto px-5 pb-3">
        <div className="flex flex-col gap-1.5">
          <span className="text-[13px] font-semibold">{t("goal.new.period.kind")}</span>
          <Segmented<PeriodKind>
            ariaLabel={t("goal.new.period.kind")}
            value={kind}
            onChange={setKind}
            options={periodKinds.map((k) => ({ value: k, label: t(`goal.new.period.kind.${k}`) }))}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <span className="text-[13px] font-semibold">{t("goal.new.period.which")}</span>
          <Segmented<"0" | "1">
            ariaLabel={t("goal.new.period.which")}
            value={String(offset) as "0" | "1"}
            onChange={(v) => setOffset(v === "1" ? 1 : 0)}
            options={[
              { value: "0", label: periodShort(periodOf(kind, now, 0), now) },
              { value: "1", label: periodShort(periodOf(kind, now, 1), now) },
            ]}
          />
        </div>
        <Field
          label={t("goal.new.period.text", { when })}
          hint={t("goal.new.period.text.hint")}
          error={(tried && errors.text) || serverFor("text")}
        >
          {(control) => (
            <input
              {...control}
              value={text}
              onChange={(e) => setText(e.target.value)}
              autoComplete="off"
              enterKeyHint="next"
              className={inputClass}
            />
          )}
        </Field>
        <Field
          label={t("goal.new.period.criteria")}
          hint={t("goal.new.period.criteria.hint")}
          error={(tried && errors.criteria) || serverFor("criteria")}
        >
          {(control) => (
            <input
              {...control}
              value={criteria}
              onChange={(e) => setCriteria(e.target.value)}
              autoComplete="off"
              enterKeyHint="done"
              className={inputClass}
            />
          )}
        </Field>
        <GoalAgentsField
          target={target}
          picked={picked}
          onPick={pick}
          hint={t("goal.new.period.agent.hint")}
          error={serverFor("agent")}
        />
        {server && !server.field ? (
          <p role="alert" data-testid="goal-period-error" className="text-[13px] text-danger">
            {server.text}
          </p>
        ) : null}
      </div>
      <div className="flex flex-wrap justify-end gap-2 border-t border-border px-5 pt-3 pb-1">
        <ActionButton tone="outline" onClick={onClose} disabled={busy}>
          {t("goal.new.cancel")}
        </ActionButton>
        <ActionButton type="submit" tone="primary" busy={busy}>
          {t("goal.new.period.create")}
        </ActionButton>
      </div>
    </form>
  );
}

function BigGoalForm({ onClose }: { onClose: () => void }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  // 草稿（FEN-23）：關掉再開還在，開成功才清掉。
  const [title, setTitle, clearTitle] = useDraft("eg.draft.goals.new.title");
  const [text, setText, clearText] = useDraft("eg.draft.goals.new.text");
  const [criteria, setCriteria, clearCriteria] = useDraft("eg.draft.goals.new.criteria");
  // 負責秘書（agentKey）與建在哪台（S3-7b）：選了秘書就建在她那台；沒選是主伺服器，膠囊可以改。
  const target = useSiteTarget("");
  const { picked, pick, ids } = useGoalAgents(target);
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const [server, setServer] = useState<{ field?: string; text: string } | null>(null);

  const errors = {
    title: title.trim() === "" ? t("goal.new.title.required") : "",
    text: text.trim() === "" ? t("goal.new.text.required") : "",
    criteria: criteria.trim() === "" ? t("goal.new.criteria.required") : "",
  };
  const serverFor = (field: string) => (server?.field === field ? server.text : "");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setTried(true);
    if (errors.title || errors.text || errors.criteria) {
      // 錯誤畫出來之後把焦點帶到第一個沒填的欄（GOL-14）。
      const form = e.currentTarget as HTMLFormElement;
      requestAnimationFrame(() => focusFirstInvalid(form));
      return;
    }
    if (!target.ready) {
      // 選的秘書那台現在用不了：不送，也不改建到主伺服器。
      setServer({ text: t("site.create.blocked", { name: siteName(target.site) }) });
      return;
    }
    setBusy(true);
    setServer(null);
    const site = target.site;
    try {
      await createGoal(
        client,
        { title, text, criteria, agents: ids },
        (id) => void navigate({ to: "/goals/$id", params: { id }, search: homeSearch(site) }),
        site,
      );
      clearTitle();
      clearText();
      clearCriteria();
      onClose();
    } catch (err) {
      const field = err instanceof ApiError ? err.field : undefined;
      const reason = err instanceof ApiError ? err.message : t("settings.error.generic");
      setServer(
        field && ["title", "text", "criteria", "agent"].includes(field)
          ? { field, text: reason }
          : { text: t("goal.new.failed", { reason }) },
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={(e) => void submit(e)} noValidate className="flex flex-col">
      <div className="flex max-h-[calc(var(--hg-visible-h)*0.6)] flex-col gap-4 overflow-y-auto px-5 pb-3">
        <Field
          label={t("goal.new.field.title")}
          hint={t("goal.new.field.title.hint")}
          error={(tried && errors.title) || serverFor("title")}
        >
          {(control) => (
            <input
              {...control}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              autoComplete="off"
              enterKeyHint="next"
              className={inputClass}
            />
          )}
        </Field>
        <Field
          label={t("goal.new.field.text")}
          hint={t("goal.new.field.text.hint")}
          error={(tried && errors.text) || serverFor("text")}
        >
          {(control) => (
            <textarea
              {...control}
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={5}
              autoComplete="off"
              className={cn(inputClass, "py-2")}
            />
          )}
        </Field>
        <Field
          label={t("goal.new.field.criteria")}
          hint={t("goal.new.field.criteria.hint")}
          error={(tried && errors.criteria) || serverFor("criteria")}
        >
          {(control) => (
            <textarea
              {...control}
              value={criteria}
              onChange={(e) => setCriteria(e.target.value)}
              rows={3}
              autoComplete="off"
              className={cn(inputClass, "py-2")}
            />
          )}
        </Field>
        <GoalAgentsField
          target={target}
          picked={picked}
          onPick={pick}
          hint={t("goal.new.agent.hint")}
          error={serverFor("agent")}
        />
        {server && !server.field ? (
          <p role="alert" className="text-[13px] text-danger">
            {server.text}
          </p>
        ) : null}
      </div>
      <div className="flex flex-wrap justify-end gap-2 border-t border-border px-5 pt-3 pb-1">
        <ActionButton tone="outline" onClick={onClose} disabled={busy}>
          {t("goal.new.cancel")}
        </ActionButton>
        <ActionButton type="submit" tone="primary" busy={busy}>
          {t("goal.new.create")}
        </ActionButton>
      </div>
    </form>
  );
}
