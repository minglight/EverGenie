package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/minglight/evergenie/internal/base/platform"
)

// 昨晚清掉之前寫的摘要從對話狀態檔帶進開場；沒有狀態檔、沒寫摘要就不出這一節。
func TestInstructionsCarryLastSummary(t *testing.T) {
	m := &Module{home: t.TempDir()}
	if got := m.lastSummary("code"); got != "" {
		t.Fatalf("沒有狀態檔：%q", got)
	}
	write := func(body string) {
		path := platform.RuntimeDir(m.home, "sessions", "code.md")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\nschema: 1\nname: code\n"+body+"---\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	if got := m.lastSummary("code"); got != "" {
		t.Fatalf("沒寫摘要：%q", got)
	}
	write("last_summary:\n    at: \"2026-12-22T03:41:00+08:00\"\n    text: |-\n        - 改好每晚清掉\n        - 等主人試\n")
	if got := m.lastSummary("code"); !strings.Contains(got, "- 改好每晚清掉\n- 等主人試") || !strings.Contains(got, "2026-12-22 03:41") {
		t.Fatalf("開場要帶摘要：%q", got)
	}
	if got := m.lastSummary("../code"); got != "" {
		t.Fatalf("名稱不正確：%q", got)
	}
}
