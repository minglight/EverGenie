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
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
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

var (
	hitRE     = regexp.MustCompile(`^(.*:\d+: )([^（]*)`)
	bracketRE = regexp.MustCompile(`\[[^\]]*\]`)
)

// builtinRules 是 public-check.sh 內建規則的名字（TestBuiltinRuleNamesMatch 守著）。不在這裡面的是私人清單裡自己取的名字，也可能看得出是誰。
var builtinRules = map[string]bool{"email": true, "ts-net": true, "users-path": true, "secret-token": true, "private-key": true,
	"secret-field": true, "private-ip": true, "image-metadata": true, "odd-filename": true}

const listedWord = "私人清單裡的字"

// hitLines 只留「檔案:行號: 類別」：檔名裡的私人字那支工具已經遮過；類別後面附的提示（命中的頭尾幾個字）、
// 私人清單裡取的名字都不留，這些字會進隊伍檔、紀錄與通知。
func hitLines(out string) string {
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		m := hitRE.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		kind := strings.TrimSpace(m[2])
		if !builtinRules[kind] {
			kind = listedWord
		}
		where := bracketRE.ReplaceAllStringFunc(m[1], func(b string) string { // 檔名裡遮掉的地方寫的是那一條的名字
			if builtinRules[strings.Trim(b, "[]")] {
				return b
			}
			return "[" + listedWord + "]"
		})
		if keep = append(keep, where+kind); len(keep) == 8 {
			break
		}
	}
	return tilde(strings.Join(keep, "\n"))
}

// escapeRE 是把字換一種寫法的樣子：\uXXXX、\u{…}、\UXXXXXXXX、\xXX、%XX、&#…;。
var escapeRE = regexp.MustCompile(`(?:\\u[0-9a-fA-F]{4}|\\u\{[0-9a-fA-F]{1,6}\}|\\U[0-9a-fA-F]{8}|\\x[0-9a-fA-F]{2}|%[0-9a-fA-F]{2}|&#(?:[0-9]{1,7}|[xX][0-9a-fA-F]{1,6});)+`)
var escapeOne = regexp.MustCompile(`\\u[0-9a-fA-F]{4}|\\u\{[0-9a-fA-F]+\}|\\U[0-9a-fA-F]{8}|\\x[0-9a-fA-F]{2}|%[0-9a-fA-F]{2}|&#[0-9xXa-fA-F]+;`)

// unescape 把換了寫法的字還原；包兩層的最多解三輪。解出來的控制字元換成空格：換行會讓行號跑掉，NUL 會讓整個檔被當成二進位跳過。
func unescape(data []byte) []byte {
	for range 3 {
		out := escapeRE.ReplaceAllFunc(data, func(run []byte) []byte {
			var b []byte
			var pair rune
			for _, e := range escapeOne.FindAll(run, -1) {
				digits, base, raw := strings.Trim(string(e[1:]), "uUxX#{};"), 16, e[0] == '%' || e[1] == 'x'
				if e[0] == '&' && e[2] != 'x' && e[2] != 'X' {
					base = 10
				}
				n, err := strconv.ParseInt(digits, base, 32)
				switch c := rune(n); {
				case err != nil:
					b = append(b, ' ')
				case raw:
					b = append(b, byte(n))
				case pair != 0 && utf16.IsSurrogate(c):
					b, pair = utf8.AppendRune(b, utf16.DecodeRune(pair, c)), 0
				case utf16.IsSurrogate(c):
					pair = c
				default:
					b, pair = utf8.AppendRune(b, c), 0
				}
			}
			return bytes.Map(func(c rune) rune {
				if unicode.IsControl(c) {
					return ' '
				}
				return c
			}, bytes.ToValidUTF8(b, []byte(" ")))
		})
		if bytes.Equal(out, data) {
			break
		}
		data = out
	}
	return data
}

// scanTwice 掃一次原樣；有換了寫法的字的檔，還原之後再掃一次（同樣的檔名、同一份放行清單）。
func scanTwice(ctx context.Context, tools repo, dir string) error {
	if err := scanDir(ctx, tools, dir); err != nil {
		return err
	}
	plain, err := os.MkdirTemp("", shipName+"-scan-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(plain)
	found := false
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out := data
		if rel != filepath.FromSlash(allowFile) {
			if out = unescape(data); bytes.Equal(out, data) {
				return nil
			}
			found = true
		}
		return writeUnder(plain, filepath.ToSlash(rel), out)
	}); err != nil {
		return err
	}
	if !found {
		return nil
	}
	if err := scanDir(ctx, tools, plain); isHit(err) {
		return errHit{"換了寫法（\\uXXXX、%XX 這類）的字，還原之後：\n" + err.Error()}
	} else if err != nil {
		return err
	}
	return nil
}

