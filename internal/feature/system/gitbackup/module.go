// internal/feature/system/gitbackup/module.go — ai_docs/modules/system.md（system/gitbackup：家的 git 備份，GBK-n）。
package gitbackup

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// Notifier 是 inbox 塊的 notify：推不上去超過一天、照片的舊紀錄太大時通知主人。
type Notifier interface {
	Send(context.Context, *sdk.Notification) (*sdk.Notification, error)
}

// Deps 都可以是 nil。
type Deps struct {
	Notify Notifier
	Clock  platform.Clock
}

// 時間的規則（GBK-3、4、5）。
const (
	every        = time.Hour        // 每小時看一次
	textTimeout  = 10 * time.Minute // 文字那個一次最多做這麼久（不含推）
	mediaTimeout = 45 * time.Minute // 照片那個第一次可能很大；做不完的下一小時接著做（比每小時短，不會疊到下一次）
	pruneTimeout = 2 * time.Hour    // 清舊紀錄最多做這麼久
	failNotify   = 24 * time.Hour   // 推不上去超過這麼久才通知一次；backup 失敗超過這麼久健檢亮「!」
)

// pruneAskBytes：照片的舊紀錄估計超過 1 GiB 才問（測試調小）。
var pruneAskBytes = int64(1) << 30

// Module 是家的 git 備份。
type Module struct {
	d       Deps
	mu      sync.Mutex
	home    string
	log     *slog.Logger
	sandbox bool
	stopped bool            // Stop 之後不再開背景清理
	ctx     context.Context // 背景清舊紀錄用：Stop 時取消
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	// 兩個 repo 各一把鎖：同一個 repo 同時只有一件事在做（每小時的備份、清舊紀錄），不會疊在一起。
	textLock, mediaLock sync.Mutex
	textRun, mediaRun   atomic.Bool
	pruning             atomic.Bool
	stateMu             sync.Mutex

	gitPath func() (string, error) // 測試換掉；nil＝findGit
	// 找 git 的結果記 10 分鐘（看板常常問現況；macOS 上每次找都要問一次系統開發工具在不在）
	gitMu    sync.Mutex
	gitBin   string
	gitErr   error
	gitFound time.Time
}

func New(d Deps) *Module { return &Module{d: d} }

func (m *Module) Name() string { return "gitbackup" }

func (m *Module) SetHome(dir string) { m.mu.Lock(); defer m.mu.Unlock(); m.home = dir }

func (m *Module) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bg, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.ctx, m.cancel, m.stopped = bg, cancel, false
	m.mu.Unlock()
	home := m.homeDir()
	if home == "" {
		return nil
	}
	h, err := platform.LoadHome(home)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.log, m.sandbox = platform.NewLogger(h, "gitbackup"), h.Runtime.Sandbox
	m.mu.Unlock()
	return nil
}

// Stop 取消背景在清的舊紀錄並等它收手（git 被收掉；repo 停在清之前或清完的樣子，不會壞）。
func (m *Module) Stop(ctx context.Context) error {
	m.mu.Lock()
	cancel := m.cancel
	m.stopped = true
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return nil
}

func (m *Module) homeDir() string { m.mu.Lock(); defer m.mu.Unlock(); return m.home }

func (m *Module) logger() *slog.Logger {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return m.log
}

func (m *Module) now() time.Time {
	if m.d.Clock != nil {
		return m.d.Clock.Now()
	}
	return platform.SystemClock{}.Now()
}

func (m *Module) git() (string, error) {
	if m.gitPath != nil {
		return m.gitPath()
	}
	m.gitMu.Lock()
	defer m.gitMu.Unlock()
	if now := time.Now(); m.gitFound.IsZero() || now.Sub(m.gitFound) > 10*time.Minute {
		m.gitBin, m.gitErr = findGit()
		m.gitFound = now
	}
	return m.gitBin, m.gitErr
}

func (m *Module) lock(kind string) (*sync.Mutex, *atomic.Bool) {
	if kind == sdk.BackupGitMedia {
		return &m.mediaLock, &m.mediaRun
	}
	return &m.textLock, &m.textRun
}

