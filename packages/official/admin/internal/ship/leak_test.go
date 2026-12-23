package ship

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

// 會公開的東西審到了沒有：公開推送前的隱私審查、換了寫法的私人字、清單自己的名字。

// asked 記下每一次問審查的規則與內容，並照 reply 回（nil＝都過）。
type asked struct {
	mu    sync.Mutex
	rules []string
	body  []string
}

func (w *world) record(reply func(who string, r *Review)) *asked {
	a := &asked{}
	w.asker = func(req *sdk.EngineAskRequest) (string, error) {
		a.mu.Lock()
		a.rules, a.body = append(a.rules, req.Instructions), append(a.body, req.Message)
		a.mu.Unlock()
		return verdict(req, reply)
	}
	return a
}

func (a *asked) take() (rules, body string, n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rules, body, n = strings.Join(a.rules, "\n"), strings.Join(a.body, "\n"), len(a.body)
	a.rules, a.body = nil, nil
	return rules, body, n
}

// 只在 commit 訊息、只在中間某個 commit、最後還在的：三種都要到審查的人手上。
func (w *world) leaky(name string) {
	w.branch(name, map[string]string{"app.txt": "最後還在的字\n"})
	w.commit("只在訊息裡的字", map[string]string{"notes.txt": "加了又刪的檔\n", "other.txt": "one\n加了又刪的行\n"})
	w.commit("清掉", map[string]string{"notes.txt": "", "other.txt": "one\n"})
}

// S4：每週推送前審的是推出去的全部，不管 commit 是誰放的（這裡是人手放進正本的）。審過綁起點與終點，沒變就不重問，變了就重審。
func TestPublishReviewsEverythingThatGoesOut(t *testing.T) {
	w := newWorld(t)
	w.leaky("p")
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	a := w.record(nil)
	if res, err := w.s.Publish(context.Background(), true); err != nil || res.Pushed {
		t.Fatal(err)
	}
	rules, body, _ := a.take()
	for _, part := range []string{"只在訊息裡的字", "加了又刪的檔", "加了又刪的行", "最後還在的字"} {
		has(t, "審查收到的", body, part)
	}
	from, to := w.main(w.public), w.main(w.live)
	has(t, "綁起點與終點", rules, from+".."+to)
	if res, err := w.s.Publish(context.Background(), true); err != nil || res.Pushed {
		t.Fatal(err)
	}
	if _, _, n := a.take(); n != 0 {
		t.Errorf("同一段審過了，又問了 %d 次", n)
	}
	w.land("p2", map[string]string{"app.txt": "又一版\n"})
	if res, err := w.s.Publish(context.Background(), false); err != nil || !res.Pushed {
		t.Fatal(err)
	}
	if _, body, _ := a.take(); !strings.Contains(body, "又一版") || !strings.Contains(body, "只在訊息裡的字") {
		t.Errorf("終點變了要整段重審：%s", body)
	}
}

