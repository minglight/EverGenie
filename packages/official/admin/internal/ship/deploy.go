package ship

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 部署工具（scripts/deploy.sh）說的話：結束碼 1 有「換上去沒過、已經換回」跟「還沒動就停了」兩種，只有前一種該怪這一件。
// TestDeployScriptStillSaysTheseWords 守著那支腳本還這樣說。
const (
	saidSwappedBack = "→ 自動換回上一版"
	saidKeptPrev    = "已留下 bin.prev/"        // 之後 bin/ 就可能是新的了
	saidNoPrev      = "沒有可以換回的上一版"           // 已經換回過，或還沒動
	saidRestored    = "已把 bin.prev/ 換回 bin/" // 執行檔真的換回了，後面沒過的是檢查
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

// stageNeed 是上這一批要留多久：部署、觀察，再加壞了退回來的時間；這整段都不能碰到安靜時段。
func (s *Ship) stageNeed(it *Item, homes []Home, soak time.Duration) time.Duration {
	n := 0
	for _, h := range homes {
		if run := it.Homes[h.Target]; run == nil || !run.Changed {
			n++
		}
	}
	return time.Duration(n)*time.Duration(s.Cfg.Check.DeployMinutes)*time.Minute + soak + rollBuffer
}

func (s *Ship) deployScript(ctx context.Context, sha string) (string, error) {
	tools, err := s.checkout().worktree(ctx, s.toolDir(), sha)
	return filepath.Join(tools.dir, "scripts", "deploy.sh"), err
}

// deployEnv：用手上這份（上線前那一版）部署工具，不要它自己換成剛推上去的那一份。
var deployEnv = []string{"EVERGENIE_DEPLOY_SELF_UPDATE=0"}

// deploying 部署到 Target。正在換的一定等它換完；還沒開始的，暫停或安靜時段就先不開始，但這一件已經換過的家照樣看著。
func (s *Ship) deploying(ctx context.Context, it *Item, paused bool) (bool, error) {
	if s.jobs.started(deployJob(it)) {
		return true, s.deployOne(ctx, it)
	}
	hold := ""
	if paused {
		hold = "暫停中"
	} else if until, quiet := s.Cfg.quietUntil(s.Now()); quiet {
		hold = "安靜時段不重開家，等到 " + until.Format("01-02 15:04")
	}
	if hold == "" {
		return true, s.deployOne(ctx, it)
	}
	if s.Now().Sub(it.LastProbe) >= probeEvery {
		_ = s.trace(ctx, it)
		if moved, _, err := s.watch(ctx, it); moved || err != nil {
			return moved, err
		}
	}
	return false, s.waiting(it, hold)
}

func deployJob(it *Item) string { return fmt.Sprintf("%04d-deploy-%s", it.ID, it.Target) }

// trace 查還沒確定的家真的跑哪一版（部署斷在中間時，紀錄可能還沒寫）。回看不出來的原因，空＝都查到了。
func (s *Ship) trace(ctx context.Context, it *Item) (missing string) {
	for _, h := range s.Cfg.Homes {
		run := it.Homes[h.Target]
		if run == nil || run.Changed {
			continue
		}
		p, err := s.Homes.Probe(ctx, h, s.Now())
		switch {
		case err == nil && !p.Down && p.Version != "":
			if runs(p.Version, it.Merge) && !runs(run.Before, it.Merge) {
				run.Changed, run.Half, run.At = true, false, s.Now()
			}
		case run.Skipped != "": // 部署前就看不到的家，看不到不擋路
		case err != nil:
			missing = h.Name + "：" + err.Error()
		default:
			missing = h.Name + "：家沒有回應，看不出跑哪一版"
		}
	}
	return missing
}

// markHalf 記下斷在哪個家：部署工具照順序換，每換一個家先說一次「已留下 bin.prev/」，最後說的那個就是斷掉時正在換的。
func (s *Ship) markHalf(it *Item, h Home, log string) {
	n := 0
	for _, m := range s.group(h.Target) {
		if n++; n == strings.Count(log, saidKeptPrev) {
			if run := it.Homes[m.Target]; run != nil && !run.Changed {
				run.Half = true
			}
		}
	}
}

func (s *Ship) deployOne(ctx context.Context, it *Item) error {
	h, ok := s.Cfg.home(it.Target)
	if !ok {
		s.stop(ctx, it, "設定裡沒有「"+it.Target+"」這個家了")
		return nil
	}
	name := deployJob(it)
	if it.Homes == nil {
		it.Homes = map[string]*HomeRun{}
	}
	if !s.jobs.started(name) {
		for _, m := range s.group(h.Target) {
			run := it.Homes[m.Target]
			if run != nil && run.Skipped != "" {
				continue
			}
			if run != nil { // 停下來之後再繼續：重做前先看現在跑的是哪一版
				p, err := s.Homes.Probe(ctx, m, s.Now())
				if err != nil {
					s.stop(ctx, it, m.Name+"："+err.Error())
					return nil
				}
				run.Changed = runs(p.Version, it.Merge) && !runs(run.Before, it.Merge)
				if run.Half = run.Half && !run.Changed; run.Half { // 不先換回就重做，部署工具會拿半新的執行檔蓋掉唯一的退路
					if ok, err := s.swapBack(ctx, it, m); !ok || err != nil {
						return err
					}
					run.Half = false
					if err := s.Store.Save(it); err != nil {
						return err
					}
				}
				continue
			}
			p, err := baseline(ctx, s.Homes, m, s.Now(), fmt.Sprintf("ship-%d-before-%s", it.ID, m.Target))
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || p.Down { // 還沒動就不好：不能怪這一件，也不能拿來當比較的標準
				why := "家沒有回應"
				if err != nil {
					why = err.Error()
				}
				if m.Follows != "" {
					it.Homes[m.Target] = &HomeRun{Before: p.Version, Baseline: p, Skipped: "部署前就" + why}
					continue
				}
				s.stop(ctx, it, m.Name+"部署前就有問題（"+why+"），還沒動它")
				return nil
			}
			if len(p.Errors) > 0 { // 部署工具看到任何紅字都會換回，換了也留不住，還會怪到這一件
				why := "健康檢查本來就有要處理的（" + strings.Join(p.Errors, "、") + "）"
				if m.Follows != "" {
					it.Homes[m.Target] = &HomeRun{Before: p.Version, Baseline: p, Skipped: why}
					continue
				}
				s.stop(ctx, it, m.Name+why+"，先修好再上；還沒動它")
				return nil
			}
			it.Homes[m.Target] = &HomeRun{Before: p.Version, Baseline: p}
		}
		if err := s.Store.Save(it); err != nil {
			return err
		}
		if run := it.Homes[h.Target]; run.Changed || runs(run.Before, it.Merge) {
			if run.Changed {
				s.noteUnchanged(it, h)
			}
			return s.deployed(ctx, it, h)
		}
	}
	script, err := s.deployScript(ctx, it.Base)
	if err != nil {
		return err
	}
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.toolDir(), Env: deployEnv, Argv: []string{script, h.Target}, Max: 3 * time.Duration(s.Cfg.Check.DeployMinutes) * time.Minute})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	log := s.jobs.log(name)
	if err != nil {
		if errors.Is(err, errJobLost) {
			s.markHalf(it, h, log)
			s.jobs.forget(name) // 重做前會先查各家現在跑的版本
			return s.enter(it, StateDeploy, h.Name+"：部署做到一半斷了，查過版本再接著做")
		}
		s.stop(ctx, it, h.Name+"部署："+err.Error())
		return nil
	}
	if err := s.seen(ctx, it, h); err != nil {
		s.markHalf(it, h, log)
		s.jobs.forget(name)
		s.stop(ctx, it, "部署之後"+err.Error())
		return nil
	}
	main := it.Homes[h.Target]
	switch {
	case rc == 0 && main.Changed:
		return s.deployed(ctx, it, h)
	case rc == 1 && strings.Contains(log, saidSwappedBack) && !(main.Changed && s.onlySkipped(it, h)):
		return s.fail(ctx, it, h.Name+"換上新版後檢查沒過，部署工具已經把它換回：\n"+tail(log, 12), false)
	case rc == 1 && main.Changed: // 只有跟著換的家沒換成（例如它的資料夾有人改到一半）：不是這一件的錯
		s.noteUnchanged(it, h)
		return s.deployed(ctx, it, h)
	}
	s.markHalf(it, h, log)
	s.jobs.forget(name) // 有人處理好、叫它繼續時要重做
	what := map[int]string{0: "部署工具說好了，但" + h.Name + "跑的不是這一版", 1: h.Name + "還沒動就停了（不是這一件的錯）", 2: h.Name + "的部署用法或設定不對",
		3: h.Name + "換上新版沒過，而且換不回去", 4: h.Name + "那台上要守著的服務少了"}[rc]
	if what == "" {
		what = fmt.Sprintf("%s的部署工具回了不認得的結束碼 %d", h.Name, rc)
	}
	s.stop(ctx, it, what+"：\n"+tail(log, 12))
	return nil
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
func (s *Ship) seen(ctx context.Context, it *Item, h Home) error {
	for _, m := range s.group(h.Target) {
		run := it.Homes[m.Target]
		p, err := s.Homes.Probe(ctx, m, s.Now())
		if err != nil {
			if run.Skipped != "" {
				continue
			}
			return fmt.Errorf("看不到%s的狀況：%w", m.Name, err)
		}
		run.Changed = runs(p.Version, it.Merge) && !runs(run.Before, it.Merge)
		run.At = s.Now()
	}
	return s.Store.Save(it)
}

