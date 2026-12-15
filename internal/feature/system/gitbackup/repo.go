package gitbackup

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// branch 是兩個 repo 的分支（固定，不看這台電腦 git 設定的預設分支）。
const branch = "refs/heads/main"

// 一次交給 git 的檔：最多這麼多個、這麼大（加起來）。第一次的照片 repo 可能好幾 GB，分批做，做到一半被時限切斷時，做完的那幾批下次不用重算。
const (
	batchFiles = 2000
	batchBytes = 512 << 20
)

// repo 是一個備份 repo：git 資料在 dir，工作目錄是家。
type repo struct {
	bin  string
	dir  string // <GitBackupDir>/<kind>.git
	home string
	kind string
}

func repoDir(home, kind string) string {
	return filepath.Join(platform.GitBackupDir(home), kind+".git")
}

// git 跑一個本機的 git 動作：一律指定這個 repo 的 git 資料與工作目錄（--git-dir、--work-tree），所以家裡本來的 .git 不會被讀寫，
// 家裡的 .gitignore 也不影響（只用逐檔的指令，不讓 git 自己掃資料夾）。
func (r repo) git(ctx context.Context, stdin []byte, args ...string) gitRun {
	full := append([]string{"--git-dir=" + r.dir, "--work-tree=" + r.home, "--literal-pathspecs"}, args...)
	var in *bytes.Reader
	if stdin != nil {
		in = bytes.NewReader(stdin)
	}
	if in == nil {
		return run(ctx, r.bin, r.home, localEnv(), nil, full...)
	}
	return run(ctx, r.bin, r.home, localEnv(), in, full...)
}

func (r repo) must(ctx context.Context, stdin []byte, args ...string) (string, error) {
	res := r.git(ctx, stdin, args...)
	if res.err != nil {
		return "", &gitError{op: args[0], msg: res.msg, err: res.err}
	}
	return strings.TrimSpace(string(res.out)), nil
}

// mustRaw 同 must，但輸出原樣回（`-z` 的清單不能 trim：檔名開頭可能是空白）。
func (r repo) mustRaw(ctx context.Context, stdin []byte, args ...string) (string, error) {
	res := r.git(ctx, stdin, args...)
	if res.err != nil {
		return "", &gitError{op: args[0], msg: res.msg, err: res.err}
	}
	return string(res.out), nil
}

// gitError 留著 git 的原話（給日誌與分類原因用；給主人看的是 plainError）。
type gitError struct {
	op  string
	msg string
	err error
}

func (e *gitError) Error() string { return "git " + e.op + ": " + e.msg + ": " + e.err.Error() }
func (e *gitError) Unwrap() error { return e.err }

// rawAttributes 寫進 repo 的 info/attributes（優先順序最高）：家裡的 .gitattributes 不能改掉存進去的內容
// （換行、編碼、過濾程式、$Id$ 展開都關掉），存進去的跟原檔一模一樣。
const rawAttributes = "* -text -eol -filter -ident -diff -merge -working-tree-encoding\n"

// staleLock：索引鎖放了這麼久還在，就當作上一次被切斷留下的（比兩個 repo 的時限都長，不會刪到正在用的）。
const staleLock = 2 * time.Hour

