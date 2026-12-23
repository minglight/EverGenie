package ship

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 一件綠級的從頭到尾：合併、檢查、審查、推正本與複本、先上開發家觀察、再上其他家、再觀察、通知。
func TestGreenChangeShipsEverywhere(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
	w.submit("b1")
	it := w.reach(1, StateDone)
	want(t, "等級", string(it.Grade), "green")
	want(t, "部署順序", w.deploys(), "workshop、mini、office")
	want(t, "正本", w.main(w.live), it.Merge)
	want(t, "複本", w.main(w.mirror), it.Merge)
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		if !runs(w.version(h), it.Merge) {
			t.Errorf("%s 跑的是 %s", h, w.version(h))
		}
	}
	if len(it.Reviews) != 3 {
		t.Errorf("要三位審查：%+v", it.Reviews)
	}
	if got := w.git(w.live, "rev-list", "--parents", "-n1", "main"); len(strings.Fields(got)) != 3 {
		t.Errorf("要是合併的 commit，才能一次退乾淨：%s", got)
	}
	w.mustTell("上線了")
	want(t, "公開的那份不能跟著動", w.main(w.public), w.git(w.live, "rev-parse", "main~1"))
	if code, out := w.cli("status"); code != 0 || !strings.Contains(out, "隊伍是空的") || !strings.Contains(out, "連續 1 件") {
		t.Errorf("status：%d %s", code, out)
	}
}

// A3：連交兩件，一件在跑、一件排隊；第二件測的 commit 含第一件。
func TestSecondItemWaitsAndIsTestedOnTopOfFirst(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
	w.branch("b2", map[string]string{"other.txt": "two\n"})
	w.submit("b1")
	w.submit("b2")
	w.reach(1, StateSoak)
	want(t, "第一件還沒好，第二件", string(w.item(2).State), "queued")
	first := w.reach(1, StateDone)
	second := w.reach(2, StateDone)
	checked, err := os.ReadFile(filepath.Join(w.dir, "checked"))
	if err != nil {
		t.Fatal(err)
	}
	commits := strings.Fields(string(checked))
	want(t, "第二次測的", commits[len(commits)-1], second.Merge)
	w.git(w.live, "merge-base", "--is-ancestor", first.Merge, second.Merge)
	has(t, "第二件測的內容", w.git(w.live, "show", second.Merge+":"+appFile), "hello 2")
}

// A3：測試不會過的退回，沒有任何家、正本被動到，後面的照走。
func TestFailingCheckReturnsWithoutTouchingAnyHome(t *testing.T) {
	w := newWorld(t)
	before := w.main(w.live)
	w.branch("bad", map[string]string{"app.txt": "FAILTEST\n"})
	w.branch("good", map[string]string{"other.txt": "two\n"})
	w.submit("bad")
	w.submit("good")
	it := w.reach(1, StateReturned)
	has(t, "原因", it.Note, "--- FAIL: TestApp")
	want(t, "部署", w.deploys(), "")
	want(t, "正本", w.main(w.live), before)
	if m := w.mustTell("退回，沒有上線"); !m.ToAgent {
		t.Error("退件要傳話給職位，不是通知主人")
	}
	w.reach(2, StateDone)
}

// A3：pause 之後只排隊；resume 才開始。
func TestPauseOnlyQueues(t *testing.T) {
	w := newWorld(t)
	if code, out := w.cli("pause", "--reason", "主人說先不要"); code != 0 {
		t.Fatal(out)
	}
	w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
	w.submit("b1")
	for range 5 {
		if busy, err := w.s.Step(context.Background()); busy || err != nil {
			t.Fatalf("暫停時不該有動作：%v %v", busy, err)
		}
	}
	want(t, "狀態", string(w.item(1).State), "queued")
	if _, out := w.cli("status"); !strings.Contains(out, "主人說先不要") {
		t.Errorf("status 要說停著與原因：%s", out)
	}
	w.cli("resume")
	w.reach(1, StateDone)
}

// 暫停時已經在觀察的照樣看著：不上下一批，壞了照樣退回。
func TestPauseStillWatchesAndRollsBack(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
	w.submit("b1")
	w.reach(1, StateSoak)
	w.cli("pause")
	for range 200 {
		if _, err := w.s.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.advance(time.Minute)
	}
	want(t, "暫停時不上其他家", w.deploys(), "workshop")
	w.sick["workshop"] = "新版:app.broken"
	w.until("退回", func() bool { return w.item(1).State == StateRolled })
	want(t, "退回", w.deploys(), "workshop、--rollback workshop")
}

