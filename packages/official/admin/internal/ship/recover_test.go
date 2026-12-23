package ship

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 出事之後怎麼收：停下來時還看著、退回時一個家連不到不擋別的家、停下來的記號寫不進去、通知的家自己壞了。

// spin 一分鐘一分鐘走，不管回什麼錯（環境壞掉的時候用）。
func (w *world) spin(n int) {
	for range n {
		_, _ = w.s.Step(context.Background())
		w.advance(time.Minute)
	}
}

// allSoak 讓第 1 件上完每個家、在觀察。
func (w *world) allSoak() {
	w.t.Helper()
	w.until("全部上完在觀察", func() bool {
		it := w.item(1)
		return it.State == StateSoak && it.Homes["office"] != nil && it.Homes["office"].Changed
	})
}

func (w *world) one(files map[string]string) *Item {
	w.t.Helper()
	w.branch("b1", files)
	return w.submit("b1")
}

func (w *world) newer(target string) bool { return runs(w.version(target), w.item(1).Merge) }

// H1：退回連程式資料夾的內容一起退。官方套件直接從那裡讀，只換回執行檔的話，壞的那份套件還在用。
func TestRollbackReturnsHomeContent(t *testing.T) {
	w := newWorld(t)
	before := w.git(w.repo("mini"), "rev-parse", "HEAD")
	w.talkFails["office"] = true
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("換上去", func() bool { return w.serves("mini") == "x" })
	want(t, "mini 從複本讀", w.git(w.repo("mini"), "remote", "get-url", "origin"), w.mirror)
	w.reach(1, StateRolled)
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		want(t, h+"的官方套件", w.serves(h), "hello")
		want(t, h+"的程式資料夾", w.git(w.repo(h), "rev-parse", "HEAD"), before)
	}
	w.branch("b2", map[string]string{"app.txt": "y\n"}) // 退完下一件照樣快轉得上去
	w.talkFails["office"] = false
	w.submit("b2")
	w.reach(2, StateDone)
	want(t, "下一件", w.serves("office"), "y")
}

// H1：內容沒退回去的，不管部署工具說好（舊的工具不知道要退）還是說換不回去，都不能說「退好了」。
func TestRollbackWithoutContentIsNotDone(t *testing.T) {
	for behave, says := range map[string]string{"oldtool": "程式資料夾的內容", "content": "結束碼 3"} {
		t.Run(behave, func(t *testing.T) {
			w := newWorld(t)
			w.write(filepath.Join(w.dir, "behave-rollback-workshop"), behave)
			w.one(map[string]string{"app.txt": "BROKEN\n"})
			has(t, "原因", w.stuck(1).Reason, says)
			want(t, "還在退", string(w.item(1).State), "rolling_back")
			if w.told("已經自動退回") != nil {
				t.Error("不能說退好了")
			}
			// 人把內容退好之後，叫它繼續就收得掉
			w.git(w.repo("workshop"), "reset", "-q", "--keep", "HEAD^")
			w.cli("resume")
			w.reach(1, StateRolled)
		})
	}
}

// H2：停下來時照樣看著換過的家：變差了馬上通知，連得到、確定是這一件弄壞的照樣退。
func TestStuckKeepsWatchingAndRollsBack(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.allSoak()
	w.sick["mini"] = "unreachable"
	w.stuck(1)
	w.spin(30)
	want(t, "還好好的就不動", w.deploys(), "workshop、mini、office")
	n := len(w.sent)
	w.sick["office"] = "新版:app.broken"
	w.spin(60)
	want(t, "連得到的都退", w.deploys(), "workshop、mini、office、--rollback office、--rollback mini-dev、--rollback workshop")
	if m := w.mustTell("停著的時候又變差了"); !m.Urgent || m.Routine {
		t.Error("變差要馬上通知")
	}
	m := w.mustTell("還沒退好的")
	has(t, "哪些退了", m.Body, "已經退好的：開發家、迷你開發家、辦公室")
	has(t, "哪些沒退", m.Body, "迷你：連不到")
	if got := len(w.sent) - n; got != 2 {
		t.Errorf("同一件事不要一直說：%d 則 %+v", got, w.sent[n:])
	}
	w.spin(300)
	if got := len(w.sent) - n; got != 2 {
		t.Errorf("停著時不重複通知：%d 則", got)
	}
	delete(w.sick, "mini")
	w.cli("resume")
	w.reach(1, StateRolled)
	if w.newer("mini") {
		t.Error("mini 也要退")
	}
}

