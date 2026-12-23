package ship

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 測試用的整個世界：暫存的私人正本、複本、公開 repo、一個開發用的 repo、假的部署指令、假的家、假的審查、假的看板。
// 時鐘是假的（隊伍閒著就往前撥一分鐘），git 是真的。
type world struct {
	t                 *testing.T
	dir, live, mirror string
	public, dev       string
	cfg               *Config
	s                 *Ship
	mu                sync.Mutex
	now               time.Time
	sick              map[string]string // 家 → 這個家不管跑哪一版都有的狀況；「新版:」開頭＝只有換成新版時才有
	talkFails         map[string]bool   // 上了新版之後測試對話不回的家
	broken            map[string]bool   // 版本 → 內容是不是壞的（查過就記著）
	sent              []Message
	notices           map[string]*sdk.Notification
	tasks             map[string]*sdk.Task
	goals             map[string]*sdk.Goal
	asker             func(req *sdk.EngineAskRequest) (string, error)
	log               strings.Builder
	notifyDown        bool
	hideAfterDeploy   string                 // 這個家一換成新版就連不到（部署好了、但看不到）
	noModel           bool                   // 模型服務斷線：上線後誰都不回
	errs              map[string][]time.Time // 家 → 錯誤紀錄的時間
	notifySick        map[string]bool        // 收不到通知的家
	onTalk            func(key string)       // 試對話時順便做的事
	heads             map[string]string      // 家 → 設定裡的程式資料夾停在哪（設定寫錯時跟真的不一樣）
}

const updateHook = `#!/bin/sh
if [ "$1" = refs/heads/main ] && [ "${EVERGENIE_SHIP_LAND:-}" != 1 ]; then
  echo "live 的 main 只有上線程式能推" >&2
  exit 1
fi
`

