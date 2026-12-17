package priority

import (
	"strings"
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

func TestFocusCandidatesOnlyImportantByRank(t *testing.T) {
	due := time.Date(2027, 1, 10, 20, 0, 0, 0, taipei)
	task := func(id string, st sdk.TaskStatus, rank int32, imp sdk.PriorityLevel, stale int32, goal string) sdk.Task {
		return sdk.Task{ID: id, Title: id, Agent: "code", Status: st, PriorityRank: rank, ImportanceEffective: imp, StaleDays: stale, Goal: goal}
	}
	tasks := []sdk.Task{
		task("T-1", sdk.TaskStatusWaitingUser, 4, sdk.PriorityLevelHigh, 0, ""),   // 等你、重要
		task("T-2", sdk.TaskStatusWaitingUser, 2, sdk.PriorityLevelNormal, 0, ""), // 等你但不重要：不進
		task("T-3", sdk.TaskStatusDoing, 5, sdk.PriorityLevelHigh, 0, ""),         // 進行中、重要：也進（不限等你）
		task("T-4", sdk.TaskStatusIdea, 7, sdk.PriorityLevelNormal, 12, ""),       // 沉了 12 天
		task("T-5", sdk.TaskStatusDone, 0, sdk.PriorityLevelHigh, 0, ""),          // 結束的
		task("T-6", sdk.TaskStatusIdea, 4, sdk.PriorityLevelHigh, 0, "GOAL-1"),    // 同 rank，掛在這一期目標：排前面
	}
	tasks = append(tasks, sdk.Task{ID: "T-7", Status: sdk.TaskStatusDoing, ImportanceEffective: sdk.PriorityLevelHigh, Archived: true}) // 封存的
	reminders := []sdk.Reminder{
		{ID: "R-1", Content: "重要又急", Owner: "life", Status: sdk.ReminderStatusTodo, At: due, PriorityRank: 0, PriorityTier: sdk.PriorityTierFirst, ImportanceEffective: sdk.PriorityLevelHigh},
		{ID: "R-2", Content: "今天到期、只急不重要", Owner: "life", Status: sdk.ReminderStatusTodo, At: due, PriorityRank: 3, PriorityTier: sdk.PriorityTierUrgent, ImportanceEffective: sdk.PriorityLevelNormal},
		{ID: "R-3", Content: "結束了", Owner: "life", Status: sdk.ReminderStatusShelved, PriorityRank: 0, ImportanceEffective: sdk.PriorityLevelHigh},
		{ID: "R-4", Content: "每天的、重要", Owner: "life", Status: sdk.ReminderStatusTodo, Cycle: sdk.CycleDaily, PriorityRank: 0, ImportanceEffective: sdk.PriorityLevelHigh},
		{ID: "R-5", Content: "一次性、重要", Owner: "life", Status: sdk.ReminderStatusTodo, Cycle: sdk.CycleOnce, PriorityRank: 9, ImportanceEffective: sdk.PriorityLevelHigh},
	}
	got := FocusCandidates(tasks, reminders, CurrentGoals{"GOAL-1": "這個月把書看完"})
	want := []string{"R-1", "T-6", "T-1", "T-3", "T-4", "R-5"}
	if strings.Join(ids(got), ",") != strings.Join(want, ",") {
		t.Fatalf("候選要是 %v，得到 %v", want, ids(got))
	}
	if got[1].GoalTitle != "這個月把書看完" || got[0].Kind != sdk.FocusKindReminder || got[0].Agent != "life" || got[0].DueAt.IsZero() || got[0].Done {
		t.Fatalf("欄位沒帶齊：%+v", got)
	}
}

func TestFocusCandidatesEmptyWhenNothingImportant(t *testing.T) {
	tasks := []sdk.Task{{ID: "T-1", Status: sdk.TaskStatusWaitingUser, PriorityRank: 7, ImportanceEffective: sdk.PriorityLevelNormal}}
	reminders := []sdk.Reminder{{ID: "R-1", Status: sdk.ReminderStatusTodo, At: now, PriorityRank: 3, PriorityTier: sdk.PriorityTierUrgent, ImportanceEffective: sdk.PriorityLevelNormal}}
	if got := FocusCandidates(tasks, reminders, nil); len(got) != 0 {
		t.Fatalf("沒有標重要也沒沉下去的不進（寧可空），得到 %v", ids(got))
	}
}

func TestFocusBreaksTiesByDueThenID(t *testing.T) {
	reminders := []sdk.Reminder{
		{ID: "R-9", Status: sdk.ReminderStatusTodo, ImportanceEffective: "high", PriorityTier: sdk.PriorityTierImportant, PriorityRank: 4},
		{ID: "R-2", Status: sdk.ReminderStatusTodo, ImportanceEffective: "high", PriorityTier: sdk.PriorityTierImportant, PriorityRank: 4, At: now.Add(48 * time.Hour)},
		{ID: "R-1", Status: sdk.ReminderStatusTodo, ImportanceEffective: "high", PriorityTier: sdk.PriorityTierImportant, PriorityRank: 4},
	}
	got := ids(FocusCandidates(nil, reminders, nil))
	if len(got) != 3 || got[0] != "R-2" || got[1] != "R-1" || got[2] != "R-9" {
		t.Fatalf("同 rank：有到期的在前、再照 id，得到 %v", got)
	}
}

func TestFocusItemsCarryDone(t *testing.T) {
	if !FocusTask(&sdk.Task{Status: sdk.TaskStatusCancelled}, nil).Done || FocusTask(&sdk.Task{Status: sdk.TaskStatusWaitingUser}, nil).Done {
		t.Fatal("任務單 done／cancelled 才算做完")
	}
	for st, want := range map[sdk.ReminderStatus]bool{sdk.ReminderStatusDone: true, sdk.ReminderStatusCancelled: true, sdk.ReminderStatusShelved: true, sdk.ReminderStatusTodo: false, sdk.ReminderStatusDoing: false} {
		if got := FocusReminder(&sdk.Reminder{Status: st}, nil).Done; got != want {
			t.Fatalf("待辦 %s 做完了嗎：%v", st, got)
		}
	}
}

func TestSortTasksKeepsOrderWithinRank(t *testing.T) {
	ts := []sdk.WaitingTask{{Task: &sdk.Task{ID: "A", PriorityRank: 7}}, {Task: &sdk.Task{ID: "B", PriorityRank: 0}}, {Task: &sdk.Task{ID: "C", PriorityRank: 7}}}
	SortTasks(ts)
	if ts[0].Task.ID != "B" || ts[1].Task.ID != "A" || ts[2].Task.ID != "C" {
		t.Fatalf("照 rank 穩定排序，得到 %s %s %s", ts[0].Task.ID, ts[1].Task.ID, ts[2].Task.ID)
	}
}
