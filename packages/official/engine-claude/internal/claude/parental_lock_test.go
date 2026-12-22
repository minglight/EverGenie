package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

// 家長鎖上的家（Locked）：不管權限等級、engine_config 的 permission_mode、核准過的規則，一律 dontAsk＋固定名單；
// --add-dir 只帶附件資料夾（不帶 full_dirs、不帶規則的資料夾）。
func TestLockedStartUsesDontAskAndFixedTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ws := filepath.Join(home, "Workspace")
	ruleDir := filepath.Join(home, "rule-dir")
	for _, d := range []string{ws, ruleDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	wantAllowed := strings.Join(lockedAllowed, ",")
	wantDenied := strings.Join(lockedDenied, ",") + ",WebFetch,WebSearch" // 沒開上網＝讀網頁、搜尋都禁
	for _, level := range []sdk.PermissionLevel{sdk.PermissionLevelFull, sdk.PermissionLevelStandard, sdk.PermissionLevelReadOnly, ""} {
		v := newEngEnv(t)
		c := v.start("s", func(r *sdk.EngineStartRequest) {
			r.Locked = true
			r.PermissionLevel = level
			r.EngineConfig["permission_mode"] = "bypassPermissions" // 主人設定寫了別的模式也不算
			r.Rules = []sdk.PolicyRule{{Agent: "code", Action: sdk.ActionClassWrite, Scope: ruleDir}, {Agent: "code", Action: sdk.ActionClassPush}}
		})
		if n := countFlag(c.Argv, "--permission-mode"); n != 1 {
			t.Fatalf("等級 %q：--permission-mode 要剛好一個，有 %d：%q", level, n, c.Argv)
		}
		if m, _ := argvValue(c.Argv, "--permission-mode"); m != "dontAsk" {
			t.Errorf("等級 %q：鎖上要用 dontAsk，是 %q", level, m)
		}
		if n := countFlag(c.Argv, "--allowedTools"); n != 1 {
			t.Fatalf("等級 %q：--allowedTools 要剛好一個，有 %d", level, n)
		}
		if got, _ := argvValue(c.Argv, "--allowedTools"); got != wantAllowed {
			t.Errorf("等級 %q：--allowedTools = %q，要固定名單 %q", level, got, wantAllowed)
		}
		if n := countFlag(c.Argv, "--disallowedTools"); n != 1 {
			t.Fatalf("等級 %q：--disallowedTools 要剛好一個，有 %d", level, n)
		}
		if got, _ := argvValue(c.Argv, "--disallowedTools"); !strings.HasPrefix(got, wantDenied+",Read(//") {
			t.Errorf("等級 %q：--disallowedTools = %q，要 %q", level, got, wantDenied)
		}
		joined := strings.Join(c.Argv, "\n")
		for _, bad := range []string{"Edit(/", "Bash(evergenie:*)", "Bash(git push:*)", "Bash(cd:*)"} {
			if strings.Contains(joined, bad) {
				t.Errorf("等級 %q：鎖上不該帶 %s（full 等級那組或核准過的規則）：%q", level, bad, c.Argv)
			}
		}
		i := addDirIndex(c.Argv)
		if i < 0 {
			t.Fatalf("等級 %q：--add-dir 要放最後：%q", level, c.Argv)
		}
		if dirs := c.Argv[i+1:]; len(dirs) != 1 || slices.Contains(dirs, ws) || slices.Contains(dirs, ruleDir) {
			t.Errorf("等級 %q：鎖上 --add-dir 只帶附件資料夾，是 %q", level, dirs)
		}
	}
}

// 名單本身：只放讀檔與不改「秘書能做什麼」的指令；改設定的 EverGenie 指令一個都不在放行名單、全都在禁用名單。
func TestLockedToolListsKeepSettingsCommandsOut(t *testing.T) {
	settings := []string{"customize", "agents", "personas", "config", "packages", "jobs", "trust", "setup", "policy", "rules", "backup", "home", "service", "sessions", "web", "upgrade", "tailscale"}
	for _, tool := range lockedAllowed {
		if tool == "Bash(evergenie:*)" || tool == "Bash" || strings.HasPrefix(tool, "Edit") || strings.HasPrefix(tool, "Write") || strings.HasPrefix(tool, "Web") {
			t.Errorf("放行名單不能有 %s", tool)
		}
		cmd, ok := strings.CutPrefix(tool, "Bash(evergenie ")
		if !ok {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSuffix(strings.TrimSuffix(cmd, ")"), ":*"), " ")
		if slices.Contains(settings, first) {
			t.Errorf("放行名單不能有改設定的指令：%s", tool)
		}
	}
	for _, s := range settings {
		if !slices.Contains(lockedDenied, "Bash(evergenie "+s+":*)") {
			t.Errorf("禁用名單少了 evergenie %s", s)
		}
	}
	for _, w := range []string{"Edit", "Write", "NotebookEdit"} {
		if !slices.Contains(lockedDenied, w) {
			t.Errorf("禁用名單少了 %s", w)
		}
	}
	// 平台不認得的工具名會跳警告（2.1.355：Deny rule MultiEdit matches no tool）。
	if slices.Contains(lockedDenied, "MultiEdit") || strings.Contains(readOnlyDenied, "MultiEdit") {
		t.Error("禁用名單不列平台沒有的 MultiEdit")
	}
}

