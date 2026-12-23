package ship

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/minglight/evergenie/packages/official/admin/internal/run"
	"github.com/minglight/evergenie/sdk"
)

// Ship 是上線程式：一次只推進一件的一步。
type Ship struct {
	Cfg    *Config
	Store  Store
	Homes  Homes
	Asker  Asker
	Notify Notifier
	Tasks  TaskSource
	Owner  OwnerCheck
	Now    func() time.Time
	Log    io.Writer

	jobs    jobs
	fails   int       // 連續幾次因為環境問題（連不上、寫不進去）沒走成
	halted  *Pause    // 停下來的記號寫不進硬碟時先記在這裡：這一支不再動任何家，直到寫得進去
	held    int       // 上次有幾則通知送不出去
	flushAt time.Time // 送不出去的下次什麼時候再試
	loose   []Message // 寫不進 outbox 的通知（硬碟滿了）；這時最需要說話
	step    atomic.Int64
	netWait time.Duration // 測試用：git 連網路最多等多久
	mode    atomic.Value  // 執行中的模式，寫進心跳用
}

// New 用正式的零件組一支；self 是這支執行檔的位置（引擎放在它旁邊）。
func New(cfg *Config, self string, log io.Writer) *Ship {
	s := &Ship{Cfg: cfg, Store: Store{cfg.Root()}, Now: time.Now, Log: log, Owner: noProof{}, Tasks: liveTasks{cfg}, Notify: liveNotify{cfg}}
	s.Homes = liveHomes{cfg, time.Now}
	bin := cfg.Review.EngineBin
	if bin == "" {
		bin = defaultEngine(self)
	}
	s.Asker = engineAsker{bin: bin}
	s.jobs = jobs{dir: s.logs(), poll: time.Second}
	return s
}

const (
	probeEvery  = time.Minute
	badLimit    = 3 // 連續幾次不健康才算壞：重開後頭一兩次可能還在暖機
	lostLimit   = 5
	failLimit   = 10
	roundLimit  = 2 // 同一張單退過這麼多次，再交就要主人看
	rollBuffer  = 15 * time.Minute
	loopEvery   = 5 * time.Second
	afterErrors = 30 * time.Second
)

func (s *Ship) logs() string    { return filepath.Join(s.Store.Root, "logs") }
func (s *Ship) checkout() repo  { return repo{dir: s.Cfg.Checkout, wait: s.netWait} }
func (s *Ship) toolDir() string { return filepath.Join(s.Store.Root, "work", "tools") }

func (s *Ship) logf(format string, args ...any) {
	if s.Log != nil {
		fmt.Fprintf(s.Log, "%s %s\n", s.Now().In(s.Cfg.loc).Format("2006-01-02 15:04:05"), tilde(fmt.Sprintf(format, args...)))
	}
}

// Serve 是常駐迴圈；同一個進度資料夾只會有一支在跑。
func (s *Ship) Serve(ctx context.Context) error {
	unlock, err := s.Store.lock("serve.lock", false)
	if err != nil {
		return err
	}
	defer unlock()
	s.logf("上線程式開始，模式 %s", s.Cfg.Mode)
	s.mode.Store(s.Cfg.Mode)
	if why := s.Cfg.lonely(); why != "" {
		s.logf("%s", why)
	}
	stopBeat := s.startBeat(ctx)
	defer stopBeat()
	pruned := ""
	for {
		if day := s.Now().Format("2006-01-02"); day != pruned {
			pruned = day
			s.prune()
		}
		s.step.Store(time.Now().UnixNano())
		busy, err := s.Step(ctx)
		s.step.Store(0)
		if ctx.Err() != nil {
			s.logf("上線程式停下；做到一半的下次接著做")
			return nil
		}
		wait := time.Duration(0)
		if err != nil {
			wait = afterErrors
			s.trouble(ctx, err)
		} else {
			s.fails = 0
			if !busy {
				wait = loopEvery
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// startBeat 每分鐘寫一次心跳；開發家的 admin 套件看到它停了會通知主人（run.ShipBeat）。一次完整檢查可以跑幾個小時，
// 所以不能等走完一步才寫；但一步卡得比最長的檢查還久，就不再寫，讓人來看。
func (s *Ship) startBeat(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	limit := 5 * s.checkMax()
	beat := func() {
		if at := s.step.Load(); at != 0 && time.Since(time.Unix(0, at)) > limit {
			return
		}
		mode, _ := s.mode.Load().(string)
		if err := writeJSON(filepath.Join(s.Store.Root, run.ShipBeatName), run.ShipBeat{At: s.Now(), Mode: mode}); err != nil {
			s.logf("寫不了心跳：%v", err)
		}
	}
	beat()
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				beat()
			}
		}
	}()
	return func() { cancel(); <-done }
}

const keepLogs = 30 * 24 * time.Hour

// prune 清掉一個月前的輸出（一次完整檢查的輸出有好幾 MB）；隊伍的紀錄檔很小，一直留著。
func (s *Ship) prune() {
	files, _ := filepath.Glob(filepath.Join(s.logs(), "[0-9]*"))
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && s.Now().Sub(info.ModTime()) > keepLogs {
			_ = os.RemoveAll(f)
		}
	}
}

// trouble 是環境的問題（連不上正本、寫不進硬碟）：先重試，一直不好才停下來找人。
func (s *Ship) trouble(ctx context.Context, err error) {
	s.logf("這一步沒走成，等一下再試：%v", err)
	if s.fails++; s.fails == failLimit {
		s.stop(ctx, nil, "一直走不下去："+err.Error())
	}
}

