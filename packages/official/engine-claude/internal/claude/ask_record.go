package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// askRecord 是這個 session 一題權限確認的整段內容（ECL-74）：看板只拿得到前 200 字（Summary），代答前要靠整段才認得出
// 畫面上是哪一題。每一題一個檔（掛勾是各自的行程，會同時寫），還沒結束的都留著：好幾題的內容像到分不清時就不替主人按。
type askRecord struct {
	Summary string `json:"summary"`
	Text    string `json:"text"`
}

func asksDir(home, session string) string {
	return strings.TrimSuffix(sessionFilePath(home, "asks", session), ".json")
}

func askFilePath(home, session, text string) string {
	sum := sha256.Sum256([]byte(text))
	return filepath.Join(asksDir(home, session), hex.EncodeToString(sum[:8])+".json")
}

// rememberAsk 寫不進去不影響這一題：代答時認不出來就請主人到她的對話裡按。
func (h *hookRun) rememberAsk() {
	rec := askRecord{Summary: summarizeInput(h.p.ToolInput), Text: inputText(h.p.ToolInput)}
	if err := os.MkdirAll(asksDir(h.home, h.session), 0o700); err != nil {
		return
	}
	if data, err := marshalNoEscape(rec); err == nil {
		_ = writeFileAtomic(askFilePath(h.home, h.session, rec.Text), data, 0o600)
	}
}

// forgetAsk：這一題有結果了（主人在看板答了，或動作已經做完），整段指令不留。
func (h *hookRun) forgetAsk() {
	_ = os.Remove(askFilePath(h.home, h.session, inputText(h.p.ToolInput)))
}

// forgetAsks：對話重開或結束，畫面上不會再有之前的確認框。
func (h *hookRun) forgetAsks() { _ = os.RemoveAll(asksDir(h.home, h.session)) }

func openAsks(home, session string) []askRecord {
	paths, _ := filepath.Glob(filepath.Join(asksDir(home, session), "*.json"))
	out := make([]askRecord, 0, len(paths))
	for _, p := range paths {
		var rec askRecord
		if data, err := os.ReadFile(p); err == nil && json.Unmarshal(data, &rec) == nil {
			out = append(out, rec)
		}
	}
	return out
}

// askOnScreen：畫面上的確認框是不是看板那一題（summary）。clipped＝框比畫面高、指令開頭捲掉，只對得到後半段。
//   - 開頭看得到：摘要的開頭在框裡（summaryOnScreen）就算；但記得的另一題整段都在框裡、看板這一題卻沒有，就是別題。
//   - 開頭捲掉：記得的裡面剛好只有一題的結尾跟畫面一樣、它就是看板這一題，而且沒有另一題的摘要跟它相同（看板上分不出是哪一題）。
func askOnScreen(body, summary string, asks []askRecord) (ok, clipped bool) {
	same := func(a askRecord) bool { return strings.TrimSpace(a.Summary) == strings.TrimSpace(summary) }
	if seen, isClipped := clippedCommand(body); isClipped {
		matched, mine, summaries := 0, false, 0
		for _, a := range asks {
			if same(a) {
				summaries++
			}
			if strings.HasSuffix(plainText(a.Text), seen) {
				matched++
				mine = mine || same(a)
			}
		}
		return matched == 1 && mine && summaries == 1, true
	}
	if !summaryOnScreen(body, summary) {
		return false, false
	}
	shown := plainText(withoutBars(body))
	mine, other := false, false
	for _, a := range asks {
		if text := plainText(a.Text); text != "" && strings.Contains(shown, text) {
			mine = mine || same(a)
			other = other || !same(a)
		}
	}
	return mine || !other, false
}