// 主人叫停之後程式自己又停下來：處理好、resume 一次，主人的叫停還在，不會趁機上其他家。
func TestOwnerPauseSurvivesStuckResume(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateSoak)
	w.cli("pause", "--reason", "主人說先不要")
	w.sick["workshop"] = "unreachable"
	w.until("停下來", func() bool { return w.s.Store.Paused().Kind == pauseStuck })
	delete(w.sick, "workshop")
	if _, out := w.cli("resume"); !strings.Contains(out, "主人說先不要") {
		t.Errorf("要說還停著：%s", out)
	}
	w.idleFor(60)
	want(t, "不上其他家", w.deploys(), "workshop")
	w.cli("resume")
	w.reach(1, StateDone)
}

// 停在兩個家中間（mini 換好了、office 還沒開始）時暫停：換過的照樣看著，壞了照樣退。
func TestPauseBetweenHomesStillWatches(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.until("輪到 office", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "office" })
	w.cli("pause")
	w.idleFor(30)
	want(t, "還沒上 office", w.deploys(), "workshop、mini")
	w.sick["mini"] = "新版:app.broken"
	w.until("退回", func() bool { return w.item(1).State == StateRolled })
	want(t, "換過的都退", w.deploys(), "workshop、mini、--rollback mini-dev、--rollback mini、--rollback workshop")
}

// 只有手改過打包檔、跟原始碼重新打包的不一樣：退回，審查也會被告知打包檔改了。
func TestHandEditedDistIsReturned(t *testing.T) {
	w := newWorld(t)
	told := false
	w.asker = func(req *sdk.EngineAskRequest) (string, error) {
		told = told || strings.Contains(req.Message, "看板打包出來的檔也改了")
		return passAll(req)
	}
	shot := filepath.Join(w.dir, "s.png")
	w.write(shot, "png")
	w.branch("b1", map[string]string{"app.txt": "x\n", distDir + "index.html": "dist a evil\n"})
	w.submit("b1", "--shot", shot)
	has(t, "原因", w.reach(1, StateReturned).Note, "跟從原始碼重新打包的不一樣")
	if !told {
		t.Error("審查要知道打包檔也改了")
	}
}

// 全機共用的測試鎖被別人占著：不是這一件的錯，等一下重跑，不退件。
func TestBusyTestLockDoesNotReturnItem(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "lock-busy"), "")
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateChecking)
	if _, err := w.s.Step(context.Background()); err == nil || !strings.Contains(err.Error(), "等不到別的測試") {
		t.Fatalf("要當成環境的問題：%v", err)
	}
	if err := os.Remove(filepath.Join(w.dir, "lock-busy")); err != nil {
		t.Fatal(err)
	}
	w.reach(1, StateDone)
}

// 紅級後來才被同意：不能插到正在觀察的那一件前面。
func TestApprovedRedDoesNotOvertakeSoaking(t *testing.T) {
	w := newWorld(t)
	w.s.Owner = provable{true}
	w.branch("red", map[string]string{"internal/base/app/board/login.go": "package board\n"})
	w.branch("green", map[string]string{"other.txt": "two\n"})
	w.submit("red")
	w.reach(1, StateWaiting)
	w.submit("green")
	w.reach(2, StateSoak)
	w.notice(1).Answer = &sdk.Answer{Text: optShip}
	w.until("第二件走完", func() bool {
		if w.item(1).State.shipped() {
			t.Fatal("第一件插隊了")
		}
		return w.item(2).State == StateDone
	})
	w.reach(1, StateDone)
}

// 換狀態跟寫通知之間被關掉：寧可多說一次，不能沒有人知道。
func TestNoticeIsWrittenBeforeState(t *testing.T) {
	w := newWorld(t)
	w.notifyDown = true
	w.branch("bad", map[string]string{"app.txt": "FAILTEST\n"})
	w.submit("bad")
	it := w.reach(1, StateChecking)
	path := w.s.Store.itemPath(it.ID)
	_ = os.Remove(path)
	if err := os.Mkdir(path, 0o755); err != nil { // 存不進去＝剛好在存之前斷掉
		t.Fatal(err)
	}
	if err := w.s.giveBack(context.Background(), it, "沒過"); err == nil {
		t.Fatal("應該存不進去")
	}
	if left, _ := filepath.Glob(filepath.Join(w.s.outbox(), "*returned*")); len(left) != 1 {
		t.Errorf("通知要已經在 outbox：%v", left)
	}
}