// Step 推進一步；busy＝還有事可以馬上接著做。
func (s *Ship) Step(ctx context.Context) (busy bool, err error) {
	defer s.flush(ctx) // 這一步要說的、之前沒送到的，存好狀態之後一起送
	if s.halted != nil && s.Store.SetPause(*s.halted) == nil {
		s.halted = nil
	}
	s.look(ctx)
	pause := s.paused()
	items, err := s.Store.List()
	if err != nil {
		if pause.stuck() {
			return false, nil
		}
		return false, err
	}
	if !pause.stuck() {
		for _, it := range items { // 有人叫它繼續了：上次停下來的記號不用再留
			if it.StuckID != "" {
				it.StuckID = ""
				if err := s.Store.Save(it); err != nil {
					return false, err
				}
			}
		}
	}
	if done, err := s.requests(ctx, items); done || err != nil {
		return true, err
	}
	var active, next *Item
	for _, it := range items {
		switch {
		case it.State.final():
		case it.State == StateWaiting:
			if moved, err := s.askedOwner(ctx, it); moved || err != nil {
				return true, err
			}
		case it.State != StateQueued:
			if active == nil || it.rank() > active.rank() {
				active = it
			}
		case next == nil || (it.Kind == KindUndo && next.Kind != KindUndo): // 要退的先做
			next = it
		}
	}
	if active == nil {
		if pause != nil {
			return false, nil // 暫停：只排隊
		}
		if s.publishDue(s.Now()) {
			return true, s.weekly(ctx)
		}
		if next == nil {
			return false, nil
		}
		return true, s.enter(next, StateMerging, "")
	}
	if pause != nil && active.State != StateDeploy && active.State != StateSoak && active.State != StateRolling { // 已經上去的還是要看著、壞了還是要退
		if pause.stuck() {
			return false, nil
		}
		return false, s.waiting(active, "暫停中")
	}
	if pause == nil && next != nil && next.Kind == KindUndo && active.rank() == 0 { // 主人要退的先做；還沒動到家的那一件之後重來
		if err := s.yield(active); err != nil {
			return true, err
		}
		return true, s.enter(next, StateMerging, "")
	}
	before := active.State
	defer func() {
		if pause.stuck() { // 停著時只看、只退，沒有往前走就不要一直轉
			busy = active.State != before
		}
	}()
	switch active.State {
	case StateMerging:
		return true, s.merging(ctx, active)
	case StateChecking:
		return true, s.checking(ctx, active)
	case StateGraded:
		return s.graded(ctx, active)
	case StateLanding:
		return s.landing(ctx, active)
	case StateDeploy:
		return s.deploying(ctx, active, pause)
	case StateSoak:
		return s.soaking(ctx, active, pause)
	case StateRolling:
		return s.rolling(ctx, active, pause)
	}
	return false, fmt.Errorf("第 %d 件的狀態「%s」不認得", active.ID, active.State)
}

// paused 是現在為什麼停著；停下來的記號寫不進硬碟時看記憶體裡的。
func (s *Ship) paused() *Pause {
	if s.halted != nil {
		return s.halted
	}
	return s.Store.Paused()
}

// look 從設定檔重讀現在的模式：改了馬上算數，不用重開服務（其他欄位要重開才算）。每一步開始、寫進正本之前、
// 開始部署每個家之前都看一次。設定檔壞了就停下來找人，不沿用舊的模式；已經換過的家照樣看著、壞了照樣退。
func (s *Ship) look(ctx context.Context) bool {
	c, err := LoadConfig(s.Cfg.path)
	if err != nil && pause(ctx, s.jobs.poll) { // 可能剛好有人正在存檔，隔一下再讀一次
		c, err = LoadConfig(s.Cfg.path)
	}
	if err != nil {
		s.Cfg.Mode = ""
		s.mode.Store("")
		why := tilde("設定檔有問題，不知道現在是哪個模式，先不往下做：" + err.Error())
		if now := s.paused(); !now.stuck() || !strings.Contains(now.Reason, why) {
			s.stop(ctx, nil, why)
		}
		return false
	}
	if s.Cfg.Mode != c.Mode {
		s.logf("模式是 %s", c.Mode)
		s.Cfg.Mode = c.Mode
		s.mode.Store(c.Mode)
	}
	return true
}

// allowed：現在的模式准不准換這個家。
func (s *Ship) allowed(target string) bool {
	switch s.Cfg.Mode {
	case ModeAll:
		return true
	case ModeWorkshop:
		return target == s.Cfg.Homes[0].Target
	}
	return false
}

// rank：同時有好幾件在做時先做哪個。已經動到正本或家的先做完（後來才點頭的紅級不能插隊），再來是主人要退的。
func (it *Item) rank() int {
	switch {
	case it.State.shipped():
		return 2
	case it.Kind == KindUndo:
		return 1
	}
	return 0
}

// yield 讓還沒動到家的這一件先停，checkout 讓給要退的那一件；之後從合併重來。
func (s *Ship) yield(it *Item) error {
	s.dropChecks(it)
	return s.enter(it, StateMerging, "要先退別件，這一件之後重來")
}

// dropChecks 關掉這一件還在跑的檢查。
func (s *Ship) dropChecks(it *Item) {
	for _, name := range []string{"check-%s", "check-%s-old", "web-%s"} {
		name = fmt.Sprintf("%04d-"+name, it.ID, short(it.Merge))
		s.jobs.kill(name)
		s.jobs.forget(name)
	}
}

// enter 換到下一步並存檔。
func (s *Ship) enter(it *Item, to State, note string) error {
	now := s.Now()
	it.State, it.Since, it.Note, it.Waited, it.Lost = to, now, note, "", 0
	it.History = append(it.History, Step{At: now, State: to, Note: note})
	s.logf("%s：%s %s", it.title(), stateWords[to], note)
	return s.Store.Save(it)
}