// ensure：repo 不在就建一個（第一次備份）。git 資料只放狀態資料夾；照片 repo 不壓縮（圖與影片本來就壓過，壓了只會慢）。
// 每次都補寫 info/attributes；上一次被切斷留下的舊索引鎖拿掉（新的不動：可能是另一個行程正在用，這次失敗、下一小時再試）。
func (r repo) ensure(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(r.dir, "HEAD")); err != nil {
		if err := os.MkdirAll(filepath.Dir(r.dir), 0o700); err != nil {
			return err
		}
		if res := run(ctx, r.bin, filepath.Dir(r.dir), localEnv(), nil, "init", "--bare", "--quiet", "--template=", r.dir); res.err != nil {
			return &gitError{op: "init", msg: res.msg, err: res.err}
		}
		settings := [][]string{{"symbolic-ref", "HEAD", branch}, {"config", "gc.auto", "0"}, {"config", "core.logAllRefUpdates", "false"}}
		if r.kind == sdk.BackupGitMedia {
			settings = append(settings, []string{"config", "core.compression", "0"}, []string{"config", "core.looseCompression", "0"})
		}
		for _, args := range settings {
			if _, err := r.must(ctx, nil, args...); err != nil {
				return err
			}
		}
	}
	attr := filepath.Join(r.dir, "info", "attributes")
	if old, err := os.ReadFile(attr); err != nil || string(old) != rawAttributes {
		if err := os.MkdirAll(filepath.Dir(attr), 0o700); err != nil {
			return err
		}
		if err := platform.AtomicWrite(attr, []byte(rawAttributes), 0o600); err != nil {
			return err
		}
	}
	lock := filepath.Join(r.dir, "index.lock")
	if info, err := os.Stat(lock); err == nil && time.Since(info.ModTime()) > staleLock {
		_ = os.Remove(lock)
	}
	return nil
}

// head 回這個 repo 現在的 commit 與 tree；還沒有 commit 回空的。
func (r repo) head(ctx context.Context) (commit, tree string) {
	res := r.git(ctx, nil, "rev-parse", "-q", "--verify", branch)
	if res.err != nil {
		return "", ""
	}
	commit = strings.TrimSpace(string(res.out))
	res = r.git(ctx, nil, "rev-parse", "-q", "--verify", branch+"^{tree}")
	if res.err != nil {
		return commit, ""
	}
	return commit, strings.TrimSpace(string(res.out))
}

// emptyTree 是沒有任何檔的 tree。
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// commitResult 是一次備份的結果。
type commitResult struct {
	committed bool
	head      string
	files     int
	progress  bool // 沒做完時：這次至少有一批放進去了（下一次接著做）
}

// commit 把這次要收的檔放進索引（新的、改過的加進去，不在清單的拿掉），跟上一次一樣就不記，不一樣就記一筆（訊息帶時間）。
// 只用 git 的底層指令（update-index、write-tree、commit-tree、update-ref）：不讀家裡的 .gitignore、不跑任何外掛程式、不用主人的 git 設定。
func (r repo) commit(ctx context.Context, files []file, now time.Time) (commitResult, error) {
	if err := r.ensure(ctx); err != nil {
		return commitResult{}, err
	}
	want := make(map[string]bool, len(files))
	for _, f := range files {
		want[f.rel] = true
	}
	listed, err := r.mustRaw(ctx, nil, "ls-files", "-z")
	if err != nil {
		return commitResult{}, err
	}
	var gone bytes.Buffer
	for _, p := range strings.Split(listed, "\x00") {
		if p != "" && !want[p] {
			gone.WriteString(p)
			gone.WriteByte(0)
		}
	}
	if gone.Len() > 0 {
		if _, err := r.must(ctx, gone.Bytes(), "update-index", "--force-remove", "-z", "--stdin"); err != nil {
			return commitResult{}, err
		}
	}
	for start := 0; start < len(files); {
		var batch bytes.Buffer
		var size int64
		end := start
		for end < len(files) && end-start < batchFiles && (end == start || size+files[end].size <= batchBytes) {
			batch.WriteString(files[end].rel)
			batch.WriteByte(0)
			size += files[end].size
			end++
		}
		// --remove：走完清單之後才被刪掉的檔照樣拿掉；--replace：檔變資料夾（或反過來）也收得進去。
		if _, err := r.must(ctx, batch.Bytes(), "update-index", "--add", "--remove", "--replace", "-z", "--stdin"); err != nil {
			return commitResult{progress: start > 0}, err
		}
		start = end
	}
	tree, err := r.must(ctx, nil, "write-tree")
	if err != nil {
		return commitResult{}, err
	}
	parent, old := r.head(ctx)
	if tree == old || (parent == "" && tree == emptyTree) {
		return commitResult{head: parent, files: len(files)}, nil
	}
	args := []string{"commit-tree", tree, "-m", "備份 " + now.Format("2006-01-02 15:04")}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	c, err := r.must(ctx, nil, args...)
	if err != nil {
		return commitResult{}, err
	}
	ref := []string{"update-ref", branch, c}
	if parent != "" {
		ref = append(ref, parent)
	}
	if _, err := r.must(ctx, nil, ref...); err != nil {
		return commitResult{}, err
	}
	return commitResult{committed: true, head: c, files: len(files)}, nil
}

