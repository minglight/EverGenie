package cmdline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

const usage = "\n結尾：測試\n"

// run 跑一個指令，回結束碼、stdout、stderr。EVERGENIE_AGENT 固定清掉，避免吃到外面的環境。
func run(t *testing.T, cmds map[string]Command, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("EVERGENIE_AGENT", "")
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, nil, IO{Out: &out, Err: &errb}, cmds, usage)
	return code, out.String(), errb.String()
}

func TestHelpPrintsUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		code, out, _ := run(t, nil, args...)
		if code != 0 || out != Help(nil)+usage || !strings.HasPrefix(out, "用法：evergenie") {
			t.Fatalf("%v：%d %q", args, code, out)
		}
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	code, _, errb := run(t, map[string]Command{"a": {Run: func(*Env, []string) error { return nil }}}, "nope", "x", "y")
	if code != 2 || !strings.Contains(errb, "不認得的指令：nope x") || !strings.Contains(errb, usage) {
		t.Fatalf("%d %q", code, errb)
	}
}

// 「指令＋子指令」優先於單一指令：quota check 不會被當成 quota 帶一個參數。
func TestLookupPrefersSubcommand(t *testing.T) {
	var got string
	cmds := map[string]Command{
		"quota":       {Run: func(e *Env, a []string) error { got = "quota" + fmt.Sprint(a); return nil }},
		"quota check": {Run: func(e *Env, a []string) error { got = "check" + fmt.Sprint(a); return nil }},
	}
	if code, _, _ := run(t, cmds, "quota", "check", "acct"); code != 0 || got != "check[acct]" {
		t.Fatalf("%d %s", code, got)
	}
	if code, _, _ := run(t, cmds, "quota", "acct"); code != 0 || got != "quota[acct]" {
		t.Fatalf("%d %s", code, got)
	}
	if fn, rest := Lookup(cmds, nil); fn != nil || rest != nil {
		t.Fatal("沒有參數不該找到指令")
	}
}

func TestExitCodes(t *testing.T) {
	cases := map[string]struct {
		err      error
		code     int
		wantErr  string // stderr 要含的字
		noStderr bool
	}{
		"成功":       {nil, 0, "", true},
		"用法錯誤":     {Usagef("缺少 %s", "編號"), 2, "缺少 編號", false},
		"包著的用法錯誤":  {fmt.Errorf("外層：%w", Usagef("少了旗標")), 2, "少了旗標", false},
		"已回報":      {ErrReported, 1, "", true},
		"自訂結束碼":    {ExitCodeError{Code: 3}, 3, "", true},
		"API 白話錯誤": {&sdk.Error{Code: sdk.ErrorCodeNotFound, Message: "找不到這張單"}, 1, "找不到這張單", false},
		"一般錯誤":     {errors.New("壞了"), 1, "壞了", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			code, out, errb := run(t, map[string]Command{"x": {Run: func(*Env, []string) error { return c.err }}}, "x")
			if code != c.code || out != "" {
				t.Fatalf("%d %q", code, out)
			}
			if c.noStderr && errb != "" {
				t.Fatalf("不該印 stderr：%q", errb)
			}
			if !strings.Contains(errb, c.wantErr) {
				t.Fatalf("stderr %q 要含 %q", errb, c.wantErr)
			}
		})
	}
}

func TestUsageErrorPointsToHelp(t *testing.T) {
	_, _, errb := run(t, map[string]Command{"x": {Run: func(*Env, []string) error { return Usagef("少了編號") }}}, "x")
	if !strings.Contains(errb, "（evergenie help 看用法）") {
		t.Fatal(errb)
	}
}