// T4：每個 commit 的作者與提交者也會公開，要到審查的人手上；以前公開過的那幾個標出來。
func TestPrivacyReviewSeesAuthors(t *testing.T) {
	w := newWorld(t)
	w.land("p", map[string]string{"app.txt": "x\n"})
	w.git(w.dev, "-c", "user.name=住巷口的人", "-c", "user.email=lane@example.com", "commit", "-q", "--allow-empty", "-m", "空的", "--author", "寫的人 <writer@example.com>")
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	a := w.record(nil)
	if _, err := w.s.Publish(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	rules, body, _ := a.take()
	has(t, "規則", rules, "每個 commit 的作者與訊息")
	for _, part := range []string{"author 寫的人 <writer@example.com>\n", "committer 住巷口的人 <lane@example.com>\n", "（以前公開過的，不用再看）"} {
		has(t, "審查收到的", body, part)
	}
}

// S4：有疑慮、格式不對、問不到、看不完：都不推、找人；沒過的結論不會被記成過。
func TestPublishStopsWhenReviewIsNotClean(t *testing.T) {
	bad := func(change func(r *Review)) func(*world) {
		return func(w *world) { w.record(func(_ string, r *Review) { change(r) }) }
	}
	for name, c := range map[string]struct {
		set func(*world)
		why string
	}{
		"沒過":    {bad(func(r *Review) { r.Verdict, r.Findings = "fail", []string{"app.txt: 人名"} }), "app.txt: 人名"},
		"拿不準":   {bad(func(r *Review) { r.Raise, r.Summary = "red", "notes.txt 像地名" }), "notes.txt 像地名"},
		"有人下指示": {bad(func(r *Review) { r.Injected = true }), "下的指示"},
		"格式不對": {func(w *world) {
			w.asker = func(*sdk.EngineAskRequest) (string, error) { return "沒問題，可以推", nil }
		}, "問不到可用的結論"},
		"問不到": {func(w *world) {
			w.asker = func(*sdk.EngineAskRequest) (string, error) { return "", errors.New("回覆逾時") }
		}, "回覆逾時"},
		"看不完": {func(w *world) { w.cfg.Publish.MaxChunks, w.cfg.Review.ChunkBytes = 1, 300 }, "看不完"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.leaky("p")
			w.git(w.dev, "push", "-q", "live", "HEAD:main")
			c.set(w)
			w.refuse(c.why)
			w.refuse(c.why)
			w.record(nil)
			w.cfg.Publish.MaxChunks, w.cfg.Review.ChunkBytes = 40, 160_000
			if res, err := w.s.Publish(context.Background(), false); err != nil || !res.Pushed {
				t.Fatalf("審過了要推得出去：%v", err)
			}
		})
	}
}

// S4：審查的時候公開的那份被別人推了：審過的不是現在要推的這一段，不推。
func TestPublishStopsWhenPublicMovesDuringReview(t *testing.T) {
	w := newWorld(t)
	w.land("p", map[string]string{"app.txt": "x\n"})
	mid := w.main(w.live)
	w.land("p2", map[string]string{"app.txt": "y\n"})
	var once sync.Once
	w.asker = func(req *sdk.EngineAskRequest) (string, error) {
		once.Do(func() { w.git(w.dev, "push", "-q", w.public, mid+":refs/heads/main") })
		return passAll(req)
	}
	res, err := w.s.Publish(context.Background(), false)
	if err == nil || res.Pushed {
		t.Fatal("要停下來")
	}
	has(t, "原因", err.Error(), "動過了")
	want(t, "公開的那份", w.main(w.public), mid)
}

// S4：審查抄了原文，通知裡也不能有。
func TestPublishReviewFindingsAreMasked(t *testing.T) {
	w := newScanWorld(t)
	w.land("p", map[string]string{"app.txt": "x\n"})
	w.record(func(_ string, r *Review) { r.Verdict, r.Findings = "fail", []string{"app.txt: 住在藍莓小鎮"} })
	_, err := w.s.Publish(context.Background(), false)
	if err == nil || strings.Contains(err.Error(), "藍莓小鎮") {
		t.Errorf("%v", err)
	}
}

// S4：交件時看隱私的那位也看得到每個 commit 的訊息與中間版本，早點退件；其他兩位不用看。
func TestPrivacyReviewerSeesBranchHistory(t *testing.T) {
	w := newWorld(t)
	seen := map[string]string{}
	var mu sync.Mutex
	w.asker = func(req *sdk.EngineAskRequest) (string, error) {
		return verdict(req, func(who string, r *Review) {
			mu.Lock()
			defer mu.Unlock()
			seen[who] += req.Message
			if who == "privacy" && strings.Contains(req.Message, "只在訊息裡的字") {
				r.Verdict, r.Findings = "fail", []string{"commit 訊息: 人名"}
			}
		})
	}
	w.leaky("b1")
	w.submit("b1")
	has(t, "退件", w.reach(1, StateReturned).Note, "commit 訊息: 人名")
	for _, part := range []string{"只在訊息裡的字", "加了又刪的檔", "加了又刪的行"} {
		has(t, "隱私那位", seen["privacy"], part)
		if strings.Contains(seen["code"], part) {
			t.Errorf("看程式的不用看 %s", part)
		}
	}
}

