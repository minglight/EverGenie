package ship

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 手冊「安裝與設定」的例子照抄要能用：ship.json 讀得進來、四個家都在、不會公開推送；hook 跟測試裡用的那支一樣。
func TestRunbookExamplesWork(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "ai_docs", "runbooks", "ship.md"))
	if err != nil {
		t.Fatal(err)
	}
	block := func(lang string) string {
		_, rest, _ := strings.Cut(string(data), "```"+lang+"\n")
		text, _, ok := strings.Cut(rest, "```")
		if !ok {
			t.Fatalf("手冊裡找不到 %s 的例子", lang)
		}
		return text
	}
	path := filepath.Join(t.TempDir(), "ship.json")
	if err := os.WriteFile(path, []byte(block("json")), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Homes) != 4 || c.lonely() != "" || c.Mode != ModeCheckOnly || c.Public != "" {
		t.Errorf("例子要列四個家、只檢查、不公開：%+v", c)
	}
	if got := block("sh"); got != updateHook {
		t.Errorf("手冊的 hook 跟測試用的不一樣：\n%s", got)
	}
}