// A3：檢查跑到一半被關掉，重開後接著等同一次檢查，不重跑。
func TestRestartMidCheckContinues(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "hold"), "")
	w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
	w.submit("b1")
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			_, _ = w.s.Step(ctx)
		}
	}()
	name := func() string { return "0001-check-" + short(w.item(1).Merge) }
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, ok := w.s.jobs.alive(name()); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("檢查沒有開始")
		}
	}
	cancel()
	<-stopped
	want(t, "被關掉時", string(w.item(1).State), "checking")
	if _, ok := w.s.jobs.alive(name()); !ok {
		t.Fatal("上線程式被關掉，檢查不該跟著死")
	}
	if err := os.Remove(filepath.Join(w.dir, "hold")); err != nil {
		t.Fatal(err)
	}
	w.restart()
	w.reach(1, StateDone)
	checked, _ := os.ReadFile(filepath.Join(w.dir, "checked"))
	if n := len(strings.Fields(string(checked))); n != 1 {
		t.Errorf("檢查跑了 %d 次，要 1 次", n)
	}
}

// 部署到一半電腦重開（沒有結束碼）：先查家現在跑哪一版；已經換好就不再部署一次。
func TestLostDeployChecksVersionBeforeRedoing(t *testing.T) {
	for name, c := range map[string]struct {
		swapped bool
		deploys string
	}{"其實換好了": {true, "mini、office"}, "還沒換": {false, "workshop、mini、office"}} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
			w.submit("b1")
			it := w.reach(1, StateDeploy)
			// 假裝部署開始過、行程不見了
			base := Probe{Version: w.version("workshop"), Board: true}
			it.Homes = map[string]*HomeRun{"workshop": {Before: base.Version, Baseline: base}}
			if err := w.s.Store.Save(it); err != nil {
				t.Fatal(err)
			}
			start := w.s.jobs.path("0001-deploy-workshop", ".start")
			w.write(start, "")
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(start, old, old); err != nil {
				t.Fatal(err)
			}
			if c.swapped {
				w.git(w.repo("workshop"), "pull", "-q", "--ff-only")
				w.write(filepath.Join(w.dir, "homes", "workshop"), "1.0.0-9-g"+it.Merge[:8])
			}
			w.restart()
			w.reach(1, StateDone)
			want(t, "部署", w.deploys(), c.deploys)
		})
	}
}

// 推上正本之後、還沒記下就被關掉：重開後認得已經推過。
func TestRestartAfterPushDoesNotPushAgain(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
	w.submit("b1")
	it := w.reach(1, StateLanding)
	w.git(w.cfg.Checkout, "push", "-q", "origin", it.Merge+":refs/heads/main")
	w.restart()
	w.reach(1, StateDone)
	want(t, "正本", w.main(w.live), it.Merge)
}

// A3：看不出是主人交代的單子一律紅級，等主人點頭；不擋後面的。
func TestTaskWithoutOwnerIsRed(t *testing.T) {
	for name, task := range map[string]*sdk.Task{"秘書自己開的": {ID: "DEV-1", By: "code", Status: sdk.TaskStatusDoing}, "查不到": nil} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			delete(w.tasks, "DEV-1")
			if task != nil {
				w.tasks["DEV-1"] = task
			}
			w.branch("b1", map[string]string{"app.txt": "hello 2\n"})
			w.submit("b1")
			it := w.reach(1, StateWaiting)
			want(t, "等級", string(it.Grade), "red")
			want(t, "部署", w.deploys(), "")
			w.tasks["DEV-1"] = &sdk.Task{ID: "DEV-1", By: "code", Status: sdk.TaskStatusDoing, Criteria: "會動", CriteriaOwner: true}
			w.branch("b2", map[string]string{"other.txt": "two\n"})
			w.submit("b2")
			w.reach(2, StateDone)
			want(t, "第一件", string(w.item(1).State), "waiting_owner")
		})
	}
}