// waiting 記下在等什麼（給 status 看），沒變就不寫。停在這一件時不蓋掉停下來的原因。
func (s *Ship) waiting(it *Item, why string) error {
	if it.StuckID != "" {
		return s.Store.Save(it)
	}
	if it.Waited == why {
		return nil
	}
	it.Waited = why
	return s.Store.Save(it)
}

// giveBack 退給交件的人：改好再交是新的一件。
func (s *Ship) giveBack(ctx context.Context, it *Item, why string) error {
	body := why
	if it.Kind == KindChange {
		body += fmt.Sprintf("\n分支 %s 修好後再交一次。完整輸出在 %s/%04d-*。", it.Branch, tilde(s.logs()), it.ID)
	}
	s.post(Message{Key: fmt.Sprintf("ship-%d-returned", it.ID), ToAgent: true, Task: it.Task, Title: it.title() + "退回，沒有上線", Body: body})
	return s.enter(it, StateReturned, why)
}

// stop 停下整個隊伍等人處理；it 停在原來那一步，resume 之後從那裡接著做。停著時又發現別的，補在原因後面、再通知一次；
// 同一個原因只說一次。回有沒有真的停（ctx 取消＝我們自己要停了，看不到東西不能怪家，也不能停隊伍）。
func (s *Ship) stop(ctx context.Context, it *Item, why string) bool {
	if ctx.Err() != nil {
		return false
	}
	why = tilde(why)
	p := Pause{Kind: pauseStuck, Reason: why, At: s.Now()}
	title := "自動上線停下來了，要看一下"
	if it != nil {
		p.Item = it.ID
		title += "：" + it.title()
	}
	known := false
	now := s.paused()
	if now.stuck() {
		if known = strings.Contains(now.Reason, why); known {
			p = *now
		} else {
			p.Item, p.At, p.Reason = now.Item, now.At, now.Reason+"\n後來又發現："+why
		}
	}
	if !known {
		s.post(Message{Key: fmt.Sprintf("ship-stuck-%d-%d", p.Item, s.Now().UnixNano()), Kind: sdk.CategoryApprove, Urgent: true, Title: title, Body: why,
			Todo: "請秘書照維運手冊「上線程式」處理，處理好再叫它繼續（evergenie-ship resume）", Options: []string{optSeen}})
		s.logf("停下來：%s", why)
	}
	if it != nil {
		it.Waited, it.StuckID = saidStuck+p.Reason, strconv.FormatInt(s.Now().UnixNano(), 36)
		if err := s.Store.Save(it); err != nil { // 原因一樣也要存：這一步剛查到的（換到哪、斷在哪）不能掉
			s.logf("記不下停在哪：%v", err)
		}
	}
	if err := s.Store.SetPause(p); err != nil {
		s.logf("寫不了停下來的記號，這一支先不動任何家：%v", err)
		s.halted = &p
	} else {
		s.halted = nil
	}
	s.fails = 0
	s.flush(ctx)
	return true
}

// ---- 合併 ----

func (s *Ship) merging(ctx context.Context, it *Item) error {
	r := s.checkout()
	live, err := r.live(ctx)
	if err != nil {
		return err
	}
	it.Base, it.Merge, it.SameTree, it.Scanned, it.Checked, it.Reviews, it.Opaque = live, "", false, false, false, nil, nil
	it.Grade, it.Reasons, it.LockWait, it.LockTold = "", nil, 0, false
	if it.Kind == KindUndo {
		return s.mergeUndo(ctx, it)
	}
	ref := fmt.Sprintf("refs/ship/%d", it.ID)
	if _, err := r.net(ctx, "fetch", "-q", "--no-tags", it.Repo, "+refs/heads/"+it.Branch+":"+ref); isLater(err) {
		return err
	} else if err != nil {
		return s.giveBack(ctx, it, "抓不到交件的分支："+err.Error())
	}
	if ok, err := r.ancestor(ctx, it.SHA, ref); err != nil || !ok {
		return s.giveBack(ctx, it, "分支在交件之後改寫過，找不到交件時的 commit "+short(it.SHA))
	}
	if ok, err := r.ancestor(ctx, it.SHA, live); err != nil {
		return err
	} else if ok {
		return s.giveBack(ctx, it, "這個 commit 已經在正本裡了，沒有東西要上")
	}
	if err := r.clean(ctx, live); err != nil {
		return err
	}
	message := fmt.Sprintf("%s %s\n\nShip-Item: %d", it.Task, it.Summary, it.ID)
	_, merr := r.run(ctx, "merge", "--no-ff", "--no-commit", it.SHA)
	conflicts, err := r.zlines(ctx, "diff", "-z", "--name-only", "--diff-filter=U")
	if err != nil {
		return err
	}
	var real []string
	for _, p := range conflicts {
		if !strings.HasPrefix(p, distDir) {
			real = append(real, p)
		}
	}
	switch {
	case len(real) > 0:
		return s.giveBack(ctx, it, "跟現在的正本衝突，請先合併 live 的 main 再交："+strings.Join(real, "、"))
	case merr != nil && len(conflicts) == 0:
		return s.giveBack(ctx, it, "合併不了："+merr.Error())
	}
	rebuild := len(conflicts) > 0
	if !rebuild { // 兩邊都改了前端：檔案沒衝突，打包結果也不會對
		if rebuild, err = bothTouchedWeb(ctx, r, live, it.SHA); err != nil {
			return err
		}
	}
	if rebuild {
		if why, err := s.rebuildDist(ctx, it, live); err != nil || why != "" {
			if why != "" {
				return s.giveBack(ctx, it, why)
			}
			return err
		}
	}
	if _, err := r.run(ctx, "commit", "-q", "--no-verify", "-m", message); err != nil {
		return err
	}
	if it.Merge, err = r.rev(ctx, "HEAD"); err != nil {
		return err
	}
	return s.enter(it, StateChecking, "")
}