// 假的部署指令，照真的那支的順序與說法：程式資料夾先快轉到它的 origin（mini 的 origin 是複本）、留 bin.prev、換執行檔、重開、檢查，
// 沒過就換回、程式資料夾的內容也退回那個 commit。homes/<家>＝在跑的版本，bins/<家>＝硬碟上的執行檔，repos/<家>＝程式資料夾（官方套件從這裡讀）。
// 換回只能用一次；已經是最新就不重做。behave-<家>、behave-rollback-<家> 檔決定它怎麼出事。真的那支在 real_deploy_test.go 跑。
const fakeDeploy = `#!/bin/sh
d="$PWD"; while [ ! -d "$d/homes" ]; do d="$(dirname "$d")"; done
if [ "$1" = --check-rollback ]; then
  echo "$2" >>"$d/canreturn"
  rc="$(cat "$d/behave-return-$2" 2>/dev/null)"; [ -z "$rc" ] || { echo "以前的更新整理過資料格式，但比不出是不是現在這一版"; exit "$rc"; }
  exit 0
fi
if [ "$1" = --check-guard ]; then # behave-guard-<家> 一行一個結束碼，照順序用；用完了就是都在
  echo "$2" >>"$d/guards"
  f="$d/behave-guard-$2"; rc="$(head -n 1 "$f" 2>/dev/null)"; [ -z "$rc" ] || { sed 1d "$f" >"$f.new"; mv "$f.new" "$f"; }
  [ "${rc:-0}" != 4 ] || echo "✗ 不見了的服務：com.example.family"
  exit "${rc:-0}"
fi
# busy＝有另一支部署工具在動，什麼都沒做；檔裡寫還要忙幾次
n="$(cat "$d/busy" 2>/dev/null || echo 0)"
if [ "$n" -gt 0 ]; then echo $((n-1)) >"$d/busy"; echo "這台電腦上已經有另一支部署工具在動"; exit 6; fi
echo "$*" >>"$d/deploys"
echo "$EVERGENIE_DEPLOY_EXPECT" >>"$d/expect"
mkdir -p "$d/bins"
back() { git -C "$d/repos/$1" reset -q --keep "$(sed 's/.*-g//' "$d/bins/$1")" && echo "  已把 repo 的內容退回"; }
if [ "$1" = --rollback ]; then
  how="$(cat "$d/behave-rollback-$2" 2>/dev/null)"
  if [ "$how" = cut ]; then rm -f "$d/behave-rollback-$2"; echo "✗ 部署沒過：跟那台的連線斷了"; exit 5; fi
  case "$how" in ""|content|oldtool|unseen) ;; *) echo "✗ 換不回去"; exit "$how" ;; esac
  [ -f "$d/bins/$2.prev" ] || { echo "✗ 部署沒過：沒有可以換回的上一版"; exit 1; }
  mv "$d/bins/$2.prev" "$d/bins/$2"; cp "$d/bins/$2" "$d/homes/$2"
  [ "$how" != content ] || { echo "✗ 換不回去：執行檔已換回，repo 的內容還在新版"; exit 3; }
  [ "$how" = oldtool ] || back "$2"
  [ "$how" != unseen ] || { echo "✗ 連不上，這次沒看成要守的服務還在不在"; exit 4; }
  exit 0
fi
pull() { git -C "$d/repos/$1" pull -q --ff-only origin main || exit 1; main="$(git -C "$d/repos/$1" rev-parse --short=8 HEAD)"; }
keep() { [ -f "$d/bins/$1" ] || cp "$d/homes/$1" "$d/bins/$1"; cp "$d/bins/$1" "$d/bins/$1.prev"; echo "  已留下 bin.prev/"; echo "1.0.0-9-g$main" >"$d/bins/$1"; }
put() { pull "$1"; keep "$1"; cp "$d/bins/$1" "$d/homes/$1"; }
swap() { pull "$1"; keep "$1"; echo "✗ 部署後檢查沒過"; echo "→ 自動換回上一版："; mv "$d/bins/$1.prev" "$d/bins/$1"; back "$1"; }
how="$(cat "$d/behave-$1" 2>/dev/null)"
case "$how" in cut*) n="$(cat "$d/cuts" 2>/dev/null || echo 0)"; echo $((n+1)) >"$d/cuts"; [ "$n" -lt "$(cat "$d/cut-times" 2>/dev/null || echo 1)" ] || how="" ;; esac
case "$how" in
  cut) pull "$1"; keep "$1"; echo "✗ 部署沒過：跟那台的連線斷了"; exit 5 ;;
  cutdone) put "$1"; echo "✗ 部署沒過：跟那台的連線斷了"; exit 5 ;;
  slow) pull "$1"; keep "$1"; while [ -f "$d/hold-deploy" ]; do sleep 0.05; done; cp "$d/bins/$1" "$d/homes/$1"; exit 0 ;;
  swapped) swap "$1"; exit 1 ;;
  dirty) echo "repo 裡有沒提交的改動，先不部署"; exit 1 ;;
  readonly) pull "$1"; keep "$1"; echo "✗ 換不回去"; chmod 500 "$d/home/.evergenie-release/ship" "$d/home/.evergenie-release/ship/queue"; exit 3 ;;
  stuck) pull "$1"; keep "$1"; echo "✗ 換不回去"; exit 3 ;;
  half) pull "$1"; keep "$1"; exit 77 ;;
  guard) put "$1"; echo "!!! 要守的服務少了"; exit 4 ;;
  unseen) put "$1"; echo "✗ 連不上，這次沒看成要守的服務還在不在"; exit 4 ;;
  unseenswap) swap "$1"; echo "✗ 連不上，這次沒看成要守的服務還在不在"; exit 4 ;;
  odd) exit 77 ;;
  liar) exit 0 ;;
  devdirty) put "$1"; echo "mini 正式家已經部署好了；mini 開發家這次沒換成"; exit 1 ;;
  devswapped) put "$1"; swap mini-dev; exit 1 ;;
  devskip) put "$1"; echo "mini 開發家的服務沒在跑，跳過"; exit 0 ;;
esac
git -C "$d/repos/$1" fetch -q origin
case "$(cat "$d/homes/$1")" in *-g"$(git -C "$d/repos/$1" rev-parse --short=8 origin/main)") echo "已經是最新版：不重做"; exit 0 ;; esac
put "$1"
[ "$1" != mini ] || put mini-dev
exit 0
`