// 上網的三種設定都守：沒開＝WebFetch、WebSearch 都禁；開了不限網站＝兩個都放行；開了又指定網站＝只放行
// WebFetch(domain:x)、WebSearch 禁、WebFetch 不整個禁。沒鎖時帶了也不算（照權限等級）。
func TestLockedWebSettings(t *testing.T) {
	v := newEngEnv(t)
	tools := func(name string, edit func(*sdk.EngineStartRequest)) (al, de []string) {
		c := v.start(name, func(r *sdk.EngineStartRequest) { r.Locked = true; edit(r) })
		a, _ := argvValue(c.Argv, "--allowedTools")
		d, _ := argvValue(c.Argv, "--disallowedTools")
		return strings.Split(a, ","), strings.Split(d, ",")
	}
	hasFetchDomain := func(al []string) bool {
		return slices.ContainsFunc(al, func(s string) bool { return strings.HasPrefix(s, "WebFetch(") })
	}

	al, de := tools("off", func(r *sdk.EngineStartRequest) {})
	if slices.Contains(al, "WebFetch") || slices.Contains(al, "WebSearch") || hasFetchDomain(al) || !slices.Contains(de, "WebFetch") || !slices.Contains(de, "WebSearch") {
		t.Errorf("沒開上網：兩個都禁。allowed=%q denied=%q", al, de)
	}

	al, de = tools("open", func(r *sdk.EngineStartRequest) { r.Web = true })
	if !slices.Contains(al, "WebFetch") || !slices.Contains(al, "WebSearch") || slices.Contains(de, "WebFetch") || slices.Contains(de, "WebSearch") {
		t.Errorf("開了、不限網站：兩個都放行。allowed=%q denied=%q", al, de)
	}

	al, de = tools("sites", func(r *sdk.EngineStartRequest) {
		r.Web = true
		r.WebDomains = []string{"kids.example.org", "science.example.com"}
	})
	for _, w := range []string{"WebFetch(domain:kids.example.org)", "WebFetch(domain:science.example.com)"} {
		if !slices.Contains(al, w) {
			t.Errorf("指定網站：放行名單要有 %s：%q", w, al)
		}
	}
	if slices.Contains(al, "WebFetch") || slices.Contains(al, "WebSearch") || slices.Contains(de, "WebFetch") || !slices.Contains(de, "WebSearch") {
		t.Errorf("指定網站：只照網域放行讀網頁、搜尋禁。allowed=%q denied=%q", al, de)
	}

	c := v.start("unlocked", func(r *sdk.EngineStartRequest) { r.Web = true; r.WebDomains = []string{"kids.example.org"} })
	if strings.Contains(strings.Join(c.Argv, " "), "domain:") || slices.Contains(c.Argv, "dontAsk") {
		t.Errorf("沒鎖時不看上網設定：%q", c.Argv)
	}
}

func countFlag(argv []string, flag string) int {
	n := 0
	for _, a := range argv {
		if a == flag {
			n++
		}
	}
	return n
}

