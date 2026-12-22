package claude

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/minglight/evergenie/sdk"
)

// 家長鎖的第二道（ECL-72）：--allowedTools／--disallowedTools 只管平台自己的權限規則，帳號自己的設定、工作資料夾的
// 專案設定、帳號自己的 hook 寫的「放行」照樣有效（dontAsk 只拒沒被任何地方放行的）。所以鎖上的對話開的時候另外記一份
// 名單（lockFilePath，在狀態資料夾、不在家裡），PreToolUse 的 check hook 先照它判：名單外的工具、不在名單上的
// evergenie 子指令、名單外的網站、家以外的路徑一律回 deny（hook 的 deny 比任何放行規則優先）。

// lockRecord 是鎖上的對話那份名單。
type lockRecord struct {
	Allowed []string `json:"allowed"` // 跟 --allowedTools 同一份（lockedTools）
	Denied  []string `json:"denied"`  // 跟 --disallowedTools 同一份
	// Roots：讀檔工具只能讀這些資料夾底下（lockRoots：家最上層的可讀資料夾與附件資料夾；鎖上的對話一律開在家本身）。
	Roots []string `json:"roots"`
	// Excluded 是 Roots 底下仍然不能讀的（lockExcluded：家的密鑰檔、帳號的環境檔）。在它底下、又沒有更裡面的 Root 包住的一律不算。
	Excluded []string `json:"excluded,omitempty"`
}

// lockRoots 是鎖上的對話能讀的地方：家最上層的可讀資料夾（sdk.ParentalReadableDirs：vault、personas、packages、media，
// 核心判斷能分享哪些檔也用這一份）加上附件資料夾（第 1 版在 runtime/share）。家的其他東西（home.toml 與備份、settings、
// secrets、runtime、任何 .bak-…）都不在裡面。
func lockRoots(home, share string) []string {
	out := []string{}
	for _, d := range sdk.ParentalReadableDirs() {
		out = append(out, filepath.Join(home, d))
	}
	return append(out, filepath.Clean(share))
}

// lockExcluded 是落在可讀資料夾裡也不能讀的檔：home.toml 的 [secrets] file（相對路徑接在家上，secrets/ 開頭的另外接在
// 狀態資料夾上，兩個都列）、所有帳號的 env_file（homeSecretFiles），加上這個對話的帳號的 env_file。
func lockExcluded(home, envFile string) []string {
	out := []string{}
	add := func(p string) {
		if p = strings.TrimSpace(p); p == "" {
			return
		}
		p = expandTilde(p)
		if !filepath.IsAbs(p) {
			p = filepath.Join(home, p)
		}
		if p = filepath.Clean(p); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	secrets, envs := homeSecretFiles(home)
	if secrets != "" {
		add(secrets)
		if rest, ok := strings.CutPrefix(filepath.ToSlash(filepath.Clean(secrets)), "secrets/"); ok && !filepath.IsAbs(secrets) {
			add(filepath.Join(filepath.Dir(sdk.RuntimeDir(home)), "secrets", filepath.FromSlash(rest))) // 第 2 版：狀態資料夾
		}
	}
	for _, f := range append(envs, envFile) {
		add(f)
	}
	return out
}

const lockDenyReason = "這個家由家長管理（家長鎖）：這件事秘書不能做。"

// lockRestartReason：家剛鎖上，這個對話是鎖上之前開的（沒有名單）。
const lockRestartReason = "家長鎖剛改過，這個對話要重開才能用（請主人重開這個對話）。"

func lockFilePath(home, session string) string { return sessionFilePath(home, "locks", session) }

// lockedCheckTimeout 是鎖上的對話 check hook 的逾時（秒）。平台等 hook 逾時會照常做（等於放行），一般對話 5 秒
// （statusHookTimeout）；鎖上的對話要解開連結、讀名單與 home.toml，電腦忙的時候給足時間（ECL-72）。
const lockedCheckTimeout = 30

func lockedSettingsPath(home, session string) string {
	return sessionFilePath(home, "locks", session+".settings")
}

// writeLockedSettings 把帳號的設定（settings）抄一份到狀態資料夾，只把 PreToolUse 的 check hook 逾時改成 lockedCheckTimeout，
// 回新的路徑給鎖上的對話用（--settings）。讀不懂就回錯（不開沒鎖好的對話）。
func writeLockedSettings(home, session, settings string) (string, error) {
	data, err := os.ReadFile(settings)
	if err != nil {
		return "", err
	}
	var file map[string]any
	if err := json.Unmarshal(data, &file); err != nil {
		return "", err
	}
	hooks, _ := file["hooks"].(map[string]any)
	groups, _ := hooks["PreToolUse"].([]any)
	found := false
	for _, g := range groups {
		group, _ := g.(map[string]any)
		list, _ := group["hooks"].([]any)
		for _, h := range list {
			if hc, _ := h.(map[string]any); hc != nil {
				if cmd, _ := hc["command"].(string); strings.HasSuffix(cmd, " hook check") {
					hc["timeout"] = lockedCheckTimeout
					found = true
				}
			}
		}
	}
	if !found {
		return "", fmt.Errorf("設定檔裡沒有 check hook：%s", settings)
	}
	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return "", err
	}
	path := lockedSettingsPath(home, session)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return path, writeFileAtomic(path, out, 0o600)
}

