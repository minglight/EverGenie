package ship

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 部署工具（scripts/deploy.sh）說的話：結束碼 1 有「換上去沒過、已經換回」跟「還沒動就停了」兩種，只有前一種該怪這一件。
// TestDeployScriptStillSaysTheseWords 守著那支腳本還這樣說。
const (
	saidSwappedBack = "→ 自動換回上一版"
	saidKeptPrev    = "已留下 bin.prev/" // 之後 bin/ 就可能是新的了
	saidNoPrev      = "沒有可以換回的上一版"    // 已經換回過，或還沒動
	saidStuckSwap   = "換不回去"          // 換上去沒過，換回也沒做完
	saidGuardUnseen = "這次沒看成要守的服務"    // 部署有結果了（結束碼 4，或斷線的 5），但不知道要守的服務還在不在
)

// stage 是第幾批要自己部署的家：0＝先上去觀察的那一個，1＝其他的（只有 all 模式才有）。
func (s *Ship) stage(n int) []Home {
	var out []Home
	for i, h := range s.Cfg.Homes {
		if h.Follows != "" || (n == 0) != (i == 0) || (n == 1 && s.Cfg.Mode != ModeAll) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// group 是部署 target 會一起動到的家。
func (s *Ship) group(target string) []Home {
	var out []Home
	for _, h := range s.Cfg.Homes {
		if h.Target == target || h.Follows == target {
			out = append(out, h)
		}
	}
	return out
}

func (s *Ship) soakFor(it *Item) time.Duration {
	if it.Grade == Green {
		return time.Duration(s.Cfg.Soak.Green) * time.Minute
	}
	return time.Duration(s.Cfg.Soak.Other) * time.Minute
}

// stageNeed 是把 homes 上完要留多久：每個家的部署（連同跟著一起換的那個，它要另外編一次）、觀察，再加壞了退回來的時間；
// 這整段都不能碰到安靜時段。
func (s *Ship) stageNeed(it *Item, homes []Home, soak time.Duration) time.Duration {
	n := 0
	for _, h := range homes {
		for _, m := range s.group(h.Target) {
			if run := it.Homes[m.Target]; run == nil || !run.Changed && run.Skipped == "" {
				n++
			}
		}
	}
	return time.Duration(n)*time.Duration(s.Cfg.Check.DeployMinutes)*time.Minute + soak + rollBuffer
}

// left 是其他家裡還沒開始換的。
func (s *Ship) left(it *Item) []Home {
	var out []Home
	for _, h := range s.stage(1) {
		run := it.Homes[h.Target]
		if run != nil && (run.Changed || run.Skipped != "") || h.Target == it.Target && s.jobs.started(deployJob(it)) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// batch 是 target 所在的那一批，與那一批上完要觀察多久。
func (s *Ship) batch(it *Item, target string) ([]Home, time.Duration) {
	if list := s.stage(0); target == list[0].Target {
		return list, s.soakFor(it)
	}
	return s.stage(1), time.Duration(s.Cfg.Soak.Final) * time.Minute
}

func (s *Ship) deployScript(ctx context.Context, sha string) (string, error) {
	tools, err := s.checkout().worktree(ctx, s.toolDir(), sha)
	return filepath.Join(tools.dir, "scripts", "deploy.sh"), err
}

// deployEnv：用手上這份（上線前那一版）部署工具，不要它自己換成剛推上去的那一份；而且只部署 sha，正本剛好又動了就先不動。
func deployEnv(sha string) []string {
	return []string{"EVERGENIE_DEPLOY_SELF_UPDATE=0", "EVERGENIE_DEPLOY_EXPECT=" + sha}
}

// 部署工具的結束碼裡，不是「這一件好不好」的那兩種。
const (
	rcGuard = 4 // 要守的服務少了，或沒看成（saidGuardUnseen）
	rcLink  = 5 // 跟那台的連線斷了
	rcBusy  = 6 // 有另一支部署工具在動，這次什麼都沒做
)

const cutLimit = 3 // 部署時連線連續斷這麼多次就找人

func (s *Ship) deployMax() time.Duration {
	return 3 * time.Duration(s.Cfg.Check.DeployMinutes) * time.Minute
}

// since 是離 t 過了多久。時鐘往回跳過的話 t 會在未來，當成很久以前，不然要等的事會停住。
func (s *Ship) since(t time.Time) time.Duration {
	if d := s.Now().Sub(t); d >= 0 {
		return d
	}
	return 1<<63 - 1
}

// later 是「現在還不能說好不好，等一下再看」：連不到、還沒起來。試幾次都這樣才找人。
type later string

func (l later) Error() string { return string(l) }

func isLater(err error) bool {
	var l later
	return errors.As(err, &l) || errors.Is(err, errUnreachable)
}

// lost 記下這次連不到，一分鐘後再試；連續 lostLimit 次才停下來找人。回有沒有停。
func (s *Ship) lost(ctx context.Context, it *Item, why string) (stopped bool, err error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	it.LastProbe = s.Now()
	if it.Lost++; it.Lost >= lostLimit {
		it.Lost = 0
		s.stop(ctx, it, why)
		return true, nil
	}
	return false, s.waiting(it, fmt.Sprintf("%s（第 %d 次，等一下再試）", why, it.Lost))
}

// resting：剛試過連不到，還沒到再試的時間。
func (s *Ship) resting(it *Item) bool {
	return it.Lost > 0 && s.since(it.LastProbe) < probeEvery
}

// inUse：別人正在用部署工具，等一下再試，不算這一件的錯。等得比一次部署的時限還久才找人。
func (s *Ship) inUse(ctx context.Context, it *Item) error {
	now := s.Now()
	if it.Busy.IsZero() || it.Busy.After(now) {
		it.Busy = now
	}
	it.Lost, it.LastProbe = max(it.Lost, 1), now // 一分鐘後再試（resting）
	if now.Sub(it.Busy) > s.deployMax() {
		it.Busy, it.Lost = time.Time{}, 0
		s.stop(ctx, it, "一直有另一支部署工具在動，等不到它做完：看是誰在跑 scripts/deploy.sh")
		return nil
	}
	return s.waiting(it, "這台電腦上有另一支部署工具在動，等它做完")
}

// deploying 部署到 Target。正在換的一定等它換完；還沒開始的，停著、安靜時段或時間不夠就先不開始，但這一件已經換過的家照樣看著。
func (s *Ship) deploying(ctx context.Context, it *Item, held *Pause) (bool, error) {
	if s.resting(it) {
		return false, nil
	}
	if s.jobs.started(deployJob(it)) {
		if !held.stuck() || !s.jobs.busy(deployJob(it)) {
			return s.deployOne(ctx, it)
		}
		if s.since(it.LastProbe) < probeEvery { // 超過時限還在跑：等人處理的時候，之前上好的家照樣看著（正在換的那個不看）
			return false, nil
		}
		moved, _, err := s.watch(ctx, it, s.group(it.Target)...)
		return moved, err
	}
	if it.Broke != "" && !held.stuck() { // 有人處理好換不回去的那個家了：這一版就是沒過，退回，不再上一次
		why := it.Broke
		it.Broke = ""
		return true, s.fail(ctx, it, why, false)
	}
	hold := ""
	list, soak := s.batch(it, it.Target)
	for i, h := range list {
		if h.Target == it.Target {
			list = list[i:]
			break
		}
	}
	if held != nil {
		hold = "暫停中"
	} else if !s.allowed(it.Target) {
		for _, run := range it.Homes {
			if run.Changed { // 模式改小了：看完已經上的就收，不再上其他家
				it.SoakUntil, it.LastProbe, it.Bad, it.Lost = s.Now().Add(time.Duration(s.Cfg.Soak.Final)*time.Minute), time.Time{}, 0, 0
				return true, s.enter(it, StateSoak, "模式改成 "+s.Cfg.Mode+"，不再上其他家")
			}
		}
		hold = "模式改成 " + s.Cfg.Mode + "，先不部署（已經寫進正本了；要接著上就把模式改回去，不要了就 undo 它）"
	} else if seen, err := s.guardSeen(ctx, it); err != nil {
		return false, err
	} else if !seen {
		if hold = guardHold; s.paused().stuck() {
			return false, nil
		}
	} else if until, ok := s.Cfg.room(s.Now(), s.stageNeed(it, list, soak)); !ok { // 每個家開始前都重算：上一個家可能拖很久，也可能停了很久才繼續
		hold = "離不重開家的時段太近，等到 " + until.Format("01-02 15:04")
	}
	if hold == "" {
		return s.deployOne(ctx, it)
	}
	if s.since(it.LastProbe) >= probeEvery {
		s.trace(ctx, it)
		if moved, _, err := s.watch(ctx, it); moved || err != nil {
			return moved, err
		}
	}
	return false, s.waiting(it, hold)
}

func deployJob(it *Item) string { return fmt.Sprintf("%04d-deploy-%s", it.ID, it.Target) }

// ours：那個家跑的是這一件換上去的版本。
func (run *HomeRun) ours(it *Item, p Probe) bool {
	return !p.Down && runs(p.Version, it.Merge) && !runs(run.Before, it.Merge)
}

// silent：家沒有回應，或看不出版本；這時不能推翻之前記的「換過了」。
func (p Probe) silent() bool { return p.Down || p.Version == "" }

// trace 查還沒確定的家真的跑哪一版（部署斷在中間時，紀錄可能還沒寫）。
func (s *Ship) trace(ctx context.Context, it *Item) {
	for _, h := range s.Cfg.Homes {
		if run := it.Homes[h.Target]; run != nil && !run.Changed {
			if p, err := s.Homes.Probe(ctx, h, s.Now()); err == nil && run.ours(it, p) {
				run.Changed, run.Half, run.At = true, false, s.Now()
			}
		}
	}
}

// swappedTo：部署工具照順序換一群家，每換一個先說一次「已留下 bin.prev/」。回它動過幾個。
func swappedTo(log string) int { return strings.Count(log, saidKeptPrev) }

// markHalf 記下斷在哪個家：最後說「已留下 bin.prev/」的那個就是斷掉時正在換的。
func (s *Ship) markHalf(it *Item, h Home, log string) {
	for i, m := range s.group(h.Target) {
		if run := it.Homes[m.Target]; i+1 == swappedTo(log) && run != nil && !run.Changed {
			run.Half = true
		}
	}
}

// before 是部署一個家之前要弄清楚的：第一次來就記下上線前的樣子；停下來之後再繼續的，先看現在跑的是哪一版。
// ok＝可以往下部署；不行的話狀態或等待的原因已經記好了。
func (s *Ship) before(ctx context.Context, it *Item, m Home) (ok bool, err error) {
	run := it.Homes[m.Target]
	if run != nil && run.Skipped != "" {
		return true, nil
	}
	if run == nil {
		return s.firstLook(ctx, it, m)
	}
	p, err := s.Homes.Probe(ctx, m, s.Now())
	if err != nil {
		_, err = s.lost(ctx, it, m.Name+"："+err.Error())
		return false, err
	}
	switch {
	case !p.silent():
		run.Changed = run.ours(it, p)
	case run.Changed: // 換過了、現在沒回應：這就是壞了，要退，不能當成沒換過又部署一次（會把唯一的退路蓋掉）
		return false, s.fail(ctx, it, m.Name+"換成這一版之後沒有回應", false)
	case !run.Half:
		s.stop(ctx, it, m.Name+"沒有回應，看不出跑的是哪一版，先不重做部署")
		return false, nil
	}
	if run.Half = run.Half && !run.Changed; !run.Half {
		return true, nil
	}
	// 斷在一半的先換回：直接重做的話，部署工具會拿半新的執行檔蓋掉唯一的退路
	why, err := s.swapBack(ctx, it, m)
	if err == nil && why == "" {
		if p, err = s.Homes.Probe(ctx, m, s.Now()); err == nil {
			why, err = s.wentBack(ctx, it, m, p)
		}
	}
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.Is(err, errInUse):
		return false, s.inUse(ctx, it)
	case isLater(err):
		_, err = s.lost(ctx, it, err.Error())
		return false, err
	case err != nil:
		return false, err
	case why != "":
		s.stop(ctx, it, why)
		return false, nil
	}
	run.Half = false
	return true, s.Store.Save(it)
}

func (s *Ship) firstLook(ctx context.Context, it *Item, m Home) (ok bool, err error) {
	p, err := baseline(ctx, s.Homes, m, s.Now(), fmt.Sprintf("ship-%d-before-%s-%d", it.ID, m.Target, s.Now().Unix()))
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	run, why := &HomeRun{Before: p.Version, Baseline: p}, ""
	switch {
	case errors.Is(err, errUnreachable) && m.Follows == "":
		_, err = s.lost(ctx, it, m.Name+"："+err.Error()+"，還沒動它")
		return false, err
	case err != nil:
		why = "部署前就有問題（" + err.Error() + "）"
	case p.Down:
		why = "部署前就有問題（家沒有回應）"
	case len(p.ours()) > 0: // 部署工具看到這種紅字會換回，換了也留不住，還會怪到這一件；跟版本無關的（資料、排程）不擋
		why = "健康檢查本來就有要處理的（" + strings.Join(p.ours(), "、") + "），先修好再上"
	}
	if err == nil {
		if run.Repo, err = s.Homes.Head(ctx, m); err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			if errors.Is(err, errUnreachable) && m.Follows == "" {
				_, err = s.lost(ctx, it, m.Name+"："+err.Error()+"，還沒動它")
				return false, err
			}
			if why == "" {
				why = "的程式資料夾看不出停在哪個 commit，壞了會不知道有沒有退乾淨（" + err.Error() + "）"
			}
		}
	}
	if why != "" && m.Follows == "" { // 還沒動就不好：不能怪這一件，也不能拿來當比較的標準
		s.stop(ctx, it, m.Name+why+"；還沒動它")
		return false, nil
	}
	run.Skipped = why
	it.Homes[m.Target], it.Lost = run, 0
	return true, nil
}

func (s *Ship) deployOne(ctx context.Context, it *Item) (busy bool, err error) {
	h, ok := s.Cfg.home(it.Target)
	if !ok {
		s.stop(ctx, it, "設定裡沒有「"+it.Target+"」這個家了")
		return false, nil
	}
	name := deployJob(it)
	if it.Homes == nil {
		it.Homes = map[string]*HomeRun{}
	}
	if !s.jobs.started(name) {
		for _, m := range s.group(h.Target) {
			if ok, err := s.before(ctx, it, m); !ok || err != nil {
				return it.State != StateDeploy, err
			}
		}
		if err := s.Store.Save(it); err != nil {
			return false, err
		}
		if run := it.Homes[h.Target]; run.Changed || runs(run.Before, it.Merge) {
			return s.deployed(ctx, it, h)
		}
		if ok, err := s.clear(ctx, it, h); !ok || err != nil {
			return false, err
		}
	}
	script, err := s.deployScript(ctx, it.Base)
	if err != nil {
		return false, err
	}
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.toolDir(), Env: deployEnv(it.Merge), Argv: []string{script, h.Target}, Max: s.deployMax()})
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	log := s.jobs.log(name)
	if err != nil {
		if errors.Is(err, errJobLost) {
			s.markHalf(it, h, log)
			if err := s.enter(it, StateDeploy, h.Name+"：部署做到一半斷了，查過版本再接著做"); err != nil {
				return false, err
			}
			s.jobs.forget(name) // 重做前會先查各家現在跑的版本
			return true, nil
		}
		if errors.Is(err, errJobTimeout) {
			err = fmt.Errorf("超過 %d 分鐘還沒做完，那支還在跑（關到一半比慢還糟，所以沒有關它）。之前上好的家照樣看著；它自己做完會接著做，確定卡死了照維運手冊收", int(s.deployMax().Minutes()))
		}
		s.stop(ctx, it, h.Name+"部署："+err.Error())
		return false, nil
	}
	if rc == rcBusy {
		s.jobs.forget(name)
		return false, s.inUse(ctx, it)
	}
	it.Busy = time.Time{}
	unseen := it.noteGuard(h.Target, log)
	if err := s.seen(ctx, it, h, log); err != nil {
		if stopped, err := s.lost(ctx, it, "部署之後"+err.Error()); !stopped || err != nil {
			return false, err
		}
		s.markHalf(it, h, log)
		return false, s.redoLater(it, name)
	}
	main := it.Homes[h.Target]
	if rc == rcGuard && unseen { // 部署本身有結果了，只是沒看成：照結果走，補看的事記在 it.Guard
		if rc = 1; main.Changed {
			rc = 0
		}
	}
	switch {
	case rc == 0 && main.Changed:
		it.Cut = 0
		return s.deployed(ctx, it, h)
	case rc == rcLink: // 其實換好了的話，過一下重看時就認得，不會重做
		return false, s.cut(ctx, it, h, name, log)
	case rc == 1 && strings.Contains(log, saidSwappedBack) && !(main.Changed && s.onlySkipped(it, h)):
		return true, s.fail(ctx, it, h.Name+"換上新版後檢查沒過，部署工具已經把它換回：\n"+tail(log, 12), false)
	case rc == 1 && main.Changed: // 只有跟著換的家沒換成（例如它的資料夾有人改到一半）：不是這一件的錯
		return s.deployed(ctx, it, h)
	}
	s.markHalf(it, h, log)
	what := map[int]string{0: "部署工具說好了，但" + h.Name + "跑的不是這一版", 1: h.Name + "還沒動就停了（不是這一件的錯）", 2: h.Name + "的部署用法或設定不對",
		3: h.Name + "換上新版沒過，而且換不回去", rcGuard: h.Name + "那台上要守著的服務少了"}[rc]
	if what == "" {
		what = fmt.Sprintf("%s的部署工具回了不認得的結束碼 %d", h.Name, rc)
	}
	if rc == 3 {
		it.Broke = what + "：\n" + tail(log, 12)
	}
	if s.stop(ctx, it, what+"：\n"+tail(log, 12)) {
		return false, s.redoLater(it, name)
	}
	return false, nil
}