// H2：停著時主人要退：已經換過的家照樣退；已經走完的那件說清楚要先解除。
func TestUndoWhileStuck(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateDone)
	w.branch("b2", map[string]string{"other.txt": "x\n"})
	w.submit("b2")
	w.reach(2, StateSoak)
	w.sick["workshop"] = "unreachable"
	w.stuck(2)
	delete(w.sick, "workshop")
	w.cli("undo", "2")
	_, out := w.cli("undo", "1")
	has(t, "已經走完的", out, "解除之後才會退")
	w.spin(30)
	want(t, "正在觀察的那件", string(w.item(2).State), "undone")
	want(t, "開發家退了", w.deploys(), "workshop、mini、office、workshop、--rollback workshop")
	has(t, "另一件在等", w.item(4).Waited, "停著，解除之後才會退")
	w.cli("resume")
	w.reach(4, StateDone)
	want(t, "兩件都退掉", w.git(w.live, "show", "main:"+appFile), "hello")
}

// H3：退回時有一台連不到，不擋連得到的那幾個；重試過還是不行才停下來，說清楚哪些退了哪些沒有。
func TestUnreachableHomeDoesNotBlockRollback(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.allSoak()
	w.sick["office"] = "新版:app.broken"
	w.sick["mini"], w.sick["mini-dev"] = "unreachable", "unreachable"
	p := w.stuck(1)
	has(t, "退了的", p.Reason, "已經退好的：開發家、辦公室")
	has(t, "沒退的", p.Reason, "迷你：連不到那台電腦\n迷你開發家：連不到那台電腦")
	if w.newer("workshop") || w.newer("office") || !w.newer("mini") {
		t.Errorf("部署：%s", w.deploys())
	}
	want(t, "正本還沒撤", w.git(w.live, "show", "main:"+appFile), "x")
	delete(w.sick, "mini")
	delete(w.sick, "mini-dev")
	w.cli("resume")
	w.reach(1, StateRolled)
	want(t, "正本", w.git(w.live, "show", "main:"+appFile), "hello")
}

// H3：退到一半那台只斷幾分鐘：自己等到它回來，不用找人。
func TestShortOutageDuringRollbackRecovers(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.allSoak()
	w.sick["office"], w.sick["mini"] = "新版:app.broken", "unreachable"
	w.until("別的家退好了", func() bool { run := w.item(1).Homes["workshop"]; return run.Restored })
	delete(w.sick, "mini")
	w.reach(1, StateRolled)
}

// H4：收通知的家就是壞掉的那個家：換下一個家說；都不行就留著，status 看得到有幾則沒送出去。
func TestNotifyFallsBackToAnotherHome(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-rollback-workshop"), "3")
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateSoak)
	w.notifySick = map[string]bool{"workshop": true}
	w.sick["workshop"] = "down"
	w.stuck(1)
	m := w.mustTell("自動上線停下來了")
	want(t, "改送的家", m.at, "office")
	has(t, "說明", m.Body, "開發家送不到，改從這裡說")
	w.notifySick["office"], w.notifySick["mini"] = true, true
	w.s.post(Message{Key: "x", Title: "再一則"})
	w.spin(3)
	_, out := w.cli("status")
	has(t, "status", out, "有 1 則通知送不出去")
	w.notifySick["mini"] = false
	w.spin(3)
	want(t, "最後一個家", w.mustTell("再一則").at, "mini")
}

// 一則怎樣都送不出去的，不擋後面的。
func TestOneBadNoticeDoesNotBlockOthers(t *testing.T) {
	w := newWorld(t)
	w.s.Notify = pickyNotify{w}
	w.s.post(Message{Key: "a", Title: "不收的"})
	w.s.post(Message{Key: "b", Title: "後面的"})
	w.spin(1)
	w.mustTell("後面的")
	if n, _ := w.s.unsent(); n != 1 {
		t.Errorf("不收的那則留著：%d", n)
	}
}

// H5：部署工具說它自己換回了，也要拿上線前的樣子比過才算退好。
func TestToolSwappedBackButStillSick(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-mini"), "swapped")
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("在退", func() bool { return w.item(1).State == StateRolling })
	w.sick["mini"] = "data.broken"
	has(t, "原因", w.stuck(1).Reason, "迷你：換回上一版了，但還是有問題（健康檢查多了要處理的：data.broken）")
	if w.told("已經自動退回") != nil {
		t.Error("不能說退好了")
	}
}

