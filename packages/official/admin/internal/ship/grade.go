package ship

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/minglight/evergenie/sdk"
)

// Grade 是一件的等級：綠、黃自動上線（黃觀察久一點），紅要主人點頭。
type Grade string

const (
	Green  Grade = "green"
	Yellow Grade = "yellow"
	Red    Grade = "red"
)

var gradeRank = map[Grade]int{"": 0, Green: 1, Yellow: 2, Red: 3}
var gradeWords = map[Grade]string{Green: "綠", Yellow: "黃", Red: "紅"}

// raise 只往上調；審查的人與路徑規則都不能把等級調低。
func (it *Item) raise(g Grade, why string) {
	if gradeRank[g] > gradeRank[it.Grade] {
		it.Grade = g
	}
	if why != "" && g != Green {
		it.Reasons = append(it.Reasons, gradeWords[g]+"："+why)
	}
}

type pathRule struct {
	grade Grade
	why   string
	re    *regexp.Regexp
}

func rule(g Grade, why, re string) pathRule { return pathRule{g, why, regexp.MustCompile(re)} }

// autoPaths 是可以自動上線的地方，只寫在這裡。不在裡面的一律紅：新的資料夾、新套件、沒見過的檔案種類都要先問過主人，
// 再改這張表（改這張表本身也是紅的）。大小寫要完全一樣。同一個檔命中好幾條取最高的。
var autoPaths = []pathRule{
	rule(Green, "", `^README\.md$|^ai_docs/([^/]+|(modules|guides|runbooks)/[^/]+)\.md$`),                                                                   // 一般文件（授權規則另外列紅）
	rule(Green, "", `^docs/images/[^/]+\.(png|jpg)$`),                                                                                                       // 文件的圖；新圖片看不到內容，另外會升紅
	rule(Green, "", `^web/(apps/board|packages/(ui|sdk-web))/src/.+\.(ts|tsx|css)$`),                                                                        // 看板畫面與文字
	rule(Green, "", `^web/apps/board/e2e/.+\.(ts|tsx|toml|json)$`),                                                                                          // 看板的瀏覽器測試
	rule(Green, "", `^internal/base/app/board/dist/(\.source-hash|index\.html|sw\.js|assets/[^/]+\.(js|css))$`),                                             // 看板打包檔：另外從原始碼重打包比對
	rule(Green, "", `^internal/feature/(tasks|agents|packages|system)/.+\.(go|md|golden)$`),                                                                 // 一般功能
	rule(Green, "", `^packages/official/(body|closet|closet-mine|fitness|habits|health|nutrition|personas)/(.+/)?[^/]+\.(go|ts|tsx|css|md|json|txt|toml)$`), // 已經有的套件
	rule(Green, "", `^packages/official/(admin|secretaries|engine-claude)/(.+/)?[^/]+\.(go|ts|tsx|css|md|json|jsonl|txt|toml)$`),

	rule(Yellow, "對話與引擎", `^internal/base/(session|engine|bus|timer)/.+\.(go|md|jsonl)$|^packages/official/engine-claude/`),
	rule(Yellow, "收送話與通知", `^internal/feature/(chat|inbox)/.+\.go$`),
	rule(Yellow, "排程", `^internal/feature/tasks/job/`),
	rule(Yellow, "共用規則與秘書的職責", `^internal/base/agent/.+\.(go|md|txt)$|^internal/feature/agents/|^packages/official/secretaries/|^packages/official/.+/(SKILL\.md|agents/.+)$`),
	rule(Yellow, "核心的啟動與共用部分", `^cmd/evergenie/.+\.(go|md|toml)$|^internal/base/(app|platform)/([^/]+/)*[^/]+\.go$|^sdk/.+\.(go|golden|removed)$`),
}

