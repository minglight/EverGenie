package ship

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	Hand     bool      `json:"hand,omitempty"` // 由人手放進正本的，不是這支上的

	StuckID  string        `json:"stuck_id,omitempty"`  // 停在這一件的那一次的代號；stuck 檔沒寫成時靠它看出來還停著
	LockWait time.Duration `json:"lock_wait,omitempty"` // 等別人的重型測試總共等了多久
	LockTold bool          `json:"lock_told,omitempty"`

	Target    string              `json:"target,omitempty"` // 正在部署哪個家
	Homes     map[string]*HomeRun `json:"homes,omitempty"`
	SoakUntil time.Time           `json:"soak_until,omitzero"`
	LastProbe time.Time           `json:"last_probe,omitzero"`
	Bad       int                 `json:"bad,omitempty"`   // 連續幾次看起來不健康
	Lost      int                 `json:"lost,omitempty"`  // 連續幾次連不上那台
	Cut       int                 `json:"cut,omitempty"`   // 部署到一半連線斷了，連續幾次
	Busy      time.Time           `json:"busy,omitzero"`   // 從什麼時候開始等另一支部署工具做完
	Guard     *GuardLook          `json:"guard,omitempty"` // 部署或換回時斷線、沒看成要守的服務：看到之前不能當成沒事
	Rise      string              `json:"rise,omitempty"`  // 上線後才冒出來的紅字，還沒請人決定要不要上其他家
	Broke     string              `json:"broke,omitempty"` // 換上去沒過、也換不回去：有人處理好之後走退回，不再部署同一版

	Failure string `json:"failure,omitempty"` // 為什麼退
	ByOwner bool   `json:"by_owner,omitempty"`
	Asked   bool   `json:"asked,omitempty"`  // 有家退不回去，已經停下來找過人；再繼續時重試那些家
	Revert  string `json:"revert,omitempty"` // 撤掉這一件的 commit

	History []Step `json:"history"`
}

// GuardLook 是還沒看成的那一次（部署工具的 --check-guard 補看）。
type GuardLook struct {
	Target string    `json:"target"`
	Tries  int       `json:"tries,omitempty"`
	At     time.Time `json:"at,omitzero"` // 上次補看的時間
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
	Talked   bool      `json:"talked,omitempty"`
	Skipped  string    `json:"skipped,omitempty"`
	TalkAt   time.Time `json:"talk_at,omitzero"` // 上次試對話有回的時間
	Remind   []string  `json:"remind,omitempty"` // 看到的、不會因此退回的問題，寫進完成通知
	Rose     []string  `json:"rose,omitempty"`   // 上線後才冒出來、已經請人看過的紅字代號
	Looked   time.Time `json:"looked,omitzero"`  // 錯誤紀錄上次算到什麼時候，之後新增的從這裡數
	Noise    int       `json:"noise,omitempty"`  // 錯誤紀錄比上線前多、而且還在增加，看到過幾次
	Repo     string    `json:"repo,omitempty"`   // 部署前它的程式資料夾停在哪個 commit，退回後也要是它（官方套件直接從那裡讀）

	// 退回的進度
	Swapped  bool      `json:"swapped,omitempty"`  // 部署工具說換回了；還要自己看過才算退好
	Restored bool      `json:"restored,omitempty"` // 看過了，是上線前的樣子
	Tries    int       `json:"tries,omitempty"`    // 連不到、還沒好，試過幾次
	Tried    time.Time `json:"tried,omitzero"`
	Gave     string    `json:"gave,omitempty"` // 為什麼退不回去（要人處理）
}

// Pause 是停著的記號：owner＝有人叫停（paused 檔）；stuck＝程式自己停下來等人處理（stuck 檔）。兩個分開放，誰也蓋不掉誰。
type Pause struct {
	Kind   string    `json:"kind"`
	Reason string    `json:"reason,omitempty"`
	Item   int       `json:"item,omitempty"`
	At     time.Time `json:"at"`
}

func (p *Pause) stuck() bool { return p != nil && p.Kind == pauseStuck }

const (
	pauseOwner = "owner"
	pauseStuck = "stuck"
)

// Memo 是不屬於任何一件的進度；memo.json，只有常駐的那支寫。
type Memo struct {
	Streak        int       `json:"streak"` // 連續幾件上線沒退版
	PublishTried  time.Time `json:"publish_tried,omitzero"`
	PublishResult string    `json:"publish_result,omitempty"`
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
	if kind == pauseStuck && err != nil {
		var spare Pause
		if serr := readJSON(s.spareStuck(), &spare); !os.IsNotExist(serr) {
			p, err = spare, serr
		}
	}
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
	var done resumed
	_ = readJSON(s.resumedPath(), &done)
	items, _ := s.List()
	for _, it := range items { // stuck 檔沒寫成（硬碟滿、權限不對）：那一件自己也記著停過
		if it.StuckID != "" && !slices.Contains(done.IDs, it.StuckID) {
			return &Pause{Kind: pauseStuck, Item: it.ID, At: it.Since, Reason: strings.TrimPrefix(it.Waited, saidStuck)}
		}
	}
	return s.pause(pauseOwner)
}

// saidStuck 是停下來時寫在那一件「在等什麼」的開頭。
const saidStuck = "停下來等人處理："

// resumed 記下解除過哪幾次停下來（Item.StuckID）。
type resumed struct {
	IDs []string `json:"ids"`
}

func (s Store) resumedPath() string { return filepath.Join(s.Root, "resumed.json") }

// SetPause 記下停著。stuck 檔寫不成時改放 logs/（另一個資料夾）：不屬於任何一件的停下來沒有別的地方記，重開後不能忘。
func (s Store) SetPause(p Pause) error {
	err := writeJSON(s.pausePath(p.Kind), p)
	if err != nil && p.Kind == pauseStuck && writeJSON(s.spareStuck(), p) == nil {
		return nil
	}
	return err
}

func (s Store) spareStuck() string { return filepath.Join(s.Root, "logs", "stuck.json") }

// Resume 解除一個：先解等人處理的；主人另外叫過停的話那個還在，回給呼叫的人說清楚。
func (s Store) Resume() (left *Pause, err error) {
	now := s.Paused()
	if now == nil {
		return nil, nil
	}
	if now.Kind == pauseStuck {
		items, err := s.List()
		if err != nil {
			return nil, err
		}
		var done resumed
		for _, it := range items {
			if it.StuckID != "" {
				done.IDs = append(done.IDs, it.StuckID)
			}
		}
		if err := writeJSON(s.resumedPath(), done); err != nil {
			return nil, err
		}
	}
	paths := []string{s.pausePath(now.Kind)}
	if now.Kind == pauseStuck {
		paths = append(paths, s.spareStuck())
	}
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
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
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return syncFile(dir)
}

// syncFile 把一個檔（或資料夾裡的改名）真的落到硬碟：斷電後不能忘記自己做過什麼。
func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