// H6：停下來的記號沒寫成（或寫完不見了），照樣停著、不再動任何家；重開後也看得出來。叫它繼續才會繼續。
func TestStuckWithoutMarkerStaysStopped(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-workshop"), "stuck")
	w.one(map[string]string{"app.txt": "x\n"})
	w.stuck(1)
	for range 10 {
		_ = os.Remove(w.s.Store.pausePath(pauseStuck))
		w.restart()
		w.spin(1)
	}
	want(t, "只部署過一次", w.deploys(), "workshop")
	if p := w.s.Store.Paused(); !p.stuck() || !strings.Contains(p.Reason, "換不回去") {
		t.Errorf("要看得出停著：%+v", p)
	}
	_ = os.Remove(filepath.Join(w.dir, "behave-workshop"))
	w.cli("resume")
	w.reach(1, StateRolled) // 結束碼 3：叫它繼續是退回，不是再上一次
}

// H6：進度資料夾突然寫不進去：停下來的記號改放別的地方；重開後看得出還停著，不重做部署。連那裡也寫不進去的在 TestStopWithoutItemSurvivesRestart。
func TestStuckOnReadOnlyDisk(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-workshop"), "readonly")
	w.one(map[string]string{"app.txt": "x\n"})
	serve := func(n int) { // 跟常駐迴圈一樣：走不成就記一次，記滿了停下來找人
		for range n {
			if _, err := w.s.Step(context.Background()); err != nil {
				w.s.trouble(context.Background(), err)
			}
			w.advance(time.Minute)
		}
	}
	w.reach(1, StateDeploy)
	serve(failLimit + 1)
	if !w.s.paused().stuck() {
		t.Fatal("記不下去也要停")
	}
	w.mustTell("一直走不下去")
	root := w.s.Store.Root
	defer func() { _ = os.Chmod(root, 0o700); _ = os.Chmod(w.s.Store.queue(), 0o700) }()
	serve(20)
	want(t, "不再動家", w.deploys(), "workshop")
	w.restart()
	serve(20)
	want(t, "重開後也不重做", w.deploys(), "workshop")
	if !w.s.Store.Paused().stuck() {
		t.Error("重開後要看得出還停著")
	}
	for _, d := range []string{root, w.s.Store.queue()} {
		if err := os.Chmod(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w.spin(1)
	if !w.s.Store.Paused().stuck() || w.s.halted != nil {
		t.Error("寫得進去之後要補寫記號")
	}
}

// H7：結束碼 4（換好了，但要守的服務少了）停下來之後家沒回應：記得換過了，要退，不能又部署一次把退路蓋掉。
func TestSilentHomeIsRolledBackNotRedeployed(t *testing.T) {
	w := newWorld(t)
	before := w.version("workshop")
	w.write(filepath.Join(w.dir, "behave-workshop"), "guard")
	w.one(map[string]string{"app.txt": "x\n"})
	has(t, "原因", w.stuck(1).Reason, "要守著的服務少了")
	if !w.item(1).Homes["workshop"].Changed {
		t.Fatal("換好了要記得")
	}
	w.sick["workshop"] = "新版:down"
	w.cli("resume")
	w.reach(1, StateRolled)
	want(t, "退，不重做", w.deploys(), "workshop、--rollback workshop")
	want(t, "開發家", w.version("workshop"), before)
}

// H7：部署完家就沒回應：照部署工具換過的算，觀察到沒回應就退。
func TestHomeSilentRightAfterDeploy(t *testing.T) {
	w := newWorld(t)
	w.sick["mini"] = "新版:down"
	w.one(map[string]string{"app.txt": "x\n"})
	it := w.reach(1, StateRolled)
	has(t, "原因", it.Failure, "家沒有回應")
	if w.newer("mini") || w.newer("mini-dev") || w.newer("workshop") {
		t.Errorf("都要退：%s", w.deploys())
	}
}

// H9：每個家開始前都重算時間夠不夠（含跟著 mini 一起換的那個要另外編一次），解除暫停之後也一樣。
func TestTimeIsCheckedBeforeEachHome(t *testing.T) {
	w := newWorld(t)
	left := w.s.stage(1)
	if got := w.s.stageNeed(&Item{Homes: map[string]*HomeRun{}}, left, 30*time.Minute); got != 3*15*time.Minute+30*time.Minute+rollBuffer {
		t.Errorf("mini、mini 開發家、office 各編一次：%v", got)
	}
	w.now = time.Date(2026, 3, 3, 18, 0, 0, 0, time.UTC)
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("輪到 mini", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "mini" })
	w.cli("pause")
	w.idleFor(1)
	for w.now.Hour() < 21 || w.now.Minute() < 59 {
		w.idleFor(1)
	}
	w.cli("resume")
	w.idleFor(1)
	want(t, "快到安靜時段就不開始", w.deploys(), "workshop")
	has(t, "在等什麼", w.item(1).Waited, "03-04 07:01")
	it := w.reach(1, StateDone)
	want(t, "隔天才上", it.Homes["mini"].At.Format("02 15:04"), "04 07:01")
}

// 退回也一樣：觀察到半夜才壞的，每個家都等到早上才動。（TestOvernightFailureWaitsForMorning 看的是只有開發家的情形）
func TestUndoAtNightWaits(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.allSoak()
	w.now = time.Date(2026, 3, 3, 22, 30, 0, 0, time.UTC)
	w.cli("undo", "1")
	w.spin(30)
	want(t, "半夜不動", w.deploys(), "workshop、mini、office")
	w.reach(1, StateUndone)
	if w.now.Hour() != 7 {
		t.Errorf("退的時間 %s", w.now.Format("15:04"))
	}
}

// H13：我們自己要停的時候看不到家，不是家壞了，也不能停隊伍。
func TestShutdownIsNotAHomeFailure(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("輪到 mini", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "mini" })
	ctx, cancel := context.WithCancel(context.Background())
	w.s.Homes = cancelHomes{w, "mini", cancel}
	if _, err := w.s.Step(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("要說是我們自己停的：%v", err)
	}
	w.restart()
	if p := w.s.Store.Paused(); p != nil {
		t.Errorf("不能停隊伍：%+v", p)
	}
	w.reach(1, StateDone)
	want(t, "接著做，不重做", w.deploys(), "workshop、mini、office")
}