// redPaths 不管在哪裡都要主人點頭，比對不分大小寫。
var redPaths = []pathRule{
	rule(Red, "隱藏檔或隱藏資料夾", `(^|/)\.[^/]`),
	rule(Red, toolWhy, `^(scripts|\.github|internal/tools)(/|$)|(^|/)(gnu)?makefile$|\.mk$`),
	rule(Red, "測試與建置的設定", `(^|/)(biome\.jsonc?|[jt]sconfig[^/]*\.json|[^/]*\.config(\.[^/]+)?\.[a-z]+|vite-plugin[^/]*|vitest\.[^/]*|(global[-.]?)?(setup|teardown)\.[cm]?[jt]s)$|_script_test\.go$`),
	rule(Red, "公開前檢查的清單", `^ai_docs/public-(allow|exclude)\.txt$`),
	rule(Red, whoWhy, `(^|/)(agents|claude)\.md$|^ai_docs/conventions/|^ai_docs/runbooks/(ship|release|public-release|homes)\.md$|^ai_docs/modules/admin\.md$`),
	rule(Red, "上線程式自己", `^packages/official/admin/(cmd/evergenie-ship|internal/ship)/`),
	rule(Red, "審查用的一次性提問", `^packages/official/engine-claude/(cmd/|internal/claude/ask\.go$)`),
	rule(Red, "相依套件", `(^|/)(go\.mod|go\.sum|go\.work|go\.work\.sum|package\.json|pnpm-workspace\.yaml|requirements[^/]*\.txt|npm-shrinkwrap\.json|[^/]*[-.]lock(b|file)?(\.(json|ya?ml|toml|hcl))?|\.npmrc|\.pnpmfile\.[a-z]+)$|(^|/)(vendor|patches|node_modules)/`),
	rule(Red, packWhy, `^packages/.*/package\.toml$|^internal/feature/packages/pkg/manifest\.go$`),
	// 名字看不出來、但裡面在決定「誰可以做什麼」的檔：主人限定的設定、身分怎麼認、哪些網址與檔案可以給誰看。
	rule(Red, whoWhy, `^internal/feature/system/(settings/|charter/service\.go$|host/(tailscale|phone)\.go$)|^internal/feature/packages/(data/http|pkg/claim)\.go$|^internal/feature/tasks/task/transitions\.go$|^internal/feature/agents/roster/manage\.go$|^internal/feature/inbox/notify/pushkeys\.go$`),
	rule(Red, whoWhy, `^internal/base/(platform/(web|httperr|home|download_url)|app/board/(module|pkgfiles)|app/cmdline/cmdline|session/origin)\.go$|^cmd/evergenie/packageclaim\.go$|^sdk/(pkgclaim|layout)\.go$`),
	rule(Red, whoWhy, `^packages/official/(closet(-mine)?/internal/rules/rules|engine-claude/internal/claude/engine)\.go$`),
	rule(Red, accessWhy, `^internal/(base/app/(httpserver|parental)|base/app/board/(login|cors|server|host|thismac|voiceshortcut|upload)|base/platform/(owner|identity|parental)|base/engine/policy|feature/trust/|feature/system/accounts/)`),
	rule(Red, accessWhy, `^packages/official/engine-claude/internal/claude/(lock|settings|account|hook)[^/]*$`), // 秘書能做什麼由這幾支決定
	rule(Red, accessWhy, `^(cmd|internal|sdk|web|packages)/.*(login|auth([^o/]|$)|trust|parental|permission|polic(y|ies)|secret|credential|passw|whois|keychain|vapid)[^/]*$`),
	rule(Red, accessWhy, `^(cmd|internal|sdk|web|packages)/.*(policy|permission|parental|trust|login)[^/]*/`),
	rule(Red, dataWhy, `^(cmd|internal|sdk|web|packages)/.*migrat|^ai_docs/schemas/|(^|/)schemas/|(^|/)schema[^/]*\.go$|^internal/base/(vault|platform/(layout|install_layout|move|pointer))`),
	rule(Red, dataWhy, `^internal/base/platform/relayout[^/]*$|^internal/feature/tasks/task/legacy\.go$`), // 搬舊的家、讀舊格式的單子
	rule(Red, "更新、備份與還原", `^internal/feature/system/(update|homebackup|gitbackup|backupsweep)/|^internal/base/(app/board|platform)/home_backup|^cmd/evergenie/homebackup\.go$|^install\.md$`),
	rule(Red, "刪掉主人東西的程式", `^packages/official/closet-mine/internal/run/remove\.go$`),
	rule(Red, redactWhy, `^internal/feature/system/report/redact\.go$|^internal/feature/packages/pkg/privacy\.go$`),
	rule(Red, "把東西送出去", `^internal/feature/inbox/push/`),
}