var webRE = regexp.MustCompile(`^web/|^packages/.*/pages/|^` + regexp.QuoteMeta(distDir))

func bothTouchedWeb(ctx context.Context, r repo, live, sha string) (bool, error) {
	base, err := r.run(ctx, "merge-base", live, sha)
	if err != nil {
		return false, err
	}
	for _, side := range []string{live, sha} {
		files, err := changes(ctx, r, base, side)
		if err != nil {
			return false, err
		}
		touched := false
		for _, c := range files {
			touched = touched || webRE.MatchString(c.Path) || webRE.MatchString(c.From)
		}
		if !touched {
			return false, nil
		}
	}
	return true, nil
}

// rebuildDist：看板打包結果衝突（或兩邊都改了前端）時重新打包，不手動挑。why 不空＝退件。
func (s *Ship) rebuildDist(ctx context.Context, it *Item, live string) (why string, err error) {
	r := s.checkout()
	if _, err := r.run(ctx, "checkout", "-q", "--force", live, "--", distDir); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%04d-dist-%s", it.ID, short(live))
	s.jobs.forget(name) // 合併每次都從頭來，不接著等
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: r.dir, Argv: []string{"make", "web"}, Max: 30 * time.Minute, Kill: true})
	if ctx.Err() != nil {
		s.jobs.kill(name)
		return "", ctx.Err()
	}
	if err != nil || rc != 0 {
		return "合併後看板打包不起來：\n" + tail(s.jobs.log(name), 12), nil
	}
	_, err = r.run(ctx, "add", "-A", "--", distDir)
	return "", err
}

func (s *Ship) mergeUndo(ctx context.Context, it *Item) error {
	r := s.checkout()
	victim, err := s.Store.Get(it.Undo)
	if err != nil {
		return err
	}
	if ok, err := r.ancestor(ctx, victim.Merge, it.Base); err != nil {
		return err
	} else if !ok || victim.State != StateDone {
		return s.giveBack(ctx, it, fmt.Sprintf("第 %d 件不在現在的正本裡，沒有東西要退", it.Undo))
	}
	if err := r.clean(ctx, it.Base); err != nil {
		return err
	}
	target := victim.Merge
	if victim.Hand && victim.Merge == victim.SHA { // 人手直接快轉進正本的：整條分支當成一件來撤
		if target, err = r.squash(ctx, victim.Base, victim.SHA); err != nil {
			return err
		}
	}
	rev, err := r.revert(ctx, target, fmt.Sprintf("退掉第 %d 件：%s\n\n%s\n\nThis reverts commit %s.\nShip-Item: %d", victim.ID, victim.Summary, it.Summary, victim.Merge, it.ID))
	if err != nil {
		_ = r.clean(ctx, it.Base)
		return s.giveBack(ctx, it, "後來的改動跟這一件纏在一起，退不乾淨，要人手改："+err.Error())
	}
	it.Merge, it.SameTree = rev, r.sameTree(ctx, rev, victim.Base)
	return s.enter(it, StateChecking, "")
}

// ---- 檢查與審查 ----

var toolRE = regexp.MustCompile(`(?i)^(scripts|\.github)(/|$)|(^|/)(gnu)?makefile$|\.mk$`)

