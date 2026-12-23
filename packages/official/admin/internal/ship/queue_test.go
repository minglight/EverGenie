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

// 隊伍的先後與檢查：要退的先做、等別人的測試、檢查途中正本換了、人手放進正本的件。

// H14：退已經走完的件，插在還沒動到家的件前面：正在跑檢查的那一件先停下來，退完再重來。
func TestUndoGoesBeforeUnshippedItem(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateDone)
	w.branch("b2", map[string]string{"other.txt": "x\n"})
	w.submit("b2")
	w.reach(2, StateChecking)
	hold := filepath.Join(w.dir, "hold")
	w.write(hold, "")
	stepped := make(chan error, 1)
	go func() { _, err := w.s.Step(context.Background()); stepped <- err }()
	w.waitChecked(2) // 檢查真的開始跑了
	w.cli("undo", "1")
	select {
	case err := <-stepped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("檢查還沒跑完就要讓出來")
	}
	_ = os.Remove(hold)
	w.reach(3, StateDone)
	if s := w.item(2).State; s.final() || s.shipped() {
		t.Errorf("第 2 件要還沒上：%s", s)
	}
	want(t, "退掉了", w.git(w.live, "show", "main:"+appFile), "hello")
	w.reach(2, StateDone)
	want(t, "第 2 件疊在退完的上面", w.git(w.live, "show", "main:"+appFile)+w.git(w.live, "show", "main:"+place("other.txt")), "hellox")
}

// waitChecked 等檢查跑過 n 次（checked 檔記每次測哪個 commit）。
func (w *world) waitChecked(n int) {
	w.t.Helper()
	for range 1000 {
		data, _ := os.ReadFile(filepath.Join(w.dir, "checked"))
		if len(strings.Fields(string(data))) >= n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.t.Fatalf("檢查沒有跑到第 %d 次", n)
}

// H8：排隊等別人的測試，等多久用總時間算：超過 1 小時寫在「在等什麼」，3 小時通知一次；等的時間不算進檢查的時限，也不怪這一件。
func TestLongLockWaitIsReported(t *testing.T) {
	w := newWorld(t)
	lock := filepath.Join(w.dir, "lock-wait")
	w.write(lock, "")
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateChecking)
	stepped := make(chan error, 1)
	go func() { _, err := w.s.Step(context.Background()); stepped <- err }()
	w.waitChecked(1)
	seen := func(what string, ok func() bool) {
		t.Helper()
		for range 400 {
			if ok() {
				return
			}
			w.advance(time.Minute)
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("等不到「%s」：%q", what, w.item(1).Waited)
	}
	seen("一小時", func() bool { return strings.Contains(w.item(1).Waited, "已經等超過 1 小時") })
	if w.told("一直等不到輪它測試") != nil {
		t.Error("一小時還不用通知")
	}
	seen("三小時", func() bool { return w.told("一直等不到輪它測試") != nil })
	_ = os.Remove(lock)
	if err := <-stepped; err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range w.sent {
		if strings.Contains(m.Title, "一直等不到輪它測試") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("只說一次：%d", n)
	}
	w.reach(1, StateDone)
}

// 等鎖的時間不算進時限：跑的時間才算。
func TestLockWaitDoesNotCountAsRunning(t *testing.T) {
	t.Parallel()
	// 時間留寬：每看 10 次才問一次還在不在排隊，機器忙的時候這一段會拉長
	j := jobs{dir: t.TempDir(), poll: 5 * time.Millisecond}
	free := time.Now().Add(5 * time.Second)
	job := Job{Name: "a", Dir: t.TempDir(), Argv: []string{"sleep", "6"}, Max: 4 * time.Second, Kill: true, Waiting: func() bool { return time.Now().Before(free) }}
	if rc, err := j.run(context.Background(), job); err != nil || rc != 0 {
		t.Errorf("排隊的時間不算：%d %v", rc, err)
	}
	job.Name, job.Waiting = "b", nil
	if _, err := j.run(context.Background(), job); err != errJobTimeout {
		t.Errorf("真的跑太久：%v", err)
	}
}

// H11：檢查沒過，但檢查途中正本被人手推過：不退件、不算次數，重新合併再測。
func TestFailedCheckOnMovedLiveIsRetested(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "stale"), "")
	w.one(map[string]string{"app.txt": "x\n"})
	w.branch("hand", map[string]string{"other.txt": "hand\n"})
	w.reach(1, StateChecking)
	w.git(w.dev, "push", "-q", "live", "hand:refs/heads/main")
	it := w.reach(1, StateDone)
	want(t, "疊在新的正本上", w.git(w.live, "show", "main:"+place("other.txt")), "hand")
	again := false
	for _, h := range it.History {
		again = again || strings.Contains(h.Note, "檢查的時候正本換了")
		if h.State == StateReturned {
			t.Error("不能退件")
		}
	}
	if !again {
		t.Errorf("要重新合併再測：%+v", it.History)
	}
}

