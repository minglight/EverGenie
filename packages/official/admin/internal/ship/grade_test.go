package ship

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 每種路徑各舉一個 repo 裡真的有的檔：檔案搬家、規則打錯字，這裡會先紅。
func TestGradePath(t *testing.T) {
	root := repoRoot(t)
	for path, g := range map[string]Grade{
		"scripts/deploy.sh":                                      Red,
		"Makefile":                                               Red,
		".github/workflows/ci.yml":                               Red,
		"internal/tools/doccheck/bundled.go":                     Red,
		"web/biome.json":                                         Red,
		"ai_docs/public-allow.txt":                               Red,
		"packages/official/admin/internal/ship/grade.go":         Red,
		"packages/official/admin/cmd/evergenie-ship/main.go":     Red,
		"packages/official/engine-claude/internal/claude/ask.go": Red,
		"go.mod":                                                        Red,
		"web/package.json":                                              Red,
		"web/pnpm-lock.yaml":                                            Red,
		"internal/base/app/board/login.go":                              Red,
		"internal/base/app/board/cors.go":                               Red,
		"internal/base/app/board/thismac.go":                            Red,
		"internal/base/app/httpserver.go":                               Red,
		"internal/base/app/parental.go":                                 Red,
		"internal/base/platform/owner.go":                               Red,
		"internal/base/engine/policy.go":                                Red,
		"internal/feature/trust/module.go":                              Red,
		"internal/feature/system/accounts/service.go":                   Red,
		"packages/official/engine-claude/internal/claude/settings.go":   Red,
		"web/apps/board/src/pages/policy/PolicyPage.tsx":                Red,
		"ai_docs/schemas/job.md":                                        Red,
		"cmd/evergenie/migrations.go":                                   Red,
		"packages/official/admin/schemas/release.toml":                  Red,
		"internal/base/vault/record.go":                                 Red,
		"internal/base/platform/layout.go":                              Red,
		"internal/feature/system/update/migrations.go":                  Red,
		"internal/feature/system/homebackup/restore.go":                 Red,
		"internal/base/session/dispatch.go":                             Yellow,
		"internal/base/bus/mailbox.go":                                  Yellow,
		"internal/base/timer/jobs.go":                                   Yellow,
		"internal/base/engine/module.go":                                Yellow,
		"packages/official/engine-claude/internal/claude/transcript.go": Yellow,
		"internal/feature/inbox/notify/service.go":                      Yellow,
		"internal/feature/chat/voice.go":                                Yellow,
		"internal/feature/tasks/job/events.go":                          Yellow,
		"internal/base/agent/sections.go":                               Yellow,
		"AGENTS.md":                                                     Red,
		// 管「誰可以做什麼」、但檔名看不出來的
		"internal/feature/system/settings/sites.go":                 Red,
		"internal/feature/system/settings/phone.go":                 Red,
		"internal/feature/system/settings/config.go":                Red,
		"internal/feature/system/settings/backups.go":               Red,
		"internal/feature/system/settings/cli_web.go":               Red,
		"internal/feature/system/charter/service.go":                Red,
		"internal/feature/packages/data/http.go":                    Red,
		"internal/feature/packages/pkg/claim.go":                    Red,
		"internal/feature/packages/pkg/manifest.go":                 Red,
		"cmd/evergenie/packageclaim.go":                             Red,
		"sdk/pkgclaim.go":                                           Red,
		"sdk/layout.go":                                             Red,
		"packages/official/closet-mine/internal/rules/rules.go":     Red,
		"packages/official/closet/internal/rules/rules.go":          Red,
		"internal/feature/system/host/tailscale.go":                 Red,
		"internal/feature/system/host/phone.go":                     Red,
		"packages/official/engine-claude/internal/claude/engine.go": Red,
		"internal/base/platform/web.go":                             Red,
		"internal/base/platform/httperr.go":                         Red,
		"internal/base/platform/home.go":                            Red,
		"internal/base/platform/download_url.go":                    Red,
		"internal/base/app/board/module.go":                         Red,
		"internal/base/app/board/pkgfiles.go":                       Red,
		"internal/base/app/cmdline/cmdline.go":                      Red,
		"internal/base/session/origin.go":                           Red,
		"internal/feature/inbox/notify/pushkeys.go":                 Red,
		"internal/feature/tasks/task/transitions.go":                Red,
		"internal/feature/agents/roster/manage.go":                  Red,
		"internal/base/platform/relayout.go":                        Red,
		"internal/base/platform/relayout_rewrite.go":                Red,
		"internal/feature/tasks/task/legacy.go":                     Red,
		"cmd/evergenie/homebackup.go":                               Red,
		"packages/official/closet-mine/internal/run/remove.go":      Red,
		"internal/feature/system/report/redact.go":                  Red,
		"internal/feature/packages/pkg/privacy.go":                  Red,
		"web/apps/board/vite.config.ts":                             Red,
		"cmd/evergenie/main.go":                                     Yellow,
		"sdk/notify.go":                                             Yellow,
		"packages/official/habits/internal/run/service.go":          Green,
		"internal/feature/tasks/reminder/events.go":                 Green,
		"ai_docs/modules/session.md":                                Green,
		"packages/official/admin/internal/run/config.go":            Green,
		"web/apps/board/src/main.tsx":                               Green,
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Errorf("%s 不在 repo 裡：規則要跟著改", path)
		}
		if got, _ := gradePath(path); got != g {
			t.Errorf("%s 是 %s，要 %s", path, got, g)
		}
	}
	// 不在清單裡的、換了大小寫冒充的、將來才會出現的設定檔：一律紅。
	for _, path := range []string{
		".claude/settings.json", ".gitconfig", ".gitmodules", ".golangci.yml", ".mcp.json", "internal/feature/tasks/.hidden/x.go", "web/.npmrc", "web/.pnpmfile.cjs",
		"GNUmakefile", "makefile", "web/apps/board/src/GNUMAKEFILE", "internal/feature/tasks/rules.mk", "requirements.txt", "scripts", "Scripts/deploy.sh", "newdir/x.go", "hello.md", "LICENSE", "CLAUDE.md",
		"vendor/x/y.go", "web/patches/x.patch", "web/apps/board/package-lock.json", "web/apps/board/src/yarn.lock", "web/pnpm-lock.yaml",
		"web/apps/board/postcss.config.cjs", "web/apps/board/public/sw.js", "web/apps/board/vite.config.local.ts", "web/vite-plugin-x.mjs", "web/vitest.workspace.ts", "web/apps/board/index.html", "web/apps/board/src/x.config.ts",
		"web/apps/board/e2e/global-setup.ts", "packages/official/new/package.toml", "packages/official/new/cmd/x/main.go", "packages/official/habits/package.toml", "packages/official/habits/run.sh",
		"packages/official/habits/x_script_test.go", "packages/official/Habits/pages/x.tsx", "AI_DOCS/modules/x.md", "ai_docs/Public-allow.txt", "ai_docs/modules/admin.md", "ai_docs/conventions/go.md",
		"ai_docs/runbooks/ship.md", "ai_docs/runbooks/release.md", "ai_docs/runbooks/homes.md", "ai_docs/runbooks/public-release.md", "internal/feature/inbox/push/webpush.go", "internal/feature/new/x.go",
		"internal/base/app/board/dist/other.js", "internal/base/app/board/dist/.other",
	} {
		if got, why := gradePath(path); got != Red {
			t.Errorf("%s 是 %s（%s），要 red", path, got, why)
		}
	}
	for _, path := range []string{"internal/base/app/board/dist/.source-hash", "web/apps/board/e2e/tasks.spec.ts", "internal/feature/tasks/task/service.go", "README.md", "packages/official/habits/pages/today.tsx", "ai_docs/modules/agents.md", "ai_docs/guides/parental-lock.md"} {
		if got, why := gradePath(path); got != Green {
			t.Errorf("%s 是 %s（%s），要 green", path, got, why)
		}
	}
	if got, _ := gradePath("web/apps/board/src/author.ts"); got != Green {
		t.Error("author 不是 auth")
	}
}

