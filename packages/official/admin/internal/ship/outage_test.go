package ship

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/packages/official/admin/internal/run"
	"github.com/minglight/evergenie/sdk"
)

// 不該怪這一件的事：跟版本無關的紅字、連線斷掉、別人在用部署工具、電腦睡著、時鐘跳回去、設定寫錯。

func (w *world) behave(target, how string) {
	w.t.Helper()
	w.write(filepath.Join(w.dir, "behave-"+target), how)
}

func (w *world) unbehave(target string) {
	w.t.Helper()
	if err := os.Remove(filepath.Join(w.dir, "behave-"+target)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) lines(name string) []string {
	data, _ := os.ReadFile(filepath.Join(w.dir, name))
	return strings.Fields(string(data))
}

// R1、U2：主人的資料寫壞、排程寫錯：不退、不停隊伍，寫進完成通知。上線前就有的說跟這一版無關；上線後才冒出來的不能這樣說，
// 不往別的家上，停下來等人說繼續或退（V1，每一種只說一次）；說了繼續才上，不會再問同一件事。
func TestUnrelatedRedsOnlyRemind(t *testing.T) {
	w := newWorld(t)
	w.sick["office"] = "data.invalid"
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateSoak)
	w.sick["workshop"] = "新版:data.invalid,schedule.jobs"
	why := w.stuck(1).Reason
	for _, part := range []string{"開發家上線後才有資料寫壞（data.invalid），上線前沒有", "開發家上線後才有排程要處理（schedule.jobs），上線前沒有", "還沒上其他家（迷你、辦公室），在等你", "退掉第 1 件"} {
		has(t, "原因", why, part)
	}
	if m := w.mustTell("還沒上其他家"); !m.Urgent || m.Kind != sdk.CategoryApprove {
		t.Errorf("要會推的那種：%+v", m)
	}
	w.spin(120)
	want(t, "沒人說話就不往別的家上", w.deploys(), "workshop")
	w.cli("resume")
	w.reach(1, StateDone)
	n := 0
	for _, m := range w.sent {
		if strings.Contains(m.Body, "在等你") {
			n++
		}
	}
	want(t, "只問一次", fmt.Sprint(n), "1")
	want(t, "不退", w.deploys(), "workshop、mini、office")
	m := w.mustTell("上線了")
	for _, part := range []string{"開發家：上線後才有資料寫壞（data.invalid），上線前沒有", "開發家：上線後才有排程要處理（schedule.jobs）", "辦公室：有資料寫壞（data.invalid），上線前就有，跟這一版無關"} {
		has(t, "完成通知", m.Body, part)
	}
}

// R1：對話卡住：本來就有的不算；多一個而測試對話有回，只提醒；測試對話也不通、或一次多兩個，才算這一版的錯。
func TestStuckSessionsNeedMoreEvidence(t *testing.T) {
	for name, c := range map[string]struct {
		before, after string
		quiet, bad    bool
	}{
		"多一個、對話有回":   {after: "新版:sessions.stuck"},
		"多一個、對話不回":   {after: "新版:sessions.stuck", quiet: true, bad: true},
		"一次多兩個":      {after: "新版:sessions.stuck,sessions.stuck", bad: true},
		"本來就有、又多了幾個": {before: "sessions.stuck", after: "sessions.stuck,sessions.stuck,sessions.stuck"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.sick["workshop"] = c.before
			w.one(map[string]string{"app.txt": "x\n"})
			w.reach(1, StateSoak)
			w.until("試過一次對話", func() bool { return w.item(1).Homes["workshop"].Talked })
			w.sick["workshop"], w.talkFails["workshop"] = c.after, c.quiet
			w.advance(talkAgain)
			if c.bad {
				has(t, "原因", w.reach(1, StateRolled).Failure, "對話卡住")
				return
			}
			w.reach(1, StateDone)
			want(t, "不退", w.deploys(), "workshop、mini、office")
			if body := w.mustTell("上線了").Body; strings.Contains(body, "有一個對話卡住") != (c.before == "") {
				t.Errorf("提醒：%s", body)
			}
		})
	}
}

