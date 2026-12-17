package tasks

import (
	"context"

	"github.com/minglight/evergenie/sdk"
)

// 期間目標底下的件數要同時看任務單與待辦，放在塊的組裝（DEV-179）；首頁的今天三件在子套件 tasks/focus（DEV-180）。

// openCounts 數掛在期間目標底下、還沒結束的任務單與待辦（goal.SetOpenCounter 用）。
func (m *Module) openCounts(ctx context.Context, ids []string) (map[string]int, map[string]int, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	tasks, err := m.task.List(ctx, &sdk.TasksListRequest{})
	if err != nil {
		return nil, nil, err
	}
	reminders, err := m.reminder.List(ctx, &sdk.RemindersListRequest{})
	if err != nil {
		return nil, nil, err
	}
	nt, nr := map[string]int{}, map[string]int{}
	for _, t := range tasks {
		if want[t.Goal] && t.Status != sdk.TaskStatusDone && t.Status != sdk.TaskStatusCancelled {
			nt[t.Goal]++
		}
	}
	for _, r := range reminders {
		if want[r.Goal] && r.Status != sdk.ReminderStatusDone && r.Status != sdk.ReminderStatusCancelled && r.Status != sdk.ReminderStatusShelved {
			nr[r.Goal]++
		}
	}
	return nt, nr, nil
}
