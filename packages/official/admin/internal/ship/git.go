package ship

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/minglight/evergenie/sdk"
)

const (
	liveRef  = "refs/remotes/origin/main" // checkout 的 origin 是私人正本 live
	distDir  = "internal/base/app/board/dist/"
	landFlag = "EVERGENIE_SHIP_LAND=1" // live 與複本的 update hook 認這個才放行
)

// 上線程式自己做的 commit（合併、撤掉）會公開，用固定的署名，不用這台電腦設定的人名與信箱。
var gitArgs = []string{"-c", "user.name=EverGenie", "-c", "user.email=noreply@" + sdk.ProductName + ".invalid",
	"-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "core.quotepath=false"}

// repo 是一個 git 資料夾；不吃使用者的 hook 與簽章設定。
type repo struct {
	dir  string
	wait time.Duration // 連網路的指令最多等多久；0＝netWait
}

func (r repo) cmd(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "git", append(append([]string(nil), gitArgs...), args...)...)
	c.Dir = r.dir
	c.Env = append(cleanEnv(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true")
	return c
}

func (r repo) run(ctx context.Context, args ...string) (string, error) {
	return output(r.cmd(ctx, args...), "git "+args[0])
}

// netWait 是連網路的 git 指令最多等多久；沒有時限的話，半死的連線會讓整個隊伍（和退回）一直卡著。
const netWait = 5 * time.Minute

// net 跑要連出去的 git 指令（fetch、push、ls-remote）。逾時是連線的問題，等一下再試，不能怪哪一件。
func (r repo) net(ctx context.Context, args ...string) (string, error) {
	wait := cmp.Or(r.wait, netWait)
	call, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	c := r.cmd(call, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // git 會再開 ssh，要一起關
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = 5 * time.Second
	out, err := output(c, "git "+args[0])
	if err != nil && call.Err() != nil && ctx.Err() == nil {
		return "", later(fmt.Sprintf("git %s 等了 %s 沒有回應（連線有問題）", args[0], wait))
	}
	return out, err
}

func output(c *exec.Cmd, what string) (string, error) {
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		msg := tail(errb.String(), 4)
		if msg == "" {
			msg = tail(out.String(), 4)
		}
		return out.String(), fmt.Errorf("%s 沒做成：%s（%w）", what, msg, err)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func (r repo) rev(ctx context.Context, name string) (string, error) {
	return r.run(ctx, "rev-parse", "--verify", "-q", name+"^{commit}")
}

func (r repo) has(ctx context.Context, sha string) bool {
	return r.cmd(ctx, "cat-file", "-e", sha+"^{commit}").Run() == nil
}

// ancestor：a 是不是 b 的祖先；判斷不了（commit 不在）回錯誤，不猜。
func (r repo) ancestor(ctx context.Context, a, b string) (bool, error) {
	err := r.cmd(ctx, "merge-base", "--is-ancestor", a, b).Run()
	if err == nil {
		return true, nil
	}
	if e, ok := err.(*exec.ExitError); ok && e.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("比不出 %s 跟 %s 的先後：%w", short(a), short(b), err)
}

// live 抓最新的正本，回它的 main。
func (r repo) live(ctx context.Context) (string, error) {
	if _, err := r.net(ctx, "fetch", "-q", "--no-tags", "origin", "+refs/heads/main:"+liveRef); err != nil {
		return "", fmt.Errorf("抓不到私人正本 live：%w", err)
	}
	return r.rev(ctx, liveRef)
}

// remoteMain 直接問那個網址現在的 main，不靠本機記得的。
func (r repo) remoteMain(ctx context.Context, url string) (string, error) {
	out, err := r.net(ctx, "ls-remote", url, "refs/heads/main")
	if err != nil {
		return "", err
	}
	sha, _, _ := strings.Cut(out, "\t")
	if sha == "" {
		return "", fmt.Errorf("那邊沒有 main")
	}
	return sha, nil
}

// push 只快轉、不強推、不帶 tag。land 時讓對面的 hook 放行；環境變數過不了 ssh，所以連同對面的接收指令一起帶。
func (r repo) push(ctx context.Context, url, sha string, land bool) error {
	args := []string{"push", "-q", "--no-follow-tags"}
	if land {
		args = append(args, "--receive-pack="+landFlag+" git-receive-pack")
	}
	_, err := r.net(ctx, append(args, url, sha+":refs/heads/main")...)
	return err
}

// clean 停在某個 commit、丟掉所有改動；不清 .gitignore 裡的（node_modules 重裝很慢）。
func (r repo) clean(ctx context.Context, sha string) error {
	_, _ = r.run(ctx, "merge", "--abort")
	_, _ = r.run(ctx, "revert", "--abort")
	for _, args := range [][]string{{"reset", "-q", "--hard"}, {"checkout", "-q", "--detach", "--force", sha}, {"clean", "-q", "-fd"}} {
		if _, err := r.run(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}

func (r repo) lines(ctx context.Context, args ...string) ([]string, error) {
	out, err := r.run(ctx, args...)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// zlines 讀 -z 的輸出（檔名可能有怪字）。
func (r repo) zlines(ctx context.Context, args ...string) ([]string, error) {
	var out, errb bytes.Buffer
	c := r.cmd(ctx, args...)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("git %s 沒做成：%s（%w）", args[0], tail(errb.String(), 4), err)
	}
	s := strings.TrimSuffix(out.String(), "\x00")
	if s == "" {
		return nil, nil
	}
	return strings.Split(s, "\x00"), nil
}

func (r repo) sameTree(ctx context.Context, a, b string) bool {
	return r.cmd(ctx, "diff", "--quiet", a, b).Run() == nil
}

// revert 在現在的位置撤掉一個 commit（合併的撤掉整件），回新的 commit。
func (r repo) revert(ctx context.Context, sha, message string) (string, error) {
	parents, err := r.run(ctx, "rev-list", "--parents", "-n", "1", sha)
	if err != nil {
		return "", err
	}
	args := []string{"revert", "--no-commit"}
	if len(strings.Fields(parents)) > 2 {
		args = append(args, "-m", "1")
	}
	if _, err := r.run(ctx, append(args, sha)...); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, "commit", "-q", "--allow-empty", "--no-verify", "-m", message); err != nil {
		return "", err
	}
	return r.rev(ctx, "HEAD")
}

// broughtBy 找 sha 是由正本主線上的哪個 commit 帶進來的（base 之後最早一個包含它的），回那個 commit 與它帶進來之前的正本。
func (r repo) broughtBy(ctx context.Context, sha, base, live string) (by, before string, err error) {
	line, err := r.lines(ctx, "rev-list", "--first-parent", "--reverse", base+".."+live)
	if err != nil {
		return "", base, err
	}
	before = base
	for _, c := range line {
		in, err := r.ancestor(ctx, sha, c)
		if err != nil {
			return "", base, err
		}
		if !in {
			if inside, err := r.ancestor(ctx, c, sha); err != nil || inside { // 快轉進去的：sha 自己前面那幾個也是這一件的
				if err != nil {
					return "", base, err
				}
				continue
			}
			before = c
			continue
		}
		return c, before, nil
	}
	return "", base, errors.New("主線上沒有一個 commit 帶著它")
}

// without：live 裡已經沒有「從 before 到 after」那些改動。不碰任何資料夾，在 git 裡試著撤一次，撤完一模一樣就是本來就沒有；
// 撤不了（後來的改動纏在一起）當作看不出來。
func (r repo) without(ctx context.Context, live, before, after string) bool {
	args := []string{"merge-tree", "--write-tree"}
	for _, side := range []string{live, before} { // 兩邊都接在 after 後面，合併時就以它為準
		c, err := r.run(ctx, "commit-tree", side+"^{tree}", "-p", after, "-m", "比一比")
		if err != nil {
			return false
		}
		args = append(args, c)
	}
	tree, err := r.run(ctx, args...)
	return err == nil && tree != "" && r.sameTree(ctx, tree, live)
}

// squash 做一個「從 base 直接變成 tip 的樣子」的 commit（不在任何分支上），撤掉一整條分支時用它當對象。
func (r repo) squash(ctx context.Context, base, tip string) (string, error) {
	return r.run(ctx, "commit-tree", tip+"^{tree}", "-p", base, "-m", "整條分支")
}

// worktree 讓 dir 停在 sha（沒有就建）。給「目前 live 那一版的腳本」用，跟要檢查的那份分開。
func (r repo) worktree(ctx context.Context, dir, sha string) (repo, error) {
	w := repo{dir: dir}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		_, _ = r.run(ctx, "worktree", "prune")
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return w, err
		}
		if _, err := r.run(ctx, "worktree", "add", "-q", "--detach", "--force", dir, sha); err != nil {
			return w, err
		}
	}
	return w, w.clean(ctx, sha)
}

func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}