// scanText 用私人清單與通用規則掃一段字（審查的結論要存下來之前用）。
func scanText(ctx context.Context, tools repo, text string) error {
	dir, err := os.MkdirTemp("", shipName+"-scan-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "text.txt"), []byte(text+"\n"), 0o600); err != nil {
		return err
	}
	return scanTwice(ctx, tools, dir)
}

// scanRange 掃 base..tip 會公開的全部東西：每個 commit 的原文（標頭、作者、訊息、tag 的附註）、每個 commit 改到的檔當時的樣子、
// 最後的樹。只看最後的樹不夠：先寫進去、後來刪掉的字還在歷史裡，推上公開就收不回來。全部直接從 git 的物件讀，
// 不看 checkout 出來的檔（只差大小寫的兩個檔在這台會互相蓋掉）。放行清單用 tip 那一版的，不用各個 commit 自己帶的。
//
// 回的 opaque 是程式看不出內容的檔（圖片、二進位、編成一長串的），base 已經有的不算；要人看過才能公開。
func scanRange(ctx context.Context, r, tools repo, base, tip string) (opaque []string, err error) {
	commits, err := r.lines(ctx, "rev-list", "--reverse", base+".."+tip)
	if err != nil || len(commits) == 0 {
		return nil, err
	}
	if err := scanRawCommits(ctx, r, tools, commits); err != nil {
		return nil, err
	}
	final, err := treeBlobs(ctx, r, tip)
	if err != nil {
		return nil, err
	}
	var allowed []byte // 那一版沒有放行清單＝什麼都不放行
	for _, b := range final {
		if b.path == allowFile {
			if err := r.objects(ctx, "blob", []string{b.sha}, func(_ int, data []byte) error { allowed = data; return nil }); err != nil {
				return nil, err
			}
		}
	}
	old, err := treeBlobs(ctx, r, base)
	if err != nil {
		return nil, err
	}
	look := &opaqueFinder{r: r, base: old, seen: map[string]bool{}}
	for i, sha := range commits {
		where := "commit " + short(sha)
		tree := final
		if i < len(commits)-1 {
			if tree, err = treeBlobs(ctx, r, sha); err != nil {
				return nil, err
			}
		}
		if err := checkPaths(tree); err != nil {
			return nil, fmt.Errorf("%s：%w", where, err)
		}
		files, err := changedBlobs(ctx, r, sha)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", where, err)
		}
		if err := scanBlobs(ctx, r, tools, files, allowed, look); err != nil {
			if isHit(err) {
				return nil, errHit{fmt.Sprintf("%s 裡有不能公開的字（後來刪掉也還在歷史裡，要改寫那個 commit）：\n%s", where, err)}
			}
			return nil, fmt.Errorf("%s：%w", where, err)
		}
	}
	if err := scanBlobs(ctx, r, tools, final, allowed, nil); err != nil {
		if isHit(err) {
			return nil, errHit{"現在的內容有不能公開的字：\n" + err.Error()}
		}
		return nil, fmt.Errorf("現在的內容：%w", err)
	}
	return look.found, nil
}

// knownHeaders 是看得懂的 commit 標頭；其他的（自己加的、換了編碼讓字認不出來的）不知道裡面是什麼，停下來。
var knownHeaders = map[string]bool{"tree": true, "parent": true, "author": true, "committer": true, "gpgsig": true, "gpgsig-sha256": true, "mergetag": true}

func checkHeaders(raw []byte) error {
	head, _, ok := bytes.Cut(raw, []byte("\n\n"))
	if !ok {
		head = raw
	}
	for _, l := range strings.Split(string(head), "\n") {
		if strings.HasPrefix(l, " ") { // 上一個標頭的續行
			continue
		}
		if key, _, _ := strings.Cut(l, " "); !knownHeaders[key] {
			return errHit{"帶了不認得的標頭，請重做那個 commit"}
		}
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return errHit{"訊息不是 UTF-8，掃不到裡面的字，請重做那個 commit"}
	}
	return nil
}

// scanRawCommits 掃 commit 的原文。自己一個資料夾、沒有放行清單，被掃的檔蓋不掉它，也放行不了它。
func scanRawCommits(ctx context.Context, r, tools repo, commits []string) error {
	dir, err := os.MkdirTemp("", shipName+"-scan-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	err = r.objects(ctx, "commit", commits, func(i int, data []byte) error {
		if err := checkHeaders(data); err != nil {
			return errHit{"commit " + short(commits[i]) + " " + err.Error()}
		}
		return os.WriteFile(filepath.Join(dir, "commit-"+short(commits[i])+"-message.txt"), data, 0o600)
	})
	if err != nil {
		return err
	}
	if err := scanTwice(ctx, tools, dir); err != nil {
		if isHit(err) {
			return errHit{"commit 的訊息、署名或附註裡有不能公開的字（要改寫那個 commit）：\n" + err.Error()}
		}
		return err
	}
	return nil
}

