package ship

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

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

// pathRules 照改到的檔分級，每個檔取命中的裡面最高的；沒命中＝綠。寧可多升：漏掉一個紅的比多問一次糟。
var pathRules = []pathRule{
	rule(Red, "檢查與部署的工具", `^(scripts/|Makefile$|\.github/|internal/tools/)`),
	rule(Red, "檢查的設定", `(^|/)(biome\.json|tsconfig[^/]*\.json|vitest\.config\.[a-z]+|(playwright|vite)\.config\.[a-z]+|\.gitattributes|\.gitignore)$|_script_test\.go$`),
	rule(Red, "公開前檢查的清單", `^ai_docs/public-(allow|exclude)\.txt$`),
	rule(Red, "上線程式自己", `^packages/official/admin/(cmd/evergenie-ship|internal/ship)/|^ai_docs/runbooks/ship\.md$`),
	rule(Red, "審查用的一次性提問", `^packages/official/engine-claude/(cmd/|internal/claude/ask\.go$)`),
	rule(Red, "相依套件", `(^|/)(go\.mod|go\.sum|go\.work|go\.work\.sum|package\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml|\.npmrc)$`),
	rule(Red, "登入、信任、權限、家長鎖或密鑰", `^internal/(base/app/(httpserver|parental)|base/app/board/(login|cors|server|host|thismac|voiceshortcut|upload)|base/platform/(owner|identity|parental)|base/engine/policy|feature/trust/|feature/system/accounts/)`),
	rule(Red, "登入、信任、權限、家長鎖或密鑰", `^packages/official/engine-claude/internal/claude/(lock|settings|account|hook)[^/]*$`), // 秘書能做什麼由這幾支決定
	rule(Red, "登入、信任、權限、家長鎖或密鑰", `(?i)^(cmd|internal|sdk|web|packages)/.*(login|auth([^o/]|$)|trust|parental|permission|polic(y|ies)|secret|credential|passw|whois|keychain|vapid)[^/]*$`),
	rule(Red, "登入、信任、權限、家長鎖或密鑰", `(?i)^(cmd|internal|sdk|web|packages)/.*(policy|permission|parental|trust|login)[^/]*/`),
	rule(Red, "資料格式與遷移", `(?i)^(cmd|internal|sdk|web|packages)/.*migrat|^ai_docs/schemas/|(^|/)schemas/|(^|/)schema[^/]*\.go$|^internal/base/(vault|platform/(layout|install_layout|move|pointer))`),
	rule(Red, "更新、備份與還原", `^internal/feature/system/(update|homebackup|gitbackup|backupsweep)/|^internal/base/(app/board|platform)/home_backup|^INSTALL\.md$`),

	rule(Yellow, "對話與引擎", `^internal/base/(session|engine|bus|timer)/|^packages/official/engine-claude/`),
	rule(Yellow, "收送話與通知", `^internal/feature/(chat|inbox)/`),
	rule(Yellow, "排程", `^internal/feature/tasks/job/`),
	rule(Yellow, "共用規則與秘書的職責", `^internal/base/agent/|^internal/feature/agents/|^packages/official/secretaries/|(^|/)(AGENTS|CLAUDE|SKILL)\.md$|(^|/)agents/[^/]+/`),
	rule(Yellow, "核心的啟動與共用部分", `^cmd/evergenie/|^internal/base/(app|platform)/|^sdk/`),
}

func gradePath(p string) (Grade, string) {
	g, why := Green, ""
	for _, r := range pathRules {
		if gradeRank[r.grade] > gradeRank[g] && r.re.MatchString(p) {
			g, why = r.grade, r.why
		}
	}
	return g, why
}