// S9：全文太長沒附上，要告訴審查的人，並請他看不出來就說。
func TestReviewerIsToldWhenFullTextIsMissing(t *testing.T) {
	w := newWorld(t)
	long := strings.Repeat("0123456789\n", 300)
	w.land("a", map[string]string{"a.txt": long})
	w.cfg.Review.ChunkBytes = 2000
	a := w.record(nil)
	w.branch("b1", map[string]string{"a.txt": long + "尾巴\n"})
	w.submit("b1")
	w.reach(1, StateGraded)
	rules, body, _ := a.take()
	has(t, "內容", body, "太長，沒有附上")
	has(t, "規則", rules, "光看差異判斷不了的")
}

// S8：換了寫法的私人字也擋得住：內容、commit 訊息、中間版本都是；放行清單照樣有效，行號不跑掉。
func TestEscapedPrivateWordsAreFound(t *testing.T) {
	uni, pct := `\u85cd\u8393\u5c0f\u93ae`, "%E8%97%8D%E8%8E%93%E5%B0%8F%E9%8E%AE"
	for name, text := range map[string]string{"\\u": uni, "%": pct, "一半": "藍莓\\u5c0f鎮", "HTML": "&#34253;&#x8393;小鎮",
		"兩層": strings.ReplaceAll(pct, "%", "%25"), "\\x": strings.ReplaceAll(pct, "%", `\x`), "前面有 NUL": `\u0000` + uni} {
		t.Run(name, func(t *testing.T) {
			w := newScanWorld(t)
			w.land("p", map[string]string{"notes.txt": "第一行\n住在 " + text + "\n"})
			w.refuse("notes.txt:2:")
		})
	}
	t.Run("commit 訊息", func(t *testing.T) {
		w := newScanWorld(t)
		w.branch("p", map[string]string{"app.txt": "x\n"})
		w.commit("修 "+pct, map[string]string{"app.txt": "y\n"})
		w.git(w.dev, "push", "-q", "live", "HEAD:main")
		w.refuse("commit 的訊息")
	})
	w := newScanWorld(t)
	w.land("p", map[string]string{"app.txt": `50% 的 \u4f60\u597d，me%40example.com` + "\n"})
	if res, err := w.s.Publish(context.Background(), false); err != nil || !res.Pushed {
		t.Errorf("沒有私人字的不能擋：%v", err)
	}
	for in, out := range map[string]string{`\ud83d\ude00`: "😀", `\u{1f600}\U0001F600`: "😀😀", "100%": "100%", `a\u000ab`: "a b", "%ff": " ", `C:\users`: `C:\users`} {
		want(t, in, string(unescape([]byte(in))), out)
	}
}

// S8：一個一個數字寫的位元組、用 + 接起來或一行一行的 base64：看不懂，要人看過。平常的程式不算。
func TestPackedTextIsOpaque(t *testing.T) {
	// 拆開寫，這個檔自己才不會被當成看不懂的
	hex, dec := strings.TrimSuffix(strings.Repeat("0x68, ", 9), ", "), strings.TrimSuffix(strings.Repeat("104, ", 9), ", ")
	b64 := "UHJpdmF0ZSB3b3JkcyBnbyBoZXJlIGFuZCB0aGVyZQaa"
	for name, c := range map[string]struct {
		text string
		is   bool
	}{
		"十六進位":     {"var x = []byte{" + hex + "}", true},
		"十進位":      {"var x = []byte{" + dec + "}", true},
		"JS":       {"String.fromCharCode(" + dec + ")", true},
		"用 + 接起來":  {"const x = \"" + b64[:22] + "\" +\n\t\"" + b64[22:] + "\" +\n\t\"" + b64 + "\"", true},
		"一行一行":     {"const x = `\n" + strings.Repeat(b64+"\n", 4) + "`\n", true},
		"一般的數字":    {"var x = []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}", false},
		"接起來的一般句子": {"const x = \"hello there, \" +\n\t\"general words with spaces\" +\n\t\"and more words\"", false},
		"兩三個位元組":   {"var bom = []byte{0xef, 0xbb, 0xbf}", false},
	} {
		if packedRE.MatchString(c.text) != c.is {
			t.Errorf("%s：要 %v", name, c.is)
		}
	}
	w := newWorld(t)
	w.branch("b1", map[string]string{"x.go": "package app\n\nvar x = []byte{" + dec + "}\n"})
	w.submit("b1")
	has(t, "原因", strings.Join(w.reach(1, StateWaiting).Reasons, "、"), "看不到內容")
}