func TestEnvDefaultsAndBy(t *testing.T) {
	var by string
	var noSocket bool
	var stdin string
	cmd := map[string]Command{"x": {Run: func(e *Env, _ []string) error {
		by, noSocket = e.By, e.NoSocket
		b := make([]byte, 4)
		n, _ := e.In.Read(b)
		stdin = string(b[:n])
		return nil
	}}}
	// 沒有 stdin、沒有 client、沒有 $EVERGENIE_AGENT：身分是 owner(cli)，NoSocket 為真，stdin 讀到空。
	if code, _, _ := run(t, cmd, "x"); code != 0 || by != DefaultBy || !noSocket || stdin != "" {
		t.Fatal(code, by, noSocket, stdin)
	}
	// 有 $EVERGENIE_AGENT 就用它；有給 stdin 就讀得到。
	t.Setenv("EVERGENIE_AGENT", "code")
	code := Run(context.Background(), []string{"x"}, nil, IO{In: strings.NewReader("hi"), Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}, cmd, usage)
	if code != 0 || by != "code" || stdin != "hi" {
		t.Fatal(code, by, stdin)
	}
}

func TestMessage(t *testing.T) {
	e := &Env{Ctx: context.Background()}
	if got := e.Message(&sdk.Error{Message: "白話"}); got != "白話" {
		t.Fatal(got)
	}
	if got := e.Message(errors.New("其他")); got != "其他" {
		t.Fatal(got)
	}
	conn := &url.Error{Op: "Post", URL: "http://x", Err: errors.New("refused")}
	if got := e.Message(conn); got != "連不到 EverGenie，請確認 serve 在跑" {
		t.Fatal(got)
	}
	e.NoSocket = true
	if got := e.Message(conn); !strings.Contains(got, "不知道它的位置") {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := (&Env{Ctx: ctx}).Message(errors.New("x")); got != "已中斷" {
		t.Fatal(got)
	}
}

func TestLinePrintsOneJSONLineWithoutEscapingHTML(t *testing.T) {
	var out bytes.Buffer
	e := &Env{Out: &out}
	if err := e.Line(map[string]string{"a": "<b>"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\"a\":\"<b>\"}\n" {
		t.Fatalf("%q", out.String())
	}
}

func TestSocketPath(t *testing.T) {
	t.Setenv("EVERGENIE_API_SOCKET", "")
	t.Setenv("EVERGENIE_HOME", "")
	if SocketPath() != "" || Dial() != nil {
		t.Fatal("沒有線索時要回空字串與 nil")
	}
	t.Setenv("EVERGENIE_HOME", "/h")
	if SocketPath() != "/h/runtime/sockets/api.sock" || Dial() == nil {
		t.Fatal(SocketPath())
	}
	t.Setenv("EVERGENIE_API_SOCKET", "/s.sock")
	if SocketPath() != "/s.sock" {
		t.Fatal(SocketPath())
	}
}

// DEV-88：$EVERGENIE_API_SOCKET 是標準位置但屬於別的家，又明講了 $EVERGENIE_HOME，就連 $EVERGENIE_HOME 的家；
// 同一個家、非標準位置的 socket、只有 socket 都照 socket。
func TestSocketPathFollowsExplicitHome(t *testing.T) {
	dev, prod := t.TempDir(), t.TempDir()
	devSock := filepath.Join(dev, "runtime", "sockets", "api.sock")
	prodSock := filepath.Join(prod, "runtime", "sockets", "api.sock")

	t.Setenv("EVERGENIE_API_SOCKET", devSock)
	t.Setenv("EVERGENIE_HOME", prod)
	if got := SocketPath(); got != prodSock {
		t.Fatalf("socket 屬於別的家，要照 EVERGENIE_HOME：%q", got)
	}
	if home, other := OtherHome(); !other || home != filepath.Clean(prod) {
		t.Fatalf("要認出是別的家：%q %v", home, other)
	}

	t.Setenv("EVERGENIE_HOME", dev)
	if got := SocketPath(); got != devSock {
		t.Fatalf("同一個家照 socket：%q", got)
	}
	if _, other := OtherHome(); other {
		t.Fatal("同一個家不是別的家")
	}

	t.Setenv("EVERGENIE_API_SOCKET", "/s.sock")
	t.Setenv("EVERGENIE_HOME", prod)
	if got := SocketPath(); got != "/s.sock" {
		t.Fatalf("非標準位置的 socket 不猜：%q", got)
	}

	t.Setenv("EVERGENIE_HOME", "")
	t.Setenv("EVERGENIE_API_SOCKET", devSock)
	if got := SocketPath(); got != devSock {
		t.Fatalf("只有 socket：%q", got)
	}
}

func TestMerge(t *testing.T) {
	noop := func(*Env, []string) error { return nil }
	all, err := Merge(map[string]Command{"a": {Run: noop}}, nil, map[string]Command{"b": {Run: noop}})
	if err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}
	if _, err := Merge(map[string]Command{"a": {Run: noop}}, map[string]Command{"a": {Run: noop}}); err == nil || !strings.Contains(err.Error(), `"a"`) {
		t.Fatal(err)
	}
	if _, err := Merge(map[string]Command{"": {Run: noop}}); err == nil {
		t.Fatal("空名稱要回錯")
	}
	if _, err := Merge(map[string]Command{"a x": {Run: noop, Usage: "a x"}}, map[string]Command{"a y": {Run: noop, Usage: "a y"}}); err == nil || !strings.Contains(err.Error(), "用法寫了兩份") {
		t.Fatalf("同一個頂層指令兩份用法要回錯：%v", err)
	}
}

// help 從指令表組出來：開頭的通用說明、依 Group 的固定順序分段（空的段不印）、段內依名稱排序；多行用法後面幾行縮排；
// 沒寫用法的頂層指令自動列「名稱 子指令|子指令」。
func TestHelpFromCommands(t *testing.T) {
	noop := func(*Env, []string) error { return nil }
	got := Help(map[string]Command{
		"tasks add":  {Run: noop, Usage: "tasks add|list   任務單", Group: GroupWork},
		"tasks list": {Run: noop},
		"doctor":     {Run: noop, Usage: "doctor   健康檢查\n第二行", Group: GroupSystem},
		"say":        {Run: noop, Usage: "say <職位> <內容>", Group: GroupAgents},
		"zzz b":      {Run: noop},
		"zzz a":      {Run: noop},
	})
	want := helpHeader + "\n任務、提醒與通知\n  tasks add|list   任務單\n" +
		"\n秘書與對話\n  say <職位> <內容>\n" +
		"\n這台電腦與家\n  doctor   健康檢查\n" + usageIndent + "第二行\n" +
		"\n其他\n  zzz a|b\n"
	if got != want {
		t.Fatalf("help 不對：\n%s\n---\n%s", got, want)
	}
}

// DEV-145：第 2 版的家，API socket 在狀態資料夾；$EVERGENIE_API_SOCKET 指到它也算同一個家。
func TestSocketPathFollowsLayoutV2(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte("[layout]\nversion = 2\nstate = \""+state+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(state, "runtime", "sockets", "api.sock")
	t.Setenv("EVERGENIE_API_SOCKET", "")
	t.Setenv("EVERGENIE_HOME", home)
	if got := SocketPath(); got != sock {
		t.Fatalf("第 2 版要用狀態資料夾的 socket：%q", got)
	}
	t.Setenv("EVERGENIE_API_SOCKET", sock)
	if got := SocketPath(); got != sock {
		t.Fatalf("同一個家照 socket：%q", got)
	}
	if _, other := OtherHome(); other {
		t.Fatal("狀態資料夾的 socket 屬於同一個家")
	}
	other := t.TempDir()
	t.Setenv("EVERGENIE_API_SOCKET", filepath.Join(other, "runtime", "sockets", "api.sock"))
	if got := SocketPath(); got != sock {
		t.Fatalf("socket 屬於別的家，要照 EVERGENIE_HOME：%q", got)
	}
}

// 搬家前就開著的 session 帶著第 1 版的 socket：家已是第 2 版就改連狀態資料夾的 socket（DEV-145）。
func TestSocketPathOldV1SocketAfterRelayout(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte("schema = 2\n[layout]\nversion = 2\nstate = \""+state+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(home, "runtime", "sockets", "api.sock")
	want := filepath.Join(state, "runtime", "sockets", "api.sock")
	for _, envHome := range []string{home, ""} {
		t.Setenv("EVERGENIE_HOME", envHome)
		t.Setenv("EVERGENIE_API_SOCKET", old)
		if got := SocketPath(); got != want {
			t.Fatalf("EVERGENIE_HOME=%q：舊 socket 要換成第 2 版的位置：%q", envHome, got)
		}
	}
	v1 := t.TempDir()
	v1sock := filepath.Join(v1, "runtime", "sockets", "api.sock")
	t.Setenv("EVERGENIE_HOME", v1)
	t.Setenv("EVERGENIE_API_SOCKET", v1sock)
	if got := SocketPath(); got != v1sock {
		t.Fatalf("第 1 版照原本的 socket：%q", got)
	}
}

// kidHomeTOML 是測試用、讀得進來的最小一個家（孩子的家）。
const kidHomeTOML = `[user]
name = "小孩"
timezone = "Asia/Taipei"
[slots]
default = "life"
[slots.life]
label = "日常"
remind = "08:30"
check = "18:00"
[accounts]
default = "main"
[accounts.main]
engine = "test-engine"
[web]
port = 8850
`

// DEV-182：家長的家的秘書對孩子的家下指令時算家長（owner(cli)）；孩子家自己的秘書、沒列的家的秘書照舊是秘書身分。
func TestParentDelegateOnlyForListedManagerHome(t *testing.T) {
	parent, parentState, kid, stranger := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "home.toml"), []byte("[layout]\nversion = 2\nstate = \""+parentState+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kid, "home.toml"), []byte(kidHomeTOML+"\n[parental]\nlocked = true\nmanager_homes = [\""+parent+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	parentSock := filepath.Join(parentState, "runtime", "sockets", "api.sock")
	var seen string
	cmds := map[string]Command{"who": {Run: func(e *Env, _ []string) error { seen = e.By; return nil }}}
	who := func(agent, sock, home string) string {
		t.Helper()
		t.Setenv("EVERGENIE_API_SOCKET", sock)
		t.Setenv("EVERGENIE_HOME", home)
		t.Setenv("EVERGENIE_AGENT", agent)
		seen = ""
		if code := Run(context.Background(), []string{"who"}, nil, IO{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}, cmds, usage); code != 0 {
			t.Fatalf("結束碼 %d", code)
		}
		return seen
	}
	if got := who("life", parentSock, kid); got != DefaultBy {
		t.Fatalf("家長家的秘書對孩子的家要算家長：%q", got)
	}
	if !ParentDelegate() {
		t.Fatal("ParentDelegate 要認得")
	}
	if got := who("science", filepath.Join(kid, "runtime", "sockets", "api.sock"), kid); got != "science" {
		t.Fatalf("孩子家自己的秘書不能算家長：%q", got)
	}
	if got := who("life", filepath.Join(stranger, "runtime", "sockets", "api.sock"), kid); got != "life" {
		t.Fatalf("沒列的家的秘書照舊是秘書：%q", got)
	}
	if got := who("life", parentSock, parent); got != "life" {
		t.Fatalf("在自己的家照舊是秘書：%q", got)
	}
}

// DEV-182：manager_agents 寫了，家長家只有列的職位算家長，其他職位照舊是秘書。
func TestParentDelegateOnlyListedManagerAgents(t *testing.T) {
	parent, parentState, kid := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "home.toml"), []byte("[layout]\nversion = 2\nstate = \""+parentState+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kid, "home.toml"), []byte(kidHomeTOML+"\n[parental]\nlocked = true\nmanager_homes = [\""+parent+"\"]\nmanager_agents = [\"life\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVERGENIE_API_SOCKET", filepath.Join(parentState, "runtime", "sockets", "api.sock"))
	t.Setenv("EVERGENIE_HOME", kid)
	t.Setenv("EVERGENIE_AGENT", "life")
	if !ParentDelegate() {
		t.Fatal("列的職位要算家長")
	}
	t.Setenv("EVERGENIE_AGENT", "art")
	if ParentDelegate() {
		t.Fatal("沒列的職位不算家長")
	}
}

// DEV-182（CLI-5）：家長鎖上的對話（EVERGENIE_PARENTAL_LOCKED=1）連到別的家一律回錯、不跑指令，也不算家長；
// 自己的家照常，沒有職位也不當主人。
func TestParentalLockedSessionStaysHome(t *testing.T) {
	parent, parentState, kid := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "home.toml"), []byte("[layout]\nversion = 2\nstate = \""+parentState+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kid, "home.toml"), []byte(kidHomeTOML+"\n[parental]\nlocked = true\nmanager_homes = [\""+parent+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ran, seen := false, ""
	cmds := map[string]Command{"who": {Run: func(e *Env, _ []string) error { ran, seen = true, e.By; return nil }}}
	run := func(agent, sock, home string) (int, string) {
		t.Helper()
		t.Setenv("EVERGENIE_API_SOCKET", sock)
		t.Setenv("EVERGENIE_HOME", home)
		t.Setenv("EVERGENIE_AGENT", agent)
		ran, seen = false, ""
		var errOut bytes.Buffer
		code := Run(context.Background(), []string{"who"}, nil, IO{Out: &bytes.Buffer{}, Err: &errOut}, cmds, usage)
		return code, errOut.String()
	}
	t.Setenv("EVERGENIE_PARENTAL_LOCKED", "1")
	// 孩子家鎖上的秘書想連家長的家（--home 會變成 EVERGENIE_HOME）。
	if code, msg := run("science", filepath.Join(kid, "runtime", "sockets", "api.sock"), parent); code != 1 || ran || msg != ParentalLockedOtherHome+"\n" {
		t.Fatalf("鎖上的對話不能連別的家：%d %v %q", code, ran, msg)
	}
	// 就算環境看起來像家長家的秘書，鎖上的對話也不算家長、不能連別的家。
	if code, _ := run("life", filepath.Join(parentState, "runtime", "sockets", "api.sock"), kid); code != 1 || ran || ParentDelegate() {
		t.Fatalf("鎖上的對話不算家長：%d %v", code, ran)
	}
	kidSock := filepath.Join(kid, "runtime", "sockets", "api.sock")
	if code, _ := run("science", kidSock, kid); code != 0 || seen != "science" {
		t.Fatalf("自己的家照常：%d %q", code, seen)
	}
	if code, _ := run("", kidSock, kid); code != 0 || seen == DefaultBy || seen == "" {
		t.Fatalf("鎖上的對話沒有職位也不當主人：%d %q", code, seen)
	}
}

// 家長鎖上的對話用讀檔旗標（--file、--body-file…）只能讀家裡的檔或 `-`：家外面、家的 settings／密鑰／暫存、
// 指到外面的連結、`~` 開頭（家目錄在家外面）都擋；沒鎖照常（DEV-182 第二輪 H-A）。
func TestCheckLocalFileParentalLocked(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	extra := "[secrets]\nfile = \"vault/keys.toml\"\n[accounts.main.engine_config]\nenv_file = \"" + filepath.Join(home, "personas", "env.sh") + "\"\n"
	if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte(kidHomeTOML+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	mk := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	secret := mk(filepath.Join(outside, "id_rsa"))
	note := mk(filepath.Join(home, "vault", "notes", "a.md"))
	pkgData := mk(filepath.Join(home, "packages", "mine", "x", "README.md"))
	settings := mk(filepath.Join(home, "settings", "accounts.toml"))
	runtime := mk(filepath.Join(home, "runtime", "logs", "core.log"))
	settingsBak := mk(filepath.Join(home, "settings.bak-20261222-x", "trust.toml"))
	secretsBak := mk(filepath.Join(home, "secrets.bak-20261222-x", "push.toml"))
	homeBak := mk(filepath.Join(home, "home.toml.bak-20261222-x"))
	topNote := mk(filepath.Join(home, "notes", "a.md"))
	keys := mk(filepath.Join(home, "vault", "keys.toml"))
	envFile := mk(filepath.Join(home, "personas", "env.sh"))
	hard := filepath.Join(home, "vault", "notes", "copy.txt")
	if err := os.Link(keys, hard); err != nil {
		t.Fatal(err)
	}
	named := []string{}
	for _, f := range []string{"vault/.env", "vault/.env.local", "vault/a.KEY", "media/b.pem", "packages/c.p12", "vault/old.bak-20261222-x/a.md", "vault/notes/id_rsa"} {
		named = append(named, mk(filepath.Join(home, filepath.FromSlash(f))))
	}
	link := filepath.Join(home, "vault", "notes", "link")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", outside)
	t.Setenv("EVERGENIE_HOME", home)
	t.Chdir(home)
	t.Setenv("EVERGENIE_PARENTAL_LOCKED", "")
	if err := CheckLocalFile(secret); err != nil {
		t.Fatalf("沒鎖照常：%v", err)
	}
	t.Setenv("EVERGENIE_PARENTAL_LOCKED", "1")
	for _, ok := range []string{"-", note, pkgData, "vault/notes/a.md", "./vault/notes/../notes/a.md"} {
		if err := CheckLocalFile(ok); err != nil {
			t.Errorf("%s 要放行：%v", ok, err)
		}
	}
	for _, bad := range append([]string{secret, settings, runtime, settingsBak, secretsBak, homeBak, filepath.Join(home, "home.toml"), topNote, keys, envFile, link, "~/id_rsa", "~", "~/", "~someone/id_rsa", "../" + filepath.Base(outside) + "/id_rsa", filepath.Join(home, "vault", "nope.md"), filepath.Join(home, "vault", "KEYS.toml"), hard}, named...) {
		if err := CheckLocalFile(bad); err == nil || !strings.Contains(err.Error(), "家長鎖") {
			t.Errorf("%s 要擋，是 %v", bad, err)
		}
	}
	t.Setenv("EVERGENIE_HOME", "")
	if err := CheckLocalFile(note); err == nil {
		t.Error("不知道是哪個家要擋")
	}
}

// 指令讀本機檔（os.ReadFile）之前都要先過 CheckLocalFile：掃 internal/ 與 cmd/ 裡處理指令的檔，新加的讀檔旗標漏了就會失敗。
func TestLocalFileFlagsAreChecked(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	// 讀的不是使用者給的路徑（套件自己的說明檔、救援指令讀程式自己的設定）。
	skip := map[string]bool{"internal/feature/packages/pkg/docs.go": true, "cmd/evergenie/rescuecmd.go": true}
	checked := 0
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			src := string(data)
			if skip[filepath.ToSlash(rel)] || !strings.Contains(src, "*cmdline.Env") {
				return nil
			}
			lines := strings.Split(src, "\n")
			for i, line := range lines {
				if !strings.Contains(line, "os.ReadFile(") {
					continue
				}
				checked++
				if !strings.Contains(strings.Join(lines[max(0, i-4):i+1], "\n"), "CheckLocalFile(") {
					t.Errorf("%s:%d 讀本機檔前要先呼叫 cmdline.CheckLocalFile（家長鎖，CLI-5）", rel, i+1)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 9 {
		t.Fatalf("只掃到 %d 個讀檔的地方，掃描的路徑可能錯了", checked)
	}
}