// R1：重開時噴了一批錯誤，之後就安靜了：那一批留在要看的時間裡，不能每看一次就算一次。
func TestOneBurstOfErrorsIsNotCountedAgain(t *testing.T) {
	w := newWorld(t)
	w.errs = map[string][]time.Time{}
	w.one(map[string]string{"app.txt": "x\n"})
	w.reach(1, StateSoak)
	for i := range 30 {
		w.errs["workshop"] = append(w.errs["workshop"], w.now.Add(time.Duration(i)*time.Second))
	}
	w.reach(1, StateDone)
	want(t, "不退", w.deploys(), "workshop、mini、office")
}

// V1：等的時候主人說退，就只退已經上的那個家。只上開發家的模式沒有下一個家：推播請人看、多觀察一段、照樣走完；
// 看到一半改成全部都上，也要先問過。
func TestRisenRedBeforeOtherHomes(t *testing.T) {
	start := func(t *testing.T, mode string) *world {
		w := newWorld(t)
		w.mode(mode)
		w.one(map[string]string{"app.txt": "x\n"})
		w.reach(1, StateSoak)
		w.sick["workshop"] = "新版:data.invalid"
		return w
	}
	t.Run("說退", func(t *testing.T) {
		w := start(t, "all")
		w.stuck(1)
		if code, out := w.cli("undo", "1", "--reason", "寫壞資料"); code != 0 {
			t.Fatal(out)
		}
		w.until("退好了", func() bool { return w.item(1).State.final() })
		want(t, "只退開發家", w.deploys(), "workshop、--rollback workshop")
	})
	t.Run("只上開發家", func(t *testing.T) {
		w := start(t, "workshop")
		from := w.now
		w.reach(1, StateDone)
		if took := w.now.Sub(from); took < 30*time.Minute {
			t.Errorf("要多觀察一段，只看了 %s", took)
		}
		if m := w.mustTell("開發家才有資料寫壞（data.invalid），上線前沒有"); !m.Urgent || m.Kind != sdk.CategoryApprove || !strings.Contains(m.Todo, "退掉第 1 件") {
			t.Errorf("要會推的那種：%+v", m)
		}
		want(t, "怎麼做的", w.deploys(), "workshop")
	})
	t.Run("看到一半改成全部都上", func(t *testing.T) {
		w := start(t, "workshop")
		w.until("說了", func() bool { return w.told("上線前沒有") != nil })
		w.mode("all")
		has(t, "原因", w.stuck(1).Reason, "還沒上其他家")
		want(t, "還沒上", w.deploys(), "workshop")
	})
}

// U3：重開當下分三次噴的、之後零星的幾筆，都不能湊成「一直在噴」：基準不是幾乎永遠為 0 的一分鐘。
func TestRestartBurstAndStrayErrorsAreNotCounted(t *testing.T) {
	for name, minutes := range map[string][]float64{
		"重開當下噴了好幾次": {0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 1.2, 1.3, 1.4, 1.5, 2.2, 2.3, 2.4, 2.5},
		"重開噴一批再零星冒": {0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 4, 8, 12, 16, 20, 24, 28, 32, 36},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.errs = map[string][]time.Time{}
			w.one(map[string]string{"app.txt": "x\n"})
			at := w.reach(1, StateSoak).Homes["workshop"].At
			for _, m := range minutes {
				w.errs["workshop"] = append(w.errs["workshop"], at.Add(time.Duration(m*float64(time.Minute))))
			}
			w.reach(1, StateDone)
			want(t, "不退", w.deploys(), "workshop、mini、office")
		})
	}
}

