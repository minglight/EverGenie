package priority

import (
	"sort"

	"github.com/minglight/evergenie/sdk"
)

// FocusMax 是首頁「今天三件」沒做完的最多幾件（DEV-180）。
const FocusMax = 3

// CurrentGoals 是現在這一期的期間目標：Goal id → 標題。
type CurrentGoals map[string]string

func (g CurrentGoals) of(id string) (string, string, bool) {
	if title, ok := g[id]; ok && id != "" {
		return id, title, true
	}
	return "", "", false
}

// TaskDone：任務單算做完了（done、cancelled）。
func TaskDone(t *sdk.Task) bool {
	return t.Status == sdk.TaskStatusDone || t.Status == sdk.TaskStatusCancelled
}

// ReminderDone：待辦算做完了（done、cancelled、shelved）。
func ReminderDone(r *sdk.Reminder) bool {
	return r.Status == sdk.ReminderStatusDone || r.Status == sdk.ReminderStatusCancelled || r.Status == sdk.ReminderStatusShelved
}

// Recurring：會重複的待辦（cycle 不是空、也不是 once）。它們有自己的「每日」欄，不進今天三件（DEV-180）。
func Recurring(r *sdk.Reminder) bool { return r.Cycle != "" && r.Cycle != sdk.CycleOnce }

// FocusTask 把任務單換成今天三件的一件（現在的資料＋做完了沒）；How 由名單填。
func FocusTask(t *sdk.Task, goals CurrentGoals) sdk.FocusItem {
	gid, gtitle, _ := goals.of(t.Goal)
	return sdk.FocusItem{Kind: sdk.FocusKindTask, ID: t.ID, Title: t.Title, Agent: t.Agent, Status: string(t.Status),
		PriorityTier: t.PriorityTier, PriorityRank: t.PriorityRank, StaleDays: t.StaleDays, DueAt: t.DueAt, Goal: gid, GoalTitle: gtitle, Done: TaskDone(t)}
}

// FocusReminder 把待辦換成今天三件的一件；到期用 ReminderDue（被延後前原本該做的時間）。
func FocusReminder(r *sdk.Reminder, goals CurrentGoals) sdk.FocusItem {
	gid, gtitle, _ := goals.of(r.Goal)
	return sdk.FocusItem{Kind: sdk.FocusKindReminder, ID: r.ID, Title: r.Content, Agent: r.Owner, Status: string(r.Status),
		PriorityTier: r.PriorityTier, PriorityRank: r.PriorityRank, StaleDays: r.StaleDays, DueAt: ReminderDue(r), Goal: gid, GoalTitle: gtitle, Done: ReminderDone(r)}
}

// FocusCandidates 是今天三件可以挑的，照挑的順序排好（TSK-34，DEV-180 改）：
//
//	候選：沒結束、沒封存，而且真的重要——實際重要是高（含掛在現在這一期期間目標自動算高的），或沉下去的（stale_days > 0）。
//	任務單不限狀態（不只等主人處理的）；待辦只算一次性的（cycle 空或 once），會重複的有自己的「每日」欄。
//	只有緊急（例如今天到期）而不重要的不進：寧可少，甚至沒有。
//	排序：priority_rank 小的在前；同 rank 掛在現在這一期期間目標的在前；再同照到期早的（沒有到期時間的在後）；再照 id。
//
// tasks、reminders 要是已經算好實際值的（Get／List 回的）。回全部候選，挑幾件由名單決定。
func FocusCandidates(tasks []sdk.Task, reminders []sdk.Reminder, goals CurrentGoals) []sdk.FocusItem {
	type cand struct {
		item    sdk.FocusItem
		current bool
	}
	var out []cand
	important := func(level sdk.PriorityLevel, stale int32) bool { return level == sdk.PriorityLevelHigh || stale > 0 }
	for i := range tasks {
		t := &tasks[i]
		if TaskDone(t) || t.Archived || !important(t.ImportanceEffective, t.StaleDays) {
			continue
		}
		_, _, cur := goals.of(t.Goal)
		out = append(out, cand{current: cur, item: FocusTask(t, goals)})
	}
	for i := range reminders {
		r := &reminders[i]
		if ReminderDone(r) || r.Archived || Recurring(r) || !important(r.ImportanceEffective, r.StaleDays) {
			continue
		}
		_, _, cur := goals.of(r.Goal)
		out = append(out, cand{current: cur, item: FocusReminder(r, goals)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.item.PriorityRank != b.item.PriorityRank {
			return a.item.PriorityRank < b.item.PriorityRank
		}
		if a.current != b.current {
			return a.current
		}
		ad, bd := a.item.DueAt, b.item.DueAt
		if ad.IsZero() != bd.IsZero() {
			return !ad.IsZero()
		}
		if !ad.Equal(bd) {
			return ad.Before(bd)
		}
		return a.item.ID < b.item.ID
	})
	items := make([]sdk.FocusItem, 0, len(out))
	for _, c := range out {
		items = append(items, c.item)
	}
	return items
}

// SortTasks 把任務單照 priority_rank 穩定排序（同 rank 保持原本的順序）：首頁「等你處理」用。
func SortTasks(ts []sdk.WaitingTask) {
	sort.SliceStable(ts, func(i, j int) bool {
		return rankOf(ts[i].Task) < rankOf(ts[j].Task)
	})
}

func rankOf(t *sdk.Task) int32 {
	if t == nil {
		return 1 << 30
	}
	return t.PriorityRank
}

// SortReminders 把待辦照 priority_rank 穩定排序：首頁「今天的待辦」用。
func SortReminders(rs []sdk.Reminder) {
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].PriorityRank < rs[j].PriorityRank })
}