const (
	dataWhy   = "資料格式與遷移"
	accessWhy = "登入、信任、權限、家長鎖或密鑰"
	whoWhy    = "誰可以做什麼的規則"
	packWhy   = "套件的宣告與權限"
	guardWhy  = "「是不是主人、誰做的、權限等級」的判斷"
	redactWhy = "負責遮掉私人字的程式"
	toolWhy   = "檢查與部署的工具"

	outsideWhy = "不在可以自動上線的清單裡的地方"
	blindWhy   = "審查看不到內容的檔"
	opaqueWhy  = "程式與審查都看不到內容的檔"
	ownWhy     = "本來就會刪檔或執行外部程式的檔"
	deleteWhy  = "刪檔"
	execWhy    = "執行外部程式"
	evalWhy    = "把字串當程式或網頁執行"

	reviewAsks = "審查認為要主人點頭"
)

func gradePath(p string) (Grade, string) {
	low := strings.ToLower(foldPath(p))
	if !notRed[p] {
		for _, r := range redPaths {
			if r.re.MatchString(low) {
				return Red, r.why
			}
		}
	}
	g, why := Grade(""), ""
	for _, r := range autoPaths {
		if gradeRank[r.grade] > gradeRank[g] && r.re.MatchString(p) {
			g, why = r.grade, r.why
		}
	}
	if g == "" {
		return Red, outsideWhy
	}
	return g, why
}

// notRed 是名字剛好撞到紅級規則的，只放一模一樣的路徑。
var notRed = map[string]bool{
	distDir + ".source-hash":    true, // 看板打包檔的指紋；改到就會從原始碼重新打包比對（checkDist）
	"ai_docs/modules/agents.md": true, // 秘書名冊那個模組的說明卡，不是給 AI 的規則檔
}

var (
	testFileRE = regexp.MustCompile(`(_test\.go|\.(test|spec)\.[cm]?[jt]sx?|-test\.sh)$`)
	testAreaRE = regexp.MustCompile(`(^|/)(testdata|e2e)/`)
	// 這些檔名 go test 不跑，或只在別的平台跑。
	notRunRE = regexp.MustCompile(`(^|/)(testdata|vendor|[_.][^/]*)(/|$)|_(aix|android|darwin|dragonfly|freebsd|hurd|illumos|ios|js|linux|nacl|netbsd|openbsd|plan9|solaris|wasip1|windows|zos|386|amd64|arm|arm64|loong64|mips|mips64|mips64le|mipsle|ppc64|ppc64le|riscv64|s390x|wasm)_test\.go$`)
	assertRE = regexp.MustCompile(`\bt\.(Error|Errorf|Fatal|Fatalf|Fail|FailNow)\(|\b\w+\(t\s*[,)]|\bexpect\(|\bassert[A-Z(.]|(?m:^\s*check ")`)
	caseRE   = regexp.MustCompile(`(?m:^func (Test|Fuzz)\w*\()|\b(it|test)(\.each)?\(`)
	skipRE   = regexp.MustCompile(`\bt\.Skip|testing\.Short\(\)|\b(it|test|describe)\.(skip|only|todo|fixme|skipIf|runIf)\b|\bx(it|describe)\(|//go:build|// \+build|\bif (false|!true)\b`)
	mediaRE  = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|avif|heic|svg|ico|pdf|mp[34]|mov|m4a|wav|woff2?|ttf|otf|zip|gz|tgz|sqlite|db)$`)
	screenRE = regexp.MustCompile(`^web/(apps|packages)/.*\.(tsx|css|html)$|^packages/[^/]+/[^/]+/pages/.*\.(tsx|css)$`)
	codeRE   = regexp.MustCompile(`\.(go|[cm]?[jt]sx?)$`)
)

// 主人定案：刪資料、花錢或對外發送要先問。看新增的那幾行有沒有這些呼叫；防的是沒注意到，不是存心藏。
var dangers = []pathRule{
	rule(Red, deleteWhy, `\bos\.(Remove|RemoveAll|Truncate)\b|\b(syscall|unix)\.(Unlink|Rmdir|Unlinkat)\b|\b(unlink|unlinkSync|rmSync|rmdirSync)\(`),
	rule(Red, execWhy, `\bexec\.Command|"os/exec"|\bos\.StartProcess\b|\b(syscall|unix)\.(Exec|ForkExec)\b|child_process|"(plugin|C)"|//go:(generate|linkname)`),
	rule(Red, "對外連線", `\bhttp\.(Get|Post|PostForm|Head|NewRequest|Client|DefaultClient|Transport|Serve|ListenAndServe)|\bnet\.(Dial|Listen)|"(net/smtp|net/rpc|crypto/tls)"|\b(tls|websocket)\.Dial|\bfetch\(|\bXMLHttpRequest\b|\bnew (WebSocket|EventSource)\(|\bsendBeacon\(|["'\x60]https?://`),
	rule(Red, "寄信或推播", `(?i)\bsmtp\.|web-?push\.|\bnotif(y|ier|ications?)\w*\.(send|push|create)\w*\(|\bNewNotifyClient\(`),
	rule(Red, evalWhy, `\beval\(|\bnew Function\(|dangerouslySetInnerHTML|\binnerHTML\s*=`),
}