// deployed：這個家好了，換同一批的下一個；都好了就開始觀察。
func (s *Ship) deployed(ctx context.Context, it *Item, h Home) error {
	list, soak := s.stage(0), s.soakFor(it)
	if h.Target != list[0].Target {
		list, soak = s.stage(1), time.Duration(s.Cfg.Soak.Final)*time.Minute
	}
	for i, m := range list {
		if m.Target == h.Target && i+1 < len(list) {
			it.Target = list[i+1].Target
			return s.enter(it, StateDeploy, list[i+1].Name)
		}
	}
	it.SoakUntil, it.LastProbe, it.Bad, it.Lost = s.Now().Add(soak), time.Time{}, 0, 0
	return s.enter(it, StateSoak, "看到 "+it.SoakUntil.In(s.Cfg.loc).Format("15:04"))
}

// watch 看一次換過的家：比上線前差、連續幾次都差就退回。moved＝狀態變了或停下來了；ok＝這次每個家都好。
func (s *Ship) watch(ctx context.Context, it *Item) (moved, ok bool, err error) {
	now := s.Now()
	bad, lost := "", ""
	for _, h := range s.Cfg.Homes {
		run := it.Homes[h.Target]
		if run == nil || !run.Changed || run.Skipped != "" { // 部署前就有問題的家沒有可以比的標準
			continue
		}
		since := now.Add(-time.Hour) // 跟上線前一樣看一小時，觀察過夜時才不會越積越多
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
		if !p.Down && !runs(p.Version, it.Merge) { // 有人繞過這支、直接部署了別的：不知道要退回哪裡，交給人
			s.stop(ctx, it, h.Name+"跑的不是這一件的版本（"+orUnknown(p.Version)+"），有人直接部署或換回過")
			return true, false, nil
		}
		why := p.worse(run.Baseline)
		if why == "" && !run.Talked && run.Baseline.Talk {
			if err := s.Homes.Talk(ctx, h, fmt.Sprintf("ship-%d-after-%s-%d", it.ID, h.Target, it.Bad)); err != nil {
				if ctx.Err() != nil {
					return false, false, ctx.Err()
				}
				why = "測試對話：" + err.Error()
			} else {
				run.Talked = true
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
	case it.Lost >= lostLimit:
		s.stop(ctx, it, "觀察到一半看不到狀況了，不知道好不好（"+lost+"）")
		return true, false, nil
	}
	return false, it.Bad == 0 && it.Lost == 0, s.Store.Save(it)
}

// soaking 觀察：時間到、都好，就上其他家或走完。
func (s *Ship) soaking(ctx context.Context, it *Item, paused bool) (bool, error) {
	now := s.Now()
	if now.Sub(it.LastProbe) < probeEvery {
		return false, nil
	}
	moved, ok, err := s.watch(ctx, it)
	if moved || err != nil {
		return moved, err
	}
	if !ok || now.Before(it.SoakUntil) {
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
	if paused {
		return false, s.waiting(it, "暫停中：開發家看過沒事，還沒上其他家")
	}
	if until, ok := s.Cfg.room(now, s.stageNeed(it, left, time.Duration(s.Cfg.Soak.Final)*time.Minute)); !ok {
		return false, s.waiting(it, "開發家看過沒事，離安靜時段太近，等到 "+until.Format("01-02 15:04")+" 再上其他家")
	}
	live, err := s.checkout().live(ctx)
	if err != nil {
		return false, err
	}
	if live != it.Merge {
		s.stop(ctx, it, fmt.Sprintf("正本被別的東西動過，再部署會帶上沒有檢查過的改動。這一件留在已經上的家就好：evergenie-ship keep %d；不要了：evergenie-ship undo %d", it.ID, it.ID))
		return false, nil
	}
	it.Target = left[0].Target
	return true, s.enter(it, StateDeploy, left[0].Name)
}

// fail 開始退回：換過的家全部換回去，再把正本上的這一件撤掉。
func (s *Ship) fail(ctx context.Context, it *Item, why string, byOwner bool) error {
	it.Failure, it.ByOwner, it.Traced, it.Lost, it.LastProbe = tilde(why), byOwner, false, 0, time.Time{}
	if until, quiet := s.Cfg.quietUntil(s.Now()); quiet && s.toRestore(it) != nil {
		s.post(Message{Key: fmt.Sprintf("ship-%d-late", it.ID), Kind: sdk.CategoryApprove, Urgent: true, Task: it.Task, Title: it.title() + "上線後有問題，早上才會退回",
			Body: it.Failure + "\n現在是不重開任何家的時段，" + until.Format("15:04") + " 會自動退回。", Todo: "急著要好的話，請秘書現在就退", Options: []string{optSeen}})
	}
	return s.enter(it, StateRolling, it.Failure)
}

// toRestore 是下一個要換回去的家（照上線的反順序）；沒有就 nil。
func (s *Ship) toRestore(it *Item) *Home {
	for i := len(s.Cfg.Homes) - 1; i >= 0; i-- {
		h := s.Cfg.Homes[i]
		if run := it.Homes[h.Target]; run != nil && (run.Changed || run.Half) && !run.Restored {
			return &h
		}
	}
	return nil
}

func (s *Ship) rolling(ctx context.Context, it *Item) (bool, error) {
	if !it.Traced { // 不只信紀錄：剛換好、還沒記下來就出事的家也要退
		if s.Now().Sub(it.LastProbe) < probeEvery {
			return false, nil
		}
		missing := s.trace(ctx, it)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		it.Traced, it.LastProbe = missing == "", s.Now()
		if !it.Traced {
			if it.Lost++; it.Lost >= lostLimit {
				it.Lost = 0
				s.stop(ctx, it, "要退，但不知道換到哪了（"+missing+"）")
				return false, nil
			}
		}
		return it.Traced, s.Store.Save(it)
	}
	if h := s.toRestore(it); h != nil {
		if until, quiet := s.Cfg.quietUntil(s.Now()); quiet {
			return false, s.waiting(it, "安靜時段不重開家，等到 "+until.Format("01-02 15:04")+" 再退回")
		}
		return true, s.restore(ctx, it, *h)
	}
	if ok, err := s.dropFromLive(ctx, it); err != nil || !ok {
		return true, err
	}
	m := s.Store.Memo()
	to, title := StateUndone, "照你說的退掉了"
	if !it.ByOwner {
		to, title = StateRolled, "上線後有問題，已經自動退回"
		m.Streak = 0
		if err := s.Store.SaveMemo(m); err != nil {
			s.logf("記不下連續幾件：%v", err)
		}
	}
	s.post(Message{Key: fmt.Sprintf("ship-%d-rolled", it.ID), Kind: sdk.CategoryDone, Task: it.Task, Title: it.title() + title,
		Body: it.Failure + "\n換過的家都回到上線前的版本，正本裡的這一件也撤掉了；後面的件照常排隊。"})
	if !it.ByOwner {
		s.post(Message{Key: fmt.Sprintf("ship-%d-rolled-agent", it.ID), ToAgent: true, Task: it.Task, Title: it.title() + "上線後壞了，已退回",
			Body: it.Failure + "\n要再上的話：修好、從現在的 live/main 重做一個分支（原本的 commit 已經被撤掉，直接重交合不進去）再交。"})
	}
	return true, s.enter(it, to, it.Failure)
}

// restore 把一個家換回上一版。
func (s *Ship) restore(ctx context.Context, it *Item, h Home) error {
	run := it.Homes[h.Target]
	if !s.jobs.started(rollbackJob(it, h)) { // 重做前先查版本：bin.prev 只有一份，換回兩次會換錯
		p, err := s.Homes.Probe(ctx, h, s.Now())
		if err != nil {
			s.stop(ctx, it, "要退回"+h.Name+"，但"+err.Error())
			return nil
		}
		if p.Version == run.Before && p.Version != "" && !run.Half {
			run.Restored = true
			return s.Store.Save(it)
		}
		if !p.Down && p.Version != run.Before && !runs(p.Version, it.Merge) {
			s.stop(ctx, it, "要退回"+h.Name+"，但它跑的不是這一件的版本（"+orUnknown(p.Version)+"），有人直接部署或換回過")
			return nil
		}
	}
	if ok, err := s.swapBack(ctx, it, h); !ok || err != nil {
		return err
	}
	run.Restored, run.Half = true, false
	s.logf("%s：%s 換回 %s", it.title(), h.Name, run.Before)
	return s.Store.Save(it)
}

func rollbackJob(it *Item, h Home) string { return fmt.Sprintf("%04d-rollback-%s", it.ID, h.Target) }

// swapBack 用部署工具換回上一版；ok＝家好好地跑著上線前那一版。不是就停下來找人。
// 看家真的怎樣，不只看結束碼：前端有改時，工具會拿新的打包檔名去比換回的舊看板，好好的也說沒過；已經換回過的它也說失敗。
func (s *Ship) swapBack(ctx context.Context, it *Item, h Home) (ok bool, err error) {
	run, name := it.Homes[h.Target], rollbackJob(it, h)
	script, err := s.deployScript(ctx, it.Base)
	if err != nil {
		return false, err
	}
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.toolDir(), Env: deployEnv, Argv: []string{script, "--rollback", h.Target}, Max: 3 * time.Duration(s.Cfg.Check.DeployMinutes) * time.Minute})
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	log := s.jobs.log(name)
	if !errors.Is(err, errJobTimeout) {
		s.jobs.forget(name)
	}
	if errors.Is(err, errJobLost) {
		return false, nil // 下一輪先查版本再決定要不要重做
	}
	failed := fmt.Sprintf("%s退不回上一版（結束碼 %d），現在可能還跑著有問題的版本：\n%s", h.Name, rc, tail(log, 12))
	if err != nil || rc != 0 && !(rc == 1 && strings.Contains(log, saidNoPrev)) && !(rc == 3 && strings.Contains(log, saidRestored)) {
		s.stop(ctx, it, failed)
		return false, nil
	}
	p, err := s.Homes.Probe(ctx, h, s.Now())
	if err != nil {
		s.stop(ctx, it, failed+"\n"+err.Error())
		return false, nil
	}
	if back := p.Version == run.Before && p.Version != "" || run.Before == "" && !p.Down && !runs(p.Version, it.Merge); !back {
		s.stop(ctx, it, fmt.Sprintf("%s退回之後跑的是「%s」，不是上線前的「%s」", h.Name, orUnknown(p.Version), orUnknown(run.Before)))
		return false, nil
	}
	if why := p.worse(run.Baseline); rc != 0 && run.Skipped == "" && why != "" {
		s.stop(ctx, it, h.Name+"換回上一版了，但還是有問題（"+why+"）：\n"+tail(log, 12))
		return false, nil
	}
	return true, nil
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
				s.stop(ctx, it, "正本撤掉了，但另一台的複本推不到："+err.Error())
				return false, nil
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
		rev, err := r.revert(ctx, it.Merge, fmt.Sprintf("撤掉第 %d 件：%s\n\n%s\n\nThis reverts commit %s.", it.ID, it.Summary, "上線後有問題或主人要退，由上線程式撤掉。", it.Merge))
		if err != nil {
			s.stop(ctx, it, "家都換回了，但正本撤不乾淨："+err.Error())
			return false, nil
		}
		it.Revert = rev
		if err := s.Store.Save(it); err != nil {
			return false, err
		}
	}
	if !r.sameTree(ctx, it.Revert, it.Base) { // 中間隔了別的東西：撤完的樣子沒有人測過
		why, err := s.runCheck(ctx, name, func() error { return r.clean(ctx, it.Revert) })
		if err != nil {
			return false, err
		}
		if why != "" {
			s.jobs.forget(name)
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
			continue // 正在換到一半：等它換完
		}
		if u.Kind == KindKeep {
			if victim.State != StateDeploy && victim.State != StateSoak {
				return true, s.giveBack(ctx, u, fmt.Sprintf("第 %d 件現在是「%s」，不是正在上線的", victim.ID, stateWords[victim.State]))
			}
			if err := s.enter(victim, StateDone, "到此為止，不再上其他家："+u.Summary); err != nil {
				return true, err
			}
			return true, s.enter(u, StateDone, "")
		}
		switch {
		case victim.State == StateDone && victim.Merge != "":
			continue
		case victim.State == StateRolling:
			return true, s.enter(u, StateDone, "那一件已經在退回了")
		case victim.State.final():
			return true, s.giveBack(ctx, u, fmt.Sprintf("第 %d 件現在是「%s」，沒有東西要退", victim.ID, stateWords[victim.State]))
		case victim.State.shipped():
			if err := s.fail(ctx, victim, "主人要退："+u.Summary, true); err != nil {
				return true, err
			}
		default:
			for _, name := range []string{"check-%s", "check-%s-old", "web-%s"} {
				s.jobs.kill(fmt.Sprintf("%04d-"+name, victim.ID, short(victim.Merge)))
			}
			if err := s.enter(victim, StateUndone, "還沒上線就取消了："+u.Summary); err != nil {
				return true, err
			}
		}
		return true, s.enter(u, StateDone, fmt.Sprintf("第 %d 件已經處理", victim.ID))
	}
	return false, nil
}
