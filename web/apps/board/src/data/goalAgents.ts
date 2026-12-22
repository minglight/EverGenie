import type { Goal } from "@evergenie/sdk-web";
import { matchAgent } from "./agentFilter";

// 一個 Goal 是「誰的」（GOL-20、DEV-189）：Goal 頁與今天頁的秘書篩選用同一份，頁面資料夾不能互相 import（FEN-27）。

/** 全部負責的秘書（職位 id，第一位由她回報達成）；沒指定是空的。舊資料與只有一位的只有 agent。 */
export function goalAgents(g: { agent?: string; agents?: string[] }): string[] {
  const all = g.agents && g.agents.length > 0 ? g.agents : [g.agent ?? ""];
  return all.filter((a) => a !== "" && !a.startsWith("owner("));
}

/** 篩選與徽章看「誰的」：Goal 的每一位負責秘書（DEV-183 起可以好幾位），沒有就是開的人。 */
export function goalProposers(g: Goal): string[] {
  const agents = goalAgents(g);
  return agents.length > 0 ? agents : g.by ? [g.by] : [];
}

/** 這個 Goal 在不在秘書篩選裡：任何一位負責的對上就算。 */
export function matchGoal(picked: readonly string[], g: Goal, site: string): boolean {
  return picked.length === 0 || goalProposers(g).some((a) => matchAgent(picked, a, site));
}