func (s *Ship) checking(ctx context.Context, it *Item) error {
	r := s.checkout()
	files, err := changes(ctx, r, it.Base, it.Merge)
	if err != nil {
		return err
	}
	if len(it.Shots) == 0 && it.Kind == KindChange && screens(files) {
		return s.giveBack(ctx, it, "改到畫面，但沒有附截圖：請在開發家看過、截圖後用 --shot 附上")
	}
	tools, err := r.worktree(ctx, s.toolDir(), it.Base) // 用現在正本那一版的腳本，不用交件裡的
	if err != nil {
		return err
	}
	if !it.Scanned {
		opaque, err := scanRange(ctx, r, tools, it.Base, it.Merge)
		if isHit(err) {
			return s.giveBack(ctx, it, "有不能公開的東西：\n"+err.Error())
		}
		if err != nil {
			return err
		}
		it.Scanned, it.Opaque = true, opaque
		if err := s.Store.Save(it); err != nil {
			return err
		}
	}

	it.Grade, it.Reasons = "", nil
	it.gradeFiles(files)
	if len(it.Opaque) > 0 {
		it.raise(Red, "有"+opaqueWhy+"（"+strings.Join(firstFew(it.Opaque, 3), "、")+"），公開前也要人看過")
	}
	if it.Kind == KindUndo {
		if err := it.gradeContent(ctx, r, files); err != nil {
			return err
		}
		victim, err := s.Store.Get(it.Undo)
		if err != nil {
			return err
		}
		it.easeUndo(victim)
		if it.SameTree {
			it.Checked = true
			return s.enter(it, StateGraded, "退完跟那一件上線前一模一樣，不用重測")
		}
	} else {
		if err := it.gradeContent(ctx, r, files); err != nil {
			return err
		}
		if err := it.gradeTests(ctx, r, files); err != nil {
			return err
		}
		it.gradeTask(ctx, s.Tasks)
		if err := s.gradeRounds(it); err != nil {
			return err
		}
	}

	type result struct {
		reviews []Review
		why     string
		check   bool
		err     error
	}
	work, stopWork := context.WithCancelCause(ctx) // 主人要退東西時不等檢查跑完
	defer stopWork(nil)
	if it.Kind == KindChange {
		go s.watchUndo(work, it.ID, stopWork)
	}
	results := make(chan result, 2)
	pending := 0
	if !it.Checked {
		pending++
		go func() {
			why, err := s.fullCheck(work, it, files)
			results <- result{why: why, check: true, err: err}
		}()
	}
	var parts []string
	if it.Kind == KindChange && len(it.Reviews) == 0 {
		parts, err = packDiff(ctx, r, it.Base, it.Merge, files, s.Cfg.Review.ChunkBytes, s.Cfg.Review.MaxChunks)
		var history []string
		if err == nil {
			history, err = packHistory(ctx, r, it.Base, it.Merge, s.Cfg.Review.ChunkBytes, s.Cfg.Review.MaxChunks)
		}
		if err != nil {
			it.raise(Red, "太大，審查看不完："+err.Error())
		} else {
			pending++
			go func() {
				rs, err := s.reviewAll(work, it, parts, history)
				results <- result{reviews: rs, err: err}
			}()
		}
	}
	var fails []string
	var firstErr error
	var checked bool
	var reviews []Review
	oldFail := ""
	for ; pending > 0; pending-- { // 兩邊都等完：退件時一次把要改的都說清楚，也不會留一個還在跑的檢查占著 checkout
		got := <-results
		switch {
		case got.err != nil:
			firstErr = got.err
		case got.check:
			if strings.HasPrefix(got.why, oldCheck) {
				oldFail, got.why = got.why, ""
			}
			if checked = got.why == ""; !checked {
				fails = append(fails, got.why)
			}
		default:
			reviews = got.reviews
		}
	}
	if errors.Is(context.Cause(work), errYield) && ctx.Err() == nil {
		return s.yield(it)
	}
	it.Checked = it.Checked || checked && oldFail == ""
	if reviews != nil {
		maskReviews(ctx, tools, reviews)
		it.Reviews = reviews
	}
	if firstErr != nil {
		if err := s.Store.Save(it); err != nil {
			return err
		}
		return firstErr
	}
	if oldFail != "" {
		it.raise(Red, oldFail)
	}
	if len(fails) > 0 { // 檢查跑很久，正本可能已經換了：沒過不一定是這一件的錯，重新合併再測，不退件、不算次數
		live, err := r.live(ctx)
		if err != nil {
			return err
		}
		if live != it.Base {
			return s.enter(it, StateMerging, "檢查沒過，但檢查的時候正本換了，重新合併再測")
		}
	}
	if why := it.applyReviews(it.Reviews); why != "" {
		fails = append(fails, why)
	}
	if len(fails) > 0 {
		return s.giveBack(ctx, it, strings.Join(fails, "\n"))
	}
	it.Checked = true
	return s.enter(it, StateGraded, "等級 "+gradeWords[it.Grade])
}

var errYield = errors.New("要先退別件")

// watchUndo：隊伍裡有要退的（退已經走完的、或取消正在檢查的這一件）就叫停檢查。
func (s *Ship) watchUndo(ctx context.Context, self int, stop context.CancelCauseFunc) {
	for pause(ctx, 10*s.jobs.poll) {
		if s.Store.Paused() != nil {
			continue
		}
		items, _ := s.Store.List()
		done := map[int]bool{self: true}
		for _, o := range items {
			done[o.ID] = done[o.ID] || o.State == StateDone && o.Merge != ""
		}
		for _, u := range items {
			if u.Kind == KindUndo && u.State == StateQueued && done[u.Undo] {
				stop(errYield)
				return
			}
		}
	}
}

const oldCheck = "用原本的檢查工具沒過"

// fullCheck 跑完整檢查，回沒過的原因。改到檢查工具的件跑兩次：它自己的要過；另外換回現在正本那一版的工具再跑一次，
// 沒過就把原因帶回去（oldCheck 開頭），讓主人知道檢查可能被改鬆了。
func (s *Ship) fullCheck(ctx context.Context, it *Item, files []change) (string, error) {
	r := s.checkout()
	name := fmt.Sprintf("%04d-check-%s", it.ID, short(it.Merge))
	if why, err := s.checkDist(ctx, it, files); err != nil || why != "" {
		return why, err
	}
	why, err := s.runCheck(ctx, it, name, func() error { return r.clean(ctx, it.Merge) })
	if err != nil || why != "" {
		return why, err
	}
	touched := false
	for _, c := range files {
		touched = touched || toolRE.MatchString(c.Path) || toolRE.MatchString(c.From)
	}
	if !touched {
		return "", nil
	}
	why, err = s.runCheck(ctx, it, name+"-old", func() error { return s.withOldTools(ctx, it) })
	if err == nil && why != "" {
		why = oldCheck + "（檢查可能被改鬆了）：\n" + why
	}
	return why, err
}

// checkDist：改到看板打包檔的，從原始碼強制重新打包，結果要一模一樣。完整檢查只比 .source-hash，手改過的打包檔它看不出來；
// 審查也看不到打包檔的內容，所以這裡要擋住。
func (s *Ship) checkDist(ctx context.Context, it *Item, files []change) (string, error) {
	touched := false
	for _, c := range files {
		touched = touched || strings.HasPrefix(c.Path, distDir) || strings.HasPrefix(c.From, distDir)
	}
	if !touched {
		return "", nil
	}
	r := s.checkout()
	name := fmt.Sprintf("%04d-web-%s", it.ID, short(it.Merge))
	if !s.jobs.started(name) {
		if err := r.clean(ctx, it.Merge); err != nil {
			return "", err
		}
	}
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: r.dir, Argv: []string{"make", "web", "FORCE=1"}, Env: s.heavyWait(), Max: s.checkMax(), Kill: true, Waiting: s.inLine(ctx, it, name)})
	if why, err := s.jobResult(name, "看板重新打包", rc, err); err != nil || why != "" {
		return why, err
	}
	diff, err := r.run(ctx, "status", "--porcelain", "--", distDir)
	if err != nil {
		return "", err
	}
	if diff != "" {
		return "交的看板打包檔跟從原始碼重新打包的不一樣（" + distDir + "），請跑 make web FORCE=1 再 commit：\n" + tail(diff, 6), nil
	}
	return "", nil
}

