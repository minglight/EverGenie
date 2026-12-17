package priority

import (
	"sort"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// FocusMax 是首頁「今天先做」最多幾件。
const FocusMax = 3

// CurrentGoals 是現在這一期的期間目標：Goal id → 標題。
type CurrentGoals map[string]string

// Focus 挑首頁「今天先做」（TSK-34）：
//
//	候選：①等主人處理的任務單（waiting_user）；②還沒結束的待辦，今天到期或已過期，或實際重要是高；③沉下去的（stale_days > 0）。
//	沒有標籤（priority_tier 空）而且沒有沉下去的不進（寧可只有一兩件、甚至沒有）。
//	排序：priority_rank 小的在前；同 rank 掛在現在這一期期間目標的在前；再同照到期早的（沒有到期時間的在後）；再照 id。最多 FocusMax 件。
//
// tasks、reminders 要是已經算好實際值的（Get／List 回的）；endOfToday 是家的時區今天結束的那一刻。
func Focus(tasks []sdk.Task, reminders []sdk.Reminder, goals CurrentGoals, endOfToday time.Time) []sdk.FocusItem {
	type cand struct {
		item    sdk.FocusItem
		current bool
	}
	var out []cand
	keep := func(tier sdk.PriorityTier, stale int32) bool { return tier != "" || stale > 0 }
	goalOf := func(id string) (string, string, bool) {
		if title, ok := goals[id]; ok && id != "" {
			return id, title, true
		}
		return "", "", false
	}
	for _, t := range tasks {
		if t.Status == sdk.TaskStatusDone || t.Status == sdk.TaskStatusCancelled || t.Archived {
			continue
		}
		if t.Status != sdk.TaskStatusWaitingUser && t.StaleDays == 0 {
			continue
		}
		if !keep(t.PriorityTier, t.StaleDays) {
			continue
		}
		gid, gtitle, cur := goalOf(t.Goal)
		out = append(out, cand{current: cur, item: sdk.FocusItem{Kind: sdk.FocusKindTask, ID: t.ID, Title: t.Title, Agent: t.Agent, Status: string(t.Status),
			PriorityTier: t.PriorityTier, PriorityRank: t.PriorityRank, StaleDays: t.StaleDays, DueAt: t.DueAt, Goal: gid, GoalTitle: gtitle}})
	}
	for i := range reminders {
		r := &reminders[i]
		if r.Status == sdk.ReminderStatusDone || r.Status == sdk.ReminderStatusCancelled || r.Status == sdk.ReminderStatusShelved || r.Archived {
			continue
		}
		due := ReminderDue(r)
		today := !due.IsZero() && due.Before(endOfToday)
		if !today && r.ImportanceEffective != sdk.PriorityLevelHigh && r.StaleDays == 0 {
			continue
		}
		if !keep(r.PriorityTier, r.StaleDays) {
			continue
		}
		gid, gtitle, cur := goalOf(r.Goal)
		out = append(out, cand{current: cur, item: sdk.FocusItem{Kind: sdk.FocusKindReminder, ID: r.ID, Title: r.Content, Agent: r.Owner, Status: string(r.Status),
			PriorityTier: r.PriorityTier, PriorityRank: r.PriorityRank, StaleDays: r.StaleDays, DueAt: due, Goal: gid, GoalTitle: gtitle}})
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
	items := []sdk.FocusItem{}
	for _, c := range out {
		if len(items) == FocusMax {
			break
		}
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
