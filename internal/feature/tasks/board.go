package tasks

import (
	"context"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/feature/tasks/goal"
	"github.com/minglight/evergenie/internal/feature/tasks/priority"
	"github.com/minglight/evergenie/sdk"
)

// 首頁的跨子模組資料段（DEV-179）：「今天先做」要同時看任務單、待辦與現在這一期的期間目標，放在塊的組裝；
// 挑選規則在 tasks/priority（TSK-34），這裡只把三個子模組的資料接起來。

// Board 是子模組登記的首頁資料段，加上 focus（今天先做）。
func (m *Module) Board() []app.BoardPart {
	return append(m.Group.Board(), app.BoardPart{Key: "focus", Load: m.focus})
}

func (m *Module) focus(ctx context.Context) (any, error) {
	tasks, err := m.task.List(ctx, &sdk.TasksListRequest{})
	if err != nil {
		return nil, err
	}
	reminders, err := m.reminder.List(ctx, &sdk.RemindersListRequest{})
	if err != nil {
		return nil, err
	}
	now := m.reminder.Now()
	current, err := goal.Current(ctx, m.vault, now)
	if err != nil {
		return nil, err
	}
	endOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 1)
	return priority.Focus(values(tasks), values(reminders), goal.CurrentTitles(current), endOfToday), nil
}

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

func values[T any](in []*T) []T {
	out := make([]T, 0, len(in))
	for _, v := range in {
		if v != nil {
			out = append(out, *v)
		}
	}
	return out
}
