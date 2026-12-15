package gitbackup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// Routes 登記 sdk backup 服務裡 git 備份的三個方法（其他的由同塊的 homebackup 登記）。
func (m *Module) Routes() []app.Mount {
	return []app.Mount{{Service: "backup", Impl: &service{m: m}, Methods: []string{"git_status", "set_git_remote", "prune_git_history"}}}
}

type service struct{ m *Module }

var _ interface {
	GitStatus(context.Context, *sdk.BackupGitStatusRequest) (*sdk.BackupGitStatusResponse, error)
	SetGitRemote(context.Context, *sdk.BackupSetGitRemoteRequest) (*sdk.BackupSetGitRemoteResponse, error)
	PruneGitHistory(context.Context, *sdk.BackupPruneGitHistoryRequest) (*sdk.BackupPruneGitHistoryResponse, error)
} = (*service)(nil)

func (s *service) fail(err error) error {
	out := platform.SDKError(err)
	if out.Code == sdk.ErrorCodeInternal && !errors.Is(err, context.Canceled) {
		s.m.logger().Error("request failed", "error", err)
	}
	return out
}

func (s *service) home() (string, error) {
	home := s.m.homeDir()
	if home == "" {
		return "", platform.Unavailable("還不知道家在哪裡")
	}
	return home, nil
}

// owner：只有主人能做的事（改遠端、清舊紀錄，GBK-4、5），同 SET-8 的主人判斷。
func owner(by *sdk.Actor, what string) (string, error) {
	who, err := platform.ActorName(by)
	if err != nil {
		return "", err
	}
	if !platform.IsOwner(who) {
		return "", platform.Forbidden(what + "只有主人能做；請主人在看板「設定 → 電腦 → 備份」操作")
	}
	return who, nil
}

// noGitProblem 是這台沒有 git 時給主人看的白話（看板、健檢共用）。
const noGitProblem = "這台電腦沒有 git，git 備份沒在做（整個家的備份不受影響）"

// GitStatus 誰都可以看（GBK-6）。
func (s *service) GitStatus(ctx context.Context, _ *sdk.BackupGitStatusRequest) (*sdk.BackupGitStatusResponse, error) {
	home, err := s.home()
	if err != nil {
		return nil, s.fail(err)
	}
	st := s.m.snapshot(home)
	remote := readRemote(home)
	res := &sdk.BackupGitStatusResponse{
		Text:   repoView(sdk.BackupGitText, st.Text, s.m.textRun.Load()),
		Media:  repoView(sdk.BackupGitMedia, st.Media, s.m.mediaRun.Load()),
		Remote: remote, RemoteUnconfirmed: remoteUnconfirmed(home, remote), PushAt: st.PushAt, PushOK: st.PushOK, PushError: st.PushError,
		Reclaimable: st.Reclaimable, Pruning: s.m.pruning.Load(), PruneKind: st.PruneKind, PruneAt: st.PruneAt, PruneResult: st.PruneResult,
	}
	if _, err := s.m.git(); err != nil {
		res.Problem = noGitProblem
	}
	return res, nil
}

func repoView(kind string, r repoState, running bool) sdk.BackupGitRepo {
	n := func(v int) int32 { return int32(min(v, 1<<31-1)) }
	return sdk.BackupGitRepo{Kind: kind, LastAt: r.LastAt, CheckedAt: r.CheckedAt, Bytes: r.Bytes, Files: n(r.Files),
		Error: r.Error, FailingSince: r.FailingSince, Running: running,
		Unreadable: n(r.Unreadable), UnreadableExamples: r.UnreadableEx, SecretLike: n(r.SecretLike), SecretLikeExamples: r.SecretLikeEx,
		TooBig: n(r.TooBig), TooBigExamples: r.TooBigEx}
}

// SetGitRemote 只有主人能改；網址先驗（GBK-4），寫進 home.toml 的 [backup] git_remote（跟改設定同一套備份與驗證），
// 同一個網址也記在狀態資料夾（remote.json，GBK-11）：推之前兩邊要一樣。同一個網址再設一次＝確認。
// 改了之後下一次每小時的備份就會推。
func (s *service) SetGitRemote(ctx context.Context, req *sdk.BackupSetGitRemoteRequest) (*sdk.BackupSetGitRemoteResponse, error) {
	who, err := owner(req.By, "改 git 備份的遠端")
	if err != nil {
		return nil, s.fail(err)
	}
	home, err := s.home()
	if err != nil {
		return nil, s.fail(err)
	}
	remote, err := ValidRemote(req.Remote)
	if err != nil {
		return nil, s.fail(err)
	}
	raw, err := platform.ReadHomeTable(home)
	if err != nil {
		return nil, s.fail(err)
	}
	table := map[string]any{}
	if old, ok := raw["backup"].(map[string]any); ok {
		for k, v := range old {
			table[k] = v
		}
	}
	if remote == "" {
		delete(table, "git_remote")
	} else {
		table["git_remote"] = remote
	}
	backup, err := platform.SetHomeTable(home, "backup", table, s.m.now())
	if err != nil {
		return nil, s.fail(err)
	}
	if err := saveConfirmedRemote(home, confirmedRemote{Remote: remote, By: who, At: s.m.now()}); err != nil {
		return nil, s.fail(err) // 設定檔已經改了但沒記成「主人確認過」：不會推，主人再按一次就好
	}
	s.m.update(home, func(st *state) {
		if st.PushedRemote == remote {
			return // 同一個網址（確認、重設）：推過的紀錄照舊，清掉舊紀錄之後要蓋掉的那一版也照舊
		}
		// 換了遠端：上一次推的結果不算數
		st.PushOK, st.PushError, st.PushFailSince, st.PushNotified, st.PushedHead, st.PushedRemote = false, "", time.Time{}, false, "", ""
	})
	s.m.logger().Info("git backup remote changed", "by", who, "set", remote != "", "backup", backup)
	return &sdk.BackupSetGitRemoteResponse{Remote: remote, Backup: backup}, nil
}

// PruneGitHistory 只有主人能叫；在背景做（GBK-5）。
func (s *service) PruneGitHistory(ctx context.Context, req *sdk.BackupPruneGitHistoryRequest) (*sdk.BackupPruneGitHistoryResponse, error) {
	who, err := owner(req.By, "清 git 備份的舊紀錄")
	if err != nil {
		return nil, s.fail(err)
	}
	if req.Kind != sdk.BackupGitText && req.Kind != sdk.BackupGitMedia {
		return nil, s.fail(platform.Invalid("kind", "要說清哪一個：text（文字）或 media（照片影片）"))
	}
	home, err := s.home()
	if err != nil {
		return nil, s.fail(err)
	}
	if _, err := s.m.git(); err != nil {
		return nil, s.fail(platform.Unavailable(noGitProblem))
	}
	st := s.m.snapshot(home)
	if msg := pruneBlocked(*st.repo(req.Kind)); msg != "" { // 上一次有東西讀不到：清了就永久不見（GBK-5）
		return nil, s.fail(platform.Conflict(msg))
	}
	if !s.m.startPrune(home, req.Kind, who) {
		return nil, s.fail(platform.Conflict("已經在清了，等一下看結果"))
	}
	return &sdk.BackupPruneGitHistoryResponse{Started: true}, nil
}

// sizeText 是給人看的大小。
func sizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