// guards 是判斷「是不是主人、誰做的、權限等級」的寫法。新增跟刪掉的行都看（拿掉檢查比加上更危險），
// 改到的那一段在哪個函式裡也看（只改 permissionLevel 裡回什麼，那幾行自己可以一個關鍵字都沒有）。
var guards = regexp.MustCompile(`(?i)\b(owner_?only|require_?owner|is_?owner(_?or_?system)?|(trusted|phone)_?actor|actor_?name|criteria_?owner|owner_?criteria|permission[-_]?mode|bypass_?permissions|(dis)?allowed_?tools|constant_?time_?compare|is_?loopback|remote_?addr|whois|forbidden\()` +
	`|(?i:permission_?level|trust_?level|parental|from_?owner|owner_?flag|confirmed_?by|self_?close)|LevelFor|ErrorCodeForbidden|\.Locked\b` +
	`|\bby\s*[!:=]?=\s*(id\b|want\b|"[a-z])|\brole\s*[!=]=\s*"` + // 直接用字比是誰：by != id、by == "system"、role != "user"
	`|sdk\.Actor\{|"owner\(|\bDefaultBy\b|EVERGENIE_AGENT\b|(?i:tailscale-user|x-forwarded-)`)

// ownPower：檔案裡本來就會刪檔或執行外部程式，改它的哪一行都可能改到「刪什麼、執行什麼」。
var ownPower = regexp.MustCompile(`\bos\.(Remove|RemoveAll)\(|\bexec\.Command`)

// change 是一個改到的檔。
type change struct {
	Status           byte // A、M、D、R…
	Path             string
	From             string // 改名前
	OldMode, NewMode string
	OldSHA, NewSHA   string
}

func changes(ctx context.Context, r repo, base, tip string) ([]change, error) {
	rows, err := r.zlines(ctx, "diff", "-z", "-M", "--raw", "--no-abbrev", base, tip)
	if err != nil {
		return nil, err
	}
	var out []change
	for i := 0; i < len(rows); {
		f := strings.Fields(strings.TrimPrefix(rows[i], ":"))
		if len(f) != 5 || i+1 >= len(rows) {
			return nil, fmt.Errorf("看不懂 git 列出的改動")
		}
		c := change{OldMode: f[0], NewMode: f[1], OldSHA: f[2], NewSHA: f[3], Status: f[4][0], Path: rows[i+1]}
		i += 2
		if c.Status == 'R' || c.Status == 'C' {
			if i >= len(rows) {
				return nil, fmt.Errorf("看不懂 git 列出的改動")
			}
			c.From, c.Path = c.Path, rows[i]
			i++
		}
		out = append(out, c)
	}
	return out, nil
}

const plainFile = "100644"

// gradeMode：符號連結、子模組、可以執行的檔、權限位元改變，光看路徑與內容看不出來。
func gradeMode(c change) string {
	for _, m := range []string{c.OldMode, c.NewMode} {
		switch m {
		case "120000":
			return "符號連結"
		case "160000":
			return "子模組"
		}
	}
	if c.OldMode != c.NewMode && c.Status != 'D' && (c.Status != 'A' || c.NewMode != plainFile) {
		return "檔案的執行權限"
	}
	return ""
}