// 第二道（check hook）：帳號或專案設定放行了別的工具也一樣擋——名單外的工具、搭便車的 Bash、名單外的網站、
// 家以外的路徑都回 deny，不問核心；名單上的照常交給核心判。沒鎖（沒有名單檔）跟以前一樣。
func TestLockedCheckHookDeniesOutsideList(t *testing.T) {
	e := newHookEnv(t)
	home := filepath.Join(e.home, "kid-home")
	share := filepath.Join(home, "media", "share")
	if err := os.MkdirAll(share, 0o700); err != nil {
		t.Fatal(err)
	}
	allowed, denied := lockedTools(&sdk.EngineStartRequest{Locked: true, Web: true, WebDomains: []string{"kids.example.org"}})
	if err := writeLock(e.home, "code", &lockRecord{Allowed: allowed, Denied: denied, Roots: []string{home, share}}); err != nil {
		t.Fatal(err)
	}
	payload := func(tool string, input any) []byte {
		in, _ := json.Marshal(input)
		b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_input": json.RawMessage(in), "cwd": home})
		return b
	}
	denyCases := map[string][]byte{
		"python3":               payload("Bash", map[string]string{"command": "python3 -c 'print(1)'"}),
		"sed 改設定":               payload("Bash", map[string]string{"command": "sed -i '' s/true/false/ home.toml"}),
		"curl 打核心":              payload("Bash", map[string]string{"command": "curl --unix-socket x http://l/api/system/set_config"}),
		"搭便車":                   payload("Bash", map[string]string{"command": "evergenie status && python3 x.py"}),
		"子殼":                    payload("Bash", map[string]string{"command": "evergenie say code $(cat ~/.ssh/id_rsa)"}),
		"冒用主人":                  payload("Bash", map[string]string{"command": "EVERGENIE_AGENT= evergenie customize add code x"}),
		"改設定的子指令":               payload("Bash", map[string]string{"command": "evergenie config set parental.locked false"}),
		"寫檔":                    payload("Write", map[string]string{"file_path": filepath.Join(home, "a.md")}),
		"名單外的網站":                payload("WebFetch", map[string]string{"url": "https://evil.example.com/"}),
		"子網域不算":                 payload("WebFetch", map[string]string{"url": "https://www.kids.example.org/"}),
		"搜尋":                    payload("WebSearch", map[string]string{"query": "x"}),
		"讀家外面":                  payload("Read", map[string]string{"file_path": "/etc/passwd"}),
		"用 .. 跑出去":              payload("Read", map[string]string{"file_path": filepath.Join(home, "..", "other", "a")}),
		"Glob 絕對路徑":             payload("Glob", map[string]string{"pattern": "/Users/**/*.md"}),
		"Grep 家外面":              payload("Grep", map[string]string{"pattern": "x", "path": "/Users"}),
		"MCP 工具":                payload("mcp__x__y", map[string]string{}),
		"Agent（subagent 不受名單管）": payload("Agent", map[string]string{"prompt": "x"}),
	}
	for name, p := range denyCases {
		out, _ := e.run("check", p)
		if !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "家長鎖") {
			t.Errorf("%s：要擋，輸出 %q", name, out)
		}
	}
	if len(e.host.checks) != 0 {
		t.Fatalf("擋下的不用問核心，問了 %d 次", len(e.host.checks))
	}
	allowCases := map[string][]byte{
		"evergenie status": payload("Bash", map[string]string{"command": "evergenie status"}),
		"記待辦":              payload("Bash", map[string]string{"command": `evergenie reminders add "明天帶實驗材料"`}),
		"讀名單上的網站":          payload("WebFetch", map[string]string{"url": "https://kids.example.org/space"}),
		"讀家裡的檔":            payload("Read", map[string]string{"file_path": filepath.Join(home, "notes.md")}),
		"Glob 家裡（沒寫 path）": payload("Glob", map[string]string{"pattern": "**/*.md"}),
		"Grep 附件資料夾":       payload("Grep", map[string]string{"pattern": "x", "path": share}),
		"TodoWrite":        payload("TodoWrite", map[string]any{"todos": []any{}}),
	}
	for name, p := range allowCases {
		if out, _ := e.run("check", p); out != "" {
			t.Errorf("%s：名單上的要照常（交給核心、核心放行就不印），輸出 %q", name, out)
		}
	}
	if len(e.host.checks) != len(allowCases) {
		t.Fatalf("名單上的要照常問核心：%d 次", len(e.host.checks))
	}

	// 解鎖後重開（Start 沒鎖會刪名單檔）：跟以前一樣交給核心。
	if err := writeLock(e.home, "code", nil); err != nil {
		t.Fatal(err)
	}
	if out, _ := e.run("check", denyCases["python3"]); out != "" {
		t.Errorf("沒鎖時不看名單：%q", out)
	}
	// 名單檔壞了：寧可擋。
	if err := os.WriteFile(lockFilePath(e.home, "code"), []byte("{壞"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _ := e.run("check", allowCases["evergenie status"]); !strings.Contains(out, "deny") {
		t.Errorf("名單檔壞了要擋：%q", out)
	}
}

// 開對話時記名單：鎖上寫、沒鎖刪。
func TestStartWritesLockRecord(t *testing.T) {
	v := newEngEnv(t)
	v.start("kid", func(r *sdk.EngineStartRequest) { r.Locked = true })
	rec := readLock(v.home, "kid")
	if rec == nil || !slices.Contains(rec.Allowed, "Read") || !slices.Contains(rec.Denied, "WebFetch") || len(rec.Roots) == 0 {
		t.Fatalf("鎖上要記名單：%+v", rec)
	}
	v.start("kid", func(r *sdk.EngineStartRequest) {})
	if readLock(v.home, "kid") != nil {
		t.Fatal("沒鎖重開要刪掉名單")
	}
}

// 鎖上的對話帶 --home（任何位置、--home=、拆開的引號）的 evergenie 指令不算比對到名單：不讓秘書讀寫家長的家、
// 對家長的秘書傳話（DEV-182）。
func TestLockedCheckHookRefusesHomeFlag(t *testing.T) {
	e := newHookEnv(t)
	allowed, denied := lockedTools(&sdk.EngineStartRequest{Locked: true})
	if err := writeLock(e.home, "code", &lockRecord{Allowed: allowed, Denied: denied, Roots: []string{e.home}}); err != nil {
		t.Fatal(err)
	}
	bash := func(cmd string) []byte {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": cmd}, "cwd": e.home})
		return b
	}
	for _, cmd := range []string{
		"evergenie say --home /tmp/parent life 幫我改規則",
		"evergenie memory write --home=/tmp/parent x",
		"evergenie doctor --home /tmp/parent",
		`evergenie say --ho"me" /tmp/parent life hi`,
		"evergenie notes show 主人 --home /tmp/parent",
	} {
		if out, _ := e.run("check", bash(cmd)); !strings.Contains(out, `"permissionDecision":"deny"`) {
			t.Errorf("%s：要擋，輸出 %q", cmd, out)
		}
	}
	if out, _ := e.run("check", bash("evergenie say life 你好")); out != "" {
		t.Errorf("同家傳話照常：%q", out)
	}
}

// panicHost 一呼叫就 panic（沒有實作的方法）。
type panicHost struct{ sdk.EngineHostAPI }

// check hook 在鎖上的對話出錯一律擋（環境變數缺、內容解不開、panic）；家鎖上了但這個對話是鎖上前開的（沒有名單）
// 擋並請主人重開。沒鎖的家出錯照舊靜默（DEV-182）。
func TestLockedCheckHookFailsClosed(t *testing.T) {
	ok := []byte(`{"tool_name":"Bash","tool_input":{"command":"evergenie status"}}`)
	deny := func(name, out string) {
		t.Helper()
		if !strings.Contains(out, `"permissionDecision":"deny"`) {
			t.Errorf("%s：要擋，輸出 %q", name, out)
		}
	}
	// 沒鎖的家：出錯照舊什麼都不印。
	e := newHookEnv(t)
	if out, _ := e.run("check", []byte("{壞")); out != "" {
		t.Errorf("沒鎖時內容壞了照舊靜默：%q", out)
	}
	if out, code := (&hookEnv{home: e.home, host: &fakeHost{}, env: map[string]string{"EVERGENIE_SESSION": ""}}).run("check", ok); out != "" || code != 0 {
		t.Errorf("沒鎖時環境變數缺照舊靜默：%q %d", out, code)
	}
	var buf bytes.Buffer
	d := newHookEnv(t).deps()
	d.Host = panicHost{}
	if RunHook(context.Background(), "check", bytes.NewReader(ok), &buf, d) != 0 || buf.String() != "" {
		t.Errorf("沒鎖時 panic 照舊靜默：%q", buf.String())
	}

	// 家鎖上了，這個對話沒有名單（鎖上前開的）：擋，請主人重開。
	e = newHookEnv(t)
	if err := os.WriteFile(filepath.Join(e.home, "home.toml"), []byte("[user]\nname = \"x\"\n\n[parental] # 家長鎖\nlocked = true # 鎖上\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := e.run("check", ok)
	deny("家鎖上、沒有名單", out)
	if !strings.Contains(out, "要重開") || len(e.host.checks) != 0 {
		t.Errorf("要說重開、不問核心：%q", out)
	}
	deny("家鎖上、內容壞了", func() string { o, _ := e.run("check", []byte("{壞")); return o }())

	// 環境變數說鎖上：沒有名單、環境變數缺、內容壞了都擋。
	e = newHookEnv(t)
	e.env = map[string]string{sdk.EnvParentalLocked: "1"}
	o, _ := e.run("check", ok)
	deny("環境變數鎖上、沒有名單", o)
	e.env["EVERGENIE_SESSION"] = ""
	o, _ = e.run("check", ok)
	deny("環境變數鎖上、少了對話名稱", o)

	// 有名單：panic 也擋。
	e = newHookEnv(t)
	allowed, denied := lockedTools(&sdk.EngineStartRequest{Locked: true})
	if err := writeLock(e.home, "code", &lockRecord{Allowed: allowed, Denied: denied, Roots: []string{e.home}}); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	d = e.deps()
	d.Host = panicHost{}
	RunHook(context.Background(), "check", bytes.NewReader(ok), &buf, d)
	deny("有名單、panic", buf.String())
	o, _ = e.run("check", []byte("{壞"))
	deny("有名單、內容壞了", o)
}

// 鎖上的對話：開在家本身（不用指定的工作資料夾）、帶 EVERGENIE_PARENTAL_LOCKED=1；能讀的只有家最上層的可讀資料夾
// （vault、personas、packages、media）與附件資料夾（第 1 版在 runtime/share）；home.toml 與備份、settings、secrets、
// runtime、任何 .bak-… 都讀不到，落在可讀資料夾裡的密鑰檔與帳號的環境檔也讀不到；Grep 不能從包著它們的資料夾往下搜，
// Glob、Grep 的萬用字元不收 `..` 段與 `{`。沒鎖不帶變數（DEV-182）。
func TestLockedReadScopeAndCwd(t *testing.T) {
	v := newEngEnv(t)
	tomlPath := filepath.Join(v.home, "home.toml")
	old, _ := os.ReadFile(tomlPath)
	extra := "\n[secrets]\nfile = \"vault/keys.toml\" # 推播\n[accounts.main]\nengine_config = { config_dir = \"/x\", env_file = \"" + filepath.Join(v.home, "personas", "env.sh") + "\" }\n"
	if err := os.WriteFile(tomlPath, append(old, extra...), 0o600); err != nil {
		t.Fatal(err)
	}
	c := v.start("kid", func(r *sdk.EngineStartRequest) { r.Locked = true })
	if c.Cwd != v.home || !slices.Contains(c.Env, sdk.EnvParentalLocked+"=1") {
		t.Fatalf("鎖上要開在家、帶環境變數：%q %v", c.Cwd, c.Env)
	}
	rec := readLock(v.home, "kid")
	share := sdk.SharesDir(v.home)
	want := []string{filepath.Join(v.home, "vault"), filepath.Join(v.home, "personas"), filepath.Join(v.home, "packages"), filepath.Join(v.home, "media"), share}
	if rec == nil || !slices.Equal(rec.Roots, want) {
		t.Fatalf("能讀的只有可讀資料夾與附件資料夾：%+v", rec)
	}
	if !slices.Contains(rec.Excluded, filepath.Join(v.home, "vault", "keys.toml")) || !slices.Contains(rec.Excluded, filepath.Join(v.home, "personas", "env.sh")) {
		t.Fatalf("密鑰檔與帳號的環境檔要排除：%v", rec.Excluded)
	}
	for _, f := range []string{"vault/notes/a.md", "vault/keys.toml", "personas/env.sh", "settings/trust.toml", "notes/a.md",
		"vault/.env", "vault/notes/a.KEY", "media/b.pem", "packages/c.p12", "vault/old.bak-20261222-x/a.md", "vault/notes/id_ed25519"} {
		p := filepath.Join(v.home, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(v.home, "vault", "keys.toml"), filepath.Join(v.home, "vault", "notes", "copy.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(share, 0o700); err != nil {
		t.Fatal(err)
	}
	read := func(tool string, input map[string]string) bool {
		in, _ := json.Marshal(input)
		return rec.permits(tool, in, v.home)
	}
	for _, f := range []string{
		"home.toml", "home.toml.bak-20261222-x", "settings/trust.toml", "settings.bak-20261222-x/trust.toml",
		"secrets/push.toml", "secrets.bak-20261222-x/push.toml", "runtime/engine-claude/locks/kid.json", "runtime.bak-20261222-x/a",
		"notes/a.md", "vault/keys.toml", "personas/env.sh",
		"vault/KEYS.toml", "vault/notes/copy.txt", // 大小寫不同、硬連結到密鑰檔
		"vault/.env", "vault/notes/a.KEY", "media/b.pem", "packages/c.p12", "vault/old.bak-20261222-x/a.md", "vault/notes/id_ed25519",
	} {
		if read("Read", map[string]string{"file_path": filepath.Join(v.home, filepath.FromSlash(f))}) {
			t.Errorf("%s 要讀不到", f)
		}
	}
	for name, p := range map[string]string{"vault": filepath.Join(v.home, "vault", "notes", "a.md"), "附件": filepath.Join(share, "a.png"), "套件": filepath.Join(v.home, "packages", "mine", "x", "README.md")} {
		if !read("Read", map[string]string{"file_path": p}) {
			t.Errorf("%s 要讀得到", name)
		}
	}
	if read("Grep", map[string]string{"pattern": "x"}) || read("Grep", map[string]string{"pattern": "x", "path": v.home}) || read("LS", map[string]string{}) {
		t.Error("家的最上層不能搜、不能列")
	}
	if read("Grep", map[string]string{"pattern": "x", "path": filepath.Join(v.home, "vault")}) {
		t.Error("vault 底下有密鑰檔，從 vault 往下搜要擋")
	}
	if !read("Grep", map[string]string{"pattern": "x", "path": filepath.Join(v.home, "vault", "notes")}) || !read("Glob", map[string]string{"pattern": "**/*.md", "path": filepath.Join(v.home, "vault", "notes")}) {
		t.Error("可讀資料夾底下照常搜")
	}
	for _, in := range []map[string]string{
		{"pattern": "../../settings/*", "path": filepath.Join(v.home, "vault", "notes")},
		{"pattern": "notes/../../home.toml", "path": filepath.Join(v.home, "vault")},
		{"pattern": "{a,../../settings}/*", "path": filepath.Join(v.home, "vault", "notes")},
		{"pattern": filepath.Join(v.home, "vault", "{notes,../settings}", "*")},
	} {
		if read("Glob", in) {
			t.Errorf("Glob %v 要擋", in)
		}
	}
	for _, g := range []string{"../*.toml", "{a,b}.md", "~/x", "/etc/*"} {
		if read("Grep", map[string]string{"pattern": "x", "path": filepath.Join(v.home, "vault", "notes"), "glob": g}) {
			t.Errorf("Grep glob %q 要擋", g)
		}
	}
	if !read("Grep", map[string]string{"pattern": "x", "path": filepath.Join(v.home, "vault", "notes"), "glob": "*.md"}) {
		t.Error("Grep glob *.md 照常")
	}
	if c := v.start("kid", nil); slices.ContainsFunc(c.Env, func(kv string) bool { return strings.HasPrefix(kv, sdk.EnvParentalLocked+"=") }) {
		t.Fatalf("沒鎖不帶家長鎖的變數：%v", c.Env)
	}
}

// 鎖上的對話：Bash 照殼的引號規則看（引號裡的 {} 等不算危險，雙引號裡的 $ 還是危險、引號沒關好擋）；
// 讀檔的旗標只准 `-`（DEV-182 第二輪 M-B、H-A）。習慣打卡的 data add 要真的能用。
func TestLockedCheckHookQuotesAndFileFlags(t *testing.T) {
	e := newHookEnv(t)
	allowed, denied := lockedTools(&sdk.EngineStartRequest{Locked: true})
	if err := writeLock(e.home, "code", &lockRecord{Allowed: allowed, Denied: denied, Roots: []string{e.home}}); err != nil {
		t.Fatal(err)
	}
	bash := func(cmd string) []byte {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": cmd}, "cwd": e.home})
		return b
	}
	for _, cmd := range []string{
		`evergenie data add habits.checkin --json '{"habit":"H-3","date":"2026-10-26","source":"manual","key":"manual:H-3:2026-10-26:"}'`,
		"evergenie data add habits.habit --json '{\n  \"name\": \"讀書\",\n  \"points\": 1\n}'",
		`evergenie data set habits.habit H-3 --json '{"note":null}'`,
		`evergenie data add k --json "{(a); b & c | d < e > f}"`,
		`evergenie say life '今天好 (真的); 對吧 & 嗎'`,
		`evergenie memory write --file -`,
		`evergenie memory note write 讀書 --file=-`,
	} {
		if out, _ := e.run("check", bash(cmd)); out != "" {
			t.Errorf("%s：要放行，輸出 %q", cmd, out)
		}
	}
	for _, cmd := range []string{
		`evergenie say life 'x' ; rm -rf ~`,
		`evergenie say life "$(cat ~/.ssh/id_rsa)"`,
		"evergenie say life \"`id`\"",
		`evergenie say life "a\"b"`,
		`evergenie say life 'unclosed`,
		`evergenie say life "unclosed`,
		`evergenie data add k --json {"a":1}`,
		`evergenie memory write --file /etc/hosts`,
		`evergenie memory write --file=/etc/hosts`,
		`evergenie memory write '--file=/etc/hosts'`,
		`evergenie memory note write x --"file" /etc/hosts`,
		`evergenie notes set 主人 --fi'le' ~/x.md`,
		`evergenie goal planbook GOAL-1 --file notes/a.md --note 改`,
		`evergenie data add k --json '{"a":1}' --body-file /etc/hosts`,
		`evergenie memory write --file`,
		// 控制字元：引號裡也擋（ESC 會變成終端機的按鍵）。
		"evergenie say life 'x\x1b[201~'",
		"evergenie say life \"x\x1b[201~\"",
		"evergenie say life x\x1b[201~",
		"evergenie say life 'a\rb'",
		"evergenie say life 'a\x7fb'",
		"evergenie say life 'a\u009bb'",
		"evergenie say life a\nb",
	} {
		if out, _ := e.run("check", bash(cmd)); !strings.Contains(out, `"permissionDecision":"deny"`) {
			t.Errorf("%s：要擋，輸出 %q", cmd, out)
		}
	}
}

// 鎖上的對話：`~`、`~/`、`~別人/` 開頭的路徑先換成家目錄再比，不會被當成家底下的相對路徑（DEV-182 第二輪 H-B）。
func TestLockedPathsExpandTilde(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	rec := &lockRecord{Allowed: []string{"Read", "Glob", "Grep", "LS"}, Roots: []string{home}}
	read := func(tool string, input map[string]string) bool {
		in, _ := json.Marshal(input)
		return rec.permits(tool, in, home)
	}
	t.Setenv("HOME", t.TempDir()) // 使用者的家目錄在家外面
	for _, c := range []struct{ tool, key, val string }{
		{"Read", "file_path", "~/.ssh/id_rsa"},
		{"Read", "file_path", "~"},
		{"Read", "file_path", "~/"},
		{"Read", "file_path", "~someone/.ssh/id_rsa"},
		{"LS", "path", "~"},
		{"LS", "path", "~/"},
		{"Grep", "path", "~/.ssh"},
		{"Glob", "pattern", "~/.ssh/*"},
		{"Glob", "pattern", "~someone/*"},
	} {
		if read(c.tool, map[string]string{"pattern": "x", c.key: c.val}) {
			t.Errorf("%s %s=%s 要擋", c.tool, c.key, c.val)
		}
	}
	// 家目錄就是這個家時，~/ 開頭的照樣算家裡（真的換成家目錄，不是當成相對路徑）；~別人 還是在外面。
	t.Setenv("HOME", home)
	if !read("Read", map[string]string{"file_path": "~/notes/a.md"}) {
		t.Error("~/notes/a.md 換成家目錄後在家裡，要放行")
	}
	if read("Read", map[string]string{"file_path": "~" + filepath.Base(home) + "x/a.md"}) {
		t.Error("~別人/ 要擋")
	}
}

// inside 先用沒解開連結的路徑比：在 Roots 外面的直接擋，不去解開（解開很慢會拖到逾時）；
// 所以家外面指進家裡的連結也不算家裡。家裡指到外面的連結照樣擋（DEV-182 第二輪 L-A）。
func TestLockedInsideChecksCleanPathFirst(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "notes"), filepath.Join(outside, "in")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "notes", "out")); err != nil {
		t.Fatal(err)
	}
	rec := &lockRecord{Roots: []string{home}}
	if rec.inside(filepath.Join(outside, "in", "a.md")) {
		t.Error("家外面的路徑（就算是指進家裡的連結）要先擋")
	}
	if rec.inside(filepath.Join(home, "notes", "out", "secret")) {
		t.Error("家裡指到外面的連結要擋")
	}
	if !rec.inside(filepath.Join(home, "notes", "a.md")) || !rec.inside(filepath.Join(home, "..", filepath.Base(home), "notes", "a.md")) {
		t.Error("家裡的檔照常")
	}
}

// homeParentalLocked 認 [parental] 表、parental.locked、行內表三種寫法（DEV-182 第二輪 L-B）。
func TestHomeParentalLockedForms(t *testing.T) {
	for _, c := range []struct {
		toml string
		want bool
	}{
		{"[parental]\nlocked = true\n", true},
		{"[ parental ] # 家長鎖\nlocked=true # 鎖\n", true},
		{"[\"parental\"]\n'locked' = true\n", true},
		{"parental.locked = true\n", true},
		{"parental = { manager = \"家長\", locked = true }\n", true},
		{"\"parental\" = {locked=true, manager_homes = [\"/x\"]}\n", true},
		{"parental = { locked = false }\n", false},
		{"[parental]\nlocked = false\n", false},
		{"[other]\nlocked = true\n", false},
		{"name = \"# parental.locked = true\"\n", false},
		{"[parental.extra]\nlocked = true\n", false},
		{"", false},
	} {
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte(c.toml), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := homeParentalLocked(home); got != c.want {
			t.Errorf("%q：要 %v，得到 %v", c.toml, c.want, got)
		}
	}
}

// 鎖上的對話另外帶限定路徑的禁讀規則（輸入框的 `@路徑` 不經 check hook，這種規則擋得住）：家的設定、密鑰、暫存、備份、
// 狀態資料夾、使用者家目錄的金鑰與設定資料夾、帳號的設定資料夾；家本身落在其中的那條不列（DEV-182 第四輪）。
func TestLockedReadDeniesCoverSecretsButNotHome(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	home, state := filepath.Join(user, "kid"), filepath.Join(user, "state")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte("[layout]\nversion = 2\nstate = \""+state+"\"\n[secrets]\nfile = \"vault/keys.toml\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := lockedReadDenies(home, engineConfig{ConfigDir: filepath.Join(user, ".claude-kid"), EnvFile: filepath.Join(user, "env.sh")})
	r := func(p string) string { return "Read(/" + filepath.ToSlash(p) + ")" }
	for _, want := range []string{
		r(filepath.Join(home, "home.toml*")), r(filepath.Join(home, "settings") + "/**"), r(filepath.Join(home, "secrets") + "/**"),
		r(filepath.Join(home, "runtime") + "/**"), r(filepath.Join(home, "**", "*.bak-*")), r(state + "/**"),
		r(filepath.Join(home, "vault", "keys.toml")), r(filepath.Join(user, "env.sh")),
		r(filepath.Join(user, ".ssh") + "/**"), r(filepath.Join(user, ".aws") + "/**"), r(filepath.Join(user, ".gnupg") + "/**"),
		r(filepath.Join(user, ".config") + "/**"), r(filepath.Join(user, ".claude*")), r(filepath.Join(user, ".claude-kid") + "/**"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("少了 %s：%v", want, got)
		}
	}
	if !slices.Contains(got, r(filepath.Join(home, "**", ".env*"))) || !slices.Contains(got, r(filepath.Join(home, "**", "id_*"))) {
		t.Errorf("像密鑰的檔名要列：%v", got)
	}
	// 第 1 版：附件資料夾在 runtime/share，不能整個 runtime 都禁，只列底下其他現有的。
	v1 := filepath.Join(user, "v1")
	for _, d := range []string{"runtime/share", "runtime/logs"} {
		if err := os.MkdirAll(filepath.Join(v1, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got = lockedReadDenies(v1, engineConfig{})
	if slices.Contains(got, r(filepath.Join(v1, "runtime")+"/**")) || slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "runtime/share") }) || !slices.Contains(got, r(filepath.Join(v1, "runtime", "logs")+"/**")) {
		t.Errorf("第 1 版不禁附件資料夾：%v", got)
	}
	// 家放在 ~/.config 底下：那一條不列（不然整個家都讀不到），其他照列。
	inConfig := filepath.Join(user, ".config", "kid")
	if err := os.MkdirAll(inConfig, 0o700); err != nil {
		t.Fatal(err)
	}
	got = lockedReadDenies(inConfig, engineConfig{})
	if slices.Contains(got, r(filepath.Join(user, ".config")+"/**")) || !slices.Contains(got, r(filepath.Join(user, ".ssh")+"/**")) {
		t.Errorf("家在 .config 底下時不列 .config：%v", got)
	}
	if got := lockedReadDenies(filepath.Join(user, "a,b"), engineConfig{}); slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "a,b") }) {
		t.Errorf("有逗號的路徑不列：%v", got)
	}
}