// writeLock：鎖上的對話寫名單；沒鎖的刪掉（之前鎖過、現在解開了，連同 lockedSettings 那份設定）。
func writeLock(home, session string, rec *lockRecord) error {
	path := lockFilePath(home, session)
	if rec == nil {
		if err := os.Remove(lockedSettingsPath(home, session)); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

// hasLock：這個對話有沒有鎖的名單檔（讀不讀得懂都算有）。
func hasLock(home, session string) bool {
	_, err := os.Lstat(lockFilePath(home, session))
	return err == nil || !os.IsNotExist(err)
}

// homeTOMLPairs 讀家的 home.toml，回每個值的完整鍵（`表.鍵`）與原文的值。引擎是獨立的套件 module，只 import sdk、
// 沒有 go.sum，核心在使用者的電腦上編它時不一定能下載第三方套件，所以不帶 TOML 函式庫，自己認（ECL-72）：
//   - `[表]` 底下的 `鍵 = 值`、最上層的 `a.b = 值`；
//   - 行內表 `鍵 = { a = 1, b = "x" }` 拆成 `鍵.a`、`鍵.b`（TOML 的行內表只能寫在一行；值裡有逗號的拆不準，只用來找布林與路徑）。
//
// 鍵可以加引號（`"parental"`、`'locked'`），`#` 之後是註解（引號裡的 `#` 不算）。讀不到回 nil。每次 hook 都是新的行程，讀一次很便宜。
func homeTOMLPairs(home string) [][2]string {
	data, err := os.ReadFile(filepath.Join(home, "home.toml"))
	if err != nil {
		return nil
	}
	var out [][2]string
	table := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(stripTOMLComment(line))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			table = tomlKey(strings.Trim(line, "[]"))
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = tomlKey(k), strings.TrimSpace(v)
		if table != "" {
			k = table + "." + k
		}
		if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
			for _, kv := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(v, "{"), "}"), ",") {
				if ik, iv, ok := strings.Cut(kv, "="); ok {
					out = append(out, [2]string{k + "." + tomlKey(ik), strings.TrimSpace(iv)})
				}
			}
			continue
		}
		out = append(out, [2]string{k, v})
	}
	return out
}

// homeParentalLocked：家的 home.toml 有沒有鎖上（`[parental]` 的 locked、`parental.locked`、行內表 `parental = { locked = true }`）。
// 讀不到當沒鎖（沒鎖的家行為不變），鎖上的對話另有環境變數與名單檔。
func homeParentalLocked(home string) bool {
	for _, kv := range homeTOMLPairs(home) {
		if kv[0] == "parental.locked" && kv[1] == "true" {
			return true
		}
	}
	return false
}

// homeSecretFiles 回 home.toml 的 [secrets] file 與所有帳號的 engine_config.env_file（原文，去掉引號）。
func homeSecretFiles(home string) (secrets string, envs []string) {
	for _, kv := range homeTOMLPairs(home) {
		v := strings.Trim(kv[1], `"'`)
		switch {
		case kv[0] == "secrets.file":
			secrets = v
		case strings.HasPrefix(kv[0], "accounts.") && strings.HasSuffix(kv[0], ".env_file"):
			envs = append(envs, v)
		}
	}
	return secrets, envs
}

