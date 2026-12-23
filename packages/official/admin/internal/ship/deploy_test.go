package ship

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A4：開發家上了故意壞的版本，沒人碰就回上一版、通知；接著上另一件，正本沒有壞的改動。
func TestBrokenReleaseRollsBackAndNextItemIsClean(t *testing.T) {
	w := newWorld(t)
	first, homeBefore := w.main(w.live), w.version("workshop")
	w.branch("bad", map[string]string{"app.txt": "BROKEN\n"})
	w.branch("good", map[string]string{"other.txt": "two\n"})
	w.submit("bad")
	w.submit("good")
	it := w.reach(1, StateRolled)
	has(t, "原因", it.Failure, "app.broken")
	want(t, "開發家", w.version("workshop"), homeBefore)
	want(t, "只動過開發家", w.deploys(), "workshop、--rollback workshop")
	want(t, "正本的內容回到上線前", w.git(w.live, "diff", "--stat", first, "main"), "")
	want(t, "複本", w.main(w.mirror), w.main(w.live))
	w.mustTell("上線後有問題，已經自動退回")
	w.reach(2, StateDone)
	want(t, "正本的 app.txt", w.git(w.live, "show", "main:"+appFile), "hello")
	want(t, "正本的 other.txt", w.git(w.live, "show", "main:"+place("other.txt")), "two")
	if m := w.s.Store.Memo(); m.Streak != 1 {
		t.Errorf("連續幾件要從退版後重算：%d", m.Streak)
	}
	// 撤掉之後跟上線前一樣，不重測：只測了兩件各一次
	checked, _ := os.ReadFile(filepath.Join(w.dir, "checked"))
	if n := len(strings.Fields(string(checked))); n != 2 {
		t.Errorf("檢查跑了 %d 次，要 2 次", n)
	}
}

// 上到後面的家才壞：換過的每一個家都照反順序換回，包括跟著 mini 一起換的那個。
func TestLateFailureRollsBackEveryHome(t *testing.T) {
	w := newWorld(t)
	before := map[string]string{}
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		before[h] = w.version(h)
	}
	w.talkFails["office"] = true
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	it := w.reach(1, StateRolled)
	has(t, "原因", it.Failure, "測試對話沒有回")
	want(t, "順序", w.deploys(), "workshop、mini、office、--rollback office、--rollback mini-dev、--rollback mini、--rollback workshop")
	for h, v := range before {
		want(t, h, w.version(h), v)
	}
}

// 部署結束碼 1、那個家已經自動換回：其他換過的也換回、撤掉正本那件。
func TestDeployExitOneSwappedBackRollsBackOthers(t *testing.T) {
	w := newWorld(t)
	before := w.version("workshop")
	w.write(filepath.Join(w.dir, "behave-mini"), "swapped")
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateRolled)
	want(t, "順序", w.deploys(), "workshop、mini、--rollback workshop")
	want(t, "開發家", w.version("workshop"), before)
	want(t, "正本", w.git(w.live, "show", "main:"+appFile), "hello")
}

// 結束碼 1 但跟著換的那個家被換回：正式家那邊也要退。
func TestFollowerSwappedBackRollsBackMain(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-mini"), "devswapped")
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateRolled)
	want(t, "順序", w.deploys(), "workshop、mini、--rollback mini、--rollback workshop")
}

// 結束碼 1 但只是跟著換的家資料夾有人在用：不怪這一件，繼續，最後說一聲。
func TestFollowerBusyDoesNotBlameChange(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-mini"), "devdirty")
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateDone)
	has(t, "通知", w.mustTell("上線了").Body, "迷你開發家：這次沒換成")
}

// 結束碼 3、4、不認得的、說好卻沒換、還沒動就停：停隊伍、馬上通知、不重試、不退回；處理好再叫它繼續才重做。
func TestDeployTroubleStopsQueue(t *testing.T) {
	for behave, says := range map[string]string{"stuck": "換不回去", "guard": "要守著的服務少了", "odd": "結束碼 77", "liar": "跑的不是這一版", "dirty": "還沒動就停了"} {
		t.Run(behave, func(t *testing.T) {
			w := newWorld(t)
			w.write(filepath.Join(w.dir, "behave-workshop"), behave)
			w.branch("b1", map[string]string{"app.txt": "x\n"})
			w.branch("b2", map[string]string{"other.txt": "x\n"})
			w.submit("b1")
			w.submit("b2")
			has(t, "原因", w.stuck(1).Reason, says)
			if m := w.mustTell("自動上線停下來了"); !m.Urgent || m.ToAgent {
				t.Error("要馬上通知主人")
			}
			for range 20 {
				if _, err := w.s.Step(context.Background()); err != nil {
					t.Fatal(err)
				}
				w.advance(time.Minute)
			}
			want(t, "不重試", w.deploys(), "workshop")
			want(t, "後面的不動", string(w.item(2).State), "queued")
			if err := os.Remove(filepath.Join(w.dir, "behave-workshop")); err != nil {
				t.Fatal(err)
			}
			w.cli("resume")
			if behave == "stuck" { // 換上去沒過的，處理好之後是退回，不再上同一版；後面的照走
				w.reach(1, StateRolled)
				w.reach(2, StateDone)
				return
			}
			w.reach(1, StateDone)
		})
	}
}