// cut：部署時連線斷了，不是這一件的錯。記下斷在哪個家（重做前會先換回去），過一下重做；連續斷才找人。
func (s *Ship) cut(ctx context.Context, it *Item, h Home, name, log string) error {
	s.markHalf(it, h, log)
	it.Cut++
	it.Lost, it.LastProbe = 1, s.Now()
	if it.Cut >= cutLimit {
		it.Cut, it.Lost = 0, 0
		s.stop(ctx, it, fmt.Sprintf("部署%s時連線連續斷了 %d 次（不是這一件的錯）：\n%s", h.Name, cutLimit, tail(log, 12)))
	} else if err := s.waiting(it, fmt.Sprintf("部署%s時連線斷了（第 %d 次），等一下看清楚再重做", h.Name, it.Cut)); err != nil {
		return err
	}
	return s.redoLater(it, name)
}

const guardHold = "先補看那台上要守的服務（部署時斷線沒看成）"

// noteGuard：部署工具說沒看成要守的服務就記下來，之後補看。回這次有沒有這樣說。
func (it *Item) noteGuard(target, log string) bool {
	if !strings.Contains(log, saidGuardUnseen) {
		return false
	}
	it.Guard = &GuardLook{Target: target}
	return true
}

// guardSeen：補看上次沒看成的要守的服務。seen＝都在（或沒有要補看的）；少了、或一直看不到就停下來找人。
// 看不到時一分鐘試一次；停著時不看，繼續之後再看。
func (s *Ship) guardSeen(ctx context.Context, it *Item) (seen bool, err error) {
	g := it.Guard
	if g == nil {
		return true, nil
	}
	if s.paused().stuck() || g.Tries > 0 && s.since(g.At) < probeEvery {
		return false, nil
	}
	script, err := s.deployScript(ctx, it.Base)
	if err != nil {
		return false, err
	}
	h, _ := s.Cfg.home(g.Target)
	name := fmt.Sprintf("%04d-guard-%s", it.ID, g.Target)
	s.jobs.forget(name)
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.toolDir(), Env: deployEnv(it.Merge), Argv: []string{script, "--check-guard", g.Target}, Max: s.deployMax(), Kill: true})
	switch log := s.jobs.log(name); {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case err == nil && rc == 0:
		it.Guard = nil
		return true, s.Store.Save(it)
	case err == nil && rc == rcGuard: // 說過就算交給人了，繼續之後不再擋
		it.Guard = nil
		s.stop(ctx, it, h.Name+"那台上要守著的服務少了：\n"+tail(log, 12))
		return false, nil
	case err == nil && rc != rcLink && rc != rcBusy:
		it.Guard = nil
		s.stop(ctx, it, fmt.Sprintf("要補看%s那台上要守著的服務還在不在，但看不了（結束碼 %d），要人手看：\n%s", h.Name, rc, tail(log, 12)))
		return false, nil
	}
	if g.At, g.Tries = s.Now(), g.Tries+1; g.Tries >= lostLimit {
		g.Tries = 0
		s.stop(ctx, it, "部署"+h.Name+"時斷線，之後一直看不到那台上要守著的服務還在不在")
		return false, nil
	}
	it.Waited = guardHold
	return false, s.Store.Save(it) // 試過幾次一定要存
}

