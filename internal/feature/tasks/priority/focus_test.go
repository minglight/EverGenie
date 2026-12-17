package priority

import (
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

func ids(items []sdk.FocusItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func TestFocusPicksAtMostThreeByRank(t *testing.T) {
	endOfToday := time.Date(2027, 1, 11, 0, 0, 0, 0, taipei)
	task := func(id string, st sdk.TaskStatus, rank int32, tier sdk.PriorityTier, stale int32, goal string) sdk.Task {
		return sdk.Task{ID: id, Title: id, Agent: "code", Status: st, PriorityRank: rank, PriorityTier: tier, StaleDays: stale, Goal: goal}
	}
	tasks := []sdk.Task{
		task("T-1", sdk.TaskStatusWaitingUser, 4, sdk.PriorityTierImportant, 0, ""),       // 等你、重要
		task("T-2", sdk.TaskStatusWaitingUser, 9, "", 0, ""),                              // 等你但沒有標籤：不進
		task("T-3", sdk.TaskStatusDoing, 4, sdk.PriorityTierImportant, 0, ""),             // 進行中、沒沉：不是候選
		task("T-4", sdk.TaskStatusDoing, 4, sdk.PriorityTierImportant, 12, ""),            // 沉了 12 天
		task("T-5", sdk.TaskStatusDone, 0, "", 0, ""),                                     // 結束的
		task("T-6", sdk.TaskStatusWaitingUser, 4, sdk.PriorityTierImportant, 0, "GOAL-1"), // 同 rank，掛在這一期目標：排前面
	}
	reminders := []sdk.Reminder{
		{ID: "R-1", Content: "今天到期又急", Owner: "life", Status: sdk.ReminderStatusTodo, At: endOfToday.Add(-time.Hour), PriorityRank: 0, PriorityTier: sdk.PriorityTierFirst, ImportanceEffective: "high"},
		{ID: "R-2", Content: "下個月、普通", Owner: "life", Status: sdk.ReminderStatusTodo, At: endOfToday.Add(30 * 24 * time.Hour), PriorityRank: 6, ImportanceEffective: "normal"},
		{ID: "R-3", Content: "今天、但結束了", Owner: "life", Status: sdk.ReminderStatusDone, At: endOfToday.Add(-time.Hour), PriorityRank: 0, PriorityTier: sdk.PriorityTierFirst},
	}
	got := Focus(tasks, reminders, CurrentGoals{"GOAL-1": "這個月把書看完"}, endOfToday)
	want := []string{"R-1", "T-6", "T-1"}
	if len(got) != 3 || got[0].ID != want[0] || got[1].ID != want[1] || got[2].ID != want[2] {
		t.Fatalf("今天先做要是 %v，得到 %v", want, ids(got))
	}
	if got[1].GoalTitle != "這個月把書看完" || got[0].Kind != sdk.FocusKindReminder || got[0].Agent != "life" || got[0].DueAt.IsZero() {
		t.Fatalf("欄位沒帶齊：%+v", got)
	}
}

func TestFocusSkipsItemsWithoutTierOrStale(t *testing.T) {
	endOfToday := time.Date(2027, 1, 11, 0, 0, 0, 0, taipei)
	tasks := []sdk.Task{{ID: "T-1", Status: sdk.TaskStatusWaitingUser, PriorityRank: 7}}
	reminders := []sdk.Reminder{{ID: "R-1", Status: sdk.ReminderStatusTodo, At: endOfToday.Add(-time.Hour), PriorityRank: 7}}
	if got := Focus(tasks, reminders, nil, endOfToday); len(got) != 0 {
		t.Fatalf("沒有標籤也沒沉下去的不進（寧可空），得到 %v", ids(got))
	}
}

func TestFocusBreaksTiesByDueThenID(t *testing.T) {
	endOfToday := time.Date(2027, 1, 11, 0, 0, 0, 0, taipei)
	reminders := []sdk.Reminder{
		{ID: "R-9", Status: sdk.ReminderStatusTodo, ImportanceEffective: "high", PriorityTier: sdk.PriorityTierImportant, PriorityRank: 4},
		{ID: "R-2", Status: sdk.ReminderStatusTodo, ImportanceEffective: "high", PriorityTier: sdk.PriorityTierImportant, PriorityRank: 4, At: endOfToday.Add(48 * time.Hour)},
		{ID: "R-1", Status: sdk.ReminderStatusTodo, ImportanceEffective: "high", PriorityTier: sdk.PriorityTierImportant, PriorityRank: 4},
	}
	got := ids(Focus(nil, reminders, nil, endOfToday))
	if len(got) != 3 || got[0] != "R-2" || got[1] != "R-1" || got[2] != "R-9" {
		t.Fatalf("同 rank：有到期的在前、再照 id，得到 %v", got)
	}
}

func TestSortTasksKeepsOrderWithinRank(t *testing.T) {
	ts := []sdk.WaitingTask{{Task: &sdk.Task{ID: "A", PriorityRank: 7}}, {Task: &sdk.Task{ID: "B", PriorityRank: 0}}, {Task: &sdk.Task{ID: "C", PriorityRank: 7}}}
	SortTasks(ts)
	if ts[0].Task.ID != "B" || ts[1].Task.ID != "A" || ts[2].Task.ID != "C" {
		t.Fatalf("照 rank 穩定排序，得到 %s %s %s", ts[0].Task.ID, ts[1].Task.ID, ts[2].Task.ID)
	}
}