// 鎖上的對話：貼進去的文字 `@` 換成全形 `＠`（輸入框的 `@路徑` 會讓平台直接讀檔、不經 check hook）；沒鎖的不動（DEV-182 第四輪）。
func TestLockedPasteReplacesAt(t *testing.T) {
	v := newEngEnv(t)
	v.start("kid", func(r *sdk.EngineStartRequest) { r.Locked = true })
	v.start("code", nil)
	v.tmux.setAlive("kid", true)
	v.tmux.setAlive("code", true)
	text := "看 @/etc/hosts 與 @~/.ssh/id_rsa"
	for _, name := range []string{"kid", "code"} {
		if _, err := v.e.Deliver(context.Background(), &sdk.EngineDeliverRequest{Session: name, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	var kid, code string
	for _, c := range v.tmux.callsOf("paste") {
		if c.Name == "kid" {
			kid = c.Arg
		} else if c.Name == "code" {
			code = c.Arg
		}
	}
	if strings.Contains(kid, "@") || !strings.Contains(kid, "＠/etc/hosts") {
		t.Errorf("鎖上的對話 @ 要換成全形：%q", kid)
	}
	if code != text {
		t.Errorf("沒鎖的對話不動：%q", code)
	}
	if got := v.e.sendText("kid", "x\x1b@y"); got != "x＠y" {
		t.Errorf("回答、指令同一個清理：%q", got)
	}
}

// 鎖上的對話用自己那份設定：check hook 逾時 lockedCheckTimeout（30 秒），其他 hook 不動；沒鎖用帳號的設定，重開沒鎖時刪掉。
func TestLockedSessionCheckHookTimeout(t *testing.T) {
	v := newEngEnv(t)
	c := v.start("kid", func(r *sdk.EngineStartRequest) { r.Locked = true })
	path, _ := argvValue(c.Argv, "--settings")
	if path != lockedSettingsPath(v.home, "kid") {
		t.Fatalf("鎖上的對話要用自己的設定：%q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s settingsFile
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	checks := 0
	for event, groups := range s.Hooks {
		for _, h := range groups[0].Hooks {
			switch {
			case strings.HasSuffix(h.Command, " hook check"):
				checks++
				if h.Timeout != 30 {
					t.Errorf("check 逾時 = %d，要 30", h.Timeout)
				}
			case event != "PermissionRequest" && h.Timeout != statusHookTimeout:
				t.Errorf("%s 逾時被改了：%d", event, h.Timeout)
			}
		}
	}
	if checks != 1 {
		t.Fatalf("check hook 要剛好一個：%d", checks)
	}
	c = v.start("kid", nil)
	if p, _ := argvValue(c.Argv, "--settings"); p == path {
		t.Fatal("沒鎖用帳號的設定")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("沒鎖重開要刪掉鎖上那份設定：%v", err)
	}
}