// Jobs：兩個 repo 各一個每小時的工作（GBK-3），錯開開機後的第一次；底層的計時器每項一條 goroutine，不擋服務。
// 沙盒的家（測試用、丟掉的家）不做。
func (m *Module) Jobs() []app.Job {
	job := func(kind string) func(context.Context) error {
		return func(ctx context.Context) error {
			m.mu.Lock()
			sandbox := m.sandbox
			m.mu.Unlock()
			if !sandbox {
				m.backup(ctx, kind)
			}
			return nil
		}
	}
	return []app.Job{
		{Name: "gitbackup.text", Every: every, First: 10 * time.Minute, Run: job(sdk.BackupGitText)},
		{Name: "gitbackup.media", Every: every, First: 20 * time.Minute, Run: job(sdk.BackupGitMedia)},
	}
}

// backup 做一次備份：拿不到鎖（上一次或清舊紀錄還在做）就略過這一次。回這次有沒有記一筆。
func (m *Module) backup(ctx context.Context, kind string) bool {
	home := m.homeDir()
	if home == "" {
		return false
	}
	mu, running := m.lock(kind)
	if !mu.TryLock() {
		return false
	}
	defer mu.Unlock()
	running.Store(true)
	defer running.Store(false)
	bin, err := m.git()
	if err != nil {
		return false // 沒有 git：健檢說（GBK-7），不算備份失敗
	}
	limit := textTimeout
	if kind == sdk.BackupGitMedia {
		limit = mediaTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	r := repo{bin: bin, dir: repoDir(home, kind), home: home, kind: kind}
	now := m.now()
	res, sk, collected, err := m.commitScope(cctx, r, now)
	if err != nil && ctx.Err() != nil {
		return false // 服務在收工：不記成失敗
	}
	bytes := dirBytes(r.dir)
	m.update(home, func(s *state) {
		rs := s.repo(kind)
		rs.CheckedAt, rs.Bytes = now, bytes
		if collected {
			rs.setSkipped(sk)
		}
		if err != nil {
			rs.Error = plainError(err)
			// 時限到了但這次有進展（第一次備份很多照片，要好幾個小時）不算「一直沒做成」
			inProgress := errors.Is(err, context.DeadlineExceeded) && res.progress
			if rs.FailingSince.IsZero() && !inProgress {
				rs.FailingSince = now
			}
			if inProgress {
				rs.FailingSince = time.Time{}
			}
			return
		}
		rs.Error, rs.FailingSince, rs.Files, rs.Head = "", time.Time{}, res.files, res.head
		if res.committed {
			rs.LastAt = now
		}
	})
	if err != nil {
		m.logger().Warn("git backup failed", "repo", kind, "error", err)
		return false
	}
	if res.committed {
		m.logger().Info("git backup committed", "repo", kind, "files", res.files, "head", res.head)
	}
	if kind == sdk.BackupGitText {
		m.pushIfNeeded(ctx, r, now)
	} else {
		m.checkPrune(cctx, r, now)
	}
	return res.committed
}

// commitScope 收這一次的範圍、記下沒收的（日誌一種原因一行），然後記一筆。collected：範圍有收成（沒收的清單可以信）。
func (m *Module) commitScope(ctx context.Context, r repo, now time.Time) (commitResult, skipped, bool, error) {
	text := r.kind == sdk.BackupGitText
	sc, err := collect(r.home, text)
	if err != nil {
		return commitResult{}, skipped{}, false, err
	}
	sk := skipped{unreadable: sc.unreadable(r.kind)}
	if text {
		sk.secretLike, sk.tooBig = sc.secretLike, sc.tooBig
	}
	sk.vaultIncomplete = sc.shareErr != nil
	log := m.logger()
	if len(sk.unreadable) > 0 {
		log.Warn("git backup skipped unreadable paths", "repo", r.kind, "count", len(sk.unreadable), "first", sk.unreadable[0])
	}
	if len(sk.secretLike) > 0 {
		log.Warn("git backup skipped secret-looking files", "count", len(sk.secretLike), "first", sk.secretLike[0])
	}
	if len(sk.tooBig) > 0 {
		log.Warn("git backup skipped files over the text limit", "count", len(sk.tooBig), "first", sk.tooBig[0], "limit", textMaxFile)
	}
	if sc.shareErr != nil {
		log.Warn("git backup skipped attachments: vault not fully readable", "error", sc.shareErr)
	}
	res, err := r.commit(ctx, sc.of(r.kind), now)
	return res, sk, true, err
}

// pushIfNeeded：文字那個 repo 有設遠端、而且遠端還沒有現在這版（或上一次沒推成）就推（GBK-4）。
func (m *Module) pushIfNeeded(ctx context.Context, r repo, now time.Time) {
	raw := readRemote(r.home)
	s := m.snapshot(r.home)
	if raw == "" || s.Text.Head == "" || (s.PushOK && s.PushedHead == s.Text.Head && s.PushedRemote == raw) {
		return
	}
	if remoteUnconfirmed(r.home, raw) { // 設定檔被別的方式改過、主人還沒確認：先不推（GBK-11）
		m.logger().Warn("git backup push held: remote not confirmed by the owner")
		return
	}
	lease := ""
	if s.ForcePushLease != "" && s.ForcePushRemote == raw {
		lease = s.ForcePushLease // 清掉舊紀錄之後的第一次推（GBK-5）
	}
	head := s.Text.Head
	remote, err := ValidRemote(raw) // 家的設定被直接改過也一樣擋：帶帳密、怪樣子的網址不推
	if err == nil {
		tried := s.PushTried
		m.update(r.home, func(st *state) { st.PushTried = addTried(st.PushTried, head) })
		err = m.pushChecked(ctx, r, remote, head, lease, append(tried, head))
	}
	if err != nil && ctx.Err() != nil {
		return
	}
	var reason string
	if err != nil {
		var pe *platform.Err
		if errors.As(err, &pe) {
			reason = "遠端網址的樣子不對，沒有推：" + pe.Message
		} else {
			reason = plainPushError(err)
		}
		m.logger().Warn("git backup push failed", "error", err)
	}
	notify := false
	m.update(r.home, func(st *state) {
		st.PushAt = now
		if err == nil {
			st.PushOK, st.PushError, st.PushFailSince, st.PushNotified = true, "", time.Time{}, false
			st.PushedHead, st.PushedRemote = s.Text.Head, raw
			st.ForcePushRemote, st.ForcePushLease = "", ""
			return
		}
		st.PushOK, st.PushError = false, reason
		if st.PushFailSince.IsZero() {
			st.PushFailSince = now
		}
		if !st.PushNotified && now.Sub(st.PushFailSince) >= failNotify {
			st.PushNotified, notify = true, true
		}
	})
	if notify {
		m.send(ctx, &sdk.Notification{
			Title:   "文字的備份已經超過一天推不上去",
			Context: "筆記、設定這些還是每小時都備份在這台電腦，只是沒有送到你設定的遠端。原因：" + reason,
			Todo:    "到「設定 → 電腦 → 備份」看 git 備份那一組；修好之後會自己再推",
		})
	}
}

// pushTriedMax：記最近推過（試過）的幾個 commit，拿來認「遠端那一版是不是我們推的」（GBK-5）。
const pushTriedMax = 20

func addTried(list []string, head string) []string {
	if slices.Contains(list, head) {
		return list
	}
	list = append(list, head)
	if len(list) > pushTriedMax {
		list = list[len(list)-pushTriedMax:]
	}
	return list
}

// pushChecked 推一次，失敗時查遠端現在是哪一版（GBK-4、5）：
//   - 強推回「遠端在那之後被改過」（stale info）：遠端那一版是我們推過的（ours）就換成它再推一次；不是就停下來（errOthersChanged）。
//   - 逾時、連線中斷：遠端已經是這次要推的版本，就當推成功（不讓「其實推上去了」卡住下一次的強推）。
func (m *Module) pushChecked(ctx context.Context, r repo, remote, head, lease string, ours []string) error {
	err := r.push(ctx, remote, lease)
	if err == nil || ctx.Err() != nil {
		return err
	}
	if lease != "" && staleLease(err) {
		rh, lerr := r.remoteHead(ctx, remote)
		switch {
		case lerr != nil:
			return err
		case rh == head:
			return nil
		case rh != "" && rh != lease && slices.Contains(ours, rh):
			m.logger().Info("git backup force push retried with the remote's current head", "lease", rh)
			err = r.push(ctx, remote, rh)
			if err == nil || ctx.Err() != nil {
				return err
			}
		default:
			return errOthersChanged
		}
	}
	if interrupted(err) {
		if rh, lerr := r.remoteHead(ctx, remote); lerr == nil && rh == head {
			m.logger().Info("git backup push was interrupted but the remote has this version")
			return nil
		}
	}
	return err
}

// checkPrune：每個月看一次照片的舊紀錄清掉能省多少；超過 1 GiB 就問主人（一個月最多問一次，GBK-5）。
func (m *Module) checkPrune(ctx context.Context, r repo, now time.Time) {
	month := now.Format("2006-01")
	if s := m.snapshot(r.home); s.PruneCheckMonth == month {
		return
	}
	n := r.reclaimable(ctx)
	if ctx.Err() != nil {
		return
	}
	ask := false
	m.update(r.home, func(s *state) {
		s.Reclaimable, s.PruneCheckMonth = n, month
		if n > pruneAskBytes && s.PruneAskedMonth != month {
			s.PruneAskedMonth, ask = month, true
		}
	})
	if ask {
		m.send(ctx, &sdk.Notification{
			Title:   "照片影片的備份舊紀錄可以清掉約 " + sizeText(n),
			Context: "照片影片的 git 備份留著每一張改過、刪掉的舊照片，越來越大。清掉之後只留現在這版；已經刪掉的舊照片就找不回來了。",
			Todo:    "要清的話到「設定 → 電腦 → 備份」的 git 備份那一組按「清掉舊紀錄」；不清也沒關係，下個月會再問",
		})
	}
}

func (m *Module) send(ctx context.Context, n *sdk.Notification) {
	if m.d.Notify == nil {
		return
	}
	n.Category, n.URL, n.Agent, n.Lane = sdk.CategoryDigest, "/settings/machine", "system", sdk.NotifyLaneSystem
	if _, err := m.d.Notify.Send(ctx, n); err != nil {
		m.logger().Warn("git backup notification not sent", "error", err)
	}
}

// startPrune 在背景清一個 repo 的舊紀錄（等那個 repo 正在做的備份做完才開始）。已經在清（不管哪一個）就不再開一個。
func (m *Module) startPrune(home, kind, who string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped || !m.pruning.CompareAndSwap(false, true) {
		return false
	}
	ctx := m.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer m.pruning.Store(false)
		m.prune(ctx, home, kind, who)
	}()
	return true
}

