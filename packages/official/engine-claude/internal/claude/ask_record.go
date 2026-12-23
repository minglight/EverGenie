package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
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

// forgetAsked：引擎替主人按完看板那一題，紀錄就不留（拒絕不會有「動作做完」的事件，留著會讓她改幾行再問時分不清）。
func forgetAsked(home, session, summary string) {
	for _, a := range openAsks(home, session) {
		if a.is(summary) {
			_ = os.Remove(askFilePath(home, session, a.Text))
		}
	}
}

// is：這一題的摘要就是看板上那一題的（核心存檔再讀回來會少掉頭尾的空白）。
func (a askRecord) is(summary string) bool {
	return strings.TrimSpace(a.Summary) == strings.TrimSpace(summary)
}

// askOnScreen：畫面上的確認框是不是看板那一題（summary）。clipped＝框比畫面高、指令開頭捲掉，只對得到後半段。
// 記得的不只一題的摘要（前 200 字）跟看板那一題相同：看板上分不出是哪一題，一律不算。
//   - 開頭捲掉：記得的裡面剛好只有一題的結尾跟畫面一樣，而且它就是看板這一題（看得到的太少時，要整段都看得到）。
//   - 開頭看得到：摘要的開頭在框裡（summaryOnScreen），而且整段都在框裡的那些題，最長的是看板這一題
//     （看板是「git push」、畫面是「git push --force」時，兩題都「在框裡」，畫面上的是長的那題）。
func askOnScreen(body, summary string, asks []askRecord) (ok, clipped bool) {
	seen, clipped := clippedCommand(body)
	if !clipped && !summaryOnScreen(body, summary) {
		return false, false
	}
	shown := plainText(withoutBars(body))
	summaries, matched, tail := 0, 0, false
	// 沒有紀錄的（這版上線前就掛著的）用摘要自己算。
	mine, other := 0, 0
	if text := plainText(summary); strings.Contains(shown, text) {
		mine = len(text)
	}
	for _, a := range asks {
		text, same := plainText(a.Text), a.is(summary)
		if same {
			summaries++
		}
		if clipped && strings.HasSuffix(text, seen) {
			matched++
			tail = tail || same && seen != "" && (utf8.RuneCountInString(seen) >= clippedMin || text == seen)
		}
		if !strings.Contains(shown, text) {
			continue
		}
		if same {
			mine = max(mine, len(text))
		} else {
			other = max(other, len(text))
		}
	}
	if clipped {
		return matched == 1 && tail && summaries == 1, true
	}
	return summaries <= 1 && mine >= other, false
}
