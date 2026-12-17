package focus

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/feature/tasks/goal"
	"github.com/minglight/evergenie/internal/feature/tasks/priority"
	"github.com/minglight/evergenie/sdk"
)

// 名單存在 runtime/focus/today.json（D-8：執行期的狀態、只留今天一份、不進 vault；刪掉也只是今天重挑一次）。
func statePath(home string) string { return platform.RuntimeDir(home, "focus", "today.json") }

// Today 回今天的名單（今天還沒挑就先挑、存起來）。存不下來記 WARN（一天一次）、照樣回，今天之後的讀照這份（留在記憶體）。
func (m *Module) Today(ctx context.Context) ([]sdk.FocusItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, w, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	return d.view(w), nil
}

// Add 把一張任務單或一筆一次性的待辦放進今天三件（how: owner）。
func (m *Module) Add(ctx context.Context, kind sdk.FocusKind, id, by string) ([]sdk.FocusItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, w, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	if err := d.add(kind, id, by, w); err != nil {
		return nil, err
	}
	if err := m.save(d); err != nil {
		return nil, err
	}
	return d.view(w), nil
}

// Remove 把一件拿出今天的名單（今天不再挑它），自動補排序上的下一件；回傳補上的那件（沒有就 nil）。
func (m *Module) Remove(ctx context.Context, kind sdk.FocusKind, id, by string) ([]sdk.FocusItem, *sdk.FocusItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, w, err := m.open(ctx)
	if err != nil {
		return nil, nil, err
	}
	added, err := d.remove(kind, id, by, w)
	if err != nil {
		return nil, nil, err
	}
	if err := m.save(d); err != nil {
		return nil, nil, err
	}
	return d.view(w), added, nil
}

// More 照排序再挑一件；沒有可挑的不算錯（回 nil）。
func (m *Module) More(ctx context.Context) ([]sdk.FocusItem, *sdk.FocusItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, w, err := m.open(ctx)
	if err != nil {
		return nil, nil, err
	}
	added, err := d.more(w)
	if err != nil {
		return nil, nil, err
	}
	if added != nil {
		if err := m.save(d); err != nil {
			return nil, nil, err
		}
	}
	return d.view(w), added, nil
}

// open 讀現在的任務單、待辦、期間目標與存著的名單；換日了就重挑並存檔。呼叫者拿著 mu。
// 挑好的存不下來：留在記憶體（fallback）當今天的名單，這一天之後的讀都照它、不重挑；WARN 一天只記一次。
func (m *Module) open(ctx context.Context) (*day, world, error) {
	w, err := m.world(ctx)
	if err != nil {
		return nil, world{}, err
	}
	date := m.d.Clock.Now().In(m.loc).Format("2006-01-02")
	var d *day
	if m.fallback != nil && m.fallback.Date == date {
		d = m.fallback.clone()
	} else {
		m.fallback = nil
		d = m.load()
	}
	if d.ensure(date, w) {
		if err := m.write(d); err != nil {
			m.fallback = d.clone()
			if m.warned != date {
				m.warned = date
				m.log.Warn("寫今天三件失敗，今天的名單先留在記憶體（重開服務會重挑）", "path", statePath(m.home), "error", err)
			}
		}
	}
	return d, w, nil
}

func (m *Module) world(ctx context.Context) (world, error) {
	tasks, err := m.d.Tasks.List(ctx, &sdk.TasksListRequest{})
	if err != nil {
		return world{}, err
	}
	reminders, err := m.d.Reminders.List(ctx, &sdk.RemindersListRequest{})
	if err != nil {
		return world{}, err
	}
	var goals priority.CurrentGoals
	if m.d.Vault != nil {
		// 期間目標讀不到：記 WARN、當作沒有期間目標（同 TSK-32），名單照樣能讀、能改。
		if current, err := goal.Current(ctx, m.d.Vault, m.d.Clock.Now().In(m.loc)); err != nil {
			m.log.Warn("讀期間目標失敗，今天三件先當作沒有期間目標", "error", err)
		} else {
			goals = goal.CurrentTitles(current)
		}
	}
	w := world{live: map[string]live{}}
	ts := make([]sdk.Task, 0, len(tasks))
	for _, t := range tasks {
		if t == nil || t.Archived {
			continue
		}
		ts = append(ts, *t)
		w.live[key(sdk.FocusKindTask, t.ID)] = live{item: priority.FocusTask(t, goals)}
	}
	rs := make([]sdk.Reminder, 0, len(reminders))
	for _, r := range reminders {
		if r == nil || r.Archived {
			continue
		}
		rs = append(rs, *r)
		w.live[key(sdk.FocusKindReminder, r.ID)] = live{item: priority.FocusReminder(r, goals), recurring: priority.Recurring(r)}
	}
	w.cands = priority.FocusCandidates(ts, rs, goals)
	return w, nil
}

// load 讀存著的名單；沒有檔、讀壞了都從空的開始（日期對不上，會重挑；壞檔記 WARN）。
func (m *Module) load() *day {
	if m.home == "" {
		if m.mem != nil {
			return m.mem.clone()
		}
		return &day{}
	}
	d := &day{}
	data, err := os.ReadFile(statePath(m.home))
	if errors.Is(err, os.ErrNotExist) {
		return d
	}
	if err == nil {
		err = json.Unmarshal(data, d)
	}
	if err != nil {
		m.log.Warn("讀今天三件失敗，今天重挑", "error", err)
		return &day{}
	}
	return d
}

// save 是改名單（add、remove、more）的存檔：存不下來記 WARN、回 UNAVAILABLE（這次的改動不算數）。
func (m *Module) save(d *day) error {
	if err := m.write(d); err != nil {
		m.log.Warn("寫今天三件失敗", "path", statePath(m.home), "error", err)
		return platform.Unavailable("今天三件存不下來，請稍後再試")
	}
	return nil
}

// write 整份寫回（暫存檔＋rename），存成功就不用記憶體裡的備份了。沒有家（測試）就留在記憶體。
func (m *Module) write(d *day) error {
	if m.home == "" {
		m.mem = d.clone()
		return nil
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err == nil {
		path := statePath(m.home)
		if err = os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
			err = platform.AtomicWrite(path, data, 0o600)
		}
	}
	if err != nil {
		return err
	}
	m.fallback = nil
	return nil
}