// U1：部署成功但斷線、沒看成要守的服務：不怪這一件、不重做，補看一次；看到了才上別的家。少了、一直看不到、看不了就停下來找人。
func TestUnseenGuardIsCheckedAgain(t *testing.T) {
	guards := func(w *world) string { return strings.Join(w.lines("guards"), "、") }
	t.Run("補看到了", func(t *testing.T) {
		w := newWorld(t)
		w.behave("mini", "unseen")
		w.behave("guard-mini", "5\n5\n0\n")
		w.one(map[string]string{"app.txt": "x\n"})
		w.until("還沒看到", func() bool { return len(w.lines("guards")) == 1 })
		w.advance(time.Minute)
		if _, err := w.s.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		want(t, "沒看到之前不碰別的家", w.deploys(), "workshop、mini")
		w.reach(1, StateDone)
		want(t, "怎麼做的", w.deploys(), "workshop、mini、office")
		want(t, "補看到有結果為止", guards(w), "mini、mini、mini")
	})
	t.Run("少了", func(t *testing.T) {
		w := newWorld(t)
		w.behave("mini", "unseen")
		w.behave("guard-mini", "4\n")
		w.one(map[string]string{"app.txt": "x\n"})
		p := w.stuck(1)
		has(t, "原因", p.Reason, "要守著的服務少了")
		has(t, "哪一個", p.Reason, "com.example.family")
		want(t, "不碰別的家", w.deploys(), "workshop、mini")
		w.cli("resume")
		w.reach(1, StateDone)
	})
	t.Run("一直看不到", func(t *testing.T) {
		w := newWorld(t)
		w.behave("office", "unseen") // 最後一個家：沒看成也不能當成做完了
		w.behave("guard-office", strings.Repeat("5\n", lostLimit))
		w.one(map[string]string{"app.txt": "x\n"})
		has(t, "原因", w.stuck(1).Reason, "一直看不到")
		w.spin(3)
		want(t, "停著不看", fmt.Sprint(len(w.lines("guards"))), fmt.Sprint(lostLimit))
		w.cli("resume")
		w.reach(1, StateDone)
		want(t, "繼續之後再看一次", fmt.Sprint(len(w.lines("guards"))), fmt.Sprint(lostLimit+1))
	})
	t.Run("看不了", func(t *testing.T) {
		w := newWorld(t)
		w.behave("workshop", "unseen")
		w.behave("guard-workshop", "2\n")
		w.one(map[string]string{"app.txt": "x\n"})
		has(t, "原因", w.stuck(1).Reason, "看不了（結束碼 2）")
	})
	t.Run("還沒看到就要到此為止", func(t *testing.T) {
		w := newWorld(t)
		w.behave("mini", "unseen")
		w.behave("guard-mini", "5\n4\n")
		w.one(map[string]string{"app.txt": "x\n"})
		w.until("還沒看到", func() bool { return len(w.lines("guards")) == 1 })
		if code, out := w.cli("keep", "1", "--reason", "留著"); code != 0 {
			t.Fatal(out)
		}
		has(t, "先看完才收", w.stuck(1).Reason, "要守著的服務少了")
		w.cli("resume")
		w.reach(1, StateDone)
		want(t, "不上別的家", w.deploys(), "workshop、mini")
	})
	t.Run("換上去沒過", func(t *testing.T) {
		w := newWorld(t)
		w.behave("mini", "unseenswap")
		w.behave("rollback-workshop", "unseen")
		w.one(map[string]string{"app.txt": "x\n"})
		w.reach(1, StateRolled)
		want(t, "照沒過的退", w.deploys(), "workshop、mini、--rollback workshop")
		has(t, "換回時沒看成的也補看", guards(w), "workshop")
	})
}

// U3：斷在一半、要先換回才重做的時候，遇到另一支部署工具在動：用等的，不當成連不到這個家。
func TestSwapBackBeforeRedoWaitsItsTurn(t *testing.T) {
	w := newWorld(t)
	w.behave("mini", "cut")
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("斷過了", func() bool { it := w.item(1); return it.Homes["mini"] != nil && it.Homes["mini"].Half })
	w.write(filepath.Join(w.dir, "busy"), fmt.Sprint(lostLimit+3))
	w.until("在等", func() bool { return !w.item(1).Busy.IsZero() })
	w.reach(1, StateDone)
	want(t, "怎麼做的", w.deploys(), "workshop、mini、--rollback mini、mini、office")
}