// 假的完整檢查：跑 repo 裡的 check.sh（被檢查的內容自己帶的測試），順便記下測的是哪個 commit。
const fakeCheck = `#!/bin/sh
cd "$(dirname "$0")/.." || exit 2
d="$(cd .. && pwd)"
git rev-parse HEAD >>"$d/checked"
[ -z "$(env | grep '^EVERGENIE_HOME')" ] || { echo "環境沒有清乾淨"; exit 1; }
if [ -f "$d/fail-once" ]; then sleep 0.3; rm -f "$d/fail-once"; echo "等太久了"; exit 1; fi
while [ -f "$d/hold" ]; do sleep 0.05; done
while [ -f "$d/lock-wait" ]; do echo "等另一個測試跑完：PID 1，已等 5 秒"; sleep 0.05; done
if [ -f "$d/lock-busy" ]; then echo "等了 1800 秒（上限 EVERGENIE_HEAVY_WAIT=1800）還是沒拿到鎖，放棄。"; exit 5; fi
[ "${EVERGENIE_HEAVY_WAIT:-0}" -gt 1800 ] || { echo "等鎖的時間沒有放長"; exit 1; }
if [ -f "$d/stale" ] && [ "$(git -C "$d/live.git" rev-parse main)" != "$(git rev-parse HEAD^)" ]; then echo "正本有新的東西，這份不是疊在最新的上面"; exit 1; fi
if grep -q FAILTEST packages/official/habits/app.txt; then echo "--- FAIL: TestApp"; exit 1; fi
`

const fakeScan = `#!/bin/sh
[ "$1" = --require-blocklist ] || exit 2
! grep -rn --exclude-dir=.git "藍莓""小鎮" "$2" || exit 1
`

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(cleanEnv(), landFlag)
	out, err := c.CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v：%v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	mode := os.FileMode(0o644)
	if strings.HasPrefix(text, "#!") {
		mode = 0o755
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		w.t.Fatal(err)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// TestMain 把環境換成假的：家目錄、git 設定與私人清單都在暫存資料夾；從秘書的對話裡跑測試時也讀不到真的家。
func TestMain(m *testing.M) {
	os.Exit(func() int {
		home, err := os.MkdirTemp("", "ship-home-")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(home)
		for _, kv := range os.Environ() {
			if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "EVERGENIE_") || strings.HasPrefix(k, "GIT_") || strings.HasPrefix(k, "CLAUDE") {
				os.Unsetenv(k)
			}
		}
		os.Setenv("HOME", home)
		sshPause = 5 * time.Millisecond
		must := func(err error) {
			if err != nil {
				panic(err)
			}
		}
		must(os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Someone\n\temail = someone@example.com\n"), 0o644))
		must(os.MkdirAll(filepath.Join(home, ".evergenie-release"), 0o755))
		must(os.WriteFile(filepath.Join(home, ".evergenie-release", "blocklist.txt"), []byte("藍莓小鎮  # 私人地名\n"), 0o644))
		return m.Run()
	}())
}

// newWorld 的私人字檢查是假的（快）；測檢查本身的用 newScanWorld，跑 repo 裡真的那一支。
func newWorld(t *testing.T) *world { t.Helper(); return makeWorld(t, false) }

func newScanWorld(t *testing.T) *world { t.Helper(); return makeWorld(t, true) }

func makeWorld(t *testing.T, real bool) *world {
	t.Helper()
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, dir: dir, live: filepath.Join(dir, "live.git"), mirror: filepath.Join(dir, "mirror.git"), public: filepath.Join(dir, "public.git"), dev: filepath.Join(dir, "dev"),
		now: time.Date(2026, 3, 3, 10, 0, 0, 0, time.UTC), sick: map[string]string{}, talkFails: map[string]bool{}, broken: map[string]bool{}, notices: map[string]*sdk.Notification{}, tasks: map[string]*sdk.Task{}}
	w.write(filepath.Join(w.dev, place("app.txt")), "hello\n")
	w.write(filepath.Join(w.dev, place("other.txt")), "one\n")
	w.write(filepath.Join(w.dev, place("app_test.go")), "package app\n\nfunc TestApp(t *testing.T) {\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n")
	w.write(w.dev+"/scripts/deploy.sh", fakeDeploy)
	w.write(w.dev+"/scripts/release-check.sh", fakeCheck)
	w.write(w.dev+"/"+distDir+"index.html", "dist a \n")
	w.write(filepath.Join(w.dev, place("web/src/a.ts")), "a\n")
	w.write(w.dev+"/Makefile", ".PHONY: web\nweb:\n\techo \"dist $$(cat web/apps/board/src/*.ts | tr '\\n' ' ')\" > "+distDir+"index.html\n")
	w.write(w.dev+"/scripts/public-check.sh", fakeScan)
	w.write(filepath.Join(dir, engineName), fakeEngine)
	if real {
		for _, f := range []string{"scripts/public-check.sh", "scripts/lib/public-glob.awk"} {
			data, err := os.ReadFile(filepath.Join(repoRoot(t), f))
			if err != nil {
				t.Fatal(err)
			}
			w.write(filepath.Join(w.dev, f), string(data))
		}
	}
	w.git(w.dev, "init", "-q", "-b", "main")
	w.git(w.dev, "add", "-A")
	w.git(w.dev, "commit", "-qm", "first")
	for _, bare := range []string{w.live, w.mirror, w.public} {
		w.git(dir, "clone", "-q", "--bare", w.dev, bare)
		if bare != w.public {
			w.write(filepath.Join(bare, "hooks", "update"), updateHook)
		}
	}
	w.git(w.dev, "remote", "add", "live", w.live)
	w.git(dir, "clone", "-q", w.live, filepath.Join(dir, "ship"))
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		w.write(filepath.Join(dir, "homes", h), "1.0.0-1-g"+w.git(w.live, "rev-parse", "--short=8", "main")+"\n")
		from := w.live
		if strings.HasPrefix(h, "mini") {
			from = w.mirror
		}
		w.git(dir, "clone", "-q", from, filepath.Join(dir, "repos", h))
	}

	conf := filepath.Join(dir, "home", ".evergenie-release", "ship.json")
	w.write(conf, `{"mode":"all","timezone":"UTC","checkout":"`+dir+`/ship","mirror":"`+w.mirror+`","public":"`+w.public+`",
"homes":[{"name":"開發家","target":"workshop","home":"/x","agent":"admin"},{"name":"迷你","target":"mini","home":"/x","agent":"admin"},
{"name":"迷你開發家","target":"mini-dev","follows":"mini","home":"/x","agent":"admin"},{"name":"辦公室","target":"office","home":"/x","agent":"admin"}]}`)
	if w.cfg, err = LoadConfig(conf); err != nil {
		t.Fatal(err)
	}
	w.asker = passAll
	w.tasks["DEV-1"] = &sdk.Task{ID: "DEV-1", By: "owner(web)", Status: sdk.TaskStatusDoing}
	w.restart()
	m := Memo{PublishTried: w.now}
	if err := w.s.Store.SaveMemo(m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("上線程式的紀錄：\n%s", w.log.String())
		}
	})
	return w
}