func TestTaskFromOwner(t *testing.T) {
	doing := sdk.TaskStatusDoing
	goals := map[string]*sdk.Goal{
		"GOAL-1": {State: sdk.GoalStateActive, ConfirmedBy: "owner(web)"},
		"GOAL-2": {State: sdk.GoalStateDraft},
		"GOAL-3": {State: sdk.GoalStateActive, ConfirmedBy: "owner(web)", Period: "2027-Q1"},
		"GOAL-4": {State: sdk.GoalStateDone, ConfirmedBy: "owner(web)"},
	}
	for name, c := range map[string]struct {
		task  sdk.Task
		grade Grade
	}{
		"主人開的":       {sdk.Task{By: "owner(cli)", Status: doing}, Green},
		"主人給的條件":     {sdk.Task{By: "code", Status: doing, Criteria: "會動", CriteriaOwner: true}, Green},
		"等主人驗收":      {sdk.Task{By: "owner(cli)", Status: sdk.TaskStatusWaitingUser}, Green},
		"掛在確認過的目標":   {sdk.Task{By: "code", Status: doing, Criteria: "會動", Goal: "[[GOAL-1]]"}, Green},
		"目標還沒確認":     {sdk.Task{By: "code", Status: doing, Criteria: "會動", Goal: "GOAL-2"}, Red},
		"期間目標":       {sdk.Task{By: "code", Status: doing, Criteria: "會動", Goal: "GOAL-3"}, Red},
		"目標已經結了":     {sdk.Task{By: "code", Status: doing, Criteria: "會動", Goal: "GOAL-4"}, Red},
		"目標查不到":      {sdk.Task{By: "code", Status: doing, Criteria: "會動", Goal: "GOAL-9"}, Red},
		"掛目標但沒有驗收條件": {sdk.Task{By: "code", Status: doing, Goal: "GOAL-1"}, Red},
		"標了主人給的卻是空的": {sdk.Task{By: "code", Status: doing, CriteriaOwner: true}, Red},
		"取消了":        {sdk.Task{By: "owner(cli)", Status: sdk.TaskStatusCancelled}, Red},
		"結掉了":        {sdk.Task{By: "owner(cli)", Status: sdk.TaskStatusDone}, Red},
		"還沒開始":       {sdk.Task{By: "owner(cli)", Status: sdk.TaskStatusIdea}, Red},
	} {
		w := &world{tasks: map[string]*sdk.Task{"DEV-1": &c.task}, goals: goals}
		it := &Item{Task: "DEV-1", Grade: Green}
		if it.gradeTask(context.Background(), w); it.Grade != c.grade {
			t.Errorf("%s：%s %v", name, it.Grade, it.Reasons)
		}
	}
}

// 紅級的同意：現在分不出是不是主人本人按的，所以看板上回「好，上線」也不放行；說不要則直接退件。
func TestOwnerConsentFailsClosed(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"internal/base/app/board/login.go": "package board\n"})
	w.submit("b1")
	w.reach(1, StateWaiting)
	m := w.mustTell("要你點頭才上")
	for _, o := range m.Options {
		if o == optShip {
			t.Error("按了不算數就不要給這個按鈕")
		}
	}
	if w.item(1).Notice == "" {
		t.Fatal("沒記下通知編號")
	}
	w.notice(1).Answer = &sdk.Answer{Text: optShip, Via: sdk.AnswerViaButton}
	for range 10 {
		if _, err := w.s.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.advance(time.Minute)
	}
	it := w.item(1)
	want(t, "狀態", string(it.State), "waiting_owner")
	has(t, "在等什麼", it.Waited, "不算數")
	want(t, "部署", w.deploys(), "")
	w.notice(1).Answer.Text = optDrop
	has(t, "退件原因", w.reach(1, StateReturned).Note, "主人說不要上")
}

type provable struct{ ok bool }

func (provable) CanProve() bool { return true }
func (p provable) Verify(context.Context, *sdk.Notification) (bool, string) {
	return p.ok, "不是主人本人按的"
}