// R1：慢慢一直冒的（每兩分鐘一筆）也看得出來，不會因為有一次剛好沒增加就重新算。
func TestSlowDripOfErrorsIsSeen(t *testing.T) {
	w := newWorld(t)
	w.errs = map[string][]time.Time{}
	w.one(map[string]string{"app.txt": "x\n"})
	w.allSoak()
	for i := range 60 {
		w.errs["office"] = append(w.errs["office"], w.now.Add(time.Duration(2*i)*time.Minute))
	}
	has(t, "原因", w.reach(1, StateRolled).Failure, "錯誤紀錄變多")
}

// R1：退回之後看「退好了沒」用同一套規則：資料寫壞不算沒退好。
func TestRollbackIsDoneDespiteUnrelatedReds(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "BROKEN\n"})
	w.reach(1, StateSoak)
	w.until("發現壞了", func() bool { return w.item(1).State == StateRolling })
	w.sick["workshop"] = "data.invalid,sessions.stuck"
	w.reach(1, StateRolled)
}

// R2：部署到一半連線斷了：不怪這一件。先換回再重做；連續斷才找人，繼續之後照樣做得完。
func TestCutLinkIsNotBlamed(t *testing.T) {
	for name, c := range map[string]struct{ how, times, deploys string }{
		"斷一次":      {"cut", "1", "workshop、mini、--rollback mini、mini、office"},
		"斷線但其實換好了": {"cutdone", "9", "workshop、mini、office"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.behave("mini", c.how)
			w.write(filepath.Join(w.dir, "cut-times"), c.times)
			w.one(map[string]string{"app.txt": "x\n"})
			w.reach(1, StateDone)
			want(t, "怎麼做的", w.deploys(), c.deploys)
		})
	}
	t.Run("一直斷", func(t *testing.T) {
		w := newWorld(t)
		w.behave("mini", "cut")
		w.write(filepath.Join(w.dir, "cut-times"), "3")
		w.one(map[string]string{"app.txt": "x\n"})
		p := w.stuck(1)
		has(t, "原因", p.Reason, "連續斷了 3 次（不是這一件的錯）")
		w.cli("resume")
		w.reach(1, StateDone)
	})
	t.Run("退回時斷", func(t *testing.T) {
		w := newWorld(t)
		w.behave("rollback-workshop", "cut")
		w.one(map[string]string{"app.txt": "BROKEN\n"})
		w.reach(1, StateRolled)
		want(t, "過一下再退一次", w.deploys(), "workshop、--rollback workshop、--rollback workshop")
	})
}

// R2：連網路的 git 指令有時限；逾時是連線的問題（等一下再試），不是退件的理由。
func TestSlowGitIsRetriedNotReturned(t *testing.T) {
	w := newWorld(t)
	slow := repo{dir: w.dev, wait: 300 * time.Millisecond}
	w.git(w.dev, "config", "core.sshCommand", "sleep 60 #")
	for _, args := range [][]string{{"fetch", "-q", "ssh://nowhere/x"}, {"push", "-q", "ssh://nowhere/x", "HEAD:main"}, {"ls-remote", "ssh://nowhere/x"}} {
		began := time.Now()
		if _, err := slow.net(context.Background(), args...); !isLater(err) || !strings.Contains(err.Error(), "沒有回應") {
			t.Errorf("%s：%v", args[0], err)
		}
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s 等了 %s", args[0], took)
		}
	}
	it := w.one(map[string]string{"app.txt": "x\n"})
	it.Repo, it.State = "ssh://nowhere/x", StateMerging
	if err := w.s.Store.Save(it); err != nil {
		t.Fatal(err)
	}
	w.git(w.cfg.Checkout, "config", "core.sshCommand", "sleep 60 #")
	w.s.netWait = 3 * time.Second
	if _, err := w.s.Step(context.Background()); !isLater(err) {
		t.Errorf("要說等一下再試：%v", err)
	}
	want(t, "不退件", string(w.item(1).State), "merging")
}