var modeRE = regexp.MustCompile(`"mode":"[^"]*"`)

// mode 像人一樣改設定檔裡的模式。
func (w *world) mode(m string) {
	w.t.Helper()
	data, err := os.ReadFile(w.cfg.path)
	if err != nil {
		w.t.Fatal(err)
	}
	w.write(w.cfg.path, modeRE.ReplaceAllString(string(data), `"mode":"`+m+`"`))
}

// restart 換一支新的（記憶體全沒了，只剩硬碟上的）。
func (w *world) restart() {
	w.s = &Ship{Cfg: w.cfg, Store: Store{w.cfg.Root()}, Homes: w, Asker: w, Notify: w, Tasks: w, Owner: noProof{}, Log: &w.log,
		Now: func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now }}
	w.s.jobs = jobs{dir: w.s.logs(), poll: 20 * time.Millisecond}
}

func (w *world) version(target string) string {
	data, _ := os.ReadFile(filepath.Join(w.dir, "homes", target))
	return strings.TrimSpace(string(data))
}

// Probe：跑的那一版的 app.txt 裡有 BROKEN，就當成那一版會讓家出問題。
func (w *world) Probe(_ context.Context, h Home, since time.Time) (Probe, error) {
	switch w.sick[h.Target] {
	case "unreachable":
		return Probe{}, errUnreachable
	case "down":
		return Probe{Down: true}, nil
	}
	p := Probe{Version: w.version(h.Target), Board: true, Since: since, At: w.s.Now()}
	for _, at := range w.errs[h.Target] {
		if at.After(since) && !at.After(p.At) {
			p.Logs = append(p.Logs, at)
		}
	}
	if w.hideAfterDeploy == h.Target && strings.HasPrefix(p.Version, "1.0.0-9-") {
		return Probe{}, errUnreachable
	}
	why, onlyNew := strings.CutPrefix(w.sick[h.Target], "新版:")
	if fresh := strings.HasPrefix(p.Version, "1.0.0-9-"); why != "" && (fresh || !onlyNew) {
		if why == "down" {
			return Probe{Down: true}, nil
		}
		p.Errors = append(p.Errors, strings.Split(why, ",")...)
	}
	if m := versionSHA.FindStringSubmatch(p.Version); m != nil {
		broken, known := w.broken[m[1]]
		if !known {
			broken = strings.Contains(w.git(w.live, "show", m[1]+":"+appFile), "BROKEN")
			w.broken[m[1]] = broken
		}
		if broken {
			p.Errors = append(p.Errors, "app.broken")
		}
	}
	return p, nil
}