func (m *Module) prune(ctx context.Context, home, kind, who string) {
	mu, _ := m.lock(kind)
	mu.Lock()
	defer mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, pruneTimeout)
	defer cancel()
	label := "照片影片"
	if kind == sdk.BackupGitText {
		label = "文字"
	}
	var blocked string
	m.update(home, func(s *state) { s.PruneKind, blocked = kind, pruneBlocked(*s.repo(kind)) })
	if blocked != "" { // 送出之後才有一次備份讀不到東西：一樣不清
		m.logger().Warn("git backup prune refused: last backup could not read everything", "repo", kind, "by", who)
		now := m.now()
		m.update(home, func(s *state) { s.PruneAt, s.PruneResult = now, "沒清："+blocked })
		return
	}
	bin, err := m.git()
	var result, head string
	var after int64
	if err == nil {
		r := repo{bin: bin, dir: repoDir(home, kind), home: home, kind: kind}
		before := dirBytes(r.dir)
		head, err = r.squash(ctx, m.now())
		after = dirBytes(r.dir)
		switch {
		case err == nil:
			result = label + "的備份清好了，只留現在這版；省下約 " + sizeText(max(before-after, 0))
		case err == errNothingToPrune:
			result, err = label+"的備份還沒有舊紀錄可以清", nil
		}
	}
	if err != nil {
		m.logger().Warn("git backup prune failed", "repo", kind, "by", who, "error", err)
		result = "沒清成，" + label + "的備份維持原樣：" + plainError(err)
	} else {
		m.logger().Info("git backup pruned", "repo", kind, "by", who, "result", result)
	}
	now := m.now()
	m.update(home, func(s *state) {
		s.PruneKind, s.PruneAt, s.PruneResult = kind, now, result
		if err != nil {
			return
		}
		s.repo(kind).Bytes = after
		if head != "" {
			s.repo(kind).Head = head
		}
		if kind == sdk.BackupGitMedia {
			s.Reclaimable = 0
			return
		}
		// 文字的：遠端還留著舊紀錄。下一次推到同一個遠端時蓋掉——只在遠端還是我們上次推的那一版時（GBK-5）。
		if s.PushedHead != "" && s.PushedRemote != "" {
			s.ForcePushRemote, s.ForcePushLease = s.PushedRemote, s.PushedHead
		}
		s.PushOK, s.PushedHead = false, "" // 現在這版（新的 commit）還沒推
	})
}

var (
	_ app.Module        = (*Module)(nil)
	_ app.JobProvider   = (*Module)(nil)
	_ app.RouteProvider = (*Module)(nil)
	_ app.CheckProvider = (*Module)(nil)
)