func (s *Ship) checkMax() time.Duration {
	return time.Duration(s.Cfg.Check.TimeoutMinutes) * time.Minute
}

// heavyWait：全機共用的測試鎖等多久都行，到檢查的時限為止。
func (s *Ship) heavyWait() []string {
	return []string{fmt.Sprintf("EVERGENIE_HEAVY_WAIT=%d", s.Cfg.Check.TimeoutMinutes*60)}
}

// 測試鎖（scripts/heavy-lock.sh）排隊時說的話；TestDeployScriptStillSaysTheseWords 守著。
const (
	saidLockWaiting = "等另一個測試跑完"
	saidLockGaveUp  = "還是沒拿到鎖"
)

// lockBusy：指令停在等別人的測試，不是這一件的錯。
func (s *Ship) lockBusy(name string) bool {
	logs := []string{s.jobs.log(name)}
	files, _ := filepath.Glob(filepath.Join(s.logs(), name+".d", "*"))
	for _, f := range files {
		data, _ := os.ReadFile(f)
		logs = append(logs, string(data))
	}
	for _, l := range logs {
		if strings.Contains(l, saidLockGaveUp) || strings.Contains(tail(l, 1), saidLockWaiting) {
			return true
		}
	}
	return false
}

// lockWaiting：現在正在排隊等鎖。鎖的腳本每幾秒說一次，所以只看最新的那份輸出、而且要剛寫過的。
func (s *Ship) lockWaiting(name string) bool {
	files, _ := filepath.Glob(filepath.Join(s.logs(), name+".d", "*"))
	newest, at := "", time.Now().Add(-time.Minute)
	for _, f := range append(files, s.jobs.path(name, ".log")) {
		if info, err := os.Stat(f); err == nil && !info.IsDir() && info.ModTime().After(at) {
			newest, at = f, info.ModTime()
		}
	}
	return newest != "" && strings.Contains(tail(lastBytes(newest, 4096), 1), saidLockWaiting)
}

func lastBytes(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > n {
		_, _ = f.Seek(-n, io.SeekEnd)
	}
	data, _ := io.ReadAll(io.LimitReader(f, n))
	return string(data)
}

const (
	lockSay  = time.Hour     // 等別人的測試等超過這麼久，寫進「在等什麼」
	lockTell = 3 * time.Hour // 超過這麼久就通知（一次）
)

// inLine 給 Job.Waiting：在不在排隊等鎖，順便記總共等了多久（好幾次加起來算，重新排隊不歸零）。
func (s *Ship) inLine(ctx context.Context, it *Item, name string) func() bool {
	var last time.Time
	return func() bool {
		now := s.Now()
		if !s.lockWaiting(name) {
			last = time.Time{}
			return false
		}
		if !last.IsZero() {
			before := it.LockWait
			it.LockWait += now.Sub(last)
			if it.LockWait/(10*time.Minute) != before/(10*time.Minute) {
				if it.LockWait >= lockSay {
					it.Waited = fmt.Sprintf("等這台別的測試跑完，加起來已經等超過 %d 小時", int(it.LockWait.Hours()))
				}
				if it.LockWait >= lockTell && !it.LockTold {
					it.LockTold = true
					s.tell(ctx, Message{Key: fmt.Sprintf("ship-%d-lock-%d", it.ID, now.Unix()), Kind: sdk.CategoryApprove, Task: it.Task, Title: it.title() + "一直等不到輪它測試",
						Body: "這台一次只跑一個重型測試，它" + strings.TrimPrefix(it.Waited, "等這台別的測試跑完，") + "。可能是哪個測試卡死了沒放手。", Todo: "請秘書看是誰占著", Options: []string{optSeen}})
				}
				if err := s.Store.Save(it); err != nil {
					s.logf("記不下等了多久：%v", err)
				}
			}
		}
		last = now
		return true
	}
}

// jobResult 把檢查類指令的結果分成：過了（都空）、這一件的錯（why）、環境的問題（err，等一下重跑）。
func (s *Ship) jobResult(name, what string, rc int, err error) (why string, _ error) {
	switch {
	case errors.Is(err, errJobLost):
		s.jobs.forget(name)
		return "", err
	case (errors.Is(err, errJobTimeout) || err == nil && rc != 0) && s.lockBusy(name):
		s.jobs.forget(name)
		_ = os.RemoveAll(filepath.Join(s.logs(), name+".d"))
		return "", errors.New(what + "一直等不到別的測試跑完")
	case (errors.Is(err, errJobTimeout) || err == nil && rc != 0) && s.jobs.slept(name):
		s.jobs.forget(name)
		return "", errors.New(what + "跑到一半電腦睡著過，結果不準，重跑一次")
	case errors.Is(err, errJobTimeout):
		return fmt.Sprintf("%s超過 %d 分鐘還沒跑完", what, s.Cfg.Check.TimeoutMinutes), nil
	case err != nil:
		return "", err
	case rc != 0:
		return fmt.Sprintf("%s沒過（結束碼 %d）：\n%s", what, rc, tail(s.jobs.log(name), 20)), nil
	}
	return "", nil
}

