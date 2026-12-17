package task

import (
	"context"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/feature/tasks/priority"
)

// Board 登記首頁「等你處理的任務單」（app.BoardProvider，overview 收；2026-11-01 從 overview 經 API 讀 tasks.waiting 改過來）。
// 內容跟 tasks.waiting 一樣（等你回覆、待驗收），順序照 priority_rank（DEV-179），同 rank 等最久的在前。
func (m *Module) Board() []app.BoardPart {
	return []app.BoardPart{{Key: "waiting_tasks", Load: func(ctx context.Context) (any, error) {
		list, err := m.Waiting(ctx, m.d.Clock.Now())
		if err != nil {
			return nil, err
		}
		priority.SortTasks(list) // DEV-179：照 priority_rank 穩定排序，同 rank 保持等最久的在前
		return list, nil
	}}}
}

var _ app.BoardProvider = (*Module)(nil)