// 牆上的鐘每看一次就走快 step，讓超過時限的情形不用真的等。
func fastWall(step time.Duration) func() time.Time {
	from, n := time.Now().Round(0), 0
	return func() time.Time { n++; return from.Add(time.Duration(n) * step) }
}

// R2：部署超過時限：說清楚那支還在跑；已經上好的家照樣看著，壞了要退也等那支停下來才動。它自己做完就接著做。
func TestDeployOverTime(t *testing.T) {
	start := func(t *testing.T) (*world, string) {
		w := newWorld(t)
		hold := filepath.Join(w.dir, "hold-deploy")
		w.write(hold, "")
		t.Cleanup(func() { _ = os.Remove(hold) })
		w.behave("mini", "slow")
		w.one(map[string]string{"app.txt": "x\n"})
		w.until("輪到 mini", func() bool { it := w.item(1); return it.State == StateDeploy && it.Target == "mini" })
		w.s.jobs.wall = fastWall(time.Minute)
		has(t, "原因", w.stuck(1).Reason, "那支還在跑")
		return w, hold
	}
	t.Run("做完了接著做", func(t *testing.T) {
		w, hold := start(t)
		w.spin(5)
		want(t, "不重做", w.deploys(), "workshop、mini")
		_ = os.Remove(hold)
		w.s.jobs.wall = nil
		w.cli("resume")
		w.reach(1, StateDone)
		want(t, "不重做", w.deploys(), "workshop、mini、office")
	})
	t.Run("這時開發家壞了", func(t *testing.T) {
		w, hold := start(t)
		w.sick["workshop"] = "新版:app.broken"
		w.until("要退", func() bool { return w.item(1).State == StateRolling })
		w.spin(10)
		want(t, "那支還在跑就不動", w.deploys(), "workshop、mini")
		_ = os.Remove(hold)
		w.s.jobs.wall = nil
		w.until("都退了", func() bool { return w.item(1).State == StateRolled })
		if w.newer("workshop") || w.newer("mini") {
			t.Errorf("部署：%s", w.deploys())
		}
	})
}

// R3：換上去之後退不回來的家先不上、講原因；跟著換的家也看。看不到就等一下再看。
func TestHomeThatCannotReturnIsNotDeployed(t *testing.T) {
	for _, target := range []string{"mini", "mini-dev"} {
		t.Run(target, func(t *testing.T) {
			w := newWorld(t)
			w.behave("return-"+target, "1")
			w.one(map[string]string{"app.txt": "x\n"})
			p := w.stuck(1)
			has(t, "原因", p.Reason, "換上去之後退不回來，先不上")
			has(t, "原因", p.Reason, "整理過資料格式")
			want(t, "還沒動 mini", w.deploys(), "workshop")
			w.unbehave("return-" + target)
			w.cli("resume")
			w.reach(1, StateDone)
			for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
				if !strings.Contains(strings.Join(w.lines("canreturn"), " ")+" ", h+" ") {
					t.Errorf("%s 沒有先看", h)
				}
			}
		})
	}
	w := newWorld(t)
	w.behave("return-mini", "5")
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("看不到", func() bool { return w.item(1).Lost == 2 })
	want(t, "還沒動 mini", w.deploys(), "workshop")
	w.unbehave("return-mini")
	w.reach(1, StateDone)
}

// R4：每個家開始前都再看一次正本還是不是檢查過的那一個；部署工具也只准部署那一個。
func TestEachHomeChecksLiveFirst(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.onTalk = func(key string) {
		if strings.Contains(key, "before-office") {
			w.onTalk = nil
			w.land("sneaky", map[string]string{"other.txt": "沒檢查過\n"})
		}
	}
	has(t, "原因", w.stuck(1).Reason, "正本被別的東西動過")
	want(t, "還沒動辦公室", w.deploys(), "workshop、mini")
	if got := len(w.lines("expect")); got != 2 {
		t.Errorf("每次部署都要指定：%d", got)
	}
	for _, sha := range w.lines("expect") {
		want(t, "指定的 commit", sha, w.item(1).Merge)
	}
	w.cli("keep", "1")
	w.cli("resume")
	w.reach(1, StateDone)
	want(t, "不上辦公室", w.deploys(), "workshop、mini")
}

