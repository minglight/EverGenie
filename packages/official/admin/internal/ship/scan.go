package ship

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

const allowFile = "ai_docs/public-allow.txt"

// errHit 是掃到私人字（要改內容）；其他錯誤是沒掃成（不能當作過了）。
type errHit struct{ msg string }

func (e errHit) Error() string { return e.msg }

func isHit(err error) bool {
	var h errHit
	return errors.As(err, &h)
}

// scanDir 用 tools 那一版的 scripts/public-check.sh 掃一個資料夾；沒有私人清單也算沒過。
func scanDir(ctx context.Context, tools repo, dir string) error {
	c := exec.CommandContext(ctx, filepath.Join(tools.dir, "scripts", "public-check.sh"), "--require-blocklist", dir)
	c.Env = cleanEnv()
	out, err := c.CombinedOutput()
	if err == nil {
		return nil
	}
	var e *exec.ExitError
	if errors.As(err, &e) && e.ExitCode() == 1 {
		return errHit{hitLines(string(out))}
	}
	return fmt.Errorf("私人字檢查沒做成：%s（%w）", tail(string(out), 3), err)
}

// hitLines 只留「檔案:行號: 規則」那幾行；那支工具本來就不印私人的字。
func hitLines(out string) string {
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "注意：放行清單") {
			continue
		}
		if keep = append(keep, l); len(keep) == 8 {
			break
		}
	}
	return tilde(strings.Join(keep, "\n"))
}

// scanHistory 掃 base..tip 的每一個 commit：訊息、作者，還有那個 commit 改到的檔當時的樣子。
// 只看最後的樹不夠：先寫進去、後來刪掉的字還在歷史裡，推上公開就收不回來。
// 放行清單用 allow 那個 commit 的，不用各個 commit 自己帶的。
func scanHistory(ctx context.Context, r, tools repo, base, tip, allow string) error {
	commits, err := r.lines(ctx, "rev-list", "--reverse", base+".."+tip)
	if err != nil {
		return err
	}
	allowed, err := r.run(ctx, "show", allow+":"+allowFile)
	if err != nil {
		allowed = "" // 那一版沒有放行清單＝什麼都不放行
	}
	for _, sha := range commits {
		if err := scanCommit(ctx, r, tools, sha, allowed); err != nil {
			if isHit(err) {
				return errHit{fmt.Sprintf("commit %s 裡有不能公開的字（後來刪掉也還在歷史裡，要改寫那個 commit）：\n%s", short(sha), err)}
			}
			return fmt.Errorf("commit %s：%w", short(sha), err)
		}
	}
	return nil
}

func scanCommit(ctx context.Context, r, tools repo, sha, allowed string) error {
	dir, err := os.MkdirTemp("", shipName+"-scan-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	message, err := r.run(ctx, "log", "-1", "--format=%an <%ae>%n%cn <%ce>%n%B", sha)
	if err != nil {
		return err
	}
	if err := writeUnder(dir, "COMMIT_MESSAGE.txt", []byte(message)); err != nil {
		return err
	}
	if allowed != "" {
		if err := writeUnder(dir, allowFile, []byte(allowed)); err != nil {
			return err
		}
	}
	files, err := changedBlobs(ctx, r, sha)
	if err != nil {
		return err
	}
	if err := exportBlobs(ctx, r, dir, files); err != nil {
		return err
	}
	return scanDir(ctx, tools, dir)
}

type blob struct{ mode, sha, path string }

// changedBlobs 是一個 commit 改到的檔。合併的 commit 只算跟兩邊都不一樣的（各邊自己的已經在各自的 commit 掃過）。
func changedBlobs(ctx context.Context, r repo, sha string) ([]blob, error) {
	// -c 的格式：一個冒號一個上層；最後一個 mode 與 sha 是這個 commit 的
	rows, err := r.zlines(ctx, "diff-tree", "-r", "-c", "-z", "--root", "--no-commit-id", "--no-renames", "--raw", "--no-abbrev", sha)
	if err != nil {
		return nil, err
	}
	var out []blob
	for i := 0; i+1 < len(rows); i += 2 {
		n := len(rows[i]) - len(strings.TrimLeft(rows[i], ":"))
		f := strings.Fields(strings.TrimLeft(rows[i], ":"))
		if n == 0 || len(f) < 2*(n+1) {
			return nil, fmt.Errorf("看不懂 git 列出的改動")
		}
		b := blob{mode: f[n], sha: f[2*n+1], path: rows[i+1]}
		if b.mode == "000000" { // 刪掉的
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

func exportBlobs(ctx context.Context, r repo, dir string, files []blob) error {
	if len(files) == 0 {
		return nil
	}
	var in bytes.Buffer
	for _, f := range files {
		if f.mode == "160000" {
			return errHit{f.path + "：是子模組，內容掃不到"}
		}
		if strings.IndexFunc(f.path, unicode.IsControl) >= 0 {
			return errHit{"有檔名帶控制字元，請改名"}
		}
		in.WriteString(f.sha + "\n")
	}
	c := r.cmd(ctx, "cat-file", "--batch")
	c.Stdin = &in
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	err = readBlobs(bufio.NewReader(out), dir, files)
	if err != nil {
		_ = c.Process.Kill()
	}
	if werr := c.Wait(); err == nil {
		err = werr
	}
	return err
}

func readBlobs(rd *bufio.Reader, dir string, files []blob) error {
	for _, f := range files {
		head, err := rd.ReadString('\n')
		if err != nil {
			return err
		}
		h := strings.Fields(head)
		if len(h) != 3 || h[1] != "blob" {
			return fmt.Errorf("讀不到 %s 的內容", f.path)
		}
		n, err := strconv.Atoi(h[2])
		if err != nil {
			return err
		}
		data := make([]byte, n+1) // 後面多一個換行
		if _, err := io.ReadFull(rd, data); err != nil {
			return err
		}
		if f.path == allowFile {
			f.path = "ai_docs/public-allow.changed.txt" // 照樣掃它的字，但不能讓被掃的這份決定放行什麼
		}
		if err := writeUnder(dir, f.path, data[:n]); err != nil {
			return err
		}
	}
	return nil
}

func writeUnder(dir, rel string, data []byte) error {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if !strings.HasPrefix(p, dir+string(filepath.Separator)) {
		return errHit{"有檔案的路徑跑到 repo 外面"}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// newBinaries 是 base..tip 之間任何一個 commit 新增或改過的圖片與二進位檔：程式看不出圖裡有沒有私人的東西。
func newBinaries(ctx context.Context, r repo, base, tip string) ([]string, error) {
	rows, err := r.zlines(ctx, "log", "-z", "--no-renames", "--diff-merges=combined", "--diff-filter=AMT", "--numstat", "--format=", base+".."+tip)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, row := range rows {
		f := strings.SplitN(strings.TrimSpace(row), "\t", 3)
		if len(f) != 3 || seen[f[2]] {
			continue
		}
		if f[0] == "-" || mediaRE.MatchString(f[2]) {
			seen[f[2]] = true
			out = append(out, f[2])
		}
	}
	return out, nil
}