// mildReds 是退件時可以降成黃級的紅，寫法是原因去掉「紅：」與括號裡的檔名。只列這幾種，其他的（以後新加的也算）退件一樣要主人點頭：
// 退掉一個補好的權限檢查就是把洞打開、資料已經照新格式存了舊版會讀不懂、檢查與部署的工具退了別的件就測不準。
var mildReds = map[string]bool{
	"改到" + outsideWhy:    true,
	"有" + blindWhy:       true,
	"有" + opaqueWhy:      true,
	"改到" + ownWhy:        true,
	"新增的程式會" + deleteWhy: true,
	"新增的程式會" + execWhy:   true,
	"新增的程式會" + evalWhy:   true,
}

// easeUndo：退掉一件是回到以前上過的內容，不是新東西，只有一般的紅（mildReds）時照黃級走。
// victim 是被退的那一件：審查當時認為要主人點頭的，退掉也要。
func (it *Item) easeUndo(victim *Item) {
	for _, why := range victim.Reasons {
		if strings.Contains(why, reviewAsks) {
			it.raise(Red, "那一件上線前，"+strings.TrimPrefix(why, gradeWords[Red]+"："))
		}
	}
	if it.Grade != Red {
		return
	}
	for _, why := range it.Reasons {
		if why, red := strings.CutPrefix(why, gradeWords[Red]+"："); red {
			if why, _, _ = strings.Cut(why, "（"); !mildReds[why] {
				return
			}
		}
	}
	it.Grade = Yellow
	it.Reasons = []string{gradeWords[Yellow] + "：退回以前上過的內容（那一件本來是紅級）"}
}

// gradeFiles 照路徑與檔案種類分級；同一個原因只寫一次，附前幾個檔名。
func (it *Item) gradeFiles(files []change) {
	it.raise(Green, "")
	why := reasons{}
	for _, c := range files {
		if m := gradeMode(c); m != "" {
			why.add(Red, m, c.Path)
		}
		for _, p := range []string{c.Path, c.From} { // 改名的新舊兩個位置都算：從紅的地方搬走也是動到紅的
			if p == "" {
				continue
			}
			if g, w := gradePath(p); g != Green {
				why.add(g, w, p)
			}
		}
	}
	why.raise(it, "改到")
}

// reasons 把同一個原因的檔收在一起，照先看到的順序。
type reasons map[string][]string

func (r reasons) add(g Grade, why, path string) {
	key := string(g) + "\x00" + why
	if r[key] == nil {
		r["order"] = append(r["order"], key)
	}
	r[key] = append(r[key], path)
}

func (r reasons) raise(it *Item, verb string) {
	for _, key := range r["order"] {
		g, why, _ := strings.Cut(key, "\x00")
		names := r[key]
		more := ""
		if len(names) > 3 {
			more = fmt.Sprintf(" 等 %d 個檔", len(names))
			names = names[:3]
		}
		it.raise(Grade(g), verb+why+"（"+strings.Join(names, "、")+more+"）")
	}
}

func isTest(p string) bool { return testFileRE.MatchString(p) || testAreaRE.MatchString(p) }

const noBlob = "0000000000000000000000000000000000000000"

func (r repo) blob(ctx context.Context, sha string) (string, error) {
	if sha == noBlob {
		return "", nil
	}
	var out string
	err := r.objects(ctx, "blob", []string{sha}, func(_ int, data []byte) error { out = string(data); return nil })
	return out, err
}

// unreadable：給不了審查的人看的內容（二進位、不是 UTF-8）。
func (c change) unreadable(ctx context.Context, r repo) (bool, error) {
	for _, f := range []struct{ mode, sha string }{{c.OldMode, c.OldSHA}, {c.NewMode, c.NewSHA}} {
		if f.mode == "160000" {
			return true, nil
		}
		text, err := r.blob(ctx, f.sha)
		if err != nil {
			return false, err
		}
		if strings.Contains(text, "\x00") || !utf8.ValidString(text) {
			return true, nil
		}
	}
	return false, nil
}