// 從紅的地方改名搬走，也算動到紅的。
func TestRenameOutOfRedPathIsRed(t *testing.T) {
	it := &Item{}
	it.gradeFiles([]change{{Status: 'R', From: "internal/base/app/board/login.go", Path: "internal/feature/chat/hello.go"}})
	want(t, "等級", string(it.Grade), "red")
}

const appTest = "package app\n\nfunc TestApp(t *testing.T) {\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"

// 測試被刪、被跳過、檢查變少都升紅；改名、搬動不算。
func TestWeakenedTestsAreRed(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		grade Grade
		why   string
	}{
		"刪掉測試":        {map[string]string{"app_test.go": ""}, Red, "刪掉測試檔"},
		"檢查變少":        {map[string]string{"app_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n}\n"}, Red, "少了 1 個"},
		"加跳過":         {map[string]string{"app_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n\tt.Skip(\"x\")\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Red, "跳過"},
		"前端只跑一個":      {map[string]string{"web/a.spec.ts": "it.only('x', () => { expect(1).toBe(1) })\n"}, Red, "跳過"},
		"多加測試":        {map[string]string{"b_test.go": "package app\n\nfunc TestB(t *testing.T) { t.Fatal(1) }\n"}, Green, ""},
		"改名":          {map[string]string{"app_test.go": "", "moved_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Green, ""},
		"改名成不會跑的":     {map[string]string{"app_test.go": "", "app_old.go": "package app\n\nfunc TestApp(t *testing.T) {\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Red, "不會跑的"},
		"藏在像檔名的行裡":    {map[string]string{"app_test.go": "package app\n\n/*\n++ b/x.go\n*/\nfunc TestApp(t *testing.T) {\n\tt.Skip()\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Red, "跳過"},
		"只在別的平台跑":     {map[string]string{"app_test.go": "", "app_linux_test.go": appTest}, Red, "不會跑的"},
		"搬進 testdata": {map[string]string{"app_test.go": "", "packages/official/habits/testdata/app_test.go": appTest}, Red, "不會跑的"},
		"搬進底線資料夾":     {map[string]string{"app_test.go": "", "packages/official/habits/_old/app_test.go": appTest}, Red, "不會跑的"},
		"永遠不成立":       {map[string]string{"app_test.go": strings.Replace(appTest, "if bad()", "if false", 1)}, Red, "跳過"},
		"這邊少那邊多":      {map[string]string{"app_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n}\n", "b_test.go": appTest + appTest}, Red, "少了 1 個"},
		"少一個測試":       {map[string]string{"app_test.go": strings.Replace(appTest, "func TestApp", "func testApp", 1)}, Red, "測試少了 1 個"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.branch("b", c.files)
			r, ctx := repo{dir: w.dev}, context.Background()
			files, err := changes(ctx, r, "live/main", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			it := &Item{Grade: Green}
			if err := it.gradeTests(ctx, r, files); err != nil {
				t.Fatal(err)
			}
			if it.Grade != c.grade || !strings.Contains(strings.Join(it.Reasons, "\n"), c.why) {
				t.Errorf("%s：%v", it.Grade, it.Reasons)
			}
		})
	}
}

// 光看路徑看不出來的：符號連結、子模組、執行權限。
func TestFileModesAreRed(t *testing.T) {
	w := newWorld(t)
	base := w.git(w.dev, "rev-parse", "HEAD")
	name := "packages/official/habits/x.md"
	for why, do := range map[string]func(){
		"符號連結":    func() { w.addBlob("120000", name, "/etc/hosts") },
		"子模組":     func() { w.git(w.dev, "update-index", "--add", "--cacheinfo", "160000,"+base+","+name) },
		"檔案的執行權限": func() { w.addBlob("100755", name, "x\n") },
	} {
		w.git(w.dev, "reset", "-q", "--hard", base)
		do()
		w.git(w.dev, "commit", "-qm", why)
		it := w.gradeHead(base)
		if it.Grade != Red || !strings.Contains(strings.Join(it.Reasons, "\n"), why) {
			t.Errorf("%s：%s %v", why, it.Grade, it.Reasons)
		}
	}
	w.git(w.dev, "reset", "-q", "--hard", base)
	w.git(w.dev, "update-index", "--chmod=+x", appFile)
	w.git(w.dev, "commit", "-qm", "mode")
	if it := w.gradeHead(base); it.Grade != Red {
		t.Errorf("改權限位元：%s", it.Grade)
	}
}

func (w *world) gradeHead(base string) *Item {
	w.t.Helper()
	ctx, r, it := context.Background(), repo{dir: w.dev}, &Item{}
	files, err := changes(ctx, r, base, "HEAD")
	if err != nil {
		w.t.Fatal(err)
	}
	it.gradeFiles(files)
	if err := it.gradeContent(ctx, r, files); err != nil {
		w.t.Fatal(err)
	}
	if err := it.gradeTests(ctx, r, files); err != nil {
		w.t.Fatal(err)
	}
	return it
}

// 刪資料、花錢或對外發送要先問主人：新增的行有這些呼叫就升紅；測試檔不算，已經在的行沒動到也不算。
func TestNewPowersAreRed(t *testing.T) {
	const svc = "internal/feature/tasks/task/x.go"
	for text, why := range map[string]string{
		"func f() { os.RemoveAll(dir) }":               "刪檔",
		"var rm = os.Remove":                           "刪檔",
		"import \"os/exec\"":                           "執行外部程式",
		"//go:generate sh x":                           "執行外部程式",
		"func f() { http.Post(u, t, b) }":              "對外連線",
		"const u = \"https://example.com/x\"":          "對外連線",
		"func f() { smtp.SendMail(a, b, c, d, e) }":    "寄信或推播",
		"func f() { m.notify.Send(ctx, n) }":           "寄信或推播",
		"++ b/app.txt\nfunc f() { os.RemoveAll(dir) }": "刪檔",
	} {
		t.Run(why, func(t *testing.T) {
			w := newWorld(t)
			base := w.git(w.dev, "rev-parse", "HEAD")
			w.commit("a", map[string]string{svc: "package task\n"})
			mid := w.git(w.dev, "rev-parse", "HEAD")
			w.commit("b", map[string]string{svc: "package task\n" + text + "\n"})
			it := w.gradeHead(mid)
			if it.Grade != Red || !strings.Contains(strings.Join(it.Reasons, "\n"), why) {
				t.Errorf("改的 %q：%s %v", text, it.Grade, it.Reasons)
			}
			if it := w.gradeHead(base); it.Grade != Red {
				t.Errorf("新檔 %q：%s", text, it.Grade)
			}
			w.commit("c", map[string]string{svc: "", "internal/feature/tasks/task/x_test.go": "package task\n" + text + "\n"})
			if it := w.gradeHead(base); it.Grade != Green {
				t.Errorf("測試檔 %q：%s %v", text, it.Grade, it.Reasons)
			}
		})
	}
}

// 「是不是主人、誰做的、權限模式」的判斷：加上、改寫、拿掉都要先問主人，連整個檔刪掉、改名成測試檔也算；測試檔裡的不算。
func TestOwnerGuardsAreRed(t *testing.T) {
	const svc = "internal/feature/tasks/task/x.go"
	for _, guard := range []string{
		"func f() { if _, err := ownerOnly(by, \"x\"); err != nil { return } }",
		"func f() { if !platform.IsOwner(by) { return } }",
		"func f() { if !strings.HasPrefix(by, \"owner(\") { return } }",
		"func f() { by, err := platform.ActorName(req.By) }",
		"func f() { argv = append(argv, \"--permission-mode\", mode) }",
		"func f() { req.PermissionMode = mode }",
		"func f() { if err := requireOwner(by); err != nil { return } }",
		"func f() { return platform.Forbidden(\"只有主人\") }",
		"func f() { by := &sdk.Actor{Name: name} }",
		"func f() { by := sdk.Getenv(\"EVERGENIE_AGENT\") }",
		"func f() { argv = append(argv, \"--disallowedTools\", x) }",
		"func f() { req.PermissionLevel = level }",
		"func f() { m.trustLevels = nil }",
		"func f() { return rules.LevelFor(t, agent) }",
		"func f() { if platform.ParentalOn() { return } }",
		"func f() { if h.Locked { return } }",
		"func f() { in.CriteriaFromOwner = true }",
		"func f() { r.Fields[\"owner_flag\"] = true }",
		"func f() { g.ConfirmedBy = who }",
		"func f() { w.WriteHeader(sdk.ErrorCodeForbidden.Status()) }",
		"func f() { if by != id { return } }",
		"func f() { if by != \"life\" { return } }",
		"func f() { if role != \"user\" { return } }",
	} {
		t.Run(guard, func(t *testing.T) {
			w := newWorld(t)
			head := func() string { return w.git(w.dev, "rev-parse", "HEAD") }
			red := func(what, base string) {
				t.Helper()
				if it := w.gradeHead(base); it.Grade != Red || !strings.Contains(strings.Join(it.Reasons, "\n"), guardWhy) {
					t.Errorf("%s：%s %v", what, it.Grade, it.Reasons)
				}
			}
			plain := "package task\n\nfunc g() {\n\ta()\n\tb()\n\tc()\n}\n"
			w.commit("a", map[string]string{svc: plain})
			a := head()
			w.commit("b", map[string]string{svc: plain + guard + "\n"})
			b := head()
			red("加上", a)
			w.commit("c", map[string]string{svc: plain})
			red("拿掉", b)
			w.git(w.dev, "reset", "-q", "--hard", b)
			w.commit("d", map[string]string{svc: ""})
			red("整個檔刪掉", b)
			w.git(w.dev, "reset", "-q", "--hard", b)
			w.commit("e", map[string]string{svc: "", "internal/feature/tasks/task/x_test.go": plain + guard + "\n"})
			red("改名成測試檔", b)
			w.git(w.dev, "reset", "-q", "--hard", a)
			w.commit("f", map[string]string{"internal/feature/tasks/task/y_test.go": plain + guard + "\n"})
			if it := w.gradeHead(a); it.Grade != Green {
				t.Errorf("測試檔裡的：%s %v", it.Grade, it.Reasons)
			}
		})
	}
}

// 真的檔、真的改法：權限等級、家長鎖、單子能不能自己結、記憶誰能寫。只改那種函式的本體、那幾行一個關鍵字都沒有，也要紅；
// 同一個檔裡一般的改動仍是原來的等級。
func TestRealGuardFunctionsAreRed(t *testing.T) {
	const (
		state = "internal/base/session/state.go"
		task  = "internal/feature/tasks/task/service.go"
		who   = "internal/base/agent/roster.go"
	)
	root := repoRoot(t)
	for name, c := range map[string]struct {
		path, old, new string
		grade          Grade
	}{
		"權限等級改成固定值":   {state, "return m.trustLevels.LevelFor(m.config.Trust, agent)", "return \"full\"", Red},
		"權限等級那段少一個條件": {state, "if h, err := platform.LoadHome(m.home); err == nil {", "if h, _ := platform.LoadHome(m.home); h != nil {", Red},
		"自己結單的條件放寬":   {task, "\tif g.Period != \"\" {\n\t\treturn false, nil", "\tif g.Period != \"\" {\n\t\treturn true, nil", Red},
		"記憶誰能寫":       {who, "if by != id && by != \"system\" {", "if by == \"\" {", Red},
		"主人資料誰能寫":     {who, "if by != \"life\" {", "if by == \"\" {", Red},
		"做事筆記誰能寫":     {"internal/base/agent/ownnotes.go", "if by != id && by != \"system\" {", "if by == \"\" {", Red},
		"家長鎖能讀哪些":     {"sdk/layout.go", "\"vault\", \"personas\"", "\"settings\", \"vault\", \"personas\"", Red},
		"單子的一般改動":     {task, "結單必須選擇結束狀態", "結單要選一個結束狀態", Green},
		"對話的一般改動":     {state, "無法建立對話狀態目錄", "建不了對話狀態目錄", Yellow},
		"名冊的一般改動":     {who, "代管設定不可形成循環", "代管設定不能繞一圈", Yellow},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, c.path))
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			if strings.Count(text, c.old) == 0 {
				t.Fatalf("%s 裡沒有 %q：這張表要跟著改", c.path, c.old)
			}
			w := newWorld(t)
			w.commit("a", map[string]string{c.path: text})
			base := w.git(w.dev, "rev-parse", "HEAD")
			w.commit("b", map[string]string{c.path: strings.Replace(text, c.old, c.new, 1)})
			if it := w.gradeHead(base); it.Grade != c.grade {
				t.Errorf("%s，要 %s：%v", it.Grade, c.grade, it.Reasons)
			}
		})
	}
}

// 只看新增的行：本來就有的沒動到不算。
func TestUntouchedPowersStayGreen(t *testing.T) {
	w := newWorld(t)
	w.commit("a", map[string]string{"web/src/api.ts": "const a = fetch('/api/x')\n"})
	base := w.git(w.dev, "rev-parse", "HEAD")
	w.commit("b", map[string]string{"web/src/api.ts": "// 說明\nconst a = fetch('/api/x')\n"})
	if it := w.gradeHead(base); it.Grade != Green {
		t.Errorf("本來就有的行沒動到：%v", it.Reasons)
	}
	w.commit("c", map[string]string{"web/src/api.ts": "const a = fetch('/api/y')\n"})
	if it := w.gradeHead(base); it.Grade != Red {
		t.Errorf("改了連線的那行：%s", it.Grade)
	}
}

// 本來就會刪檔或執行外部程式的檔：repo 裡這些現在都要是紅的，改哪一行都要問。
func TestFilesWithPowerAreRed(t *testing.T) {
	root, w := repoRoot(t), newWorld(t)
	for _, p := range []string{
		"internal/feature/packages/pkg/export.go", "internal/feature/packages/pkg/fork.go", "internal/feature/packages/pkg/gitsrc.go", "internal/feature/packages/pkg/service.go", "internal/feature/packages/pkg/supervise.go",
		"internal/feature/packages/pkg/toolchain.go", "internal/feature/system/host/runner.go", "internal/feature/system/host/service.go", "internal/feature/system/report/build.go", "internal/feature/system/settings/backupfiles.go",
		"packages/official/admin/internal/run/release.go", "packages/official/closet-mine/internal/promote/promote.go", "packages/official/closet-mine/internal/store/store.go", "packages/official/closet/internal/pub/reconcile.go",
	} {
		text, err := os.ReadFile(filepath.Join(root, p))
		if err != nil {
			t.Errorf("%s 不在 repo 裡：這張表要跟著改", p)
			continue
		}
		w.commit("a", map[string]string{p: string(text)})
		base := w.git(w.dev, "rev-parse", "HEAD")
		w.commit("b", map[string]string{p: string(text) + "\n// 一行說明\n"})
		if it := w.gradeHead(base); it.Grade != Red {
			t.Errorf("%s 是 %s", p, it.Grade)
		}
	}
}

// 二進位與不是 UTF-8 的檔審查的人看不到，一律紅；git 切斷的中文字不算看不到。
func TestReviewersSeeEveryReadableFile(t *testing.T) {
	w := newWorld(t)
	long := "func 這是一個名字很長很長很長很長很長很長很長很長很長很長很長很長的函式() {\n" + strings.Repeat("\t// 行\n", 9)
	w.commit("a", map[string]string{"long.go": "package app\n\n" + long + "\t// 甲\n}\n"})
	base := w.git(w.dev, "rev-parse", "HEAD")
	w.commit("b", map[string]string{"long.go": "package app\n\n" + long + "\t// 乙\n}\n"})
	ctx, r := context.Background(), repo{dir: w.dev}
	files, err := changes(ctx, r, base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	parts, err := packDiff(ctx, r, base, "HEAD", files, 100000, 3)
	if err != nil {
		t.Fatal(err)
	}
	has(t, "給審查的", strings.Join(parts, ""), "+\t// 乙")
	want(t, "等級", string(w.gradeHead(base).Grade), "green")
	for _, text := range []string{"# \xff\n", "a\x00b"} {
		w.commit("c", map[string]string{"tool.txt": text})
		it := w.gradeHead(base)
		want(t, "等級", string(it.Grade), "red")
		has(t, "原因", strings.Join(it.Reasons, ""), "看不到內容")
	}
}