func (s *Ship) withOldTools(ctx context.Context, it *Item) error {
	r := s.checkout()
	if err := r.clean(ctx, it.Merge); err != nil {
		return err
	}
	// make 先找 GNUmakefile、makefile 這兩個名字，留著就會蓋過換回來的 Makefile
	if _, err := r.run(ctx, "rm", "-q", "--ignore-unmatch", "--", ":(icase,glob)makefile", ":(icase,glob)**/GNUmakefile"); err != nil {
		return err
	}
	for _, p := range []string{"scripts", "Makefile", ".github"} {
		if _, err := r.run(ctx, "rm", "-rq", "--ignore-unmatch", "--", p); err != nil {
			return err
		}
		if r.cmd(ctx, "cat-file", "-e", it.Base+":"+p).Run() == nil {
			if _, err := r.run(ctx, "checkout", "-q", it.Base, "--", p); err != nil {
				return err
			}
		}
	}
	_, err := r.run(ctx, "commit", "-q", "--allow-empty", "--no-verify", "-m", "暫時換回原本的檢查工具（不會推出去）")
	return err
}

func (s *Ship) runCheck(ctx context.Context, it *Item, name string, prepare func() error) (string, error) {
	if !s.jobs.started(name) { // 開始過了就接著等，不能動它正在用的資料夾
		if err := prepare(); err != nil {
			return "", err
		}
	}
	rc, err := s.jobs.run(ctx, Job{Name: name, Dir: s.Cfg.Checkout, Argv: s.Cfg.Check.Command, Max: s.checkMax(), Kill: true, Waiting: s.inLine(ctx, it, name),
		Env: append(s.heavyWait(), "EVERGENIE_RELEASE_CHECK_LOGS="+filepath.Join(s.logs(), name+".d"))})
	return s.jobResult(name, "完整檢查", rc, err)
}

func (s *Ship) gradeRounds(it *Item) error {
	items, err := s.Store.List()
	if err != nil {
		return err
	}
	n := 0
	for _, o := range items {
		if o.ID < it.ID && o.Task == it.Task && o.State == StateReturned {
			n++
		}
	}
	if n >= roundLimit {
		it.raise(Red, fmt.Sprintf("%s 已經退過 %d 次", it.Task, n))
	}
	return nil
}

// ---- 上線 ----

func (s *Ship) graded(ctx context.Context, it *Item) (bool, error) {
	if s.Cfg.Mode == ModeCheckOnly {
		return true, s.onlyChecked(it)
	}
	if it.Grade == Red && it.Approved != it.subject() {
		return true, s.askOwner(ctx, it)
	}
	if until, ok := s.Cfg.room(s.Now(), s.stageNeed(it, s.stage(0), s.soakFor(it))); !ok {
		return false, s.waiting(it, "離安靜時段太近，等到 "+until.Format("01-02 15:04"))
	}
	live, err := s.checkout().live(ctx)
	if err != nil {
		return false, err
	}
	if live != it.Base {
		return true, s.enter(it, StateMerging, "正本有新的東西，重新合併再測")
	}
	return true, s.enter(it, StateLanding, "")
}

// onlyChecked 是只檢查模式的終點：說結果，不寫進正本。
func (s *Ship) onlyChecked(it *Item) error {
	s.post(Message{Key: fmt.Sprintf("ship-%d-checked", it.ID), ToAgent: true, Task: it.Task, Title: it.title() + "檢查過了，沒有上線（只檢查模式）",
		Body: "等級 " + gradeWords[it.Grade] + "\n" + strings.Join(it.Reasons, "\n")})
	return s.enter(it, StateChecked, "等級 "+gradeWords[it.Grade])
}

// subject 是主人點頭的對象：交件的 commit（重新合併還是算數，內容沒變），或要退掉哪一件。
func (it *Item) subject() string {
	if it.Kind == KindUndo {
		return fmt.Sprintf("undo-%d", it.Undo)
	}
	return it.SHA
}

func (s *Ship) askOwner(ctx context.Context, it *Item) error {
	it.Notice = ""
	m := Message{Key: fmt.Sprintf("ship-%d-ask-%s", it.ID, short(it.Merge)), Kind: sdk.CategoryApprove, Task: it.Task, Item: it.ID, Shot: it.shot(), Title: it.title() + "檢查都過了，要你點頭才上"}
	m.Body = "為什麼要問你：\n" + strings.Join(it.Reasons, "\n")
	if s.Owner.CanProve() {
		m.Todo, m.Options = "要上線嗎？", []string{optShip, optDrop}
	} else {
		_, why := s.Owner.Verify(ctx, nil)
		m.Body += "\n\n" + why + "，這裡沒有「好」可以按。要上的話直接跟秘書說，由她照舊流程做。"
		m.Todo, m.Options = "要上就直接跟秘書說；不要就按「"+optDrop+"」", []string{optSeen, optDrop}
	}
	s.post(m)
	return s.enter(it, StateWaiting, strings.Join(it.Reasons, "；")) // 之後送成功會把通知編號記進這一件
}

