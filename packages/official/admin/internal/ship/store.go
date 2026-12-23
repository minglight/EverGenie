package ship

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// State 是一件走到哪。每換一步先寫硬碟再動手，重開後從這裡接著做。
type State string

const (
	StateQueued   State = "queued"        // 排隊
	StateMerging  State = "merging"       // 合併到現在的 live
	StateChecking State = "checking"      // 公開檢查、完整檢查與三位審查
	StateGraded   State = "graded"        // 分好級了，等可以上線的時間
	StateWaiting  State = "waiting_owner" // 紅級，等主人點頭（不擋後面的）
	StateLanding  State = "landing"       // 正在推 live 與複本
	StateDeploy   State = "deploying"     // 正在部署 Target
	StateSoak     State = "soak"          // 觀察
	StateRolling  State = "rolling_back"  // 正在退回
	StateChecked  State = "checked"       // 只檢查模式的終點
	StateDone     State = "done"
	StateReturned State = "returned"    // 退給交件的人
	StateRolled   State = "rolled_back" // 上線後壞了，已退回
	StateUndone   State = "undone"      // 主人要退，已退掉（或還沒上線就取消）
)

var stateWords = map[State]string{
	StateQueued: "排隊中", StateMerging: "合併中", StateChecking: "檢查與審查中", StateGraded: "檢查過了，等可以上線的時間", StateWaiting: "等主人點頭",
	StateLanding: "寫進正本", StateDeploy: "部署中", StateSoak: "觀察中", StateRolling: "退回中", StateChecked: "檢查過了（只檢查模式，沒有上線）",
	StateDone: "已上線", StateReturned: "退回給交件的人", StateRolled: "上線後有問題，已退回", StateUndone: "已退掉",
}

func (s State) final() bool {
	switch s {
	case StateChecked, StateDone, StateReturned, StateRolled, StateUndone:
		return true
	}
	return false
}

// shipped：live 或家可能已經被這一件動到。
func (s State) shipped() bool {
	switch s {
	case StateLanding, StateDeploy, StateSoak, StateRolling:
		return true
	}
	return false
}

const (
	KindChange = "change"
	KindUndo   = "undo"
	KindKeep   = "keep" // 正在上的那一件到此為止：留在已經上的家，不上其他家
)

// Item 是隊伍裡的一件；queue/<編號>.json。
type Item struct {
	ID      int       `json:"id"`
	Kind    string    `json:"kind"`
	Task    string    `json:"task,omitempty"`
	Branch  string    `json:"branch,omitempty"`
	Repo    string    `json:"repo,omitempty"`
	SHA     string    `json:"sha,omitempty"` // 交件那時候分支的 commit；之後再推的不算
	Summary string    `json:"summary"`
	Shots   []string  `json:"shots,omitempty"`
	Undo    int       `json:"undo,omitempty"` // 退掉第幾件
	Created time.Time `json:"created"`

	State  State     `json:"state"`
	Since  time.Time `json:"since"` // 走到這一步的時間
	Note   string    `json:"note,omitempty"`
	Waited string    `json:"waited,omitempty"` // 在等什麼（安靜時段、暫停）；給 status 看

	Base     string    `json:"base,omitempty"`  // 合併時 live 的 commit
	Merge    string    `json:"merge,omitempty"` // 合併出來、測過也審過的那個 commit
	SameTree bool      `json:"same_tree,omitempty"`
	Grade    Grade     `json:"grade,omitempty"`
	Reasons  []string  `json:"reasons,omitempty"`
	Reviews  []Review  `json:"reviews,omitempty"`
	Scanned  bool      `json:"scanned,omitempty"`  // 私人字檢查過了
	Opaque   []string  `json:"opaque,omitempty"`   // 程式與審查都看不出內容的檔
	Checked  bool      `json:"checked,omitempty"`  // 完整檢查過了（重開後不用再跑）
	Approved string    `json:"approved,omitempty"` // 主人點頭的是哪個 commit（交件的那個）
	Notice   string    `json:"notice,omitempty"`   // 等主人點頭的那則通知
	Landed   time.Time `json:"landed,omitzero"`

	Target    string              `json:"target,omitempty"` // 正在部署哪個家
	Homes     map[string]*HomeRun `json:"homes,omitempty"`
	SoakUntil time.Time           `json:"soak_until,omitzero"`
	LastProbe time.Time           `json:"last_probe,omitzero"`
	Bad       int                 `json:"bad,omitempty"`  // 連續幾次看起來不健康
	Lost      int                 `json:"lost,omitempty"` // 連續幾次連不上那台

	Failure string `json:"failure,omitempty"` // 為什麼退
	ByOwner bool   `json:"by_owner,omitempty"`
	Traced  bool   `json:"traced,omitempty"` // 退之前查過每個家真的跑哪一版了
	Revert  string `json:"revert,omitempty"` // 撤掉這一件的 commit

	History []Step `json:"history"`
}

type Step struct {
	At    time.Time `json:"at"`
	State State     `json:"state"`
	Note  string    `json:"note,omitempty"`
}