var (
	testFileRE = regexp.MustCompile(`(_test\.go|\.(test|spec)\.[cm]?[jt]sx?|-test\.sh)$`)
	assertRE   = regexp.MustCompile(`\bt\.(Error|Errorf|Fatal|Fatalf|Fail|FailNow)\(|\bexpect\(|\bassert[A-Z(.]|^\s*check "`)
	skipRE     = regexp.MustCompile(`\bt\.Skip|testing\.Short\(\)|\b(it|test|describe)\.(skip|only|todo|fixme)\b|\bx(it|describe)\(|//go:build`)
	mediaRE    = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|avif|heic|svg|ico|pdf|mp[34]|mov|m4a|wav|woff2?|ttf|otf|zip|gz|tgz|sqlite|db)$`)
	screenRE   = regexp.MustCompile(`^web/(apps|packages)/.*\.(tsx|css|html)$|^packages/[^/]+/[^/]+/pages/.*\.(tsx|css)$`)
)

// change 是一個改到的檔。
type change struct {
	Status byte // A、M、D、R…
	Path   string
	From   string // 改名前
}

func changes(ctx context.Context, r repo, base, tip string) ([]change, error) {
	rows, err := r.zlines(ctx, "diff", "-z", "-M", "--name-status", base, tip)
	if err != nil {
		return nil, err
	}
	var out []change
	for i := 0; i < len(rows); {
		if rows[i] == "" || i+1 >= len(rows) {
			return nil, fmt.Errorf("看不懂 git 列出的改動")
		}
		c := change{Status: rows[i][0], Path: rows[i+1]}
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

// gradeFiles 照路徑分級；同一個原因只寫一次，附前幾個檔名。
func (it *Item) gradeFiles(files []change) {
	it.raise(Green, "")
	found := map[string][]string{}
	var order []string
	for _, c := range files {
		for _, p := range []string{c.Path, c.From} { // 改名的新舊兩個位置都算：從紅的地方搬走也是動到紅的
			g, why := gradePath(p)
			if p == "" || g == Green {
				continue
			}
			key := string(g) + "\x00" + why
			if found[key] == nil {
				order = append(order, key)
			}
			found[key] = append(found[key], p)
		}
	}
	for _, key := range order {
		g, why, _ := strings.Cut(key, "\x00")
		names := found[key]
		more := ""
		if len(names) > 3 {
			more = fmt.Sprintf(" 等 %d 個檔", len(names))
			names = names[:3]
		}
		it.raise(Grade(g), "改到"+why+"（"+strings.Join(names, "、")+more+"）")
	}
}

// gradeTests：測試被刪、被跳過、斷言變少就升紅。改名不算刪（from 有寫）。
func (it *Item) gradeTests(ctx context.Context, r repo, base, tip string, files []change) error {
	asserts := 0
	for _, c := range files {
		if c.Status == 'D' && testFileRE.MatchString(c.Path) {
			it.raise(Red, "刪掉測試檔 "+c.Path)
		}
		if c.Status == 'R' && testFileRE.MatchString(c.From) && !testFileRE.MatchString(c.Path) {
			it.raise(Red, "把測試檔改名成不會跑的 "+c.Path)
		}
	}
	diff, err := r.lines(ctx, "diff", "-M", "-U0", base, tip)
	if err != nil {
		return err
	}
	file, skipped := "", map[string]bool{}
	for _, l := range diff {
		if strings.HasPrefix(l, "+++ ") {
			if p := strings.TrimPrefix(l, "+++ b/"); p != l {
				file = strings.Trim(p, "\"\t")
			}
			continue // 刪掉的檔（+++ /dev/null）沿用 --- 那行的名字
		}
		if strings.HasPrefix(l, "--- ") {
			file = strings.Trim(strings.TrimPrefix(l, "--- a/"), "\"\t")
			continue
		}
		if len(l) == 0 || !testFileRE.MatchString(file) {
			continue
		}
		switch l[0] {
		case '+':
			asserts += len(assertRE.FindAllString(l[1:], -1))
			if skipRE.MatchString(l[1:]) && !skipped[file] {
				skipped[file] = true
				it.raise(Red, "測試裡加了跳過的寫法（"+file+"）")
			}
		case '-':
			asserts -= len(assertRE.FindAllString(l[1:], -1))
		}
	}
	if asserts < 0 {
		it.raise(Red, fmt.Sprintf("測試的檢查少了 %d 個", -asserts))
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

// TaskSource 查任務單。
type TaskSource interface {
	Task(ctx context.Context, id string) (*sdk.Task, error)
}

type liveTasks struct{ cfg *Config }

func (l liveTasks) Task(ctx context.Context, id string) (*sdk.Task, error) {
	h, _ := l.cfg.home(l.cfg.Notify.Home)
	var task *sdk.Task
	err := l.cfg.dial(ctx, h, func(c *sdk.Client) error {
		call, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		res, err := sdk.NewTasksClient(c).Get(call, &sdk.TasksGetRequest{ID: id})
		if err == nil {
			task = res.Task
		}
		return err
	})
	return task, err
}

// gradeTask：這件是不是主人交代的（主人開的單、主人給的驗收條件、或掛在 Goal 底下）；看不出來就升紅。
func (it *Item) gradeTask(ctx context.Context, src TaskSource) {
	t, err := src.Task(ctx, it.Task)
	switch {
	case err != nil || t == nil:
		it.raise(Red, "查不到單子 "+it.Task+"，不知道是不是主人交代的")
	case strings.HasPrefix(t.By, "owner(") || t.CriteriaOwner || t.Goal != "":
	default:
		it.raise(Red, it.Task+" 不是主人交代的（單子不是主人開的、沒有主人給的驗收條件、也沒有掛目標）")
	}
}