type blob struct{ mode, sha, path string }

func (b blob) where() string { return "內容編號 " + short(b.sha) + " 的檔" } // 檔名可能就有私人字，不寫出來

// foldPath 是「在不分大小寫的磁碟上算不算同一個」的鍵。
func foldPath(p string) string {
	return strings.Map(func(c rune) rune {
		low := c
		for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
			low = min(low, f)
		}
		return low
	}, p)
}

// oddPath：同一個檔名有好幾種寫法的字（組合字元、相容字、看不見的字）。標準庫沒有 NFC 可以用，直接不收，比自己換算可靠。
func oddPath(p string) bool {
	return !utf8.ValidString(p) || strings.IndexFunc(p, func(c rune) bool {
		return unicode.IsControl(c) || unicode.In(c, unicode.M, unicode.Cf, unicode.Co) || c == '\u2126' || c == '\u212a' || c == '\u212b' ||
			c >= 0x1100 && c <= 0x11ff || c >= 0xf900 && c <= 0xfaff || c >= 0x2f800 && c <= 0x2fa1f || c >= 0x1f00 && c <= 0x1fff
	}) >= 0
}

// checkPaths 擋掉掃不準的檔名：撞在一起的（取出來會互相蓋掉）、冒充放行清單的、跑到外面的、子模組。
func checkPaths(files []blob) error {
	seen := map[string]string{foldPath(allowFile): allowFile, foldPath(path.Dir(allowFile)): path.Dir(allowFile)}
	for _, f := range files {
		switch {
		case f.mode == "160000":
			return errHit{f.where() + "是子模組，內容掃不到"}
		case oddPath(f.path):
			return errHit{f.where() + "，檔名帶了控制字元、組合字元或看不見的字，請改名"}
		}
		part := ""
		for _, p := range strings.Split(f.path, "/") { // 資料夾只差大小寫也會混在一起
			if p == "" || p == "." || p == ".." || foldPath(p) == ".git" {
				return errHit{f.where() + "，路徑不對"}
			}
			part = strings.TrimPrefix(part+"/"+p, "/")
			if was, ok := seen[foldPath(part)]; ok && was != part {
				return errHit{f.where() + "，檔名或資料夾名跟另一個只差大小寫（或撞到放行清單的名字），請改名"}
			}
			seen[foldPath(part)] = part
		}
	}
	return nil
}

func treeBlobs(ctx context.Context, r repo, sha string) ([]blob, error) {
	rows, err := r.zlines(ctx, "ls-tree", "-r", "-z", "--full-tree", sha)
	if err != nil {
		return nil, err
	}
	var out []blob
	for _, row := range rows {
		meta, path, ok := strings.Cut(row, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return nil, fmt.Errorf("看不懂 git 列出的檔")
		}
		out = append(out, blob{mode: f[0], sha: f[2], path: path})
	}
	return out, nil
}

