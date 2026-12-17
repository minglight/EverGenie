package focus

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/internal/base/vault"
	"github.com/minglight/evergenie/sdk"
)

var taipei = time.FixedZone("Asia/Taipei", 8*3600)

// clock 是可以撥的時鐘。
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) set(t time.Time) { c.mu.Lock(); defer c.mu.Unlock(); c.now = t }

// source 是假的任務單與待辦（重要緊急的實際值直接寫好，等於 List 算完的樣子）；calls 數 List 被叫幾次。
type source struct {
	mu        sync.Mutex
	tasks     []*sdk.Task
	reminders []*sdk.Reminder
	calls     int
	rotate    bool // 每次讀都把第一件的 rank 調到最後（測兩個請求同時第一次讀只挑一份）
}

func (s *source) List(_ context.Context, _ *sdk.TasksListRequest) ([]*sdk.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.rotate && len(s.tasks) > 0 {
		s.tasks[0].PriorityRank = int32(100 + s.calls)
		s.tasks = append(s.tasks[1:], s.tasks[0])
	}
	out := []*sdk.Task{}
	for _, t := range s.tasks {
		c := *t
		out = append(out, &c)
	}
	return out, nil
}

type reminderSource struct{ s *source }

func (r reminderSource) List(_ context.Context, _ *sdk.RemindersListRequest) ([]*sdk.Reminder, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	out := []*sdk.Reminder{}
	for _, x := range r.s.reminders {
		c := *x
		out = append(out, &c)
	}
	return out, nil
}

func (s *source) task(id string) *sdk.Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (s *source) setTask(id string, f func(*sdk.Task)) {
	t := s.task(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	f(t)
}

func (s *source) setReminder(id string, f func(*sdk.Reminder)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.reminders {
		if r.ID == id {
			f(r)
		}
	}
}

func important(id string, rank int32) *sdk.Task {
	return &sdk.Task{ID: id, Title: id, Agent: "code", Status: sdk.TaskStatusDoing, ImportanceEffective: sdk.PriorityLevelHigh, PriorityRank: rank, PriorityTier: sdk.PriorityTierImportant}
}

// newModule 建一個今天三件：home 空的就放記憶體；時鐘停在 2027-01-10 09:00（台北）。
func newModule(t *testing.T, home string, src *source) (*Module, *clock) {
	t.Helper()
	c := &clock{now: time.Date(2027, 1, 10, 9, 0, 0, 0, taipei)}
	m := New(Deps{Tasks: src, Reminders: reminderSource{src}, Clock: c})
	m.home = home
	m.loc = taipei
	return m, c
}

func ids(items []sdk.FocusItem) string {
	var out []string
	for _, it := range items {
		s := it.ID
		if it.Done {
			s += "✓"
		}
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func mustToday(t *testing.T, m *Module) []sdk.FocusItem {
	t.Helper()
	items, err := m.Today(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestTodayIsFixedForTheDayAndDoneStays(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4)}}
	m, _ := newModule(t, "", src)
	if got := ids(mustToday(t, m)); got != "SEC-1,SEC-2,SEC-3" {
		t.Fatalf("第一次讀照排序挑 3 件：%s", got)
	}
	// 做完一件：留在名單上標做完，不自動補；排序變了也不換。
	src.setTask("SEC-1", func(t *sdk.Task) { t.Status = sdk.TaskStatusDone })
	src.setTask("SEC-4", func(t *sdk.Task) { t.PriorityRank = 0 })
	items := mustToday(t, m)
	if got := ids(items); got != "SEC-1✓,SEC-2,SEC-3" {
		t.Fatalf("整天固定、做完的留著：%s", got)
	}
	if items[0].How != sdk.FocusHowAuto || items[0].Status != string(sdk.TaskStatusDone) {
		t.Fatalf("帶現在的資料與 how：%+v", items[0])
	}
}

func TestNewDayRepicks(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4)}}
	m, c := newModule(t, "", src)
	mustToday(t, m)
	if _, _, err := m.Remove(context.Background(), "", "SEC-2", "owner(test)"); err != nil {
		t.Fatal(err)
	}
	src.setTask("SEC-1", func(t *sdk.Task) { t.Status = sdk.TaskStatusDone })
	// 台北 23:59 還是同一天；過了午夜（UTC 還是前一天的 16:00）就重挑，昨天換掉的今天又可以挑。
	c.set(time.Date(2027, 1, 10, 23, 59, 0, 0, taipei))
	if got := ids(mustToday(t, m)); got != "SEC-1✓,SEC-3,SEC-4" {
		t.Fatalf("同一天照舊：%s", got)
	}
	c.set(time.Date(2027, 1, 11, 0, 1, 0, 0, taipei))
	if got := ids(mustToday(t, m)); got != "SEC-2,SEC-3,SEC-4" {
		t.Fatalf("換日（家的時區）重挑、做完的不再進、換掉的重新算：%s", got)
	}
}