// R7：設定裡只有一個家：status 與啟動紀錄都警告；執行中的模式看心跳，不是只看設定檔。
func TestStatusShowsRunningModeAndLonelyHome(t *testing.T) {
	w := newWorld(t)
	if _, out := w.cli("status"); strings.Contains(out, "只有一個") || strings.Contains(out, "執行中的那支現在的模式") {
		t.Errorf("好好的不用說：%s", out)
	}
	unlock, err := w.s.Store.lock("serve.lock", false)
	if err != nil {
		t.Fatal(err)
	}
	w.mode(ModeWorkshop)
	w.idleFor(1)
	w.s.startBeat(context.Background())()
	var beat run.ShipBeat
	if err := readJSON(filepath.Join(w.s.Store.Root, run.ShipBeatName), &beat); err != nil || beat.Mode != ModeWorkshop {
		t.Errorf("心跳要寫執行中的模式：%+v %v", beat, err)
	}
	w.mode(ModeCheckOnly) // 設定改了，執行中的還沒看到
	_, out := w.cli("status")
	has(t, "status", out, "執行中的那支現在的模式：workshop")
	_, out = w.cli("status", "--json")
	has(t, "json", out, `"running_mode": "workshop"`)
	unlock()

	data, err := os.ReadFile(w.cfg.path)
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(data), `,{"name":"迷你"`)
	w.write(w.cfg.path, head+"]}")
	_, out = w.cli("status")
	has(t, "status", out, "能收通知的家只有一個")
	if w.cfg, err = LoadConfig(w.cfg.path); err != nil {
		t.Fatal(err)
	}
	w.restart()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = w.s.Serve(ctx)
	has(t, "啟動紀錄", w.log.String(), "能收通知的家只有一個")
}

// R7：部署成功之後，設定的程式資料夾要真的停在這一版；不是就停下來說 repo 可能寫錯。改好之後接著走，不重做部署。
func TestWrongRepoSettingIsNoticed(t *testing.T) {
	w := newWorld(t)
	w.heads = map[string]string{"mini": strings.Repeat("a", 40)}
	w.one(map[string]string{"app.txt": "x\n"})
	has(t, "原因", w.stuck(1).Reason, "設定的 repo 可能寫錯")
	w.cli("resume")
	has(t, "還沒改好", w.stuck(1).Reason, "設定的 repo 可能寫錯")
	w.heads = nil
	w.cli("resume")
	w.allSoak()
	w.sick["office"] = "新版:app.broken" // 之前記的上線前位置是錯的，也要退得回去
	w.reach(1, StateRolled)
	want(t, "不重做", w.deploys(), "workshop、mini、office、--rollback office、--rollback mini-dev、--rollback mini、--rollback workshop")
}

// R8：時鐘往回跳：觀察照樣走得完，不用等到它追回來。
func TestClockGoingBackDoesNotFreeze(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	w.allSoak()
	w.idleFor(2)
	w.advance(-2 * time.Hour)
	from := w.now
	w.reach(1, StateDone)
	if took := w.now.Sub(from); took > time.Hour {
		t.Errorf("停住了 %s", took)
	}
}