// 以後核心能證明是主人本人時的那條路：證明得了才上線，證明不了照樣等。
func TestProvenOwnerConsentShips(t *testing.T) {
	w := newWorld(t)
	w.s.Owner = provable{false}
	w.branch("b1", map[string]string{"internal/base/app/board/login.go": "package board\n"})
	w.submit("b1")
	w.reach(1, StateWaiting)
	if m := w.mustTell("要你點頭才上"); m.Options[0] != optShip {
		t.Errorf("按鈕：%v", m.Options)
	}
	w.notice(1).Answer = &sdk.Answer{Text: optShip}
	for range 5 {
		if _, err := w.s.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.advance(time.Minute)
	}
	want(t, "冒充的", string(w.item(1).State), "waiting_owner")
	w.s.Owner = provable{true}
	it := w.reach(1, StateDone)
	want(t, "等級", string(it.Grade), "red")
}

// 等主人點頭的那件，由人手照舊流程上了，就自己收掉。
func TestWaitingItemShippedByHandIsDone(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"internal/base/app/board/login.go": "package board\n"})
	it := w.submit("b1")
	w.reach(1, StateWaiting)
	w.git(w.dev, "push", "-q", "live", it.SHA+":refs/heads/main")
	w.reach(1, StateDone)
}

// 合併：看板打包結果衝突就重新打包，別的衝突退給交件的人。
func TestConflicts(t *testing.T) {
	w := newWorld(t)
	shot := filepath.Join(w.dir, "s.png")
	w.write(shot, "png")
	w.branch("web1", map[string]string{"web/src/b.ts": "b\n", distDir + "index.html": "dist a b \n"})
	w.branch("web2", map[string]string{"web/src/c.ts": "c\n", distDir + "index.html": "dist a c \n"})
	w.branch("text1", map[string]string{"app.txt": "x\n"})
	w.branch("text2", map[string]string{"app.txt": "y\n"})
	for _, b := range []string{"web1", "web2", "text1", "text2"} {
		w.submit(b, "--shot", shot)
	}
	w.reach(1, StateDone)
	w.reach(2, StateDone)
	want(t, "重新打包的結果", w.git(w.live, "show", "main:"+distDir+"index.html"), "dist a b c")
	w.reach(3, StateDone)
	it := w.reach(4, StateReturned)
	has(t, "原因", it.Note, "app.txt")
}

// 交件之後分支改寫、改到畫面沒附截圖，都退回。
func TestReturnsWhenBranchRewrittenOrNoScreenshot(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.branch("b1", map[string]string{"app.txt": "y\n"})
	has(t, "改寫", w.reach(1, StateReturned).Note, "改寫過")
	w.branch("b2", map[string]string{"web/apps/board/src/page.tsx": "x\n"})
	w.submit("b2")
	has(t, "沒截圖", w.reach(2, StateReturned).Note, "截圖")
}

// 同一張單退過兩次，第三次要主人看。
func TestThirdRoundNeedsOwner(t *testing.T) {
	w := newWorld(t)
	for i, text := range []string{"FAILTEST 1\n", "FAILTEST 2\n"} {
		w.branch("b1", map[string]string{"app.txt": text})
		w.submit("b1")
		w.reach(i+1, StateReturned)
	}
	w.branch("b1", map[string]string{"app.txt": "ok\n"})
	w.submit("b1")
	has(t, "原因", w.reach(3, StateWaiting).Note, "退過 2 次")
}

// 只檢查模式：檢查完就停，不推、不部署。
func TestCheckOnlyModeStopsAfterChecks(t *testing.T) {
	w := newWorld(t)
	w.mode(ModeCheckOnly)
	before := w.main(w.live)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateChecked)
	want(t, "正本", w.main(w.live), before)
	want(t, "部署", w.deploys(), "")
}

// 只上開發家的模式：不碰其他家。
func TestWorkshopModeOnlyTouchesFirstHome(t *testing.T) {
	w := newWorld(t)
	w.mode(ModeWorkshop)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateDone)
	want(t, "部署", w.deploys(), "workshop")
}

