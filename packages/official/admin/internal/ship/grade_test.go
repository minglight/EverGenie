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
		"AGENTS.md":                                                     Yellow,
		"web/apps/board/vite.config.ts":                                 Red,
		"cmd/evergenie/main.go":                                         Yellow,
		"sdk/notify.go":                                                 Yellow,
		"packages/official/habits/internal/run/service.go":              Green,
		"internal/feature/tasks/reminder/events.go":                     Green,
		"ai_docs/modules/session.md":                                    Green,
		"packages/official/admin/internal/run/config.go":                Green,
		"web/apps/board/src/main.tsx":                                   Green,
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Errorf("%s 不在 repo 裡：規則要跟著改", path)
		}
		if got, _ := gradePath(path); got != g {
			t.Errorf("%s 是 %s，要 %s", path, got, g)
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

// 測試被刪、被跳過、檢查變少都升紅；改名、搬動不算。
func TestWeakenedTestsAreRed(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		grade Grade
		why   string
	}{
		"刪掉測試":    {map[string]string{"app_test.go": ""}, Red, "刪掉測試檔"},
		"檢查變少":    {map[string]string{"app_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n}\n"}, Red, "少了 1 個"},
		"加跳過":     {map[string]string{"app_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n\tt.Skip(\"x\")\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Red, "跳過"},
		"前端只跑一個":  {map[string]string{"web/a.spec.ts": "it.only('x', () => { expect(1).toBe(1) })\n"}, Red, "跳過"},
		"多加測試":    {map[string]string{"b_test.go": "package app\n\nfunc TestB(t *testing.T) { t.Fatal(1) }\n"}, Green, ""},
		"搬到別的檔":   {map[string]string{"app_test.go": "", "moved_test.go": "package app\n\nfunc TestApp(t *testing.T) {\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Green, ""},
		"改名成不會跑的": {map[string]string{"app_test.go": "", "app_old.go": "package app\n\nfunc TestApp(t *testing.T) {\n\tif bad() {\n\t\tt.Fatal(\"x\")\n\t}\n}\n"}, Red, "不會跑的"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.branch("b", c.files)
			r, ctx := repo{w.dev}, context.Background()
			files, err := changes(ctx, r, "live/main", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			it := &Item{Grade: Green}
			if err := it.gradeTests(ctx, r, "live/main", "HEAD", files); err != nil {
				t.Fatal(err)
			}
			if it.Grade != c.grade || !strings.Contains(strings.Join(it.Reasons, "\n"), c.why) {
				t.Errorf("%s：%v", it.Grade, it.Reasons)
			}
		})
	}
}