// askedOwner 看等主人點頭的那一件有沒有結果；moved＝有往前。
func (s *Ship) askedOwner(ctx context.Context, it *Item) (moved bool, err error) {
	if s.since(it.LastProbe) < probeEvery {
		return false, nil
	}
	it.LastProbe = s.Now()
	if err := s.Store.Save(it); err != nil {
		return false, err
	}
	r := s.checkout()
	if live, err := r.live(ctx); err == nil && it.SHA != "" {
		if in, err := r.ancestor(ctx, it.SHA, live); err == nil && in {
			it.Hand, it.Merge = true, ""
			if it.Merge, it.Base, err = r.broughtBy(ctx, it.SHA, it.Base, live); err != nil {
				s.logf("%s：找不到是正本的哪個 commit 帶進去的：%v", it.title(), err)
			}
			return true, s.enter(it, StateDone, "已由人手放進正本（沒有核對主人同意）")
		}
	}
	if it.Kind == KindUndo {
		if gone, err := s.undoneByHand(ctx, it); gone || err != nil {
			return gone, err
		}
	}
	if it.Notice == "" {
		return false, nil
	}
	n, err := s.notice(ctx, it.Notice)
	if err != nil {
		return false, nil // 那個家可能正在重開，下次再看
	}
	if refused(n) {
		return true, s.giveBack(ctx, it, "主人說不要上")
	}
	if !agreed(n) {
		return false, nil
	}
	ok, why := s.Owner.Verify(ctx, n)
	if !ok {
		return false, s.waiting(it, why)
	}
	it.Approved = it.subject()
	return true, s.enter(it, StateGraded, "主人點頭了")
}

// undoneByHand：等點頭的退件，正本裡已經沒有那一件的內容（有人照流程退掉了）就收掉，兩件都記好。
// 還連不到正本、或後來的改動纏在一起看不出來，就繼續等。
func (s *Ship) undoneByHand(ctx context.Context, it *Item) (bool, error) {
	victim, err := s.Store.Get(it.Undo)
	if err != nil {
		return false, err
	}
	if victim.State == StateDone {
		r := s.checkout()
		live, err := r.live(ctx)
		if err != nil || !r.without(ctx, live, victim.Base, victim.Merge) {
			return false, nil
		}
		if err := s.enter(victim, StateUndone, fmt.Sprintf("已由人手從正本退掉（第 %d 件要退的）", it.ID)); err != nil {
			return true, err
		}
	}
	it.Hand, it.Merge = true, "" // 不知道是哪個 commit 退的，所以這一件自己不能再退
	return true, s.enter(it, StateDone, "已由人手從正本退掉（沒有核對主人同意）")
}

func (s *Ship) landing(ctx context.Context, it *Item) (bool, error) {
	if s.resting(it) {
		return false, nil
	}
	r := s.checkout()
	live, err := r.live(ctx)
	if err != nil {
		return false, err
	}
	if !s.look(ctx) { // 抓正本可能花了幾分鐘，寫之前再看一次模式
		return false, nil
	}
	if s.Cfg.Mode == ModeCheckOnly && live == it.Base {
		return true, s.onlyChecked(it)
	}
	switch live {
	case it.Merge: // 上次推完還沒記下就被關掉
	case it.Base:
		if err := r.push(ctx, "origin", it.Merge, true); err != nil {
			return false, err
		}
	default:
		if in, err := r.ancestor(ctx, it.Merge, live); err != nil || in {
			s.stop(ctx, it, "推上正本之後，有別的東西直接接在後面，不知道現在的正本測過沒有")
			return false, nil
		}
		return true, s.enter(it, StateMerging, "正本有新的東西，重新合併再測")
	}
	if it.Landed.IsZero() {
		it.Landed = s.Now()
		if err := s.Store.Save(it); err != nil {
			return false, err
		}
	}
	if err := s.mirror(ctx, it.Merge); err != nil {
		_, err = s.lost(ctx, it, "正本推好了，但另一台的複本推不到，還沒有動任何家："+err.Error())
		return false, err
	}
	it.Target = s.stage(0)[0].Target
	return true, s.enter(it, StateDeploy, s.stage(0)[0].Name)
}

func (s *Ship) mirror(ctx context.Context, sha string) error {
	if s.Cfg.Mirror == "" {
		return nil
	}
	if now, err := s.checkout().remoteMain(ctx, s.Cfg.Mirror); err == nil && now == sha {
		return nil
	}
	return s.checkout().push(ctx, s.Cfg.Mirror, sha, true)
}

// finish 是走完了：記連續幾件、通知主人。
func (s *Ship) finish(ctx context.Context, it *Item) error {
	var names, notes []string
	for _, h := range s.Cfg.Homes {
		if run := it.Homes[h.Target]; run != nil {
			if run.Changed {
				names = append(names, h.Name)
			}
			if run.Skipped != "" {
				notes = append(notes, h.Name+"："+run.Skipped)
			} else if !run.Baseline.Talk {
				notes = append(notes, h.Name+"：上線前測試對話就沒有回，這次沒辦法拿它確認")
			}
			for _, note := range run.Remind {
				notes = append(notes, h.Name+"："+note)
			}
		}
	}
	if it.Kind == KindUndo {
		victim, err := s.Store.Get(it.Undo)
		if err != nil {
			return err
		}
		if victim.State != StateUndone {
			victim.Revert = it.Merge
			if err := s.enter(victim, StateUndone, fmt.Sprintf("由第 %d 件退掉", it.ID)); err != nil {
				return err
			}
		}
	}
	body := "上到：" + strings.Join(names, "、") + "。觀察沒有問題。"
	if len(notes) > 0 {
		body += "\n要注意：\n" + strings.Join(notes, "\n")
	}
	s.post(Message{Key: fmt.Sprintf("ship-%d-done", it.ID), Kind: sdk.CategoryDone, Routine: true, Task: it.Task, Shot: it.shot(), Title: it.title() + "上線了",
		Body: body + fmt.Sprintf("\n想退掉就跟秘書說「退掉第 %d 件」。", it.ID)})
	if err := s.enter(it, StateDone, strings.Join(names, "、")); err != nil {
		return err
	}
	m := s.Store.Memo()
	m.Streak++
	if err := s.Store.SaveMemo(m); err != nil {
		s.logf("記不下連續幾件：%v", err)
	}
	return nil
}