// clear：開始換一個家（連同跟著它換的）之前的最後一眼。先確定換上去之後退得回來、正本還是檢查過的那一個，最後看模式
// （前面看各家的狀況、試對話可能花了好幾分鐘）：沒有人叫停，模式還准換它。不行就先不開始，下一步 deploying 會照新的情況處理。
func (s *Ship) clear(ctx context.Context, it *Item, h Home) (bool, error) {
	for _, m := range s.group(h.Target) {
		if ok, err := s.canReturn(ctx, it, m); !ok || err != nil {
			return false, err
		}
	}
	if ok, err := s.stillLive(ctx, it); !ok || err != nil {
		return false, err
	}
	return s.look(ctx) && s.paused() == nil && s.allowed(h.Target), ctx.Err()
}

// canReturn 請部署工具先看：現在換上去的話，之後退不退得回來。退不回來就不上，等人處理。
func (s *Ship) canReturn(ctx context.Context, it *Item, m Home) (bool, error) {
	script, err := s.deployScript(ctx, it.Base)
	if err != nil {
		return false, err
	}
	name := fmt.Sprintf("%04d-canreturn-%s", it.ID, m.Target)
	s.jobs.forget(name) // 只看不動，每次都重看
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.toolDir(), Env: deployEnv(it.Merge), Argv: []string{script, "--check-rollback", m.Target}, Max: s.deployMax(), Kill: true})
	switch log := s.jobs.log(name); {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case err != nil || rc == rcLink:
		_, err = s.lost(ctx, it, m.Name+"：看不出換上去之後退不退得回來，還沒動它")
		return false, err
	case rc != 0:
		s.stop(ctx, it, m.Name+"換上去之後退不回來，先不上：\n"+tail(log, 6))
		return false, nil
	}
	return true, nil
}

