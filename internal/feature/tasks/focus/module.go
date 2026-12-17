// internal/feature/tasks/focus/module.go — 說明卡 ai_docs/modules/tasks.md（TSK-34、TSK-35）。

package focus

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/base/vault"
	"github.com/minglight/evergenie/sdk"
)

// TaskLister 是同塊的任務單（task.Module）：只讀清單（已經算好重要緊急的實際值）。
type TaskLister interface {
	List(ctx context.Context, q *sdk.TasksListRequest) ([]*sdk.Task, error)
}

// ReminderLister 是同塊的待辦（reminder.Module）：只讀清單。
type ReminderLister interface {
	List(ctx context.Context, q *sdk.RemindersListRequest) ([]*sdk.Reminder, error)
}

// GoalVault 是讀現在這一期期間目標要的 vault（goal.Current 用）。
type GoalVault interface {
	List(context.Context, string, vault.Query) ([]vault.Record, error)
}

// Deps：Tasks、Reminders 由塊的 New 接同塊的子模組（測試換成假的）；Vault 讀現在這一期的期間目標（沒給就當沒有）；Clock 沒給用系統時鐘。
type Deps struct {
	Tasks     TaskLister
	Reminders ReminderLister
	Vault     GoalVault
	Clock     platform.Clock
}

// Module 是今天三件。mu 包住「讀名單→（換日就挑）→改→寫回」整段：兩個請求同時第一次讀，只會挑一份。
type Module struct {
	d    Deps
	mu   sync.Mutex
	home string
	loc  *time.Location
	log  *slog.Logger
	mem  *day // 沒有家（單元測試）時名單放記憶體
	// fallback：有家但今天挑好的名單存不下來時，先留在記憶體當今天的名單（整天固定，不每次讀都重挑），
	// 存成功或換日就不用了。warned 是記過「存不下來」WARN 的那天（一天只記一次）。
	fallback *day
	warned   string
}

// New 只存欄位（MOD-N4）。
func New(d Deps) *Module {
	if d.Clock == nil {
		d.Clock = platform.SystemClock{}
	}
	return &Module{d: d, loc: time.Local, log: slog.Default()}
}

func (m *Module) Name() string { return "focus" }

// SetHome 設家的資料夾（名單存在它的 runtime/focus/）。
func (m *Module) SetHome(dir string) { m.mu.Lock(); defer m.mu.Unlock(); m.home = dir }

// Start 讀家的時區與 log；沒有家（測試）就用本機時區、不存檔。
func (m *Module) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.home == "" {
		return nil
	}
	h, err := platform.LoadHome(m.home)
	if err != nil {
		return err
	}
	h.Clock = m.d.Clock
	m.loc = h.Location()
	m.log = platform.NewLogger(h, "focus")
	return nil
}

func (m *Module) Stop(context.Context) error { return nil }

// Board 登記首頁的 focus（今天三件）。
func (m *Module) Board() []app.BoardPart {
	return []app.BoardPart{{Key: "focus", Load: func(ctx context.Context) (any, error) { return m.Today(ctx) }}}
}

var (
	_ app.Module        = (*Module)(nil)
	_ app.BoardProvider = (*Module)(nil)
	_ app.RouteProvider = (*Module)(nil)
)
