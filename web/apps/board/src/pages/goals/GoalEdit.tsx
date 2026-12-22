import type { Goal, GoalsUpdateRequest } from "@evergenie/sdk-web";
import { type AgentOption, AgentPicker, cn, Field } from "@evergenie/ui";
import { useState } from "react";
import { EditButton, EditDialog, EditGroup, editInputClass } from "../../components/EditForm";
import { goalAgents } from "../../data/goalAgents";
import { type TextKey, t } from "../../i18n/zh-TW";
import { toggleAgent } from "./goalText";

export interface GoalDraft {
  title: string;
  text: string;
  criteria: string;
  /** 負責秘書的職位 id，第一位由她回報；空的＝不指定。 */
  agents: string[];
}
export type GoalPatch = Omit<GoalsUpdateRequest, "id" | "by">;

/** 沒指定秘書的 Goal，agent 記的是 owner(…)：表單上當成沒選（goalAgents）。 */
export function goalDraftOf(
  g: Pick<Goal, "title" | "text" | "criteria" | "agent" | "agents">,
): GoalDraft {
  return {
    title: g.title ?? "",
    text: g.text ?? "",
    criteria: g.criteria ?? "",
    agents: goalAgents(g),
  };
}

/** 只送改過的欄位（跟打開那一刻比，同任務單的編輯，WEB-161）。 */
export function goalPatch(before: GoalDraft, after: GoalDraft): GoalPatch {
  const patch: GoalPatch = {};
  for (const key of ["title", "text", "criteria"] as const) {
    const next = after[key].trim();
    if (next !== before[key].trim()) patch[key] = next;
  }
  if (after.agents.join() !== before.agents.join()) patch.agents = after.agents;
  return patch;
}

/** 三個欄位都不能清成空白；2026-11-01 之前的舊 Goal 本來就沒有驗收條件，不逼著補。 */
export function goalDraftErrors(
  before: GoalDraft,
  d: GoalDraft,
): Partial<Record<keyof GoalDraft, TextKey>> {
  const errors: Partial<Record<keyof GoalDraft, TextKey>> = {};
  if (d.title.trim() === "") errors.title = "goal.new.title.required";
  if (d.text.trim() === "") errors.text = "goal.new.text.required";
  if (d.criteria.trim() === "" && before.criteria.trim() !== "")
    errors.criteria = "goal.new.criteria.required";
  return errors;
}

/** Goal 詳情的「編輯」（DEV-183）：只有主人能改，秘書改不了；期間目標的負責秘書只是標示（DEV-189），說明換一句。
 * 按鈕只在進行中出現；打到一半秘書回報完成，表單留著、存的時候說原因，打的字不會不見。 */
export function GoalEdit({
  goal,
  agents,
  onSave,
}: {
  goal: Goal;
  agents: AgentOption[];
  onSave: (patch: GoalPatch) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  return (
    <>
      {(goal.state ?? "active") === "active" ? <EditButton onClick={() => setOpen(true)} /> : null}
      {open ? (
        <GoalEditDialog
          goal={goal}
          agents={agents}
          onSave={onSave}
          onClose={() => setOpen(false)}
        />
      ) : null}
    </>
  );
}

function GoalEditDialog({
  goal,
  agents,
  onSave,
  onClose,
}: {
  goal: Goal;
  agents: AgentOption[];
  onSave: (patch: GoalPatch) => Promise<void>;
  onClose: () => void;
}) {
  const [before] = useState(() => goalDraftOf(goal));
  const [draft, setDraft] = useState<GoalDraft>(before);
  const [tried, setTried] = useState(false);
  const set = <K extends keyof GoalDraft>(key: K, value: GoalDraft[K]) =>
    setDraft((d) => ({ ...d, [key]: value }));
  const errors = goalDraftErrors(before, draft);
  const errorOf = (key: keyof GoalDraft) => {
    const found = tried ? errors[key] : undefined;
    return found ? t(found) : undefined;
  };
  return (
    <EditDialog
      open
      title={t("goal.edit.title")}
      onClose={onClose}
      invalid={Object.keys(errors).length > 0}
      onTried={() => setTried(true)}
      patch={() => goalPatch(before, draft)}
      onSave={onSave}
    >
      <Field
        label={t("goal.new.field.title")}
        hint={goal.period ? t("goal.edit.title.period") : undefined}
        error={errorOf("title")}
      >
        {(control) => (
          <input
            {...control}
            value={draft.title}
            onChange={(e) => set("title", e.target.value)}
            autoComplete="off"
            enterKeyHint="next"
            className={editInputClass}
          />
        )}
      </Field>
      <Field label={t("goal.new.field.text")} error={errorOf("text")}>
        {(control) => (
          <textarea
            {...control}
            value={draft.text}
            onChange={(e) => set("text", e.target.value)}
            rows={4}
            className={cn(editInputClass, "resize-y py-2.5")}
          />
        )}
      </Field>
      <Field label={t("goal.new.field.criteria")} error={errorOf("criteria")}>
        {(control) => (
          <textarea
            {...control}
            value={draft.criteria}
            onChange={(e) => set("criteria", e.target.value)}
            rows={3}
            className={cn(editInputClass, "resize-y py-2.5")}
          />
        )}
      </Field>
      <EditGroup
        label={t("goal.new.agent")}
        hint={t(goal.period ? "goal.new.period.agent.hint" : "goal.new.agent.hint")}
      >
        <AgentPicker
          label={t("goal.new.agent")}
          value={draft.agents}
          agents={agents}
          onChange={(v) => set("agents", toggleAgent(draft.agents, v))}
        />
      </EditGroup>
      <p className="text-xs text-muted">
        {t(goal.period ? "goal.edit.note.period" : "goal.edit.note")}
      </p>
    </EditDialog>
  );
}