func TestRemoveSkipsForTodayAndRefills(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4), important("SEC-5", 5)}}
	m, _ := newModule(t, "", src)
	mustToday(t, m)
	items, added, err := m.Remove(context.Background(), sdk.FocusKindTask, "SEC-2", "owner(test)")
	if err != nil {
		t.Fatal(err)
	}
	if ids(items) != "SEC-1,SEC-3,SEC-4" || added == nil || added.ID != "SEC-4" || added.How != sdk.FocusHowAuto {
		t.Fatalf("換一件：拿掉、補排序上的下一件：%s %+v", ids(items), added)
	}
	// 換掉的今天不再挑：再換一件補的是 SEC-5，不是 SEC-2。
	if _, added, err = m.Remove(context.Background(), "", "SEC-1", "code"); err != nil || added == nil || added.ID != "SEC-5" {
		t.Fatalf("秘書照主人的話換掉自動挑的：%+v %v", added, err)
	}
	// 沒有可補的：拿掉了，名單少一件，不算錯。
	items, added, err = m.Remove(context.Background(), "", "SEC-3", "owner(test)")
	if err != nil || added != nil || ids(items) != "SEC-4,SEC-5" {
		t.Fatalf("沒得補就少一件：%s %+v %v", ids(items), added, err)
	}
	if _, _, err := m.Remove(context.Background(), "", "SEC-9", "owner(test)"); platform.CodeOf(err) != sdk.ErrorCodeNotFound {
		t.Fatalf("不在名單上的回 NOT_FOUND：%v", err)
	}
}

func TestMorePicksOneOnlyWhenRoom(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4)}}
	m, _ := newModule(t, "", src)
	mustToday(t, m)
	if _, _, err := m.More(context.Background()); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("三件還沒做完不能再挑：%v", err)
	}
	for _, id := range []string{"SEC-1", "SEC-2", "SEC-3"} {
		src.setTask(id, func(t *sdk.Task) { t.Status = sdk.TaskStatusDone })
	}
	items, added, err := m.More(context.Background())
	if err != nil || added == nil || added.ID != "SEC-4" || ids(items) != "SEC-1✓,SEC-2✓,SEC-3✓,SEC-4" {
		t.Fatalf("都做完了再挑一件：%s %+v %v", ids(items), added, err)
	}
	src.setTask("SEC-4", func(t *sdk.Task) { t.Status = sdk.TaskStatusDone })
	if items, added, err = m.More(context.Background()); err != nil || added != nil || len(items) != 4 {
		t.Fatalf("沒有可挑的：不算錯、沒有新的：%s %+v %v", ids(items), added, err)
	}
}

