package gitbackup

import (
	"context"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
)

// Checks：健檢（GBK-7）。沒有 git、備份或推一直失敗超過一天，都只亮「!」（不是紅的：家照常運作，只是少了這份備份）。
func (m *Module) Checks() []app.Check {
	return []app.Check{{Name: "data.git_backup", RunAll: m.check}}
}

func (m *Module) check(ctx context.Context) []app.CheckResult {
	home := m.homeDir()
	if home == "" {
		return nil
	}
	m.mu.Lock()
	sandbox := m.sandbox
	m.mu.Unlock()
	if sandbox {
		return nil
	}
	if _, err := m.git(); err != nil {
		return []app.CheckResult{{Status: app.StatusWarn, Message: noGitProblem,
			Fix: "這台電腦裝好 git 就會開始（Mac 裝好系統的開發工具就有）；裝好之後下一小時自己開始備份，不用另外設定"}}
	}
	out := failing(m.snapshot(home), m.now())
	if raw := readRemote(home); remoteUnconfirmed(home, raw) {
		out = append(out, app.CheckResult{Status: app.StatusWarn, Message: "文字備份的遠端被改過、還沒經過主人確認，先不推",
			Fix: "請主人到看板「設定 → 電腦 → 備份」的 git 備份那一組，確認用這個網址或改掉；確認之後下一小時會推"})
	}
	return out
}

// failing 列一直失敗超過一天的（沒有就是空的＝正常）。
func failing(s state, now time.Time) []app.CheckResult {
	var out []app.CheckResult
	long := func(since time.Time) bool { return !since.IsZero() && now.Sub(since) >= failNotify }
	if long(s.Text.FailingSince) {
		out = append(out, app.CheckResult{Status: app.StatusWarn, Message: "筆記、設定的 git 備份已經超過一天沒做成：" + s.Text.Error,
			Fix: "到看板「設定 → 電腦 → 備份」看 git 備份那一組；問題排除後下一小時會自己再做"})
	}
	if long(s.Media.FailingSince) {
		out = append(out, app.CheckResult{Status: app.StatusWarn, Message: "照片影片的 git 備份已經超過一天沒做成：" + s.Media.Error,
			Fix: "到看板「設定 → 電腦 → 備份」看 git 備份那一組；問題排除後下一小時會自己再做"})
	}
	if long(s.PushFailSince) {
		out = append(out, app.CheckResult{Status: app.StatusWarn, Message: "文字的 git 備份已經超過一天推不到你設定的遠端：" + s.PushError,
			Fix: "到看板「設定 → 電腦 → 備份」看 git 備份那一組，確認遠端網址；修好之後會自己再推"})
	}
	return out
}
