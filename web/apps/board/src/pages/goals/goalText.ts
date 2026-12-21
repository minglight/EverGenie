import type { Goal, GoalState } from "@evergenie/sdk-web";
import type { PillTone } from "../../components/Pill";
import type { TextKey } from "../../i18n/zh-TW";

export const stateKey: Record<GoalState, TextKey> = {
  active: "goal.state.active",
  draft: "goal.state.draft",
  done: "goal.state.done",
  withdrawn: "goal.state.withdrawn",
};

export const stateTone: Record<GoalState, PillTone> = {
  active: "accent",
  draft: "attention",
  done: "ok",
  withdrawn: "muted",
};

/** 修改紀錄裡的欄位名（伺服器給的 changed）。 */
export const editFieldKey: Record<string, TextKey> = {
  title: "goal.new.field.title",
  text: "goal.section.text",
  criteria: "goal.section.criteria",
  agents: "goal.field.agent",
  state: "goal.field.state",
};

/** 全部負責的秘書（職位 id，第一位由她回報達成）；沒指定是空的。舊資料與只有一位的只有 agent。 */
export function goalAgents(g: { agent?: string; agents?: string[] }): string[] {
  const all = g.agents && g.agents.length > 0 ? g.agents : [g.agent ?? ""];
  return all.filter((a) => a !== "" && !a.startsWith("owner("));
}

/** 按一位秘書：沒選就接在最後，選了就拿掉。 */
export function toggleAgent(agents: readonly string[], id: string): string[] {
  return agents.includes(id) ? agents.filter((a) => a !== id) : [...agents, id];
}

/** 是不是主人自己開的（看板的 by 是 owner(web)）。 */
export function openedByOwner(g: Goal): boolean {
  return (g.by ?? "").startsWith("owner(");
}