// 退不回去：停下來找人，不假裝退好了。
func TestRollbackFailureStops(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "behave-rollback-workshop"), "3")
	w.branch("b1", map[string]string{"app.txt": "BROKEN\n"})
	w.submit("b1")
	has(t, "原因", w.stuck(1).Reason, "退不回上一版")
	want(t, "還在退", string(w.item(1).State), "rolling_back")
}

// 複本推不到：還沒動任何家就停下來；修好後接著做。
func TestMirrorFailureStopsBeforeAnyDeploy(t *testing.T) {
	w := newWorld(t)
	moved := w.mirror + ".away"
	if err := os.Rename(w.mirror, moved); err != nil {
		t.Fatal(err)
	}
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	has(t, "原因", w.stuck(1).Reason, "複本推不到")
	want(t, "部署", w.deploys(), "")
	if err := os.Rename(moved, w.mirror); err != nil {
		t.Fatal(err)
	}
	w.cli("resume")
	it := w.reach(1, StateDone)
	want(t, "複本", w.main(w.mirror), it.Merge)
}

// 部署前家就有問題：不動它、不怪這一件。上線前就有的健康檢查項目也不算這一件弄壞的。
func TestTroubleBeforeDeployIsNotBlamed(t *testing.T) {
	w := newWorld(t)
	w.sick["workshop"] = "down"
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	has(t, "原因", w.stuck(1).Reason, "部署前就有問題")
	want(t, "部署", w.deploys(), "")
	// 本來就有紅字：部署工具一定會換回，所以先請人修，不拿這一件去試
	w.sick["workshop"] = "disk.old-problem"
	w.cli("resume")
	has(t, "原因", w.stuck(1).Reason, "disk.old-problem")
	want(t, "部署", w.deploys(), "")
	delete(w.sick, "workshop")
	w.cli("resume")
	w.reach(1, StateDone)
}

// 跟著換的家本來就有紅字，被部署工具換回：不怪這一件，正式家留著，最後說一聲。
func TestFollowerWithOldTroubleDoesNotBlameChange(t *testing.T) {
	w := newWorld(t)
	w.sick["mini-dev"] = "disk.old-problem"
	w.write(filepath.Join(w.dir, "behave-mini"), "devswapped")
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateDone)
	has(t, "通知", w.mustTell("上線了").Body, "disk.old-problem")
	want(t, "不退", w.deploys(), "workshop、mini、office")
}

// 換回之後家還是壞的：停下來找人，不說「退好了」。
func TestRollbackToSickHomeStops(t *testing.T) {
	w := newWorld(t)
	shot := filepath.Join(w.dir, "s.png")
	w.write(shot, "png")
	w.branch("web", map[string]string{"web/src/b.ts": "b\n", distDir + "index.html": "dist a b \n"})
	w.submit("web", "--shot", shot)
	w.reach(1, StateSoak)
	w.sick["workshop"] = "app.broken"
	has(t, "原因", w.stuck(1).Reason, "還是有問題")
}

// 部署成功、但還沒記下來就看不到那台：這時叫退，要真的退，不能說「都退好了」。
func TestUndoAfterUnseenDeployReallyRollsBack(t *testing.T) {
	w := newWorld(t)
	before := w.version("workshop")
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateDeploy)
	w.hideAfterDeploy = "workshop"
	w.stuck(1)
	w.hideAfterDeploy = ""
	w.cli("undo", "1")
	w.cli("resume")
	w.reach(1, StateUndone)
	want(t, "真的退了", w.deploys(), "workshop、--rollback workshop")
	want(t, "開發家", w.version("workshop"), before)
}

// 要退的時候一直看不到那台：停下來，不假裝退好了。
func TestUndoWhileUnreachableStops(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateDeploy)
	w.hideAfterDeploy = "workshop"
	w.stuck(1)
	w.cli("undo", "1")
	w.cli("resume")
	has(t, "原因", w.stuck(1).Reason, "還沒退好的：\n開發家：連不到")
	want(t, "還在退", string(w.item(1).State), "rolling_back")
	want(t, "正本還沒撤", w.git(w.live, "show", "main:"+appFile), "x")
}

