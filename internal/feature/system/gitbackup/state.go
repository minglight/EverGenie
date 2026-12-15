package gitbackup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// repoState 是一個 repo 上一次備份的紀錄。
type repoState struct {
	LastAt       time.Time `json:"last_at"`       // 最後一次有變動、記下來的時間
	CheckedAt    time.Time `json:"checked_at"`    // 最後一次檢查
	Bytes        int64     `json:"bytes"`         // repo 佔的空間
	Files        int       `json:"files"`         // 現在這版幾個檔
	Head         string    `json:"head"`          // 現在的 commit
	Error        string    `json:"error"`         // 白話的失敗原因
	FailingSince time.Time `json:"failing_since"` // 連續失敗從什麼時候開始
}

// state 是 git 備份的紀錄（<GitBackupDir>/status.json）。
type state struct {
	Text  repoState `json:"text"`
	Media repoState `json:"media"`

	PushAt        time.Time `json:"push_at"`
	PushOK        bool      `json:"push_ok"`
	PushError     string    `json:"push_error"`
	PushFailSince time.Time `json:"push_fail_since"`
	PushNotified  bool      `json:"push_notified"` // 這一輪連續失敗已經通知過
	PushedHead    string    `json:"pushed_head"`
	PushedRemote  string    `json:"pushed_remote"`

	Reclaimable     int64     `json:"reclaimable"`
	PruneCheckMonth string    `json:"prune_check_month"` // 每月看一次：上次看的月份（2006-01）
	PruneAskedMonth string    `json:"prune_asked_month"` // 同一個月只問一次
	PruneAt         time.Time `json:"prune_at"`
	PruneResult     string    `json:"prune_result"`
}

func (s *state) repo(kind string) *repoState {
	if kind == sdk.BackupGitMedia {
		return &s.Media
	}
	return &s.Text
}

func statePath(home string) string { return filepath.Join(platform.GitBackupDir(home), "status.json") }

func loadState(home string) state {
	var s state
	if data, err := os.ReadFile(statePath(home)); err == nil {
		_ = json.Unmarshal(data, &s) // 讀不懂就當沒有紀錄（下一次備份會補上）
	}
	return s
}

// update 讀、改、寫紀錄（同一個模組裡用 m.stateMu 排隊）。
func (m *Module) update(home string, fn func(*state)) state {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	s := loadState(home)
	fn(&s)
	if data, err := json.MarshalIndent(s, "", "  "); err == nil {
		if err := os.MkdirAll(filepath.Dir(statePath(home)), 0o700); err == nil {
			if err := platform.AtomicWrite(statePath(home), data, 0o600); err != nil {
				m.logger().Warn("git backup status not saved", "error", err)
			}
		}
	}
	return s
}

func (m *Module) snapshot(home string) state {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	return loadState(home)
}