func TestAddByOwnerUpToThreeUndone(t *testing.T) {
	src := &source{
		tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3),
			{ID: "SEC-8", Title: "不重要但主人要做", Status: sdk.TaskStatusIdea, ImportanceEffective: sdk.PriorityLevelNormal, PriorityRank: 9}},
		reminders: []*sdk.Reminder{{ID: "R-1", Content: "一次性的", Status: sdk.ReminderStatusTodo, ImportanceEffective: sdk.PriorityLevelNormal}},
	}
	m, _ := newModule(t, "", src)
	mustToday(t, m)
	if _, err := m.Add(context.Background(), "", "SEC-8", "owner(test)"); platform.CodeOf(err) != sdk.ErrorCodeConflict || !strings.Contains(err.Error(), "已經滿了") {
		t.Fatalf("沒做完的已經 3 件：%v", err)
	}
	src.setTask("SEC-1", func(t *sdk.Task) { t.Status = sdk.TaskStatusCancelled })
	items, err := m.Add(context.Background(), "", "SEC-8", "owner(test)")
	if err != nil || ids(items) != "SEC-1✓,SEC-2,SEC-3,SEC-8" || items[3].How != sdk.FocusHowOwner {
		t.Fatalf("做完一件就能放（不重要的也行，主人決定）：%s %v", ids(items), err)
	}
	if items, err = m.Add(context.Background(), sdk.FocusKindTask, "SEC-8", "owner(test)"); err != nil || len(items) != 4 {
		t.Fatalf("已經在名單上的再放一次不重複、不算錯：%s %v", ids(items), err)
	}
	// 秘書不能拿掉主人放的；主人自己可以。
	if _, _, err := m.Remove(context.Background(), "", "SEC-8", "code"); platform.CodeOf(err) != sdk.ErrorCodeForbidden {
		t.Fatalf("秘書拿掉主人放的：%v", err)
	}
	if _, _, err := m.Remove(context.Background(), "", "SEC-8", "owner(test)"); err != nil {
		t.Fatal(err)
	}
	// 秘書照主人的話也能放；放滿了照樣擋。
	if _, err := m.Add(context.Background(), sdk.FocusKindReminder, "R-1", "code"); err != nil {
		t.Fatalf("秘書照主人的話放一筆待辦：%v", err)
	}
	if _, err := m.Add(context.Background(), "", "SEC-8", "owner(test)"); platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("又滿了：%v", err)
	}
}

func TestAddRejectsRecurringDoneAndMissing(t *testing.T) {
	src := &source{
		tasks: []*sdk.Task{{ID: "SEC-1", Status: sdk.TaskStatusDone}, {ID: "SEC-2", Status: sdk.TaskStatusDoing, Archived: true}},
		reminders: []*sdk.Reminder{
			{ID: "R-1", Status: sdk.ReminderStatusTodo, Cycle: sdk.CycleDaily, ImportanceEffective: sdk.PriorityLevelHigh},
			{ID: "R-2", Status: sdk.ReminderStatusShelved},
		},
	}
	m, _ := newModule(t, "", src)
	for id, want := range map[string]sdk.ErrorCode{"R-1": sdk.ErrorCodeConflict, "R-2": sdk.ErrorCodeConflict, "SEC-1": sdk.ErrorCodeConflict, "SEC-2": sdk.ErrorCodeNotFound, "SEC-9": sdk.ErrorCodeNotFound} {
		if _, err := m.Add(context.Background(), "", id, "owner(test)"); platform.CodeOf(err) != want {
			t.Errorf("%s：要 %s，得到 %v", id, want, err)
		}
	}
	if _, err := m.Add(context.Background(), "goal", "SEC-1", "owner(test)"); platform.CodeOf(err) != sdk.ErrorCodeInvalid {
		t.Fatalf("種類不對：%v", err)
	}
	if got := mustToday(t, m); len(got) != 0 {
		t.Fatalf("每天的待辦重要也不自動挑：%s", ids(got))
	}
}