// S8：命中時不留清單自己取的名字，長得像內建規則的、寫在檔名裡的都一樣。
func TestListNamesAreNotKept(t *testing.T) {
	want(t, "像內建的名字", hitLines("a.txt:3: my-old-laptop"), "a.txt:3: "+listedWord)
	want(t, "檔名裡", hitLines("x/[my-old-laptop]-[email].txt:0: my-old-laptop（檔名）"), "x/["+listedWord+"]-[email].txt:0: "+listedWord)
	want(t, "內建的留著", hitLines("a.txt:3: ts-net（a…t）"), "a.txt:3: ts-net")
}

func TestBuiltinRuleNamesMatch(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "public-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, m := range regexp.MustCompile(`(?m)^add_rule ([a-z-]+) gen `).FindAllStringSubmatch(string(data), -1) {
		names = append(names, m[1])
	}
	m := regexp.MustCompile(`(?m)^GENERIC_NAMES=" \$\{R_NAME\[\*\]\} ([a-z -]+) "$`).FindStringSubmatch(string(data))
	if len(names) < 5 || m == nil {
		t.Fatal("看不懂 public-check.sh 的規則名")
	}
	names = append(names, strings.Fields(m[1])...)
	for _, n := range names {
		if !builtinRules[n] {
			t.Errorf("少了 %s", n)
		}
	}
	for n := range builtinRules {
		if !slices.Contains(names, n) {
			t.Errorf("%s 不是內建規則", n)
		}
	}
}

// S5：平常算黃的檔本來就會刪檔或執行程式，改到也要問。S6：改了對答案的檔至少黃，刪掉就紅；自己寫的檢查函式少叫了也算變弱。
func TestQuietWeakening(t *testing.T) {
	w := newWorld(t)
	head := func() string { return w.git(w.dev, "rev-parse", "HEAD") }
	const (
		yellow = "internal/feature/chat/x.go"
		golden = "internal/feature/tasks/testdata/list.golden"
		test   = "internal/feature/tasks/task/x_test.go"
		asks   = "package task\n\nfunc TestX(t *testing.T) {\n\twant(t, a(), 1)\n\tmust(t, b())\n\tcheckAll(t)\n}\n"
	)
	step := func(what string, g Grade, files map[string]string) {
		t.Helper()
		base := head()
		w.commit(what, files)
		if it := w.gradeHead(base); it.Grade != g {
			t.Errorf("%s：%s，要 %s %v", what, it.Grade, g, it.Reasons)
		}
	}
	w.commit("a", map[string]string{yellow: "package chat\n\nfunc f() { os.Remove(p) }\n", golden: "一\n", test: asks})
	step("黃級會刪檔的檔改一行註解", Red, map[string]string{yellow: "package chat\n\n// 說明\nfunc f() { os.Remove(p) }\n"})
	step("期望值跟著程式改", Yellow, map[string]string{golden: "二\n", "internal/feature/tasks/task/y.go": "package task\n"})
	step("少叫一個 must(t, …)", Red, map[string]string{test: strings.Replace(asks, "\tmust(t, b())\n", "\t_ = b()\n", 1)})
	step("少叫一個 checkAll(t)", Red, map[string]string{test: strings.Replace(asks, "\tmust(t, b())\n\tcheckAll(t)\n", "", 1)})
	step("期望值刪掉", Red, map[string]string{golden: ""})
}