// H10：紅級由人手上線收掉時，記下正本裡是哪個 commit 帶進它的；之後說要退，退得掉，只退它。
func TestUndoHandLandedItem(t *testing.T) {
	const red = "tools/extra.sh" // 一般的紅：不在自動上線的清單裡的地方，退掉時降成黃，會自己走完
	for name, land := range map[string]func(w *world, sha string){
		"快轉": func(w *world, sha string) { w.git(w.dev, "push", "-q", "live", sha+":refs/heads/main") },
		"合併": func(w *world, sha string) {
			w.branch("m", map[string]string{"other.txt": "別人先放的\n"})
			w.git(w.dev, "merge", "-q", "--no-ff", "-m", "by hand", sha)
			w.commit("later", map[string]string{"third.txt": "後來的\n"})
			w.git(w.dev, "push", "-q", "live", "m:refs/heads/main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.branch("b1", map[string]string{red: "echo 1\n"})
			w.commit("second", map[string]string{red: "echo 2\n", "app.txt": "x\n"}) // 分支有兩個 commit
			it := w.submit("b1")
			w.reach(1, StateWaiting)
			land(w, it.SHA)
			has(t, "收掉", w.reach(1, StateDone).Note, "沒有核對主人同意")
			w.cli("undo", "1")
			w.reach(2, StateDone)
			want(t, "整件都退掉", w.git(w.live, "ls-tree", "--name-only", "-r", "main", red)+w.git(w.live, "show", "main:"+appFile), "hello")
			if name == "合併" {
				want(t, "別人的還在", w.git(w.live, "show", "main:"+place("other.txt"))+w.git(w.live, "show", "main:"+place("third.txt")), "別人先放的後來的")
			}
			if !runs(w.version("office"), w.item(2).Merge) {
				t.Error("退掉也要部署到每個家")
			}
		})
	}
}

// 要退的那一件改過資料格式：資料已經是新格式了，只退程式會讀不懂，照樣要人看。
func TestUndoOfDataFormatNeedsOwner(t *testing.T) {
	w := newWorld(t)
	it := w.oneRed("internal/base/vault/migrate_x.go")
	w.git(w.dev, "push", "-q", "live", it.SHA+":refs/heads/main")
	w.reach(1, StateDone)
	w.cli("undo", "1")
	has(t, "原因", strings.Join(w.reach(2, StateWaiting).Reasons, ""), dataWhy)
}

func (w *world) oneRed(path string) *Item {
	w.t.Helper()
	it := w.one(map[string]string{path: "package x\n"})
	w.reach(1, StateWaiting)
	return it
}

// 登入、權限、「誰可以做什麼」的件退掉它一樣要主人點頭：退掉一個補好的權限檢查，就是把洞打開。沒給原因時不說是主人要退的。
func TestUndoOfAccessNeedsOwner(t *testing.T) {
	for name, c := range map[string]struct{ path, was, now, why string }{
		"登入":       {"internal/base/app/board/login.go", "", "package board\n", accessWhy},
		"誰可以做什麼":   {"internal/feature/system/settings/x.go", "", "package settings\n", whoWhy},
		"套件的權限":    {"packages/official/habits/package.toml", "", "x = 1\n", packWhy},
		"權限判斷":     {"internal/feature/tasks/task/x.go", "package task\n", "package task\n\nfunc f() { _ = ownerOnly(by) }\n", guardWhy},
		"遮私人字的程式":  {"internal/feature/system/report/redact.go", "", "package report\n", redactWhy},
		"部署的工具":    {"scripts/extra.sh", "", "echo 1\n", toolWhy},
		"測試的設定":    {"web/vitest.config.ts", "", "export default {}\n", "測試與建置的設定"},
		"公開前的清單":   {"ai_docs/public-allow.txt", "", "x\n", "公開前檢查的清單"},
		"上線程式自己":   {"packages/official/admin/internal/ship/x.go", "", "package ship\n", "上線程式自己"},
		"一次性提問":    {"packages/official/engine-claude/internal/claude/ask.go", "", "package claude\n", "審查用的一次性提問"},
		"相依套件":     {"web/package.json", "", "{}\n", "相依套件"},
		"拿掉的刪檔放回來": {"internal/feature/tasks/task/x.go", "package task\n\nfunc f() { _ = os.RemoveAll(dir) }\n", "package task\n\nfunc f() {}\n", "新增的程式會刪檔"},
		"還原備份":     {"internal/feature/system/homebackup/x.go", "", "package homebackup\n", "更新、備份與還原"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if c.was != "" {
				w.branch("setup", map[string]string{c.path: c.was})
				w.git(w.dev, "push", "-q", "live", "setup:refs/heads/main")
			}
			w.branch("b1", map[string]string{c.path: c.now})
			it := w.submit("b1")
			w.reach(1, StateWaiting)
			w.git(w.dev, "push", "-q", "live", it.SHA+":refs/heads/main")
			w.reach(1, StateDone)
			w.cli("undo", "1")
			undo := w.reach(2, StateWaiting)
			has(t, "原因", strings.Join(undo.Reasons, ""), c.why)
			want(t, "沒說原因就照實寫", undo.Summary, "退掉第 1 件")
			want(t, "不動家", w.deploys(), "")
		})
	}
}