// touched 是一個檔新增與刪掉的行，與改到的每一段在哪個函式裡（git 寫在 @@ 後面的那一行；接在函式後面新增的也會算在它裡面，寧可多問）。
// 直接比兩份內容，不靠解析整份差異裡的檔名：內容自己可以寫得像檔名那一行。
func touched(ctx context.Context, r repo, c change) (added, removed, inside string, err error) {
	switch {
	case c.NewSHA == c.OldSHA:
		return "", "", "", nil
	case c.OldSHA == noBlob:
		added, err = r.blob(ctx, c.NewSHA)
		return added, "", "", err
	case c.NewSHA == noBlob:
		removed, err = r.blob(ctx, c.OldSHA)
		return "", removed, "", err
	}
	rows, err := r.lines(ctx, "diff", "-U0", "--text", "--no-ext-diff", "--no-textconv", "--no-color", c.OldSHA, c.NewSHA)
	if err != nil {
		return "", "", "", err
	}
	var plus, minus, funcs []string
	in := false
	for _, l := range rows {
		switch { // 內容的行一定以 + - 或空格開頭，不會跟 @@ 那行混在一起
		case strings.HasPrefix(l, "@@"):
			in = true
			if _, name, ok := strings.Cut(l[2:], "@@"); ok {
				funcs = append(funcs, name)
			}
		case in && strings.HasPrefix(l, "+"):
			plus = append(plus, l[1:])
		case in && strings.HasPrefix(l, "-"):
			minus = append(minus, l[1:])
		}
	}
	return strings.Join(plus, "\n"), strings.Join(minus, "\n"), strings.Join(funcs, "\n"), nil
}

// gradeContent：新增的行會刪檔、執行程式、對外連線、寄東西就升紅；動到「是不是主人」這類判斷的（刪掉的行、在那種函式裡面改的都算）升紅；本來就會刪檔或執行程式的檔，改到哪一行都升紅。
func (it *Item) gradeContent(ctx context.Context, r repo, files []change) error {
	why, who, own, blind := reasons{}, reasons{}, reasons{}, reasons{}
	for _, c := range files {
		if c.Status != 'D' && c.NewSHA != c.OldSHA && !strings.HasPrefix(c.Path, distDir) {
			hidden, err := c.unreadable(ctx, r)
			if err != nil {
				return err
			}
			if hidden {
				blind.add(Red, blindWhy, c.Path)
			}
		}
		prog := func(p string) bool { return codeRE.MatchString(p) && !strings.HasPrefix(p, distDir) && !isTest(p) }
		if c.NewMode == "160000" || !prog(c.Path) && !prog(c.From) {
			continue
		}
		if c.Status == 'R' && !prog(c.Path) { // 改名成測試檔或不是程式的檔，等於整個刪掉
			c.NewSHA = noBlob
		}
		text, gone, inside, err := touched(ctx, r, c)
		if err != nil {
			return err
		}
		if guards.MatchString(text) || guards.MatchString(gone) || guards.MatchString(inside) {
			who.add(Red, guardWhy, c.Path)
		}
		for _, d := range dangers {
			if d.re.MatchString(text) {
				why.add(Red, d.why, c.Path)
			}
		}
		if g, _ := gradePath(c.Path); g == Red {
			continue
		}
		before, err := r.blob(ctx, c.OldSHA)
		if err != nil {
			return err
		}
		if ownPower.MatchString(before) {
			own.add(Red, ownWhy, c.Path)
		}
	}
	why.raise(it, "新增的程式會")
	who.raise(it, "動到")
	own.raise(it, "改到")
	blind.raise(it, "有")
	return nil
}

// gradeTests：期望值的檔改了升黃；測試檔被刪、搬到不會跑的地方、多了跳過的寫法、任何一個檔的檢查或測試變少就升紅。
func (it *Item) gradeTests(ctx context.Context, r repo, files []change) error {
	for _, c := range files {
		for _, p := range []string{c.Path, c.From} { // 測試拿來對答案的檔：改了它，測試就跟著過
			switch {
			case !strings.HasSuffix(p, ".golden") || c.Status == 'A':
			case c.Status == 'D' || !strings.HasSuffix(c.Path, ".golden"):
				it.raise(Red, "刪掉測試的期望值 "+p)
			case c.NewSHA != c.OldSHA:
				it.raise(Yellow, "改了測試的期望值 "+p)
			}
		}
		from := c.From
		if from == "" && c.OldSHA != noBlob {
			from = c.Path
		}
		was, now := testFileRE.MatchString(from), c.Status != 'D' && testFileRE.MatchString(c.Path)
		switch {
		case was && c.Status == 'D':
			it.raise(Red, "刪掉測試檔 "+c.Path)
			continue
		case was && !now, now && notRunRE.MatchString(c.Path) && (from == "" || !notRunRE.MatchString(from)):
			it.raise(Red, "測試檔變成不會跑的 "+c.Path)
			continue
		case !now:
			continue
		}
		before, err := r.blob(ctx, c.OldSHA)
		if err != nil {
			return err
		}
		after, err := r.blob(ctx, c.NewSHA)
		if err != nil {
			return err
		}
		count := func(re *regexp.Regexp) (int, int) {
			return len(re.FindAllString(before, -1)), len(re.FindAllString(after, -1))
		}
		if a, b := count(skipRE); b > a {
			it.raise(Red, "測試裡加了跳過的寫法（"+c.Path+"）")
		}
		if a, b := count(assertRE); b < a {
			it.raise(Red, fmt.Sprintf("測試的檢查少了 %d 個（%s）", a-b, c.Path))
		}
		if a, b := count(caseRE); b < a {
			it.raise(Red, fmt.Sprintf("測試少了 %d 個（%s）", a-b, c.Path))
		}
	}
	return nil
}