func (w *world) Talk(_ context.Context, h Home, key string) error {
	if w.onTalk != nil {
		w.onTalk(key)
	}
	if w.talkFails[h.Target] && strings.Contains(key, "after") || w.noModel && !strings.Contains(key, "before") {
		return errors.New("等了 6 分鐘，測試對話沒有回")
	}
	return nil
}

func (w *world) repo(target string) string { return filepath.Join(w.dir, "repos", target) }

func (w *world) Head(_ context.Context, h Home) (string, error) {
	if w.sick[h.Target] == "unreachable" {
		return "", errUnreachable
	}
	if head := w.heads[h.Target]; head != "" {
		return head, nil
	}
	return w.git(w.repo(h.Target), "rev-parse", "HEAD"), nil
}

// serves 是那個家讀到的官方套件內容（直接從程式資料夾讀，不在執行檔裡）。
func (w *world) serves(target string) string {
	data, _ := os.ReadFile(filepath.Join(w.repo(target), appFile))
	return strings.TrimSpace(string(data))
}

func (w *world) Send(_ context.Context, h Home, m Message) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.notifyDown || w.notifySick[h.Target] {
		return "", errors.New("家正在重開")
	}
	m.at = h.Target
	w.sent = append(w.sent, m)
	id := fmt.Sprintf("M-%d", len(w.sent))
	w.notices[id] = &sdk.Notification{ID: id}
	return id, nil
}

func (w *world) Get(_ context.Context, _ Home, id string) (*sdk.Notification, error) {
	return w.notices[id], nil
}

func (w *world) Task(_ context.Context, id string) (*sdk.Task, error) {
	if t := w.tasks[id]; t != nil {
		return t, nil
	}
	return nil, errors.New("找不到")
}

func (w *world) Goal(_ context.Context, id string) (*sdk.Goal, error) {
	if g := w.goals[id]; g != nil {
		return g, nil
	}
	return nil, errors.New("找不到")
}

func (w *world) Ask(_ context.Context, req *sdk.EngineAskRequest) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.asker(req)
}

// fakeEngine 給從指令列跑的那幾個測試用：審查一律說過。
const fakeEngine = `#!/bin/sh
req=$(cat)
sha=$(printf '%s' "$req" | sed -n 's/.*\\"commit\\":\\"\([0-9a-f.]*\)\\".*/\1/p')
who=$(printf '%s' "$req" | sed -n 's/.*\\"reviewer\\":\\"\([a-z]*\)\\".*/\1/p')
printf '%s' "{\"reply\":\"{\\\"commit\\\":\\\"$sha\\\",\\\"reviewer\\\":\\\"$who\\\",\\\"verdict\\\":\\\"pass\\\",\\\"raise\\\":\\\"none\\\",\\\"injected\\\":false,\\\"summary\\\":\\\"好\\\",\\\"findings\\\":[]}\"}"
`

var askedRE = regexp.MustCompile(`"commit":"([0-9a-f.]+)","reviewer":"([a-z]+)"`)

func verdict(req *sdk.EngineAskRequest, change func(who string, r *Review)) (string, error) {
	m := askedRE.FindStringSubmatch(req.Instructions)
	r := Review{Commit: m[1], Reviewer: m[2], Verdict: "pass", Raise: "none", Summary: "沒問題", Findings: []string{}}
	if change != nil {
		change(m[2], &r)
	}
	out, err := json.Marshal(map[string]any{"commit": r.Commit, "reviewer": r.Reviewer, "verdict": r.Verdict, "raise": r.Raise, "injected": r.Injected, "summary": r.Summary, "findings": r.Findings})
	return string(out), err
}

func passAll(req *sdk.EngineAskRequest) (string, error) { return verdict(req, nil) }

// branch 從現在的 live 開一個分支，改幾個檔、commit。
func (w *world) branch(name string, files map[string]string) {
	w.t.Helper()
	w.git(w.dev, "fetch", "-q", "live")
	w.git(w.dev, "checkout", "-q", "-B", name, "live/main")
	w.commit(name, files)
}

// place：測試裡的檔名寫短的，放到可以自動上線的資料夾裡；要放在別處就寫完整路徑（有斜線的照原樣）。
func place(name string) string {
	switch {
	case strings.HasPrefix(name, "web/src/"):
		return "web/apps/board/" + strings.TrimPrefix(name, "web/")
	case strings.Contains(name, "/"):
		return name
	}
	return "packages/official/habits/" + name
}