// 部署斷在一半（執行檔換了、家還跑舊的）：重做之前先換回，不然唯一的退路會被半新的執行檔蓋掉；叫退也一樣要換回。
// 換上去沒過、又換不回去的（stuck，結束碼 3）是這一版不好：處理好之後走退回，不再部署同一版。
func TestHalfDoneDeployKeepsWayBack(t *testing.T) {
	bins := func(w *world, f string) string {
		data, _ := os.ReadFile(filepath.Join(w.dir, "bins", f))
		return strings.TrimSpace(string(data))
	}
	for _, c := range [][2]string{{"half", "resume"}, {"half", "undo"}, {"stuck", "resume"}, {"stuck", "undo"}} {
		behave, ask := c[0], c[1]
		t.Run(behave+" "+ask, func(t *testing.T) {
			w := newWorld(t)
			before := w.version("workshop")
			w.write(filepath.Join(w.dir, "behave-workshop"), behave)
			w.branch("b1", map[string]string{"app.txt": "x\n"})
			w.submit("b1")
			w.stuck(1)
			want(t, "退路", bins(w, "workshop.prev"), before)
			if behave == "stuck" && ask == "resume" {
				w.cli("resume")
				w.reach(1, StateRolled)
				want(t, "退回，不再部署同一版", w.deploys(), "workshop、--rollback workshop")
				want(t, "執行檔", bins(w, "workshop"), before)
				return
			}
			if behave == "half" {
				w.cli("resume") // 還沒好就叫它繼續，又停在同一個地方：斷在一半的記號不能掉
				w.stuck(1)
			}
			if err := os.Remove(filepath.Join(w.dir, "behave-workshop")); err != nil {
				t.Fatal(err)
			}
			if ask == "undo" {
				w.cli("undo", "1")
				w.cli("resume")
				w.reach(1, StateUndone)
				want(t, "執行檔", bins(w, "workshop"), before)
				return
			}
			w.cli("resume")
			w.reach(1, StateSoak)
			want(t, "先換回再重做", w.deploys(), "workshop、--rollback workshop、workshop、--rollback workshop、workshop")
			want(t, "退路還是上線前那一版", bins(w, "workshop.prev"), before)
		})
	}
}

// 觀察中有人把別的推上正本：停下來，keep 讓它留在已經上的家、不上其他家，後面的照走。
func TestKeepEndsItemWhereItIs(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateSoak)
	w.branch("hand", map[string]string{"other.txt": "hand\n"})
	w.git(w.dev, "push", "-q", "live", "hand:refs/heads/main")
	has(t, "原因要說怎麼辦", w.stuck(1).Reason, "evergenie-ship keep 1")
	if code, out := w.cli("keep", "1"); code != 0 {
		t.Fatal(out)
	}
	w.cli("resume")
	w.reach(1, StateDone)
	want(t, "不上其他家", w.deploys(), "workshop")
	w.branch("b2", map[string]string{"third.txt": "x\n"})
	w.submit("b2")
	w.reach(3, StateDone)
	w.cli("keep", "3")
	has(t, "已經走完的", w.reach(4, StateReturned).Note, "不是正在上線的")
}

// 觀察到一半連不到那台：不知道好壞就停下來問，不亂退。
func TestUnreachableDuringSoakStops(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateSoak)
	w.sick["workshop"] = "unreachable"
	has(t, "原因", w.stuck(1).Reason, "連不到")
	want(t, "不退", w.deploys(), "workshop")
}

// 偶爾一次看起來不好不退；要連續幾次。
func TestSingleBadProbeDoesNotRollBack(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateSoak)
	w.sick["workshop"] = "app.warming"
	for w.item(1).Bad == 0 {
		if _, err := w.s.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.advance(time.Minute)
	}
	delete(w.sick, "workshop")
	w.reach(1, StateDone)
}

// 安靜時段：晚上交的到早上才上；開發家看過沒事但來不及的，隔天早上才上其他家。
func TestQuietHoursNeverRestartHomes(t *testing.T) {
	w := newWorld(t)
	w.now = time.Date(2026, 3, 3, 21, 0, 0, 0, time.UTC)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	it := w.reach(1, StateDone)
	for target, run := range it.Homes {
		if _, quiet := w.cfg.quietUntil(run.At); quiet {
			t.Errorf("%s 在 %s 重開，是安靜時段", target, run.At.Format("15:04"))
		}
	}
	want(t, "開發家當晚上", it.Homes["workshop"].At.Format("02"), "03")
	want(t, "其他家隔天", it.Homes["mini"].At.Format("02 15:04"), "04 07:01")

	w.now = time.Date(2026, 3, 4, 21, 40, 0, 0, time.UTC)
	w.branch("b2", map[string]string{"app.txt": "y\n"})
	w.submit("b2")
	it = w.reach(2, StateDone)
	want(t, "太晚交的整件隔天", it.Homes["workshop"].At.Format("02 15:04"), "05 07:01")
}