// H13：mini 開發家這次被部署工具跳過（說成功）：完成通知要講。
func TestSkippedFollowerIsReported(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-mini"), "devskip")
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateDone)
	m := w.mustTell("上線了")
	has(t, "通知", m.Body, "迷你開發家：這次沒換成")
	if !m.Routine {
		t.Error("例行報告不推手機")
	}
	if w.newer("mini-dev") {
		t.Error("世界不對：它不該換")
	}
}

// H13：測試對話沒有回，但拿來對照的家也不回：是模型服務斷線，不怪這一件；一直不好才停下來問。
func TestModelOutageIsNotBlamed(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("輪到 mini", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "mini" })
	w.noModel = true
	has(t, "原因", w.stuck(1).Reason, "可能是模型服務斷線")
	want(t, "不退", w.deploys(), "workshop、mini、office")
	w.noModel = false
	w.cli("resume")
	w.reach(1, StateDone)
}

// 斷一下就好的：自己等，不用找人。
func TestShortModelOutageRecovers(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateDeploy)
	w.noModel = true
	w.until("看到不回", func() bool { return w.item(1).Lost == 2 })
	w.noModel = false
	w.reach(1, StateDone)
}

// H13：上線後錯誤紀錄變多：只跟一樣長的時間比，換上才十幾分鐘就看得出來。
func TestErrorBurstIsSeenEarly(t *testing.T) {
	w := newWorld(t)
	w.errs = map[string][]time.Time{}
	for i := range 40 { // 上線前一小時的前半段就有 40 筆
		w.errs["workshop"] = append(w.errs["workshop"], w.now.Add(-55*time.Minute+time.Duration(i)*time.Second))
	}
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateSoak)
	for i := range 40 { // 每 10 秒一筆，一直在噴
		w.errs["workshop"] = append(w.errs["workshop"], w.now.Add(time.Duration(i)*10*time.Second))
	}
	from := w.now
	has(t, "原因", w.reach(1, StateRolled).Failure, "錯誤紀錄變多")
	if took := w.now.Sub(from); took > 10*time.Minute {
		t.Errorf("要很快看得出來：%s", took)
	}
}

// 已經是最新的家不重做：上線前有人先部署過這一版。
func TestHomeAlreadyOnThisVersion(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	it := w.reach(1, StateDeploy)
	w.git(w.repo("workshop"), "pull", "-q", "--ff-only")
	w.write(filepath.Join(w.dir, "homes", "workshop"), "1.0.0-9-g"+it.Merge[:8]+"\n")
	w.reach(1, StateDone)
	want(t, "開發家不重做", w.deploys(), "mini、office")
}

type cancelHomes struct {
	*world
	at     string
	cancel context.CancelFunc
}

func (c cancelHomes) Probe(ctx context.Context, h Home, since time.Time) (Probe, error) {
	if h.Target == c.at && strings.Contains(c.deploys(), c.at) {
		c.cancel()
		return Probe{}, errUnreachable // ssh 被我們自己關掉時就長這樣
	}
	return c.world.Probe(ctx, h, since)
}

type pickyNotify struct{ *world }

func (p pickyNotify) Send(ctx context.Context, h Home, m Message) (string, error) {
	if m.Title == "不收的" {
		return "", &sdk.Error{Code: sdk.ErrorCodeInvalid, Message: "看不懂"}
	}
	return p.world.Send(ctx, h, m)
}