// stillLive：正本還是檢查過的那一個。部署工具上的是正本最新的，多出來的東西沒有人檢查過。
func (s *Ship) stillLive(ctx context.Context, it *Item) (bool, error) {
	live, err := s.checkout().live(ctx)
	if err != nil {
		return false, err
	}
	if live != it.Merge {
		s.stop(ctx, it, fmt.Sprintf("正本被別的東西動過，再部署會帶上沒有檢查過的改動。這一件留在已經上的家就好：evergenie-ship keep %d；不要了：evergenie-ship undo %d", it.ID, it.ID))
		return false, nil
	}
	return true, nil
}

// redoLater：有人處理好、叫它繼續時要重做這次部署。停下來的事真的記住了才能這樣（記不住的話，留著結束碼，重開後會照它再停一次）。
func (s *Ship) redoLater(it *Item, name string) error {
	err := s.Store.Save(it)
	if err == nil {
		s.jobs.forget(name)
	}
	return err
}

// onlySkipped：沒換成的都是部署前就有問題的家。
func (s *Ship) onlySkipped(it *Item, h Home) bool {
	for _, m := range s.group(h.Target) {
		if run := it.Homes[m.Target]; !run.Changed && run.Skipped == "" {
			return false
		}
	}
	return true
}

func (s *Ship) noteUnchanged(it *Item, h Home) {
	for _, m := range s.group(h.Target) {
		if run := it.Homes[m.Target]; m.Follows != "" && !run.Changed && run.Skipped == "" {
			run.Skipped = "這次沒換成，照舊跑原本的版本"
		}
	}
}

// seen 部署完去看每個家真的跑哪一版，不只信部署工具說的。部署前就有問題的也看：工具照樣可能換了它，退的時候要一起退。
// 沒回應的不猜：部署工具換過它的執行檔、又沒說換回，就當成換過了（接下來的觀察會發現它沒回應而退）。
func (s *Ship) seen(ctx context.Context, it *Item, h Home, log string) error {
	for i, m := range s.group(h.Target) {
		run := it.Homes[m.Target]
		p, err := s.Homes.Probe(ctx, m, s.Now())
		if err != nil {
			if run.Skipped != "" {
				continue
			}
			return fmt.Errorf("看不到%s的狀況：%w", m.Name, err)
		}
		if !p.silent() {
			run.Changed = run.ours(it, p)
		} else if n := swappedTo(log); i+1 < n || i+1 == n && !strings.Contains(log, saidSwappedBack) && !strings.Contains(log, saidStuckSwap) {
			run.Changed = true
		}
		run.At = s.Now()
	}
	it.Lost = 0
	return s.Store.Save(it)
}

// placed 確認換上去的家真的是從設定裡的那個程式資料夾部署的：它的 HEAD 要是這一版。不是就停：設定寫錯的話，壞了會查錯地方，
// 以為內容退乾淨了。
func (s *Ship) placed(ctx context.Context, it *Item, h Home) (bool, error) {
	for _, m := range s.group(h.Target) {
		run := it.Homes[m.Target]
		if !run.Changed {
			continue
		}
		head, err := s.Homes.Head(ctx, m)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if errors.Is(err, errUnreachable) {
			_, err = s.lost(ctx, it, m.Name+"："+err.Error()+"，看不到它的程式資料夾")
			return false, err
		}
		if err == nil && head == it.Merge {
			continue
		}
		if err == nil {
			err = errors.New("停在 " + short(head))
		}
		run.Repo = "看錯地方" // 之前記的也是從那裡讀的，退回時改比版本
		s.stop(ctx, it, fmt.Sprintf("%s已經換成這一版了，但設定的程式資料夾 %s 不是這一版（%v）：設定的 repo 可能寫錯。改好設定、重開上線程式再繼續", m.Name, tilde(m.Repo), err))
		return false, nil
	}
	return true, nil
}

// deployed：這個家好了，換同一批的下一個；都好了就開始觀察。
func (s *Ship) deployed(ctx context.Context, it *Item, h Home) (busy bool, err error) {
	if ok, err := s.placed(ctx, it, h); !ok || err != nil {
		if s.paused().stuck() && err == nil { // 等人改設定；繼續之後再看一次，不重做部署
			err = s.redoLater(it, deployJob(it))
		}
		return false, err
	}
	s.noteUnchanged(it, h)
	list, soak := s.batch(it, h.Target)
	for i, m := range list {
		if m.Target == h.Target && i+1 < len(list) {
			it.Target = list[i+1].Target
			return true, s.enter(it, StateDeploy, list[i+1].Name)
		}
	}
	if until := s.Now().Add(soak); it.SoakUntil.Before(until) { // 換別的家的時候發現要多看一陣子的（rose），不能縮短
		it.SoakUntil = until
	}
	it.LastProbe, it.Bad, it.Lost = time.Time{}, 0, 0
	return true, s.enter(it, StateSoak, "看到 "+it.SoakUntil.In(s.Cfg.loc).Format("15:04"))
}