// changedBlobs 是一個 commit 改到的檔。合併的 commit 只算跟兩邊都不一樣的（各邊自己的已經在各自的 commit 掃過）。
func changedBlobs(ctx context.Context, r repo, sha string) ([]blob, error) {
	// -c 的格式：一個冒號一個上層；最後一個 mode 與 sha 是這個 commit 的
	rows, err := r.zlines(ctx, "diff-tree", "-r", "-c", "-z", "--root", "--no-commit-id", "--no-renames", "--raw", "--no-abbrev", sha)
	if err != nil {
		return nil, err
	}
	var out []blob
	for i := 0; i < len(rows); i += 2 {
		n := len(rows[i]) - len(strings.TrimLeft(rows[i], ":"))
		f := strings.Fields(strings.TrimLeft(rows[i], ":"))
		if n == 0 || len(f) < 2*(n+1) || i+1 >= len(rows) {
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

// scanBlobs 把一批檔從 git 取到暫存資料夾、連同放行清單一起掃。放行清單自己被改到的話另外掃，不讓被掃的那份決定放行什麼。
func scanBlobs(ctx context.Context, r, tools repo, files []blob, allowed []byte, look *opaqueFinder) error {
	var plain, lists []blob
	for _, f := range files {
		if f.path == allowFile {
			lists = append(lists, f)
		} else {
			plain = append(plain, f)
		}
	}
	for _, part := range []struct {
		files []blob
		allow bool
	}{{plain, true}, {lists, false}} {
		if len(part.files) == 0 {
			continue
		}
		if err := func() error {
			dir, err := os.MkdirTemp("", shipName+"-scan-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			if part.allow && allowed != nil {
				if err := writeUnder(dir, allowFile, allowed); err != nil {
					return err
				}
			}
			ids := make([]string, len(part.files))
			for i, f := range part.files {
				ids[i] = f.sha
			}
			if err := r.objects(ctx, "blob", ids, func(i int, data []byte) error {
				if look != nil {
					if err := look.see(ctx, part.files[i], data); err != nil {
						return err
					}
				}
				return writeUnder(dir, part.files[i].path, data)
			}); err != nil {
				return err
			}
			return scanTwice(ctx, tools, dir)
		}(); err != nil {
			return err
		}
	}
	return nil
}

// objects 照順序讀一批 git 物件的原文。
func (r repo) objects(ctx context.Context, kind string, ids []string, use func(i int, data []byte) error) error {
	c := r.cmd(ctx, "cat-file", "--batch")
	c.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	rd := bufio.NewReader(out)
	err = func() error {
		for i, id := range ids {
			head, err := rd.ReadString('\n')
			if err != nil {
				return err
			}
			h := strings.Fields(head)
			if len(h) != 3 || h[1] != kind {
				return fmt.Errorf("讀不到 git 物件 %s 的內容", short(id))
			}
			n, err := strconv.Atoi(h[2])
			if err != nil {
				return err
			}
			data := make([]byte, n+1) // 後面多一個換行
			if _, err := io.ReadFull(rd, data); err != nil {
				return err
			}
			if err := use(i, data[:n]); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		_ = c.Process.Kill()
	}
	if werr := c.Wait(); err == nil {
		err = werr
	}
	return err
}

func writeUnder(dir, rel string, data []byte) error {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if !strings.HasPrefix(p, dir+string(filepath.Separator)) {
		return errHit{"有檔案的路徑跑到 repo 外面"}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // 已經有了＝撞名，不能蓋過去
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// packedRE 是把別的東西編成文字塞進來的樣子：data: 的圖片影音檔案、很長的 base64、一行接一行或用 + 接起來的 base64、一個一個數字寫的位元組。
var packedRE = regexp.MustCompile("(?m:^[ \t\"'+`]*[A-Za-z0-9+/=]{40,}[\"',+ \t`]*\r?\n){4,}|(?:[\"'`][A-Za-z0-9+/_=-]{16,}[\"'`]\\s*\\+\\s*){2,}[\"'`][A-Za-z0-9+/_=-]{2,}[\"'`]" +
	`|(?:0[xX][0-9a-fA-F]{1,2}\s*,\s*){7,}0[xX]|(?:byte|[Uu]int8|Uint8Array|fromCharCode|fromCodePoint|bytes)\W{0,4}(?:[0-9]{1,3}\s*,\s*){7,}[0-9]` +
	`|(?i)data:(?:image|video|audio|application)/[a-z0-9.+-]+[^,"'\s]{0,80};base64,[a-z0-9+/=_-]{16,}|(?:[a-z0-9+/=_-]{250}){4,}|(?m:^[ \t"'+]*[a-z0-9+/=]{60,}["',+ \t]*\r?\n){12,}`)

// opaqueFinder 找程式看不出內容的檔。公開的那份（base）已經有的一模一樣的內容不算新的。
type opaqueFinder struct {
	r     repo
	base  []blob
	seen  map[string]bool
	found []string
	known map[string]bool // base 裡已經有的編碼內容；用到才讀
}

func (o *opaqueFinder) see(ctx context.Context, f blob, data []byte) error {
	if o.seen[f.path+"\x00"+f.sha] {
		return nil
	}
	o.seen[f.path+"\x00"+f.sha] = true
	why := ""
	packed := packedRE.FindAll(data, -1)
	switch {
	case f.mode == "120000":
		return nil // 內容就是它指到的路徑，已經當字掃
	case mediaRE.MatchString(f.path):
		why = "圖片或檔案"
	case bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data):
		why = "不是 UTF-8 的文字"
	case len(packed) > 0:
		why = "編成文字的內容"
	default:
		return nil
	}
	for _, b := range o.base {
		if b.sha == f.sha {
			return nil
		}
	}
	if why == "編成文字的內容" {
		if o.known == nil {
			o.known = map[string]bool{}
			ids := make([]string, 0, len(o.base))
			for _, b := range o.base {
				if b.mode != "160000" {
					ids = append(ids, b.sha)
				}
			}
			if err := o.r.objects(ctx, "blob", ids, func(_ int, d []byte) error {
				for _, m := range packedRE.FindAll(d, -1) {
					o.known[string(m)] = true
				}
				return nil
			}); err != nil {
				return err
			}
		}
		fresh := false
		for _, m := range packed {
			fresh = fresh || !o.known[string(m)]
		}
		if !fresh {
			return nil
		}
	}
	name := f.path + "（" + why + "）"
	if !o.seen[name] {
		o.seen[name] = true
		o.found = append(o.found, name)
	}
	return nil
}