// tomlKey 把 TOML 的鍵整理成 `a.b` 的樣子：去掉空白與每一段的引號。
func tomlKey(k string) string {
	parts := strings.Split(strings.TrimSpace(k), ".")
	for i, p := range parts {
		parts[i] = strings.Trim(strings.TrimSpace(p), `"'`)
	}
	return strings.Join(parts, ".")
}

// stripTOMLComment 去掉一行裡 `#` 之後的註解（引號裡的 `#` 不算）。
func stripTOMLComment(line string) string {
	var quote rune
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#':
			return line[:i]
		}
	}
	return line
}

// readLock 讀這個對話的名單；沒有＝沒鎖。檔案在卻讀不懂：當成鎖上而且什麼都不放（寧可擋）。
func readLock(home, session string) *lockRecord {
	data, err := os.ReadFile(lockFilePath(home, session))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return &lockRecord{}
	}
	var rec lockRecord
	if json.Unmarshal(data, &rec) != nil {
		return &lockRecord{}
	}
	return &rec
}

// lockPermits：鎖上時這次工具呼叫放不放行。禁用名單先看；放行名單要比對到，讀檔工具另外看路徑在不在 Roots 底下。
func (rec *lockRecord) permits(tool string, input json.RawMessage, cwd string) bool {
	fields := map[string]any{}
	_ = json.Unmarshal(input, &fields)
	for _, rule := range rec.Denied {
		if ruleMatches(rule, tool, fields) {
			return false
		}
	}
	for _, rule := range rec.Allowed {
		if !ruleMatches(rule, tool, fields) {
			continue
		}
		switch tool {
		case "Read", "Glob", "Grep", "LS":
			return rec.pathsInside(tool, fields, cwd)
		}
		return true
	}
	return false
}

// ruleMatches 比對一條平台權限規則：`工具`、`Bash(指令)`（整句一樣）、`Bash(指令:*)`（指令開頭、後面接空白或結束）、
// `WebFetch(domain:網域)`（網址的主機一樣）。Bash 指令照殼的引號規則看（lockedShellWords）：引號外有串接、轉向、子殼、
// 變數展開的字元、雙引號裡有 `$`、反引號、反斜線、引號沒關好，一律不算比對到（不讓 `evergenie say x && 別的指令`
// 搭便車）；帶 --home 的也不算（namesOtherHome：不讓秘書連到別的家）；讀檔的旗標給的不是 `-` 也不算（readsLocalFile）。
func ruleMatches(rule, tool string, fields map[string]any) bool {
	name, arg, hasArg := strings.Cut(rule, "(")
	if name != tool {
		return false
	}
	if !hasArg {
		return true
	}
	arg = strings.TrimSuffix(arg, ")")
	switch tool {
	case "Bash":
		cmd := strings.TrimSpace(stringField(fields, "command"))
		words, ok := lockedShellWords(cmd)
		if cmd == "" || !ok || namesOtherHome(words) || readsLocalFile(words) {
			return false
		}
		cmd = strings.Join(strings.Fields(cmd), " ")
		if prefix, ok := strings.CutSuffix(arg, ":*"); ok {
			return cmd == prefix || strings.HasPrefix(cmd, prefix+" ")
		}
		return cmd == arg
	case "WebFetch":
		domain, ok := strings.CutPrefix(arg, "domain:")
		if !ok {
			return false
		}
		u, err := url.Parse(strings.TrimSpace(stringField(fields, "url")))
		if err != nil || u.Hostname() == "" {
			return false
		}
		return strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), domain)
	}
	return false
}