// watch 看一次換過的家：比上線前差、連續幾次都差就退回。moved＝開始退回或停下來了；ok＝這次每個家都好。
// 有的家連不到、有的家壞了：壞的照算，不等連不到的那個。skip 是現在不看的（正在換的）。
func (s *Ship) watch(ctx context.Context, it *Item, skip ...Home) (moved, ok bool, err error) {
	now := s.Now()
	var bad, lost, odd, loud string
	for _, h := range s.Cfg.Homes {
		run := it.Homes[h.Target]
		if slices.ContainsFunc(skip, func(m Home) bool { return m.Target == h.Target }) {
			continue
		}
		if run == nil || !run.Changed || run.Skipped != "" { // 部署前就有問題的家沒有可以比的標準
			continue
		}
		if run.At.After(now) || run.Looked.After(now) { // 時鐘往回跳過
			run.At, run.Looked = now, now
		}
		since := now.Add(-time.Hour) // 最多看一小時，觀察過夜時才不會越積越多
		if run.At.After(since) {
			since = run.At
		}
		p, err := s.Homes.Probe(ctx, h, since)
		if ctx.Err() != nil {
			return false, false, ctx.Err()
		}
		if err != nil {
			lost = h.Name + "：" + err.Error()
			continue
		}
		if !p.silent() && !runs(p.Version, it.Merge) { // 有人繞過這支、直接部署了別的：不知道要退回哪裡，交給人
			odd = h.Name + "跑的不是這一件的版本（" + p.Version + "），有人直接部署或換回過"
			continue
		}
		why, unsure, err := s.judge(ctx, it, h, p)
		if err == nil && why == "" && unsure == "" && !run.Talked && run.Baseline.Talk {
			why, unsure, err = s.tryTalk(ctx, it, h)
		}
		if err != nil {
			return false, false, err
		}
		if unsure != "" {
			lost = unsure
		}
		if noise := run.hear(p); noise != "" {
			loud = h.Name + "：" + noise
			s.logf("%s %s（還在增加，第 %d 次）", it.title(), loud, run.Noise)
			if run.Noise >= badLimit {
				why = noise
				it.Bad = badLimit // 已經分開看到好幾次了，不用再湊
			}
		}
		if why != "" {
			bad = h.Name + "：" + why
		}
	}
	it.LastProbe = now
	if it.Bad++; bad == "" {
		it.Bad = 0
	}
	if it.Lost++; lost == "" {
		it.Lost = 0
	}
	if bad != "" {
		s.logf("%s 觀察到不對（連續第 %d 次）：%s", it.title(), it.Bad, bad)
	}
	switch {
	case it.Bad >= badLimit:
		return true, false, s.fail(ctx, it, "上線後"+bad, false)
	case odd != "":
		s.stop(ctx, it, odd)
		return true, false, nil
	case it.Lost >= lostLimit:
		s.stop(ctx, it, "觀察到一半看不到狀況了，不知道好不好（"+lost+"）")
		return true, false, nil
	}
	if left := s.left(it); it.Rise != "" && len(left) > 0 { // 可能是這一版寫壞的：不自己往下一個家上，等人說繼續或退
		var names []string
		for _, h := range left {
			names = append(names, h.Name)
		}
		why := it.Rise + "\n" + roseWhy + "所以沒有自動退回。\n還沒上其他家（" + strings.Join(names, "、") + "），在等你：請負責的秘書看是哪一筆。不是這一版寫的，就叫它繼續（evergenie-ship resume）；" +
			fmt.Sprintf("是的話跟秘書說「退掉第 %d 件」", it.ID)
		it.Rise = ""
		s.stop(ctx, it, why)
		return true, false, nil
	}
	return false, it.Bad == 0 && it.Lost == 0 && loud == "", s.Store.Save(it)
}

const talkAgain = 10 * time.Minute // 有對話卡住時，測試對話剛回過這麼久以內就不用再試

// judge 拿一個家現在的樣子跟上線前比：bad＝變差了；unsure＝現在分不出來。跟這一版無關的只記下來提醒。觀察與退回之後的確認都用這一套。
func (s *Ship) judge(ctx context.Context, it *Item, h Home, p Probe) (bad, unsure string, err error) {
	run := it.Homes[h.Target]
	c := p.compare(run.Baseline)
	for _, note := range c.notes {
		run.remind(note)
	}
	s.rose(it, h, c.rise)
	if c.bad != "" || !c.stuck {
		return c.bad, "", nil
	}
	if run.Baseline.Talk && s.since(run.TalkAt) >= talkAgain {
		if bad, unsure, err = s.tryTalk(ctx, it, h); bad != "" {
			bad = "上線前沒有對話卡住，現在有一個，而且" + bad
		}
		if bad != "" || unsure != "" || err != nil {
			return bad, unsure, err
		}
	}
	run.remind("上線後有一個對話卡住（" + stuckCheck + "），看起來不是這一版的錯，請負責的秘書看一下")
	return "", "", nil
}

// rose：上線前沒有、上線後才冒出來的「資料寫壞」「排程」紅字。這支分不出是不是這一版寫壞的，資料也可能已經寫了、退程式不一定對：
// 不自動退，每個家每一種請人看一次，並且多觀察一段。還有家沒上的話記在 it.Rise，watch 會停下來等人決定。
const roseWhy = "可能是這一版寫壞的，也可能剛好碰上。資料可能已經寫進去了，只退程式不一定會好，"

func (s *Ship) rose(it *Item, h Home, ids []string) {
	run := it.Homes[h.Target]
	for _, id := range ids {
		if slices.Contains(run.Rose, id) {
			continue
		}
		run.Rose = append(run.Rose, id)
		what := "上線後才" + notOurs[id] + "，上線前沒有"
		run.remind(what + "；當時已經請你看過")
		until := s.Now().Add(time.Duration(s.Cfg.Soak.Other) * time.Minute)
		if it.SoakUntil.Before(until) {
			it.SoakUntil = until
		}
		s.logf("%s %s：%s", it.title(), h.Name, what)
		if it.State != StateRolling {
			it.Rise = strings.TrimPrefix(it.Rise+"\n"+h.Name+what, "\n")
			if len(s.left(it)) > 0 {
				continue
			}
		}
		then := fmt.Sprintf("所以沒有自動退回；先多觀察 %d 分鐘。", s.Cfg.Soak.Other)
		if it.State == StateRolling {
			then = "這一件本來就在退回了，退完請再看一次好了沒。"
		}
		s.post(Message{Key: fmt.Sprintf("ship-%d-rose-%s-%s", it.ID, h.Target, id), Kind: sdk.CategoryApprove, Urgent: true, Task: it.Task, Title: it.title() + "上線後，" + h.Name + strings.TrimPrefix(what, "上線後"),
			Body: roseWhy + then,
			Todo: fmt.Sprintf("請負責的秘書看是哪一筆、是不是這一版寫的；是的話跟秘書說「退掉第 %d 件」", it.ID), Options: []string{optSeen}})
	}
}