// 那一件上線前審查就說要主人點頭：退掉它也要，不管改的是什麼檔。
func TestUndoOfReviewerRaisedNeedsOwner(t *testing.T) {
	w := newWorld(t)
	w.asker = func(req *sdk.EngineAskRequest) (string, error) {
		return verdict(req, func(who string, r *Review) {
			if who == "security" {
				r.Raise, r.Summary = "red", "補了一個檢查"
			}
		})
	}
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	it := w.submit("b1")
	w.reach(1, StateWaiting)
	w.git(w.dev, "push", "-q", "live", it.SHA+":refs/heads/main")
	w.reach(1, StateDone)
	w.cli("undo", "1")
	has(t, "原因", strings.Join(w.reach(2, StateWaiting).Reasons, ""), "那一件上線前，資安"+reviewAsks+"：補了一個檢查")
}

// 紅級的退件由人手退完：正本已經沒有那一件的內容就自己收掉，那一件記成已退掉；只退一半、或後來又放回去的不算。
func TestHandUndoneItemCloses(t *testing.T) {
	const red = "scripts/extra.sh"
	w := newWorld(t)
	w.branch("b1", map[string]string{red: "echo 1\n"})
	w.commit("second", map[string]string{red: "echo 2\n", "app.txt": "x\n"})
	it := w.submit("b1")
	w.reach(1, StateWaiting)
	w.git(w.dev, "push", "-q", "live", it.SHA+":refs/heads/main")
	w.reach(1, StateDone)
	w.cli("undo", "1")
	w.reach(2, StateWaiting)
	look := func(want State) {
		t.Helper()
		w.advance(probeEvery)
		if _, err := w.s.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := w.item(2).State; got != want {
			t.Errorf("第 2 件是 %s，要 %s", got, want)
		}
	}
	look(StateWaiting)
	w.commit("half", map[string]string{red: "", "other.txt": "別人的\n"})
	w.git(w.dev, "push", "-q", "live", "HEAD:refs/heads/main")
	look(StateWaiting)
	w.commit("rest", map[string]string{"app.txt": "hello\n"})
	w.git(w.dev, "push", "-q", "live", "HEAD:refs/heads/main")
	look(StateDone)
	has(t, "收掉", w.item(2).Note, "已由人手從正本退掉")
	want(t, "那一件", string(w.item(1).State), string(StateUndone))
	want(t, "不動家", w.deploys(), "")
}

// 正本裡撤掉的那個 commit 會公開：沒給原因就不能說是主人要退的。
func TestUndoMessageSaysOnlyWhatIsKnown(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateSoak)
	w.cli("undo", "1")
	w.reach(1, StateUndone)
	w.branch("b2", map[string]string{"app.txt": "y\n"})
	w.submit("b2")
	w.reach(3, StateDone)
	w.cli("undo", "3")
	w.reach(4, StateDone)
	if log := w.git(w.live, "log", "--format=%B", "main"); strings.Contains(log, "主人") || strings.Count(log, "This reverts commit") != 2 {
		t.Errorf("公開的 commit 訊息：%s", log)
	}
}

// H10：找不到是哪個 commit 帶進去的（改寫過再放進正本）：老實說要人手退，不假裝退掉了。
func TestUndoRewrittenRedSaysHandNeeded(t *testing.T) {
	w := newWorld(t)
	w.oneRed("internal/base/app/board/login.go")
	w.cli("undo", "1")
	has(t, "說明", w.reach(1, StateUndone).Note, "要人手退")
}

// H12：心跳一分鐘寫一次、跑檢查時也寫；status 看得到。
func TestStatusShowsHeartbeat(t *testing.T) {
	w := newWorld(t)
	stop := w.s.startBeat(context.Background())
	stop()
	_, out := w.cli("status")
	has(t, "status", out, "最後心跳：03-03 10:00")
	_, out = w.cli("status", "--json")
	has(t, "status --json", out, `"beat": "2026-03-03T10:00:00Z"`)
}