// 觀察過夜時壞了：不半夜重開，先通知，早上才退。
func TestOvernightFailureWaitsForMorning(t *testing.T) {
	w := newWorld(t)
	w.now = time.Date(2026, 3, 3, 21, 0, 0, 0, time.UTC)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.until("過了十點", func() bool { return w.now.Hour() == 22 })
	w.sick["workshop"] = "新版:app.broken"
	w.until("發現壞了", func() bool { return w.item(1).State == StateRolling })
	w.mustTell("早上才會退回")
	want(t, "半夜不動", w.deploys(), "workshop")
	w.reach(1, StateRolled)
	if h := w.now.Hour(); h != 7 {
		t.Errorf("退回的時間是 %s", w.now.Format("15:04"))
	}
}

// A4：undo 退得掉隔了一件的，而且後來那一件還在；隔了別件所以要重跑檢查。
func TestUndoAcrossLaterItem(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "one\n"})
	w.submit("b1")
	w.reach(1, StateDone)
	w.branch("b2", map[string]string{"other.txt": "two\n"})
	w.submit("b2")
	w.reach(2, StateDone)
	if code, out := w.cli("undo", "1", "--reason", "主人不喜歡"); code != 0 {
		t.Fatal(out)
	}
	it := w.reach(3, StateDone)
	want(t, "第一件", string(w.item(1).State), "undone")
	want(t, "app.txt", w.git(w.live, "show", "main:"+appFile), "hello")
	want(t, "other.txt", w.git(w.live, "show", "main:"+place("other.txt")), "two")
	if it.SameTree {
		t.Error("中間隔了一件，要重測")
	}
	checked, _ := os.ReadFile(filepath.Join(w.dir, "checked"))
	commits := strings.Fields(string(checked))
	want(t, "最後測的", commits[len(commits)-1], it.Merge)
	if !runs(w.version("office"), it.Merge) {
		t.Errorf("退掉也要部署到每個家：%s", w.version("office"))
	}
	if code, _ := w.cli("undo", "1"); code != 0 {
		t.Fatal("交件本身要收")
	}
	has(t, "退兩次", w.reach(4, StateReturned).Note, "沒有東西要退")
}

// undo 最近那一件：退完跟上線前一樣，不重測。
func TestUndoLatestSkipsRetest(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "one\n"})
	w.submit("b1")
	w.reach(1, StateDone)
	w.cli("undo", "1")
	it := w.reach(2, StateDone)
	if !it.SameTree || len(it.Reviews) != 0 {
		t.Errorf("不用重測：%+v", it)
	}
}

// 退不乾淨（後來的件改了同一個地方）：退給人，不硬退。
func TestUndoConflictIsReturned(t *testing.T) {
	w := newWorld(t)
	for i, text := range []string{"one\n", "two\n"} {
		w.branch("b", map[string]string{"app.txt": text})
		w.submit("b")
		w.reach(i+1, StateDone)
	}
	w.cli("undo", "1")
	has(t, "原因", w.reach(3, StateReturned).Note, "纏在一起")
	want(t, "正本", w.git(w.live, "show", "main:"+appFile), "two")
}

// 主人要退正在觀察的：馬上退；還沒上線的：取消，不上。
func TestUndoInFlightAndQueued(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "one\n"})
	w.branch("b2", map[string]string{"other.txt": "two\n"})
	w.submit("b1")
	w.submit("b2")
	w.reach(1, StateSoak)
	w.cli("undo", "2")
	w.cli("undo", "1")
	w.reach(2, StateUndone)
	w.reach(1, StateUndone)
	want(t, "部署", w.deploys(), "workshop、--rollback workshop")
	want(t, "正本", w.git(w.live, "show", "main:"+appFile), "hello")
	want(t, "這兩張退件單", string(w.item(3).State)+string(w.item(4).State), "donedone")
}

// 部署工具的這幾句話是判斷依據：它改了說法，這裡要先紅，不能默默判錯。
func TestDeployScriptStillSaysTheseWords(t *testing.T) {
	for file, words := range map[string][]string{
		"deploy.sh":     {saidSwappedBack, saidKeptPrev, saidNoPrev, saidStuckSwap, saidGuardUnseen, "scripts/deploy.sh --check-guard <mini|office|workshop|mini-dev>", "EVERGENIE_DEPLOY_SELF_UPDATE", "  scripts/deploy.sh --rollback [--dry-run] <mini|office|workshop|mini-dev>"},
		"heavy-lock.sh": {saidLockWaiting, saidLockGaveUp, "EVERGENIE_HEAVY_WAIT"},
	} {
		data, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", file))
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range words {
			if !strings.Contains(string(data), s) {
				t.Errorf("scripts/%s 裡找不到「%s」：上線程式靠它判斷，要一起改", file, s)
			}
		}
	}
}