func TestOnlyImportantIsPickedNotJustUrgent(t *testing.T) {
	due := time.Date(2027, 1, 10, 18, 0, 0, 0, taipei)
	src := &source{
		tasks: []*sdk.Task{{ID: "SEC-1", Status: sdk.TaskStatusWaitingUser, ImportanceEffective: sdk.PriorityLevelNormal, PriorityRank: 3, PriorityTier: sdk.PriorityTierUrgent, DueAt: due}},
		reminders: []*sdk.Reminder{
			{ID: "R-1", Status: sdk.ReminderStatusTodo, At: due, ImportanceEffective: sdk.PriorityLevelNormal, PriorityRank: 3, PriorityTier: sdk.PriorityTierUrgent},
			{ID: "R-2", Status: sdk.ReminderStatusTodo, Cycle: sdk.CycleWeekly, ImportanceEffective: sdk.PriorityLevelHigh, PriorityRank: 0},
			{ID: "R-3", Status: sdk.ReminderStatusTodo, ImportanceEffective: sdk.PriorityLevelNormal, StaleDays: 9, PriorityRank: 6},
		},
	}
	m, _ := newModule(t, "", src)
	if got := ids(mustToday(t, m)); got != "R-3" {
		t.Fatalf("只有今天到期（只急不重要）的、會重複的不進；沉下去的進：%s", got)
	}
}

func TestDeletedOrArchivedDropsFromList(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4)}}
	m, _ := newModule(t, "", src)
	mustToday(t, m)
	src.setTask("SEC-2", func(t *sdk.Task) { t.Archived = true })
	src.mu.Lock()
	src.tasks = append(src.tasks[:2], src.tasks[3:]...) // SEC-3 刪掉
	src.mu.Unlock()
	if got := ids(mustToday(t, m)); got != "SEC-1" {
		t.Fatalf("刪掉、封存的從回傳拿掉（不算做完、不自動補）：%s", got)
	}
	// 拿掉的不佔名額：可以再挑。
	if _, added, err := m.More(context.Background()); err != nil || added == nil || added.ID != "SEC-4" {
		t.Fatalf("再挑一件：%+v %v", added, err)
	}
}

func TestConcurrentFirstReadPicksOnce(t *testing.T) {
	home := t.TempDir()
	var tasks []*sdk.Task
	for _, id := range []string{"SEC-1", "SEC-2", "SEC-3", "SEC-4", "SEC-5", "SEC-6"} {
		tasks = append(tasks, important(id, int32(len(tasks))))
	}
	// 每讀一次排序就變（第一件掉到最後）：要是兩個請求各挑一份，名單會不一樣。
	src := &source{tasks: tasks, rotate: true}
	m, _ := newModule(t, home, src)
	const n = 16
	got := make([]string, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			items, err := m.Today(context.Background())
			if err != nil {
				t.Error(err)
			}
			got[i] = ids(items)
		}(i)
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		if got[i] != got[0] || got[0] == "" {
			t.Fatalf("同時第一次讀只挑一份：%q vs %q", got[0], got[i])
		}
	}
	// 存在 runtime/focus/today.json：重開（新的 Module、同一個家）還是同一份。
	if _, err := os.Stat(statePath(home)); err != nil {
		t.Fatal(err)
	}
	again, _ := newModule(t, home, src)
	if g := ids(mustToday(t, again)); g != got[0] {
		t.Fatalf("重開後照存著的名單：%s vs %s", g, got[0])
	}
}

func TestBrokenStateFileRepicks(t *testing.T) {
	home := t.TempDir()
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1)}}
	m, _ := newModule(t, home, src)
	if err := os.MkdirAll(platform.RuntimeDir(home, "focus"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath(home), []byte("{壞掉"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ids(mustToday(t, m)); got != "SEC-1" {
		t.Fatalf("壞檔從空的開始、今天重挑：%s", got)
	}
}

// 主人把今天換掉的那件再放回來：「今天不再自動挑它」的記號跟著取消。
func TestOwnerReaddClearsSkip(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3)}}
	m, _ := newModule(t, "", src)
	mustToday(t, m)
	if _, _, err := m.Remove(context.Background(), "", "SEC-2", "owner(test)"); err != nil {
		t.Fatal(err)
	}
	if len(m.mem.Skipped) != 1 {
		t.Fatalf("換掉的記下來：%+v", m.mem.Skipped)
	}
	items, err := m.Add(context.Background(), "", "SEC-2", "owner(test)")
	if err != nil || ids(items) != "SEC-1,SEC-3,SEC-2" || items[2].How != sdk.FocusHowOwner {
		t.Fatalf("放回來排最後、how 是 owner：%s %v", ids(items), err)
	}
	if len(m.mem.Skipped) != 0 {
		t.Fatalf("放回來就取消換掉的記號：%+v", m.mem.Skipped)
	}
}