// lockedShellWords 照殼的引號規則把指令拆成字（引號拿掉），同時檢查安不安全：
//   - 引號外：換行、`;&|` 反引號 `$<>(){}` 與反斜線都算危險（串接、轉向、子殼、變數展開、跳脫）；
//   - 單引號裡：除了關掉的 `'` 什麼都不危險（殼不展開任何東西）；
//   - 雙引號裡：`$`、反引號、反斜線還是危險（殼會展開），其他（含 `{}()&|;<>` 與換行）不危險；
//   - 引號沒關好算危險；
//   - 控制字元不管在哪裡都危險（tab 與引號裡的換行除外）：ESC 之類的會變成終端機的按鍵。
//
// 危險回 ok=false。
func lockedShellWords(cmd string) (words []string, ok bool) {
	var quote rune
	var cur strings.Builder
	inWord := false
	for i, r := range cmd {
		// 控制字元（含引號裡）一律危險：C0（只留 tab，與引號裡的換行）、DEL、C1、不是 UTF-8 的位元組。
		if r == utf8.RuneError && !strings.HasPrefix(cmd[i:], "\uFFFD") {
			return nil, false
		}
		if (r < 0x20 && r != '\t' && (r != '\n' || quote == 0)) || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return nil, false
		}
		switch quote {
		case '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		case '"':
			switch r {
			case '"':
				quote = 0
			case '$', '`', '\\':
				return nil, false
			default:
				cur.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case strings.ContainsRune("\n\r;&|`$<>(){}\\", r):
			return nil, false
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, false
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, true
}

// namesOtherHome：指令帶了 --home（或 --home=）。全域的 --home 寫在哪個位置都算（app CLI-2），名單只比開頭擋不住，
// 所以帶了就不算比對到；看的是拿掉引號後的字（`--ho"me"` 在殼裡也是 --home）。
func namesOtherHome(words []string) bool {
	for _, w := range words {
		if w == "--home" || strings.HasPrefix(w, "--home=") {
			return true
		}
	}
	return false
}

// lockFileFlags 是指令讀本機檔的旗標（app CLI-5）：鎖上時只准 `-`（標準輸入），核心的指令那邊也會再擋一次家外面的檔。
var lockFileFlags = []string{"--file", "--body-file", "--card"}

// readsLocalFile：指令用讀檔的旗標讀本機檔（`--file 路徑`、`--file=路徑`，引號拆開後再看），值不是 `-` 就算。
func readsLocalFile(words []string) bool {
	for i, w := range words {
		for _, f := range lockFileFlags {
			if w == f {
				if i+1 >= len(words) || words[i+1] != "-" {
					return true
				}
			} else if v, ok := strings.CutPrefix(w, f+"="); ok && v != "-" {
				return true
			}
		}
	}
	return false
}

// unsafeGlob：萬用字元裡有 `{`，或有一段是 `..`。
func unsafeGlob(g string) bool {
	if strings.Contains(g, "{") {
		return true
	}
	for _, seg := range strings.FieldsFunc(g, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

// pathsInside：讀檔工具要讀的位置（Read 的 file_path；Glob、Grep、LS 的 path，沒寫是工作資料夾；Glob 的 pattern
// 是絕對路徑時算進去；pattern 與 Grep 的 glob 有 `..` 段或 `{` 一律不收，unsafeGlob）都在 Roots 底下、不在 Excluded 底下；
// Grep 搜的資料夾底下也不能包著 Excluded。
func (rec *lockRecord) pathsInside(tool string, fields map[string]any, cwd string) bool {
	var paths []string
	switch tool {
	case "Read":
		paths = append(paths, stringField(fields, "file_path"))
	default:
		base := stringField(fields, "path")
		if base == "" {
			base = cwd
		}
		paths = append(paths, base)
		// Glob 的 pattern、Grep 的 glob 是萬用字元：`..` 段（往上跳）與 `{a,b}`（一次展開好幾個位置，前面的前綴比不出來）
		// 一律不收；Grep 的 glob 只是篩選搜到的檔名，也不收 `~`、完整路徑。
		if tool == "Glob" && unsafeGlob(stringField(fields, "pattern")) {
			return false
		}
		if g := stringField(fields, "glob"); tool == "Grep" && (unsafeGlob(g) || strings.HasPrefix(g, "~") || filepath.IsAbs(g)) {
			return false
		}
		if pattern := expandTilde(stringField(fields, "pattern")); tool == "Glob" && pattern != "" {
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(absUnder(base, cwd), pattern)
			}
			if i := strings.IndexAny(pattern, "*?[{"); i >= 0 {
				pattern = filepath.Dir(pattern[:i] + "x")
			}
			paths = append(paths, pattern)
		}
	}
	for _, p := range paths {
		if p == "" || !rec.inside(absUnder(p, cwd)) {
			return false
		}
	}
	// Grep 會往下讀內容：搜的資料夾底下有不能讀的（例：從家的最上層搜會搜到 settings）就不放，要指定底下的資料夾。
	if tool == "Grep" && rec.covers(absUnder(paths[0], cwd)) {
		return false
	}
	return true
}

// covers：dir（照連結解開）底下有某個存在的 Excluded。
func (rec *lockRecord) covers(dir string) bool {
	dir = resolvePath(dir)
	for _, ex := range rec.Excluded {
		if ex == "" {
			continue
		}
		if _, err := os.Stat(ex); err != nil {
			continue
		}
		if under(strings.ToLower(resolvePath(filepath.Clean(ex))), strings.ToLower(dir)) {
			return true
		}
	}
	return false
}

// absUnder 把工具給的路徑變成完整路徑：`~` 開頭一律先換成家目錄（expandTilde），其他不是完整路徑的接在 cwd 後面。
func absUnder(p, cwd string) string {
	p = expandTilde(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// expandTilde：`~`、`~/…` 換成 $HOME；`~別人/…` 不去查別人的家目錄，一律當成 $HOME 的上一層加那個名字（比對時落在
// Roots 外面就擋）。跟核心 platform.ExpandTilde 同一個規則。不是 `~` 開頭的照原樣回。
func expandTilde(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		h = string(filepath.Separator)
	}
	rest := p[1:]
	if rest == "" || strings.HasPrefix(rest, "/") {
		return filepath.Join(h, rest)
	}
	return filepath.Join(filepath.Dir(h), rest)
}

// inside：p 先不解開連結比一次（在 Roots 外面就不往下），再照連結解開後在某個 Roots 底下，而且沒有落在那個 Root 裡面的 Excluded 底下（Excluded 裡面另有一個 Root
// 包住 p 時，那個 Root 自己算，例：第 1 版的附件資料夾在 runtime/ 底下）。
func (rec *lockRecord) inside(p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	// 先用沒解開連結的路徑比：明顯在 Roots 外面的直接擋，不去解開（解開很慢的位置會拖到 hook 逾時，逾時等於放行）。
	p = filepath.Clean(p)
	near := false
	for _, root := range rec.Roots {
		if root != "" && (under(p, filepath.Clean(root)) || under(p, resolvePath(filepath.Clean(root)))) {
			near = true
			break
		}
	}
	if !near {
		return false
	}
	p = resolvePath(p)
	excluded := make([]string, 0, len(rec.Excluded))
	for _, ex := range rec.Excluded {
		if ex != "" {
			excluded = append(excluded, resolvePath(filepath.Clean(ex)))
		}
	}
	for _, root := range rec.Roots {
		if root == "" {
			continue
		}
		root = resolvePath(filepath.Clean(root))
		if !under(p, root) {
			continue
		}
		// 排除的比對不分大小寫（macOS 預設的磁碟不分），硬連結到排除的檔也算（os.SameFile）；像密鑰或備份的檔名一律不行
		// （sdk.ParentalDeniedPath：.env*、*.key、*.pem、*.p12、*.bak-*、id_*，核心同一份）。
		rel, err := filepath.Rel(root, p)
		blocked := err != nil || sdk.ParentalDeniedPath(rel)
		info, statErr := os.Stat(p)
		for _, ex := range excluded {
			if blocked {
				break
			}
			if lp, lx := strings.ToLower(p), strings.ToLower(ex); under(lp, lx) && under(lx, strings.ToLower(root)) && lx != strings.ToLower(root) {
				blocked = true
			} else if exInfo, err := os.Stat(ex); statErr == nil && err == nil && !exInfo.IsDir() && os.SameFile(info, exInfo) {
				blocked = true
			}
		}
		if !blocked {
			return true
		}
	}
	return false
}

// under：p 是 dir 本身或在它底下。
func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// resolvePath 把連結解開；檔案還不在就解開最近一層在的上層資料夾再接回去。
func resolvePath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir, base := filepath.Split(p)
	dir = filepath.Clean(dir)
	if dir == p || dir == "." || dir == string(filepath.Separator) {
		return p
	}
	return filepath.Join(resolvePath(dir), base)
}