// headBytes 是現在這版所有檔加起來多大（git 記的大小）。
func (r repo) headBytes(ctx context.Context) (int64, error) {
	out, err := r.must(ctx, nil, "ls-tree", "-r", "-l", "-z", "--full-tree", branch)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, line := range strings.Split(out, "\x00") {
		meta, _, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 4 {
			continue
		}
		if n, err := strconv.ParseInt(fields[3], 10, 64); err == nil {
			total += n
		}
	}
	return total, nil
}

// reclaimable 估「只留現在這版」能省多少：repo 存的資料（objects/）減掉現在這版所有檔的大小（照片影片那個不壓縮，
// 存的不會比原檔小，所以這個數字偏小、是保守值）；算不出來回 0。
func (r repo) reclaimable(ctx context.Context) int64 {
	if c, _ := r.head(ctx); c == "" {
		return 0
	}
	cur, err := r.headBytes(ctx)
	if err != nil {
		return 0
	}
	if n := dirBytes(filepath.Join(r.dir, "objects")) - cur; n > 0 {
		return n
	}
	return 0
}

// squash 把紀錄改成只剩一個 commit（現在這版），清掉舊的紀錄與用不到的資料（GBK-5），回新的 commit。兩個 repo 都可以：
// 照片的為了省空間；文字的為了把不小心放進去的檔（密碼、太大的檔）從紀錄裡拿掉。
func (r repo) squash(ctx context.Context, now time.Time) (string, error) {
	parent, tree := r.head(ctx)
	if parent == "" || tree == "" {
		return "", errNothingToPrune
	}
	c, err := r.must(ctx, nil, "commit-tree", tree, "-m", "只留 "+now.Format("2006-01-02 15:04")+" 這一版（清掉舊紀錄）")
	if err != nil {
		return "", err
	}
	if _, err := r.must(ctx, nil, "update-ref", branch, c, parent); err != nil {
		return "", err
	}
	if _, err := r.must(ctx, nil, "reflog", "expire", "--expire=now", "--all"); err != nil {
		return "", err
	}
	// 只刪用不到的散裝物件（prune），不重新打包：這兩個 repo 從來不打包（gc.auto 0），所以舊的檔都是散裝的、刪得掉；
	// 重新打包要另外一份跟整個 repo 一樣大的空間，照片 repo 可能好幾百 GB，會把磁碟寫滿。
	_, err = r.must(ctx, nil, "prune", "--expire=now")
	return c, err
}

var errNothingToPrune = errors.New("nothing to prune")

// dirBytes 是資料夾裡所有一般檔加起來多大（不跟符號連結）。
func dirBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// plainError 把備份沒做成的原因換成給主人看的白話（git 的原話只進日誌）。
func plainError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "這次做太久、先停下來了（第一次備份照片會比較久），下一次會接著做"
	}
	msg := err.Error()
	var ge *gitError
	if errors.As(err, &ge) {
		msg = ge.msg
	}
	switch {
	case strings.Contains(msg, "No space left") || strings.Contains(msg, "no space left"):
		return "這台電腦的空間不夠，這次沒備份成；清出一些空間後會自己再試"
	case strings.Contains(msg, "Permission denied") || strings.Contains(msg, "permission denied"):
		return "有檔案讀不到（沒有權限），這次沒備份成；下一次會再試"
	}
	return "這次沒備份成（git 回報錯誤），下一次會再試"
}