// tryTalk 跟剛換過的家試一句話。沒回的話，再找一個對照的家（還沒換的，或換過而且回過的）試：它有回＝是這個家的問題（why）；
// 它也不回＝多半是模型服務斷線，分不出來（unsure），不能怪這一件。
func (s *Ship) tryTalk(ctx context.Context, it *Item, h Home) (why, unsure string, err error) {
	key := func(who string, m Home) string {
		return fmt.Sprintf("ship-%d-%s-%s-%d", it.ID, who, m.Target, s.Now().Unix())
	}
	terr := s.Homes.Talk(ctx, h, key("after", h))
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if terr == nil {
		it.Homes[h.Target].Talked, it.Homes[h.Target].TalkAt = true, s.Now()
		return "", "", nil
	}
	if errors.Is(terr, errUnreachable) {
		return "", h.Name + "：" + terr.Error(), nil
	}
	var fresh, talked []Home
	for _, m := range s.Cfg.Homes {
		switch run := it.Homes[m.Target]; {
		case m.Target == h.Target:
		case run == nil || !run.Changed && run.Baseline.Talk:
			fresh = append(fresh, m)
		case run.Changed && run.Talked:
			talked = append(talked, m)
		}
	}
	quiet := ""
	for i, m := range append(fresh, talked...) {
		if i == 2 { // 一次最多等 6 分鐘，不一個一個問完
			break
		}
		cerr := s.Homes.Talk(ctx, m, key("control", m))
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if cerr == nil {
			quiet = ""
			break
		}
		quiet = m.Name
	}
	if quiet != "" {
		return "", h.Name + "的測試對話沒有回，但拿來對照的" + quiet + "也沒有回，可能是模型服務斷線：" + terr.Error(), nil
	}
	return "測試對話：" + terr.Error(), "", nil
}

// soaking 觀察：時間到、都好，就上其他家或走完。
func (s *Ship) soaking(ctx context.Context, it *Item, held *Pause) (bool, error) {
	now := s.Now()
	if s.since(it.LastProbe) < probeEvery {
		return false, nil
	}
	if most := max(s.soakFor(it), time.Duration(max(s.Cfg.Soak.Final, s.Cfg.Soak.Other))*time.Minute); it.SoakUntil.Sub(now) > most { // 時鐘往回跳過
		it.SoakUntil = now.Add(most)
	}
	moved, ok, err := s.watch(ctx, it)
	if moved || err != nil {
		return moved, err
	}
	if seen, err := s.guardSeen(ctx, it); err != nil || !seen { // 沒看到之前照樣觀察，只是不走完、也不上別的家
		return false, err
	}
	if !ok || now.Before(it.SoakUntil) || held.stuck() {
		return false, nil
	}
	var left []Home
	for _, h := range s.stage(1) {
		if it.Homes[h.Target] == nil {
			left = append(left, h)
		}
	}
	if len(left) == 0 {
		return true, s.finish(ctx, it)
	}
	if held != nil {
		return false, s.waiting(it, "暫停中：開發家看過沒事，還沒上其他家")
	}
	if until, ok := s.Cfg.room(now, s.stageNeed(it, left, time.Duration(s.Cfg.Soak.Final)*time.Minute)); !ok {
		return false, s.waiting(it, "開發家看過沒事，離安靜時段太近，等到 "+until.Format("01-02 15:04")+" 再上其他家")
	}
	if ok, err := s.stillLive(ctx, it); !ok || err != nil {
		return false, err
	}
	it.Target = left[0].Target
	return true, s.enter(it, StateDeploy, left[0].Name)
}

// fail 開始退回：換過的家全部換回去，再把正本上的這一件撤掉。
func (s *Ship) fail(ctx context.Context, it *Item, why string, byOwner bool) error {
	it.Failure, it.ByOwner, it.Asked, it.Lost, it.LastProbe = tilde(why), byOwner, false, 0, time.Time{}
	it.Broke, it.Busy, it.Cut = "", time.Time{}, 0
	moved := false
	for _, run := range it.Homes {
		run.Swapped, run.Restored, run.Tries, run.Tried, run.Gave = false, false, 0, time.Time{}, ""
		moved = moved || run.Changed || run.Half
	}
	until, quiet := s.Cfg.quietUntil(s.Now())
	switch {
	case !moved || byOwner:
	case quiet:
		s.post(Message{Key: fmt.Sprintf("ship-%d-late", it.ID), Kind: sdk.CategoryApprove, Urgent: true, Task: it.Task, Title: it.title() + "上線後有問題，早上才會退回",
			Body: it.Failure + "\n現在是不重開任何家的時段，" + until.Format("15:04") + " 會自動退回。", Todo: "急著要好的話，請秘書現在就退", Options: []string{optSeen}})
	case s.paused().stuck():
		s.post(Message{Key: fmt.Sprintf("ship-%d-worse", it.ID), Kind: sdk.CategoryApprove, Urgent: true, Task: it.Task, Title: it.title() + "停著的時候又變差了，正在退回",
			Body: it.Failure + "\n連得到的家會自己退回上線前的版本；之前停下來的原因還沒解除，仍然要看。", Todo: "請秘書看一下", Options: []string{optSeen}})
	}
	return s.enter(it, StateRolling, it.Failure)
}