// 模式改了馬上算數，不用重開服務：寫進正本之前、開始換每個家之前都再看一次；已經換過的家照樣看著、壞了照樣退。
func TestModeChangeTakesEffect(t *testing.T) {
	start := func(t *testing.T) *world {
		w := newWorld(t)
		w.one(map[string]string{"app.txt": "x\n"})
		return w
	}
	atMini := func(w *world) {
		w.until("輪到 mini", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "mini" })
	}
	t.Run("還沒寫進正本", func(t *testing.T) {
		w := start(t)
		before := w.main(w.live)
		w.reach(1, StateLanding)
		w.mode(ModeCheckOnly)
		w.reach(1, StateChecked)
		want(t, "正本", w.main(w.live), before)
		want(t, "部署", w.deploys(), "")
	})
	t.Run("抓正本的時候才改", func(t *testing.T) {
		w := start(t)
		before := w.main(w.live)
		w.reach(1, StateLanding)
		slow := filepath.Join(w.dir, "slow-fetch")
		w.write(slow, "#!/bin/sh\nsed -i.bak 's/\"mode\":\"all\"/\"mode\":\"check-only\"/' '"+w.cfg.path+"'\nexec git-upload-pack \"$@\"\n")
		w.git(w.cfg.Checkout, "config", "remote.origin.uploadpack", slow)
		w.reach(1, StateChecked)
		want(t, "正本", w.main(w.live), before)
	})
	t.Run("寫進正本、還沒部署", func(t *testing.T) {
		w := start(t)
		w.reach(1, StateDeploy)
		w.mode(ModeCheckOnly)
		w.idleFor(30)
		want(t, "部署", w.deploys(), "")
		has(t, "在等什麼", w.item(1).Waited, ModeCheckOnly)
		w.mode(ModeAll)
		w.reach(1, StateDone)
	})
	t.Run("只剩開發家", func(t *testing.T) {
		w := start(t)
		atMini(w)
		w.mode(ModeWorkshop)
		w.reach(1, StateDone)
		want(t, "部署", w.deploys(), "workshop")
	})
	t.Run("試對話的時候才改", func(t *testing.T) {
		w := start(t)
		w.onTalk = func(key string) {
			if strings.Contains(key, "before-mini-") {
				w.mode(ModeWorkshop)
			}
		}
		w.reach(1, StateDone)
		want(t, "部署", w.deploys(), "workshop")
	})
	t.Run("試對話的時候叫停", func(t *testing.T) {
		w := start(t)
		w.onTalk = func(key string) {
			if strings.Contains(key, "before-mini-") {
				w.cli("pause")
			}
		}
		atMini(w)
		w.idleFor(5)
		want(t, "部署", w.deploys(), "workshop")
	})
	t.Run("換過的照樣退", func(t *testing.T) {
		w := start(t)
		w.until("mini 換好、輪到 office", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "office" })
		w.mode(ModeCheckOnly)
		w.sick["mini"] = "新版:app.broken"
		w.reach(1, StateRolled)
		want(t, "順序", w.deploys(), "workshop、mini、--rollback mini-dev、--rollback mini、--rollback workshop")
	})
}

// 設定檔壞了：停下來找人，不沿用舊的模式；已經換過的家照樣看著、壞了照樣退；修好、叫它繼續才往下。
func TestBrokenConfigStops(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.branch("b2", map[string]string{"other.txt": "y\n"})
	w.submit("b2")
	w.reach(1, StateSoak)
	good, err := os.ReadFile(w.cfg.path)
	if err != nil {
		t.Fatal(err)
	}
	w.write(w.cfg.path, `{"mode":"al`)
	has(t, "原因", w.stuck(0).Reason, "設定檔有問題")
	w.idleFor(60)
	want(t, "不再換別的家", w.deploys(), "workshop")
	n := 0
	for _, m := range w.sent {
		if strings.Contains(m.Body, "設定檔有問題") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("同一件事說了 %d 次", n)
	}
	w.cli("resume") // 還沒修就叫它繼續：設定檔讀不懂，指令自己也會擋
	w.write(w.cfg.path, string(good))
	w.sick["workshop"] = "新版:app.broken"
	w.until("停著也退", func() bool { return w.item(1).State == StateRolled })
	want(t, "後面的不動", string(w.item(2).State), "queued")
	delete(w.sick, "workshop")
	w.cli("resume")
	w.reach(2, StateDone)
}

// 通知的那個家剛好在重開：留著，之後再送，不掉。
func TestNotificationIsRetried(t *testing.T) {
	w := newWorld(t)
	w.notifyDown = true
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateDone)
	if len(w.sent) != 0 {
		t.Fatal("還沒通")
	}
	w.notifyDown = false
	w.restart()
	if _, err := w.s.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.mustTell("上線了")
}
