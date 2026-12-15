package gitbackup

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// pushTimeout：推一次最多等這麼久（不互動，卡住就算這次失敗，下一小時再試）。
const pushTimeout = 3 * time.Minute

// scpLike 是 ssh 的簡寫：[帳號@]主機:路徑（例 git@github.com:me/backup.git）。
var scpLike = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?[A-Za-z0-9][A-Za-z0-9.-]*:[A-Za-z0-9._~/][^\s]*$`)

const remoteHint = "網址要是 ssh（例 git@github.com:你的帳號/備份.git）或 https（例 https://github.com/你的帳號/備份.git）"

// ValidRemote 檢查遠端網址的樣子（GBK-4）：只收 ssh（簡寫或 ssh://）與 https；不收帶帳號密碼的（https 的帳號那一段整個不收，
// token 常常就放在那裡；ssh 只收帳號、不收密碼）。空＝不推。回整理過的網址。
func ValidRemote(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n\x00\\") || strings.Contains(s, "::") || len(s) > 500 {
		return "", platform.Invalid("remote", remoteHint)
	}
	creds := platform.Invalid("remote", "網址裡不能放帳號或密碼（例如 https://帳號:密碼@…）；EverGenie 不碰帳密，推的時候用這台電腦本來登入 git 的方式")
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "ssh://"):
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || u.Hostname() == "" || strings.Trim(u.Path, "/") == "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return "", platform.Invalid("remote", remoteHint)
		}
		if u.User != nil {
			if _, hasPass := u.User.Password(); hasPass || u.Scheme == "https" {
				return "", creds
			}
			if strings.HasPrefix(u.User.Username(), "-") {
				return "", platform.Invalid("remote", remoteHint)
			}
		}
		if strings.HasPrefix(u.Hostname(), "-") {
			return "", platform.Invalid("remote", remoteHint)
		}
		return s, nil
	case strings.Contains(s, "://"):
		return "", platform.Invalid("remote", remoteHint)
	case scpLike.MatchString(s):
		user, _, _ := strings.Cut(s, ":")
		if strings.Count(user, "@") > 1 {
			return "", creds
		}
		return s, nil
	}
	return "", platform.Invalid("remote", remoteHint)
}

// readRemote 讀 home.toml 的 [backup] git_remote（空＝不推）。
func readRemote(home string) string {
	raw, err := platform.ReadHomeTable(home)
	if err != nil {
		return ""
	}
	t, _ := raw["backup"].(map[string]any)
	s, _ := t["git_remote"].(string)
	return strings.TrimSpace(s)
}

// errMediaNeverPushed：照片影片那個 repo 永遠不推（法律第 7 條）；程式裡擋，就算 repo 被設了遠端也一樣。
var errMediaNeverPushed = errors.New("照片影片的備份只放在這台電腦，不推出去")

// push 把文字那個 repo 推到遠端。平常不強推：遠端有不一樣的紀錄就算失敗，不蓋掉別的東西。
// lease 不是空的（清掉舊紀錄之後的第一次推，GBK-5）：遠端的分支還是 lease 那一版才蓋掉，被別人改過一樣失敗。
func (r repo) push(ctx context.Context, remote, lease string) error {
	if r.kind != sdk.BackupGitText {
		return errMediaNeverPushed
	}
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	args := []string{"--git-dir=" + r.dir, "-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always", "push", "--quiet", "--no-verify"}
	if lease != "" {
		args = append(args, "--force-with-lease="+branch+":"+lease)
	}
	args = append(args, "--", remote, branch+":"+branch)
	res := run(ctx, r.bin, r.dir, pushEnv(), nil, args...)
	if res.err != nil {
		return &gitError{op: "push", msg: res.msg, err: res.err}
	}
	return nil
}

// plainPushError 是推不上去的白話原因（git 的原話只進日誌）。
func plainPushError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "推太久沒有完成（網路太慢或連不上），下一小時會再試"
	}
	msg := err.Error()
	var ge *gitError
	if errors.As(err, &ge) {
		msg = ge.msg
	}
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "could not resolve host") || strings.Contains(low, "could not resolve hostname") || strings.Contains(low, "network is unreachable") || strings.Contains(low, "connection timed out") || strings.Contains(low, "connection refused") || strings.Contains(low, "operation timed out"):
		return "連不上那個網址（網路斷了，或網址打錯），下一小時會再試"
	case strings.Contains(low, "repository not found") || strings.Contains(low, "does not appear to be a git repository") || strings.Contains(low, "not found"):
		return "找不到那個 repo：網址打錯，或這台電腦沒有權限看到它"
	case strings.Contains(low, "permission denied") || strings.Contains(low, "authentication failed") || strings.Contains(low, "could not read username") || strings.Contains(low, "host key verification failed") || strings.Contains(low, "403"):
		return "這台電腦沒有權限推到那個 repo：請確認這台電腦登入過 git、那個 repo 是你自己的"
	case strings.Contains(low, "stale info"):
		return "遠端在上次推之後被別的地方改過，為了不蓋掉那些改動，這次沒有推；請確認那個 repo 只給這個備份用"
	case strings.Contains(low, "rejected") || strings.Contains(low, "fetch first") || strings.Contains(low, "non-fast-forward"):
		return "遠端已經有不一樣的紀錄，推不上去；請用一個新的、空的私人 repo"
	case strings.Contains(low, "large") || strings.Contains(low, "exceeds"):
		return "有檔案太大，遠端不收（以前放進去的大檔還在紀錄裡）；到 git 備份那一組按文字的「清掉舊紀錄」，之後太大的檔不會再放進去"
	}
	return "推不上去（遠端回報錯誤），下一小時會再試"
}
