package ship

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 公開推送：把私人正本的 main 快轉推到公開的那份。推出去就收不回來，所以任何一項看不清楚都不推。

const publishLast = 10 * time.Hour // 排定時間過後最多等隊伍空下來多久

// lastSlot 是 t 之前最近一次該公開推送的時間。
func (c *Config) lastSlot(t time.Time) time.Time {
	t = t.In(c.loc)
	back := (int(t.Weekday()) - c.Publish.Weekday + 7) % 7
	at := clockOn(t.AddDate(0, 0, -back), c.Publish.Time)
	if at.After(t) {
		at = clockOn(at.AddDate(0, 0, -7), c.Publish.Time)
	}
	return at
}

// publishDue：這一週的還沒試過。第一次啟動不補推上一週的，等下一個排定的時間。
func (s *Ship) publishDue(now time.Time) bool {
	if s.Cfg.Public == "" || s.Cfg.Mode == ModeCheckOnly {
		return false
	}
	m := s.Store.Memo()
	if m.PublishTried.IsZero() {
		m.PublishTried = now
		m.PublishResult = "還沒推過"
		if err := s.Store.SaveMemo(m); err != nil {
			s.logf("記不下公開推送的時間：%v", err)
		}
		return false
	}
	return s.Cfg.lastSlot(now).After(m.PublishTried)
}

// weekly 是常駐迴圈到時間做的那一次；沒推成就通知，下週再試（或處理好之後手動跑 publish）。
func (s *Ship) weekly(ctx context.Context) error {
	now := s.Now()
	res, err := s.Publish(ctx, false, "")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && res.Busy && now.Sub(s.Cfg.lastSlot(now)) < publishLast {
		return nil
	}
	m := s.Store.Memo()
	m.PublishTried, m.PublishResult = now, res.Text
	key := "ship-publish-" + now.In(s.Cfg.loc).Format("20060102")
	if err != nil {
		m.PublishResult = "沒有推：" + tilde(err.Error())
	}
	if serr := s.Store.SaveMemo(m); serr != nil {
		return serr // 記不下來就會一直重推、重複通知
	}
	switch {
	case err != nil:
		s.logf("公開推送沒有做：%v", err)
		s.tell(ctx, Message{Key: key, Kind: sdk.CategoryApprove, Title: "這週的公開推送先停下來，沒有推", Body: tilde(err.Error()),
			Todo: "請秘書看過原因再決定", Options: []string{optSeen}})
	case res.Pushed:
		s.tell(ctx, Message{Key: key, Kind: sdk.CategoryDone, Title: "這週的公開推送做好了", Body: res.Text})
	}
	return nil
}

type PublishResult struct {
	Pushed bool
	Busy   bool // 因為隊伍正在上線才沒推，晚一點可以再試
	Text   string
}

// Publish 做一次公開推送。reviewed 是人看過圖片與二進位檔之後放行的那個 live commit（完整 sha），只放行這一項。
func (s *Ship) Publish(ctx context.Context, dry bool, reviewed string) (PublishResult, error) {
	var res PublishResult
	if s.Cfg.Public == "" {
		return res, fmt.Errorf("設定沒有寫 public（公開那份的 git 網址）")
	}
	unlock, err := s.Store.lock("publish.lock", false)
	if err == errLocked {
		return res, fmt.Errorf("已經有一個公開推送在做")
	}
	if err != nil {
		return res, err
	}
	defer unlock()
	if err := s.idle(); err != nil {
		res.Busy = true
		return res, err
	}
	r := s.checkout()
	live, err := r.live(ctx)
	if err != nil {
		return res, err
	}
	if _, err := r.run(ctx, "fetch", "-q", "--no-tags", s.Cfg.Public, "+refs/heads/main:refs/ship/public"); err != nil {
		return res, fmt.Errorf("抓不到公開的那份：%w", err)
	}
	public, err := r.rev(ctx, "refs/ship/public")
	if err != nil {
		return res, err
	}
	if public == live {
		res.Text = "公開的那份已經是最新的"
		return res, nil
	}
	if ok, err := r.ancestor(ctx, public, live); err != nil {
		return res, err
	} else if !ok {
		return res, fmt.Errorf("公開的那份有正本沒有的 commit（%s），不能快轉；不強推，要人看", short(public))
	}
	n, err := r.run(ctx, "rev-list", "--count", public+".."+live)
	if err != nil {
		return res, err
	}
	tree, err := r.worktree(ctx, filepath.Join(s.Store.Root, "work", "publish"), live)
	if err != nil {
		return res, err
	}
	if err := scanDir(ctx, tree, tree.dir); err != nil {
		return res, fmt.Errorf("現在的內容沒過公開前檢查：%w", err)
	}
	if err := scanHistory(ctx, r, tree, public, live, live); err != nil {
		return res, err
	}
	files, err := newBinaries(ctx, r, public, live)
	if err != nil {
		return res, err
	}
	if len(files) > 0 && reviewed != live {
		more := ""
		if len(files) > 10 {
			more = fmt.Sprintf(" 等 %d 個", len(files))
			files = files[:10]
		}
		return res, fmt.Errorf("有新的圖片或二進位檔，程式看不出裡面有沒有私人的東西，要人看過：%s%s。看過沒問題就用 evergenie-ship publish --reviewed %s", strings.Join(files, "、"), more, live)
	}
	res.Text = fmt.Sprintf("%s 個 commit，%s → %s", n, short(public), short(live))
	if dry {
		return res, nil
	}
	if err := s.idle(); err != nil { // 檢查要幾分鐘，推之前再看一次
		res.Busy = true
		return res, err
	}
	if err := r.push(ctx, s.Cfg.Public, live, false); err != nil {
		return res, err
	}
	if now, err := r.remoteMain(ctx, s.Cfg.Public); err != nil || now != live {
		return res, fmt.Errorf("推完再看，公開的那份不是剛推的那一版")
	}
	res.Pushed = true
	return res, nil
}

// idle：隊伍沒有暫停、也沒有正在上線或還在觀察的（還沒確定要留的東西不公開）。
func (s *Ship) idle() error {
	if s.Store.Paused() != nil {
		return fmt.Errorf("自動上線現在停著，公開推送也不做")
	}
	items, err := s.Store.List()
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.State.shipped() {
			return fmt.Errorf("%s還在%s，等它有結果再推", it.title(), stateWords[it.State])
		}
	}
	return nil
}