// rolling 退回：照上線的反順序把每個家換回去。連不到的先跳過、過一下再試，不擋別的家；每個家都有結果之後，
// 有退不回去的才停下來找人（說清楚哪些退了、哪些沒有），都好了才撤正本。
func (s *Ship) rolling(ctx context.Context, it *Item, held *Pause) (bool, error) {
	if it.Asked {
		if held.stuck() {
			return false, nil
		}
		it.Asked = false // 有人處理過、叫它繼續了
		for _, run := range it.Homes {
			run.Tries, run.Gave = 0, ""
		}
	}
	if s.resting(it) {
		return false, nil
	}
	if name := deployJob(it); s.jobs.started(name) { // 部署超過時限、還沒做完就要退：等它停下來，兩支不能同時換同一個家
		if s.jobs.busy(name) {
			return false, s.waiting(it, "部署的那支還在跑，等它停下來再退回")
		}
		rc, done := s.jobs.exit(name)
		if h, ok := s.Cfg.home(it.Target); ok && !(done && (rc == 0 || strings.Contains(s.jobs.log(name), saidSwappedBack))) {
			s.markHalf(it, h, s.jobs.log(name))
		}
		return true, s.redoLater(it, name)
	}
	pending := false
	for i := len(s.Cfg.Homes) - 1; i >= 0; i-- {
		h := s.Cfg.Homes[i]
		run := it.Homes[h.Target]
		if run == nil || run.Restored || run.Gave != "" {
			continue
		}
		if run.Tries > 0 && s.since(run.Tried) < probeEvery {
			pending = true
			continue
		}
		why, err := s.restore(ctx, it, h)
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		case errors.Is(err, errQuiet):
			until, _ := s.Cfg.quietUntil(s.Now())
			return false, s.waiting(it, "安靜時段不重開家，等到 "+until.Format("01-02 15:04")+" 再退回")
		case errors.Is(err, errInUse):
			return false, s.inUse(ctx, it)
		case isLater(err):
			run.Tried = s.Now()
			if run.Tries++; run.Tries >= lostLimit {
				run.Gave = err.Error()
			} else {
				pending = true
			}
			s.logf("%s：%s 還沒退好（第 %d 次）：%v", it.title(), h.Name, run.Tries, err)
			if err := s.Store.Save(it); err != nil {
				return false, err
			}
			continue
		case err != nil:
			return false, err
		case why != "":
			run.Gave = why
		default:
			run.Restored, run.Half = true, false
			s.logf("%s：%s 是上線前的 %s", it.title(), h.Name, orUnknown(run.Before))
		}
		return true, s.Store.Save(it)
	}
	if pending {
		return false, nil
	}
	var good, left []string
	for _, h := range s.Cfg.Homes {
		if run := it.Homes[h.Target]; run != nil && run.Gave != "" {
			left = append(left, h.Name+"："+run.Gave)
		} else if run != nil && run.Swapped {
			good = append(good, h.Name)
		}
	}
	if len(left) > 0 {
		it.Asked = true
		if len(good) == 0 {
			good = []string{"沒有"}
		}
		s.stop(ctx, it, "要退回，但有的家退不好。\n已經退好的："+strings.Join(good, "、")+"\n還沒退好的：\n"+strings.Join(left, "\n")+"\n正本還沒撤，等這幾個家處理好再繼續。")
		return false, nil
	}
	if seen, err := s.guardSeen(ctx, it); err != nil || !seen {
		return false, err
	}
	if ok, err := s.dropFromLive(ctx, it); err != nil || !ok {
		return err == nil && !s.resting(it) && !s.paused().stuck(), err
	}
	m := s.Store.Memo()
	to, title := StateUndone, "退掉了"
	if !it.ByOwner {
		to, title = StateRolled, "上線後有問題，已經自動退回"
		m.Streak = 0
		if err := s.Store.SaveMemo(m); err != nil {
			s.logf("記不下連續幾件：%v", err)
		}
	}
	s.post(Message{Key: fmt.Sprintf("ship-%d-rolled", it.ID), Kind: sdk.CategoryDone, Routine: true, Task: it.Task, Title: it.title() + title,
		Body: it.Failure + "\n換過的家都回到上線前的樣子（版本、程式資料夾與健康檢查都看過），正本裡的這一件也撤掉了；後面的件照常排隊。"})
	if !it.ByOwner {
		s.post(Message{Key: fmt.Sprintf("ship-%d-rolled-agent", it.ID), ToAgent: true, Task: it.Task, Title: it.title() + "上線後壞了，已退回",
			Body: it.Failure + "\n要再上的話：修好、從現在的 live/main 重做一個分支（原本的 commit 已經被撤掉，直接重交合不進去）再交。"})
	}
	return true, s.enter(it, to, it.Failure)
}

var (
	errQuiet = errors.New("安靜時段不重開家")
	errInUse = errors.New("另一支部署工具在動")
)

// restore 讓一個家回到上線前的樣子。都空＝好了；why＝退不回去，要人處理；isLater(err)＝現在看不出來，等一下再試。
// 每次都先看家現在跑哪一版，不只信紀錄：剛換好、還沒記下來就出事的家也要退；已經換回的不能再換一次（bin.prev 只有一份）。
func (s *Ship) restore(ctx context.Context, it *Item, h Home) (why string, err error) {
	run := it.Homes[h.Target]
	p, err := s.Homes.Probe(ctx, h, s.Now())
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	untouched := run.Skipped != "" && !run.Changed && !run.Half // 部署前就有問題、也沒換它的家，看不到不擋路
	if err != nil {
		if untouched {
			return "", nil
		}
		return "", later(err.Error())
	}
	if !run.Swapped && !s.jobs.started(rollbackJob(it, h)) {
		switch {
		case run.ours(it, p):
			run.Changed = true
		case run.Half:
		case p.silent() && run.Changed:
		case p.silent() && untouched:
			return "", nil
		case p.silent():
			return "", later("家沒有回應，看不出跑的是哪一版")
		case p.Version == run.Before || run.Before == "": // 還沒換到它，或部署工具已經自己換回
			return s.wentBack(ctx, it, h, p)
		default:
			return "跑的不是這一件的版本（" + p.Version + "），有人直接部署或換回過", nil
		}
		if _, quiet := s.Cfg.quietUntil(s.Now()); quiet {
			return "", errQuiet
		}
	}
	if !run.Swapped {
		if why, err := s.swapBack(ctx, it, h); why != "" || err != nil {
			return why, err
		}
		run.Swapped = true
		if err := s.Store.Save(it); err != nil {
			return "", err
		}
		if p, err = s.Homes.Probe(ctx, h, s.Now()); err != nil {
			return "", later("換回了，但" + err.Error())
		}
	}
	return s.wentBack(ctx, it, h, p)
}

// wentBack 看一個家是不是真的回到上線前：版本、程式資料夾的內容（官方套件直接從那裡讀）、健康狀況都要對。
func (s *Ship) wentBack(ctx context.Context, it *Item, h Home, p Probe) (why string, err error) {
	run := it.Homes[h.Target]
	switch {
	case p.silent():
		return "", later("換回上一版了，但家沒有回應")
	case p.Version != run.Before && (run.Before != "" || run.ours(it, p)):
		return fmt.Sprintf("退回之後跑的是「%s」，不是上線前的「%s」", p.Version, orUnknown(run.Before)), nil
	}
	if run.Repo != "" {
		head, err := s.Homes.Head(ctx, h)
		if err != nil {
			return "", later("看不出程式資料夾有沒有退回：" + err.Error())
		}
		if head != run.Repo && !runs(run.Before, head) {
			return fmt.Sprintf("執行檔是上線前那一版了，但程式資料夾的內容（官方套件、看板檔）停在 %s，不是上線前的 %s", short(head), short(run.Repo)), nil
		}
	}
	if run.Skipped == "" {
		bad, unsure, err := s.judge(ctx, it, h, p)
		switch {
		case err != nil:
			return "", err
		case bad != "":
			return "", later("換回上一版了，但還是有問題（" + bad + "）")
		case unsure != "": // 版本、內容都回到上線前了，剩下的多半是模型服務斷線，不是退不好
			run.remind(unsure)
		}
	}
	return "", nil
}

