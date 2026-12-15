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
	return []app.Mount{{Service: "backup", Impl: &service{m: m}, Methods: []string{"git_status", "set_git_remote", "prune_media_history"}}}
}

type service struct{ m *Module }

var _ interface {
	GitStatus(context.Context, *sdk.BackupGitStatusRequest) (*sdk.BackupGitStatusResponse, error)
	SetGitRemote(context.Context, *sdk.BackupSetGitRemoteRequest) (*sdk.BackupSetGitRemoteResponse, error)
	PruneMediaHistory(context.Context, *sdk.BackupPruneMediaHistoryRequest) (*sdk.BackupPruneMediaHistoryResponse, error)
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
	res := &sdk.BackupGitStatusResponse{
		Text:   repoView(sdk.BackupGitText, st.Text, s.m.textRun.Load()),
		Media:  repoView(sdk.BackupGitMedia, st.Media, s.m.mediaRun.Load()),
		Remote: readRemote(home), PushAt: st.PushAt, PushOK: st.PushOK, PushError: st.PushError,
		Reclaimable: st.Reclaimable, Pruning: s.m.pruning.Load(), PruneAt: st.PruneAt, PruneResult: st.PruneResult,
	}
	if _, err := s.m.git(); err != nil {
		res.Problem = noGitProblem
	}
	return res, nil
}

func repoView(kind string, r repoState, running bool) sdk.BackupGitRepo {
	return sdk.BackupGitRepo{Kind: kind, LastAt: r.LastAt, CheckedAt: r.CheckedAt, Bytes: r.Bytes, Files: int32(min(r.Files, 1<<31-1)),
		Error: r.Error, FailingSince: r.FailingSince, Running: running}
}

// SetGitRemote 只有主人能改；網址先驗（GBK-4），寫進 home.toml 的 [backup] git_remote（跟改設定同一套備份與驗證）。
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
	s.m.update(home, func(st *state) { // 換了遠端：上一次推的結果不算數
		st.PushOK, st.PushError, st.PushFailSince, st.PushNotified, st.PushedHead, st.PushedRemote = false, "", time.Time{}, false, "", ""
	})
	s.m.logger().Info("git backup remote changed", "by", who, "set", remote != "", "backup", backup)
	return &sdk.BackupSetGitRemoteResponse{Remote: remote, Backup: backup}, nil
}

// PruneMediaHistory 只有主人能叫；在背景做（GBK-5）。
func (s *service) PruneMediaHistory(ctx context.Context, req *sdk.BackupPruneMediaHistoryRequest) (*sdk.BackupPruneMediaHistoryResponse, error) {
	who, err := owner(req.By, "清照片影片備份的舊紀錄")
	if err != nil {
		return nil, s.fail(err)
	}
	home, err := s.home()
	if err != nil {
		return nil, s.fail(err)
	}
	if _, err := s.m.git(); err != nil {
		return nil, s.fail(platform.Unavailable(noGitProblem))
	}
	if !s.m.startPrune(home, who) {
		return nil, s.fail(platform.Conflict("已經在清了，等一下看結果"))
	}
	return &sdk.BackupPruneMediaHistoryResponse{Started: true}, nil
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