// 存不下來：讀照樣回挑好的（下次再挑），改的回 UNAVAILABLE。
func TestSaveFailureReadsButChangesFail(t *testing.T) {
	home := t.TempDir()
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2)}}
	m, _ := newModule(t, home, src)
	// 名單的資料夾位置被一個檔佔住，寫不進去。
	dir := platform.RuntimeDir(home, "focus")
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ids(mustToday(t, m)); got != "SEC-1,SEC-2" {
		t.Fatalf("存不下來也照樣回：%s", got)
	}
	if _, _, err := m.Remove(context.Background(), "", "SEC-1", "owner(test)"); platform.CodeOf(err) != sdk.ErrorCodeUnavailable {
		t.Fatalf("改的存不下來回 UNAVAILABLE：%v", err)
	}
}

// 存不下來的那天：挑好的名單留在記憶體，整天照它回（排序變了也不重挑）、WARN 只記一次；隔天重挑、再記一次。
func TestSaveFailureKeepsTodayInMemoryAndWarnsOnce(t *testing.T) {
	home := t.TempDir()
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2), important("SEC-3", 3), important("SEC-4", 4)}}
	m, c := newModule(t, home, src)
	var logs strings.Builder
	m.log = slog.New(slog.NewTextHandler(&logs, nil))
	dir := platform.RuntimeDir(home, "focus")
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ids(mustToday(t, m)); got != "SEC-1,SEC-2,SEC-3" {
		t.Fatalf("第一次讀照排序挑：%s", got)
	}
	src.setTask("SEC-4", func(t *sdk.Task) { t.PriorityRank = 0 })
	for range 3 {
		if got := ids(mustToday(t, m)); got != "SEC-1,SEC-2,SEC-3" {
			t.Fatalf("存不下來也整天固定、不重挑：%s", got)
		}
	}
	if n := strings.Count(logs.String(), "寫今天三件失敗"); n != 1 {
		t.Fatalf("同一天只記一次 WARN，記了 %d 次：%s", n, logs.String())
	}
	c.set(time.Date(2027, 1, 11, 9, 0, 0, 0, taipei))
	if got := ids(mustToday(t, m)); got != "SEC-4,SEC-1,SEC-2" {
		t.Fatalf("隔天重挑：%s", got)
	}
	if n := strings.Count(logs.String(), "寫今天三件失敗"); n != 2 {
		t.Fatalf("隔天再記一次，記了 %d 次", n)
	}
	// 修好了：存得下來就寫進檔案，不再用記憶體裡的。
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.More(context.Background()); err == nil || platform.CodeOf(err) != sdk.ErrorCodeConflict {
		t.Fatalf("三件沒做完時再挑一件照舊擋：%v", err)
	}
	if _, _, err := m.Remove(context.Background(), "", "SEC-2", "owner(test)"); err != nil {
		t.Fatal(err)
	}
	if m.fallback != nil {
		t.Fatal("存成功就不用記憶體裡的名單")
	}
	again, _ := newModule(t, home, src)
	again.d.Clock = c
	if got := ids(mustToday(t, again)); got != "SEC-4,SEC-1,SEC-3" {
		t.Fatalf("存進檔案的是記憶體那份改過的：%s", got)
	}
}

// 讀期間目標失敗：記 WARN、當作沒有期間目標，名單照樣能讀。
type badVault struct{}

func (badVault) List(context.Context, string, vault.Query) ([]vault.Record, error) {
	return nil, errors.New("讀不到")
}

func TestGoalReadFailureDegrades(t *testing.T) {
	src := &source{tasks: []*sdk.Task{important("SEC-1", 1)}}
	m, _ := newModule(t, "", src)
	m.d.Vault = badVault{}
	if got := ids(mustToday(t, m)); got != "SEC-1" {
		t.Fatalf("期間目標讀不到也照樣挑：%s", got)
	}
}