func rollbackJob(it *Item, h Home) string { return fmt.Sprintf("%04d-rollback-%s", it.ID, h.Target) }

// swapBack 用部署工具換回上一版。why 空＝工具說換回了（或本來就沒有東西可以換回），呼叫的人還要自己看過才算。
func (s *Ship) swapBack(ctx context.Context, it *Item, h Home) (why string, err error) {
	name := rollbackJob(it, h)
	script, err := s.deployScript(ctx, it.Base)
	if err != nil {
		return "", err
	}
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.toolDir(), Env: deployEnv(it.Merge), Argv: []string{script, "--rollback", h.Target}, Max: s.deployMax()})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	log := s.jobs.log(name)
	if !errors.Is(err, errJobTimeout) {
		s.jobs.forget(name)
	}
	if it.noteGuard(h.Target, log) && rc == rcGuard { // 換回做完了，只是沒看成要守的服務；有沒有真的換回，呼叫的人會看
		rc = 0
	}
	switch {
	case errors.Is(err, errJobLost):
		return "", later("換回做到一半斷了") // 下一次先查版本再決定要不要重做
	case err != nil:
		return "換回上一版：" + err.Error(), nil
	case rc == rcBusy:
		return "", errInUse
	case rc == rcLink:
		return "", later("換回時連線斷了") // 做到一半的，下一次會接著做
	case rc != 0 && !(rc == 1 && strings.Contains(log, saidNoPrev)):
		return fmt.Sprintf("退不回上一版（結束碼 %d），現在可能還跑著有問題的版本：\n%s", rc, tail(log, 12)), nil
	}
	return "", nil
}

// dropFromLive 把這一件從正本撤掉、推到複本；ok＝正本已經沒有這一件的東西。
func (s *Ship) dropFromLive(ctx context.Context, it *Item) (ok bool, err error) {
	r := s.checkout()
	live, err := r.live(ctx)
	if err != nil {
		return false, err
	}
	if in, err := r.ancestor(ctx, it.Merge, live); err != nil {
		return false, err
	} else if !in {
		return true, nil // 還沒推上去
	}
	if it.Revert != "" {
		if in, err := r.ancestor(ctx, it.Revert, live); err == nil && in {
			if err := s.mirror(ctx, live); err != nil {
				it.Asked, err = s.lost(ctx, it, "正本撤掉了，但另一台的複本推不到："+err.Error())
				if it.Asked && err == nil {
					err = s.Store.Save(it)
				}
				return false, err
			}
			return true, nil
		}
	}
	name := fmt.Sprintf("%04d-check-revert-%s", it.ID, short(live))
	parent := ""
	if it.Revert != "" {
		parent, _ = r.rev(ctx, it.Revert+"^1")
	}
	if parent != live { // 還沒做，或做完之後正本又動了
		if err := r.clean(ctx, live); err != nil {
			return false, err
		}
		why := "上線後有問題，由上線程式自動撤掉。"
		if it.ByOwner {
			why = "有人要求退掉，由上線程式撤掉。"
		}
		rev, err := r.revert(ctx, it.Merge, fmt.Sprintf("撤掉第 %d 件：%s\n\n%s\n\nThis reverts commit %s.", it.ID, it.Summary, why, it.Merge))
		if err != nil {
			it.Asked = true
			s.stop(ctx, it, "家都換回了，但正本撤不乾淨："+err.Error())
			return false, nil
		}
		it.Revert = rev
		if err := s.Store.Save(it); err != nil {
			return false, err
		}
	}
	if !r.sameTree(ctx, it.Revert, it.Base) { // 中間隔了別的東西：撤完的樣子沒有人測過
		why, err := s.runCheck(ctx, it, name, func() error { return r.clean(ctx, it.Revert) })
		if err != nil {
			return false, err
		}
		if why != "" {
			s.jobs.forget(name)
			it.Asked = true
			s.stop(ctx, it, "家都換回了，但撤掉之後的正本檢查沒過，還沒推："+why)
			return false, nil
		}
	}
	if err := r.push(ctx, "origin", it.Revert, true); err != nil {
		return false, err
	}
	return false, nil // 下一輪確認真的在正本上，再推複本
}

// requests 處理要退的與到此為止的：還沒上線的直接取消、正在上線或觀察的馬上退回；已經上完的照一般的件排隊做。
func (s *Ship) requests(ctx context.Context, items []*Item) (bool, error) {
	for _, u := range items {
		if u.Kind == KindChange || u.State != StateQueued {
			continue
		}
		var victim *Item
		for _, it := range items {
			if it.ID == u.Undo {
				victim = it
			}
		}
		if victim == nil {
			return true, s.giveBack(ctx, u, fmt.Sprintf("沒有第 %d 件", u.Undo))
		}
		if victim.State == StateDeploy && s.jobs.started(deployJob(victim)) {
			if err := s.waiting(u, "那一件正在部署到一半，等它換完"); err != nil {
				return true, err
			}
			continue
		}
		if u.Kind == KindKeep {
			if victim.State != StateDeploy && victim.State != StateSoak {
				return true, s.giveBack(ctx, u, fmt.Sprintf("第 %d 件現在是「%s」，不是正在上線的", victim.ID, stateWords[victim.State]))
			}
			if victim.Guard != nil { // 還不知道要守的服務在不在，不能就這樣收掉
				if err := s.waiting(u, guardHold); err != nil {
					return true, err
				}
				continue
			}
			if err := s.enter(victim, StateDone, "到此為止，不再上其他家："+u.Summary); err != nil {
				return true, err
			}
			return true, s.enter(u, StateDone, "")
		}
		switch {
		case victim.State == StateDone && victim.Merge != "":
			if p := s.Store.Paused(); p != nil { // 退已經走完的要往正本寫、再部署一輪，停著時不做
				if err := s.waiting(u, "停著，解除之後才會退（"+p.Reason+"）"); err != nil {
					return true, err
				}
			}
			continue
		case victim.State == StateRolling:
			return true, s.enter(u, StateDone, "那一件已經在退回了")
		case victim.State.final():
			why := fmt.Sprintf("第 %d 件現在是「%s」，沒有東西要退", victim.ID, stateWords[victim.State])
			if victim.Hand {
				why = fmt.Sprintf("第 %d 件是人手放進正本的，找不到是哪個 commit 帶進去的，這裡退不掉，要人手退", victim.ID)
			}
			return true, s.giveBack(ctx, u, why)
		case victim.State.shipped():
			if err := s.fail(ctx, victim, u.Summary, true); err != nil {
				return true, err
			}
		default:
			note := "還沒上線就取消了："
			if victim.State == StateWaiting {
				note = "這支沒有上它，取消了（正本裡沒看到它；如果有人把它改寫過再放進去，要人手退）："
			}
			s.dropChecks(victim)
			if err := s.enter(victim, StateUndone, note+u.Summary); err != nil {
				return true, err
			}
		}
		return true, s.enter(u, StateDone, fmt.Sprintf("第 %d 件已經處理", victim.ID))
	}
	return false, nil
}
