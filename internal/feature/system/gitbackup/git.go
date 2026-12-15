package gitbackup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// 備份的作者：固定的名字與一定送不到的信箱，不用主人的 git 設定、也不改它（GBK-3）。
const (
	authorName  = "EverGenie 備份"
	authorEmail = "backup@evergenie.invalid"
)

// errNoGit：這台電腦沒有能用的 git。
var errNoGit = errors.New("no usable git")

// findGit 找這台的 git：照服務的 PATH 找，再看常見的位置。macOS 的 /usr/bin/git 只是個轉接：開發工具沒裝時一跑就跳出
// 安裝視窗，所以先問系統開發工具在不在，不在就當作沒有 git（不能每小時跳一次視窗）。
func findGit() (string, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		for _, p := range []string{"/opt/homebrew/bin/git", "/usr/local/bin/git"} {
			if info, serr := os.Stat(p); serr == nil && info.Mode().IsRegular() {
				return p, nil
			}
		}
		return "", errNoGit
	}
	if runtime.GOOS == "darwin" && bin == "/usr/bin/git" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if exec.CommandContext(ctx, "/usr/bin/xcode-select", "-p").Run() != nil {
			return "", errNoGit
		}
	}
	return bin, nil
}

// gitRun 是跑一次 git 的結果。
type gitRun struct {
	out []byte
	err error
	msg string // stderr（給日誌與判斷原因用，不直接給主人看）
}

// localEnv：本機的 git 動作不讀這台電腦的 git 設定（全域與系統的都不讀），也不吃外面帶進來的 GIT_* 環境，
// 結果只看這個家的檔案；作者固定（GBK-3）。
func localEnv() []string {
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") && !strings.HasPrefix(kv, "LC_ALL=") {
			env = append(env, kv)
		}
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C",
		"GIT_AUTHOR_NAME="+authorName, "GIT_AUTHOR_EMAIL="+authorEmail,
		"GIT_COMMITTER_NAME="+authorName, "GIT_COMMITTER_EMAIL="+authorEmail,
	)
}

// pushEnv：推的時候用這台電腦本來的 git 登入方式（全域設定、鑰匙圈、ssh 金鑰都照舊），EverGenie 不碰帳密；
// 但絕不互動：不問密碼、沒有終端機、整次有時限（GBK-4）。只拿掉會指錯 repo 的 GIT_* 環境。
func pushEnv() []string {
	drop := map[string]bool{"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_OBJECT_DIRECTORY": true,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": true, "GIT_NAMESPACE": true, "GIT_PREFIX": true, "GIT_TERMINAL_PROMPT": true,
		"GIT_ASKPASS": true, "LC_ALL": true}
	env := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			env = append(env, kv)
		}
	}
	// ssh 的指令不換（主人在 git 設定裡指定的金鑰、指令照用）；git 跑在自己的行程群組、沒有終端機，ssh 問不了密碼，
	// 也不用跳視窗問（SSH_ASKPASS_REQUIRE=never），卡住的靠整次的時限收掉。
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "SSH_ASKPASS_REQUIRE=never", "LC_ALL=C")
}

// run 跑 git：自己一個行程群組、脫離終端機（任何要問人的都直接失敗），ctx 到期或取消時整個群組一起收掉。
func run(ctx context.Context, bin, dir string, env []string, stdin io.Reader, args ...string) gitRun {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return gitRun{out: out.Bytes(), err: err, msg: strings.TrimSpace(errb.String())}
}