// R8：檢查跑到一半電腦睡著：睡著的時間不算在時限裡；醒來才失敗的不怪這一件，重跑一次。
func TestSleepDuringCheckRunsAgain(t *testing.T) {
	w := newWorld(t)
	w.write(filepath.Join(w.dir, "fail-once"), "")
	base, n := time.Now().Round(0), 0
	w.s.jobs.wall = func() time.Time {
		if n++; n > 3 {
			return time.Now().Round(0).Add(9 * time.Hour) // 睡了 9 小時，比檢查的時限長
		}
		return base
	}
	w.one(map[string]string{"app.txt": "x\n"})
	var said string
	for range 20 {
		if _, err := w.s.Step(context.Background()); err != nil {
			said += err.Error()
		}
		if w.item(1).State != StateChecking && w.item(1).State != StateMerging && w.item(1).State != StateQueued {
			break
		}
	}
	has(t, "說", said, "電腦睡著過")
	if it := w.item(1); it.State == StateReturned || !it.Checked {
		t.Errorf("不能怪這一件：%s %s", it.State, it.Note)
	}
	if got := len(w.lines("checked")); got != 2 {
		t.Errorf("要重跑一次：跑了 %d 次", got)
	}
	// 沒睡過的失敗照樣算這一件的
	w2 := newJobs(t)
	w2.wall = nil
	if rc, err := w2.run(context.Background(), Job{Name: "x", Dir: "/", Argv: []string{"false"}, Max: time.Minute}); rc != 1 || err != nil || w2.slept("x") {
		t.Errorf("%d %v", rc, err)
	}
}

func newJobs(t *testing.T) jobs {
	return jobs{dir: t.TempDir(), poll: 10 * time.Millisecond}
}

// R9：別人正在用部署工具（結束碼 6）：什麼都沒做，等它做完再上，不停隊伍、不怪這一件；退回也一樣等。等太久才找人。
func TestWaitsForAnotherDeployTool(t *testing.T) {
	w := newWorld(t)
	busy := func(n string) { w.write(filepath.Join(w.dir, "busy"), n) }
	busy("7")
	w.one(map[string]string{"app.txt": "x\n"})
	w.until("在等", func() bool { return strings.Contains(w.item(1).Waited, "另一支部署工具") })
	w.allSoak()
	want(t, "等到了才上", w.deploys(), "workshop、mini、office")
	busy("8")
	w.sick["office"] = "新版:app.broken"
	w.reach(1, StateRolled)

	w.branch("b2", map[string]string{"app.txt": "y\n"})
	delete(w.sick, "office")
	busy("999")
	w.submit("b2")
	has(t, "原因", w.stuck(2).Reason, "一直有另一支部署工具在動")
	busy("0")
	w.cli("resume")
	w.reach(2, StateDone)
}

// R10：不屬於任何一件的停下來：平常的記號寫不成時改放別的地方，重開後還記得停著；連那裡都寫不進去，這一支也不再動。
func TestStopWithoutItemSurvivesRestart(t *testing.T) {
	w := newWorld(t)
	w.one(map[string]string{"app.txt": "x\n"})
	root, logs := w.s.Store.Root, w.s.logs()
	chmod := func(mode os.FileMode, dirs ...string) {
		for _, d := range dirs {
			if err := os.Chmod(d, mode); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700); _ = os.Chmod(logs, 0o700) })
	chmod(0o500, root)
	w.s.stop(context.Background(), nil, "一直走不下去：硬碟")
	chmod(0o700, root)
	w.restart()
	w.spin(10)
	want(t, "重開後不動", string(w.item(1).State), "queued")
	p := w.s.Store.Paused()
	if !p.stuck() || !strings.Contains(p.Reason, "一直走不下去") {
		t.Fatalf("要記得停著：%+v", p)
	}
	w.cli("resume")
	if p := w.s.Store.Paused(); p != nil {
		t.Errorf("解除之後就沒有了：%+v", p)
	}
	chmod(0o500, root, logs)
	w.s.stop(context.Background(), nil, "又寫不進去")
	if w.s.halted == nil {
		t.Error("記不下去也要停")
	}
	chmod(0o700, root, logs)
	w.spin(1)
	if w.s.halted != nil || !w.s.Store.Paused().stuck() {
		t.Error("寫得進去之後要補寫記號")
	}
	w.cli("resume")
	w.reach(1, StateDone)
}