// HomeRun 是這一件在一個家的狀況。
type HomeRun struct {
	Before   string    `json:"before"` // 部署前跑的版本，退回後要是它
	Baseline Probe     `json:"baseline"`
	Changed  bool      `json:"changed"` // 換成這一件了
	At       time.Time `json:"at,omitzero"`
	Half     bool      `json:"half,omitempty"` // 部署斷在一半：執行檔可能已經換成新的，家還跑著舊的
	Restored bool      `json:"restored,omitempty"`
	Talked   bool      `json:"talked,omitempty"`
	Skipped  string    `json:"skipped,omitempty"`
}

// Pause 是停著的記號：owner＝有人叫停（paused 檔）；stuck＝程式自己停下來等人處理（stuck 檔）。兩個分開放，誰也蓋不掉誰。
type Pause struct {
	Kind   string    `json:"kind"`
	Reason string    `json:"reason,omitempty"`
	Item   int       `json:"item,omitempty"`
	At     time.Time `json:"at"`
}

const (
	pauseOwner = "owner"
	pauseStuck = "stuck"
)

// Memo 是不屬於任何一件的進度；memo.json，只有常駐的那支寫。
type Memo struct {
	Streak        int       `json:"streak"` // 連續幾件上線沒退版
	PublishTried  time.Time `json:"publish_tried,omitzero"`
	PublishResult string    `json:"publish_result,omitempty"`
	Beat          time.Time `json:"beat,omitzero"` // 常駐的那支最近一次動的時間
}

// Store 是進度資料夾。交件的指令只新增檔案，之後只有常駐的那支改（所以不會互相蓋掉）；暫停是另一個檔。
type Store struct{ Root string }

func (s Store) queue() string { return filepath.Join(s.Root, "queue") }
func (s Store) itemPath(id int) string {
	return filepath.Join(s.queue(), fmt.Sprintf("%04d.json", id))
}

// Add 配一個編號、存成新的一件。
func (s Store) Add(it *Item) error {
	unlock, err := s.lock("ids.lock", true)
	if err != nil {
		return err
	}
	defer unlock()
	items, err := s.List()
	if err != nil {
		return err
	}
	it.ID = 1
	if n := len(items); n > 0 {
		it.ID = items[n-1].ID + 1
	}
	return s.Save(it)
}

func (s Store) Save(it *Item) error { return writeJSON(s.itemPath(it.ID), it) }

func (s Store) Get(id int) (*Item, error) {
	var it Item
	if err := readJSON(s.itemPath(id), &it); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("沒有第 %d 件", id)
		}
		return nil, err
	}
	return &it, nil
}

// List 照編號排；有一份讀不懂就整個報錯，不當作沒有那一件（可能正上線到一半）。
func (s Store) List() ([]*Item, error) {
	entries, err := os.ReadDir(s.queue())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("讀不到隊伍資料夾：%w", err)
	}
	var out []*Item
	for _, e := range entries {
		id, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		it, err := s.Get(id)
		if err != nil {
			return nil, fmt.Errorf("第 %d 件的進度檔壞了，先不動任何東西：%w", id, err)
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s Store) pausePath(kind string) string {
	if kind == pauseStuck {
		return filepath.Join(s.Root, "stuck")
	}
	return filepath.Join(s.Root, "paused")
}

func (s Store) pause(kind string) *Pause {
	var p Pause
	err := readJSON(s.pausePath(kind), &p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		p = Pause{Reason: "停著的記號讀不懂，當成停著"} // 判斷不了就不動
	}
	p.Kind = kind
	return &p
}

// Paused 是現在為什麼停著；兩種都有時先說等人處理的那個。
func (s Store) Paused() *Pause {
	if p := s.pause(pauseStuck); p != nil {
		return p
	}
	return s.pause(pauseOwner)
}

func (s Store) SetPause(p Pause) error { return writeJSON(s.pausePath(p.Kind), p) }

// Resume 解除一個：先解等人處理的；主人另外叫過停的話那個還在，回給呼叫的人說清楚。
func (s Store) Resume() (left *Pause, err error) {
	now := s.Paused()
	if now == nil {
		return nil, nil
	}
	if err := os.Remove(s.pausePath(now.Kind)); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s.Paused(), nil
}

func (s Store) Memo() Memo {
	var m Memo
	_ = readJSON(filepath.Join(s.Root, "memo.json"), &m) // 沒有或壞了就從頭算：只影響連續幾件與上次公開推送的時間
	return m
}

func (s Store) SaveMemo(m Memo) error { return writeJSON(filepath.Join(s.Root, "memo.json"), m) }

var errLocked = errors.New("已經有一支上線程式在跑")

// lock 拿一把檔案鎖；行程不見了系統會自己放掉。
func (s Store) lock(name string, wait bool) (func(), error) {
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Root, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLocked
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

// writeJSON 原子寫入：先寫暫存檔、落到硬碟，再改名。
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'), 0o600)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
