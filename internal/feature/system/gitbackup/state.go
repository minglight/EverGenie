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

	// 上一次沒收的檔（數量與前幾個路徑，GBK-2、8、9）
	Unreadable   int      `json:"unreadable"`
	UnreadableEx []string `json:"unreadable_ex,omitempty"`
	SecretLike   int      `json:"secret_like"`
	SecretLikeEx []string `json:"secret_like_ex,omitempty"`
	TooBig       int      `json:"too_big"`
	TooBigEx     []string `json:"too_big_ex,omitempty"`
	// VaultIncomplete：vault 沒讀完，附件的引用清單不完整（這次附件一個都沒收，GBK-10）
	VaultIncomplete bool `json:"vault_incomplete,omitempty"`
}

// skipped 是一次備份沒收的檔。
type skipped struct {
	unreadable, secretLike, tooBig []string
	vaultIncomplete                bool
}

func (r *repoState) setSkipped(sk skipped) {
	ex := func(list []string) []string {
		if len(list) == 0 {
			return nil
		}
		return append([]string(nil), list[:min(len(list), examplesMax)]...)
	}
	r.Unreadable, r.UnreadableEx = len(sk.unreadable), ex(sk.unreadable)
	r.SecretLike, r.SecretLikeEx = len(sk.secretLike), ex(sk.secretLike)
	r.TooBig, r.TooBigEx = len(sk.tooBig), ex(sk.tooBig)
	r.VaultIncomplete = sk.vaultIncomplete
}

// pruneBlocked：上一次這個 repo 的備份有東西讀不到（或 vault 沒讀完）時不准清舊紀錄（GBK-5）——那些檔這一版不在，
// 清掉舊紀錄就連舊版本一起永久不見。回給主人看的白話；空＝可以清。
func pruneBlocked(r repoState) string {
	if r.Unreadable == 0 && !r.VaultIncomplete {
		return ""
	}
	example := "vault 裡的檔"
	if len(r.UnreadableEx) > 0 {
		example = r.UnreadableEx[0]
	}
	return "上一次備份有資料夾讀不到（例：" + example + "），現在清會把那些檔的舊版本一起清掉。先讓它讀得到、等下一次備份成功再清。"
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
	// 文字的清掉舊紀錄之後，下一次推到同一個遠端要蓋掉遠端的舊紀錄（GBK-5）：只在遠端還是我們上次推的那一版時才蓋
	// （--force-with-lease=<分支>:<ForcePushLease>）；推成功就清掉，之後照常不強推。
	ForcePushRemote string `json:"force_push_remote,omitempty"`
	ForcePushLease  string `json:"force_push_lease,omitempty"`
	// PushTried：最近推過（試過）的 commit，最多 pushTriedMax 個；強推被拒時拿來認遠端那一版是不是我們推的。
	PushTried []string `json:"push_tried,omitempty"`

	Reclaimable     int64     `json:"reclaimable"`
	PruneCheckMonth string    `json:"prune_check_month"` // 每月看一次：上次看的月份（2006-01）
	PruneAskedMonth string    `json:"prune_asked_month"` // 同一個月只問一次
	PruneKind       string    `json:"prune_kind"`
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

// confirmedRemote 是主人經看板或指令設的遠端（GBK-11）：記在狀態資料夾，不在家的設定檔裡；
// 設定檔的 [backup] git_remote 跟它不一樣就是被別的方式改過，先不推。
type confirmedRemote struct {
	Remote string    `json:"remote"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

func remotePath(home string) string { return filepath.Join(platform.GitBackupDir(home), "remote.json") }

func loadConfirmedRemote(home string) string {
	var c confirmedRemote
	if data, err := os.ReadFile(remotePath(home)); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	return c.Remote
}

func saveConfirmedRemote(home string, c confirmedRemote) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(remotePath(home)), 0o700); err != nil {
		return err
	}
	return platform.AtomicWrite(remotePath(home), data, 0o600)
}

// remoteUnconfirmed：設定檔裡有遠端，但不是主人確認過的那一個。
func remoteUnconfirmed(home, raw string) bool { return raw != "" && raw != loadConfirmedRemote(home) }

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