const appFile = "packages/official/habits/app.txt"

func (w *world) commit(message string, files map[string]string) {
	w.t.Helper()
	for p, text := range files {
		p = place(p)
		if text == "" {
			w.git(w.dev, "rm", "-q", p)
			continue
		}
		w.write(filepath.Join(w.dev, p), text)
	}
	w.git(w.dev, "add", "-A")
	w.git(w.dev, "commit", "-qm", message)
}

func (w *world) cli(args ...string) (int, string) {
	w.t.Helper()
	var out strings.Builder
	code := Main(context.Background(), append(args, "--config", w.cfg.path), filepath.Join(w.dir, "evergenie-ship"), &out, &out)
	return code, out.String()
}

// idleFor 讓隊伍空轉 n 分鐘。
func (w *world) idleFor(n int) {
	w.t.Helper()
	for range n {
		if _, err := w.s.Step(context.Background()); err != nil {
			w.t.Fatal(err)
		}
		w.advance(time.Minute)
	}
}

func (w *world) submit(branch string, extra ...string) *Item {
	w.t.Helper()
	code, out := w.cli(append([]string{"submit", "--task", "DEV-1", "--branch", branch, "--repo", w.dev, "--summary", "改一下 " + branch}, extra...)...)
	if code != 0 {
		w.t.Fatalf("交件：%d %s", code, out)
	}
	items, err := w.s.Store.List()
	if err != nil {
		w.t.Fatal(err)
	}
	return items[len(items)-1]
}

func (w *world) item(id int) *Item {
	w.t.Helper()
	it, err := w.s.Store.Get(id)
	if err != nil {
		w.t.Fatal(err)
	}
	return it
}

func (w *world) advance(d time.Duration) {
	w.mu.Lock()
	w.now = w.now.Add(d)
	w.mu.Unlock()
}

// until 一直推進到 done 說好；閒著就把時鐘往前撥一分鐘。
func (w *world) until(what string, done func() bool) {
	w.t.Helper()
	for i := 0; i < 2000; i++ {
		if done() {
			return
		}
		busy, err := w.s.Step(context.Background())
		if err != nil {
			w.t.Fatalf("等「%s」時：%v", what, err)
		}
		if !busy {
			w.advance(time.Minute)
		}
	}
	w.t.Fatalf("等不到「%s」", what)
}

func (w *world) reach(id int, want State) *Item {
	w.t.Helper()
	w.until(string(want), func() bool {
		it := w.item(id)
		if it.State != want && it.State.final() {
			w.t.Fatalf("第 %d 件走到 %s 就停了（要 %s）：%s", id, it.State, want, it.Note)
		}
		if p := w.s.Store.Paused(); p != nil && it.State != want {
			w.t.Fatalf("第 %d 件在 %s 停下來了：%s", id, it.State, p.Reason)
		}
		return it.State == want
	})
	return w.item(id)
}

func (w *world) stuck(id int) *Pause {
	w.t.Helper()
	var p *Pause
	w.until("停下來", func() bool { p = w.s.Store.Paused(); return p != nil })
	if p.Kind != pauseStuck || p.Item != id {
		w.t.Fatalf("停的不對：%+v", p)
	}
	return p
}

// notice 是第 id 件等主人點頭的那則通知。
func (w *world) notice(id int) *sdk.Notification {
	return w.notices[strings.TrimPrefix(w.item(id).Notice, "workshop/")]
}

func (w *world) deploys() string {
	data, _ := os.ReadFile(filepath.Join(w.dir, "deploys"))
	return strings.Join(strings.Split(strings.TrimSpace(string(data)), "\n"), "、")
}

func (w *world) main(bare string) string { return w.git(bare, "rev-parse", "main") }

func (w *world) told(part string) *Message {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, m := range w.sent {
		if strings.Contains(m.Title+"\n"+m.Body, part) {
			return &w.sent[i]
		}
	}
	return nil
}

func (w *world) mustTell(part string) *Message {
	w.t.Helper()
	m := w.told(part)
	if m == nil {
		w.t.Fatalf("沒有通知說「%s」：%+v", part, w.sent)
	}
	return m
}

func want(t *testing.T, what, got, expect string) {
	t.Helper()
	if got != expect {
		t.Fatalf("%s：%q，要 %q", what, got, expect)
	}
}

func has(t *testing.T, what, got, part string) {
	t.Helper()
	if !strings.Contains(got, part) {
		t.Fatalf("%s：%q 裡沒有 %q", what, got, part)
	}
}