func screens(files []change) bool {
	for _, c := range files {
		if c.Status != 'D' && screenRE.MatchString(c.Path) && !testFileRE.MatchString(c.Path) && !strings.Contains(c.Path, "/e2e/") {
			return true
		}
	}
	return false
}

// TaskSource 查任務單與目標。
type TaskSource interface {
	Task(ctx context.Context, id string) (*sdk.Task, error)
	Goal(ctx context.Context, id string) (*sdk.Goal, error)
}

type liveTasks struct{ cfg *Config }

func (l liveTasks) call(ctx context.Context, do func(context.Context, *sdk.Client) error) error {
	h, _ := l.cfg.home(l.cfg.Notify.Home)
	return l.cfg.dial(ctx, h, func(c *sdk.Client) error {
		call, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return do(call, c)
	})
}

func (l liveTasks) Task(ctx context.Context, id string) (task *sdk.Task, err error) {
	err = l.call(ctx, func(ctx context.Context, c *sdk.Client) error {
		res, err := sdk.NewTasksClient(c).Get(ctx, &sdk.TasksGetRequest{ID: id})
		if err == nil {
			task = res.Task
		}
		return err
	})
	return task, err
}

func (l liveTasks) Goal(ctx context.Context, id string) (goal *sdk.Goal, err error) {
	err = l.call(ctx, func(ctx context.Context, c *sdk.Client) error {
		res, err := sdk.NewGoalsClient(c).Get(ctx, &sdk.GoalsGetRequest{ID: id})
		if err == nil {
			goal = res.Goal
		}
		return err
	})
	return goal, err
}

// gradeTask：這件是不是主人交代的；看不出來就升紅。單子要還在做，而且是主人開的、有主人給的驗收條件，或掛在主人確認過的目標底下
// （跟秘書能不能自己結單同一套看法；這裡多要求目標還在進行中）。
// 「主人給的驗收條件」是秘書自己標的：防的是忘了問，不防存心亂標。
func (it *Item) gradeTask(ctx context.Context, src TaskSource) {
	t, err := src.Task(ctx, it.Task)
	if err != nil || t == nil {
		it.raise(Red, "查不到單子 "+it.Task+"，不知道是不是主人交代的")
		return
	}
	switch t.Status {
	case sdk.TaskStatusDoing, sdk.TaskStatusWaitingUser, sdk.TaskStatusWaitingExternal:
	default:
		it.raise(Red, it.Task+" 不在進行中（還沒開始、已經結掉或取消）")
		return
	}
	if strings.HasPrefix(t.By, "owner(") || t.Criteria != "" && t.CriteriaOwner {
		return
	}
	if id := strings.TrimSuffix(strings.TrimPrefix(t.Goal, "[["), "]]"); id != "" && t.Criteria != "" {
		g, err := src.Goal(ctx, id)
		if err != nil || g == nil {
			it.raise(Red, "查不到 "+it.Task+" 掛的目標 "+id+"，不知道是不是主人交代的")
			return
		}
		if g.ConfirmedBy != "" && g.State == sdk.GoalStateActive && g.Period == "" {
			return
		}
	}
	it.raise(Red, it.Task+" 不是主人交代的（單子不是主人開的、沒有主人給的驗收條件，也沒有掛在主人確認過、還在進行的目標底下；期間目標不算）")
}
