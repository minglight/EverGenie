package claude

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 畫面辨識只有三個用途（ECL-N3）：啟動時的信任資料夾對話框、送 Enter 前的確認框檢查、
// 逾時後替主人在原生確認框或選擇題上按（ECL-37、ECL-58）。
// 關鍵字來自 testdata/spike/screens；其他畫面（Remote Control 已啟用等）都不算。
//
// 平台的畫面字一律不分大小寫比（DEV-169）：2.1.341 把 footer 從「Enter to confirm · Esc to cancel」改成小寫
// 「enter to confirm · esc to cancel」，只認大寫的話信任框認不出來、新對話全卡在啟動中。比對平台的字都經過
// hasPrefixFold／containsFold／equalFold，不要直接用 strings.HasPrefix／Contains／==。

// hasPrefixFold：s 以 prefix 開頭（不分大小寫）。
func hasPrefixFold(s, prefix string) bool {
	return strings.HasPrefix(strings.ToLower(s), strings.ToLower(prefix))
}

// containsFold：s 裡有 sub（不分大小寫）。
func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// equalFold：兩段字一樣（不分大小寫）。
func equalFold(a, b string) bool { return strings.EqualFold(a, b) }

// trustYesOptions：信任框第二個選項的寫法。工作資料夾第一次啟動是「Yes, I trust this folder」（trust-folder.txt）；
// 2.1.326 起 --add-dir 帶進沒用過的資料夾另外跳「Adding a new directory」，選項是「Yes, add it」（trust-add-dir.txt）。
// 兩種都是第一項 No、第二項 Yes，答法一樣（↓＋Enter）。2.1.337 起 --add-dir 那個框的 No 改寫成「No, start without it」
// （footer 也從 Esc to cancel 變 Esc to exit，trust-add-dir-337.txt）：平台每次改一點字就認不得、整台的秘書卡在啟動中，
// 所以 trustCursor 不再只認寫死的字，改看框的樣子（標題問資料夾＋No、Yes 兩項），見 trustCursor。
// 2.1.341 起 footer 改成小寫（trust-folder-341.txt、trust-add-dir-341.txt）。鍵存小寫，查的時候先轉小寫。
var trustYesOptions = map[string]bool{"yes, i trust this folder": true, "yes, add it": true}

// isTrustScreen：啟動時的信任對話框（預設選項是 No 那一項）。
// 只認畫面最底下、一行一行長成對話框的樣子：最後幾行裡有「Enter to confirm」那一行，緊接在它上面是 No、Yes 兩項。
// 對話區引用到這些字（秘書在回覆裡說明這個框，底下還有輸入框）不算：以前只要整個畫面有關鍵字就算，
// 秘書引用了「trust this folder」「No, exit」就被當成卡住，主人在看板按了只會把 ↓＋Enter 打進她的輸入框。
// 格式照 2.1.309（trust-folder.txt）、2.1.326（trust-add-dir.txt）、2.1.337（trust-add-dir-337.txt）、
// 2.1.341（trust-folder-341.txt、trust-add-dir-341.txt）錄的樣本，換版本要重錄一份。
func isTrustScreen(screen string) bool {
	_, ok := trustCursor(screen)
	return ok
}

// trustCursor：畫面是信任框時回游標停在哪一項（true＝Yes 那一項；主人在終端機按過 ↓ 就會這樣）。
func trustCursor(screen string) (onYes bool, ok bool) {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	n := len(lines)
	// footer 下面可能多一行提示（例如「Press Ctrl-C again to exit」），所以看最後三行。
	for i := n - 1; i >= 2 && i >= n-3; i-- {
		if !hasPrefixFold(lines[i], "Enter to confirm") {
			continue
		}
		no, yes := lines[i-2], lines[i-1]
		noCur, yesCur := strings.HasPrefix(no, "❯"), strings.HasPrefix(yes, "❯")
		no = strings.TrimSpace(strings.TrimPrefix(no, "❯"))
		yes = strings.TrimSpace(strings.TrimPrefix(yes, "❯"))
		if noCur == yesCur {
			return false, false
		}
		// 錄過的寫法直接認；沒錄過的（平台改了字）要 No、Yes 開頭，而且框裡有問資料夾的標題才算（權限確認框的選項有編號，
		// 標題也不一樣，不會被當成信任框）。
		if equalFold(no, "No, exit") && trustYesOptions[strings.ToLower(yes)] {
			return yesCur, true
		}
		if !isNoLabel(no) || !isYesLabel(yes) || !hasTrustHeader(lines[:i-2]) {
			return false, false
		}
		return yesCur, true
	}
	return false, false
}

// looseTrustScreen：畫面看起來是信任框、但跟 isTrustScreen 認得的格式對不上（平台改了選項的寫法，例如加了編號）：
// 有 No 開頭的選項行、而且沒有輸入框（對話區引用這些字時底下有輸入框），再加上二擇一：
// 框裡有問資料夾的標題（isTrustHeader），或選項正好是「No, exit」而且看得到「trust」。
// 只認「No, …」加任意「trust」會把改檔確認框（「3. No, and tell Claude what to do differently」、diff 裡有 trust 字樣）、
// 計畫確認框（「No, keep planning」）都當成信任框，看板就一直誤報。
// 只用來「不要往裡面貼字」和「讓主人知道」，絕不拿來按鍵。
// 只看畫面最底下那一段（looseTrustTail 行非空行）、而且 No 那一項要自己是一個選項行；畫面是認得的別種框
// （權限確認、選擇題、清單裡的平台選單）就不算——那些框開著時也沒有輸入框，對話區提到信任框的字不能把它們蓋掉。
func looseTrustScreen(screen string) bool {
	if isTrustScreen(screen) {
		return false
	}
	if containsFold(screen, "Do you want to proceed?") || findBlocker(screen) != nil {
		return false
	}
	if _, ok := parseQuestionDialog(screen); ok {
		return false
	}
	if _, hasBox := inputBox(screen); hasBox {
		return false
	}
	var tail []string
	for _, l := range strings.Split(screen, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			tail = append(tail, t)
		}
	}
	if len(tail) > looseTrustTail {
		tail = tail[len(tail)-looseTrustTail:]
	}
	option, exit, header, trust := false, false, false, false
	for _, l := range tail {
		option = option || looseNoExit.MatchString(l)
		exit = exit || looseNoExitOld.MatchString(l)
		header = header || isTrustHeader(l)
		trust = trust || containsFold(l, "trust")
	}
	return option && (header || exit && trust)
}

const looseTrustTail = 14

// looseNoExit：No 那一項自己一行（「No」或「No, …」，前面可以有游標、編號；2.1.337 起是「No, start without it」）。
var looseNoExit = regexp.MustCompile(`(?i)^(` + dialogCursor + `)?\s*(\d+[.)]\s*)?No(, .+)?$`)

// looseNoExitOld：2.1.326 以前的「No, exit」自己一行（前面可以有游標、編號）。
var looseNoExitOld = regexp.MustCompile(`(?i)^(` + dialogCursor + `)?\s*(\d+[.)]\s*)?No, exit$`)

// isNoLabel／isYesLabel：信任框選項的開頭（去掉游標之後；有編號的不算，那是別種框或沒錄過的格式）。
func isNoLabel(l string) bool  { return equalFold(l, "No") || hasPrefixFold(l, "No, ") }
func isYesLabel(l string) bool { return equalFold(l, "Yes") || hasPrefixFold(l, "Yes, ") }

// trustHeaderLoose：沒錄過的信任框標題（例「Adding new directories:」）：一行、冒號結尾、講的是工作區、資料夾。
var trustHeaderLoose = regexp.MustCompile(`(?i)^(accessing|adding|add|trust)\b.*\b(workspace|director(y|ies)|folders?)\b.*:$`)

// isTrustHeader：這一行（已去掉前後空白）是信任框的標題。
func isTrustHeader(l string) bool {
	return slices.ContainsFunc(trustHeaders, func(h string) bool { return equalFold(h, l) }) || trustHeaderLoose.MatchString(l)
}

// hasTrustHeader：最後一條橫線之後（就是這個框裡）有信任框的標題。畫面上沒有橫線就不算：
// 框的範圍分不出來，往上掃會掃到對話區引用的「Adding a new directory:」，把底下別種 No／Yes 框當成信任框按下去。
func hasTrustHeader(lines []string) bool {
	r := lastRule(lines)
	return r >= 0 && slices.ContainsFunc(lines[r+1:], isTrustHeader)
}

// lastRule：最後一條整行都是橫線的行（信任框的上緣）；沒有回 -1。lines 已去掉前後空白、沒有空行。
func lastRule(lines []string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Trim(lines[i], "─") == "" {
			return i
		}
	}
	return -1
}

// isConfirmDialog：畫面上有等著人按的確認框。這時送 Enter 可能變成「允許」或「離開」。
func isConfirmDialog(screen string) bool {
	if isTrustScreen(screen) || looseTrustScreen(screen) {
		return true
	}
	return containsFold(screen, "Do you want to proceed?") && containsFold(screen, "1. Yes")
}

// confirmDialog 是畫面上原生確認框的選項（ECL-37）：options 照畫面上的編號；cursor 是游標（❯）停的那一項（0＝看不到）；
// body 是確認框那一段（從最後一條橫線到選項，去掉游標），按鍵之後拿來判斷還是不是同一個確認框。
type confirmDialog struct {
	options []dialogOption
	cursor  int
	body    string
}

type dialogOption struct {
	n     int
	label string
}

const dialogCursor = "❯"

var optionLine = regexp.MustCompile(`^\s*(` + dialogCursor + `)?\s*(\d+)\.\s+(\S.*?)\s*$`)

// parseConfirmDialog：權限確認框（不含啟動時的信任資料夾）。樣本：testdata/spike/screens/permission-dialog.txt（四選一）、
// hook-ask-dialog.txt（動手前檢查要主人確認的兩選一）、permission-dialog-341.txt（2.1.341：footer 小寫，前面多了 tab to amend…）。
// 只看「Do you want to proceed?」之後到「Esc to cancel」那一行之間的編號行（不分大小寫）。
// summaryOnScreen：看板顯示的摘要（指令或檔名的開頭）出現在確認框裡（去掉空白比，畫面會折行）。沒有摘要就不擋。
func summaryOnScreen(body, summary string) bool {
	want := []rune(plainText(summary))
	if len(want) == 0 {
		return true
	}
	if len(want) > 24 {
		want = want[:24]
	}
	return strings.Contains(plainText(body), string(want)) || strings.Contains(plainText(withoutBars(body)), string(want))
}

// plainText 拿掉空白（畫面會折行）與「❯」（confirmDialog.body 已經把它換成空白），兩邊都這樣處理再比。
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || string(r) == dialogCursor {
			return -1
		}
		return r
	}, s)
}

// withoutBars 拿掉每行最前面的一條「│」（2.1.356 的確認框在指令每行前面畫的直線）；指令自己的「│」留著。
func withoutBars(body string) string {
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(strings.TrimSpace(l), "│")
	}
	return strings.Join(lines, "\n")
}

// clippedMin：指令開頭被捲掉時，畫面上至少要看得到這麼多字（去空白後）才拿來認是哪一題。
const clippedMin = 64

// moreLines：確認框比畫面高時平台寫的「↑ 12 more lines」。
var moreLines = regexp.MustCompile(`(?i)^\s*↑\s*\d+ more lines?\s*$`)

// clippedCommand：確認框比畫面高、指令開頭被捲掉（permission-dialog-long-356.txt）時，回畫面上看得到的那一段指令
// （plainText）。指令上下各有一條「╌」：開頭被捲掉時只剩下面那條；兩條都在、或框的上緣（─）還看得到，就不是被捲掉。
func clippedCommand(body string) (string, bool) {
	lines := strings.Split(body, "\n")
	bottom, dashes := -1, 0
	for i, l := range lines {
		if isDashLine(l) {
			bottom = i
			dashes++
		}
	}
	if dashes != 1 || isRuleLine(lines[0]) || !slices.ContainsFunc(lines, moreLines.MatchString) {
		return "", false
	}
	seen := plainText(withoutBars(strings.Join(lines[:bottom], "\n")))
	return seen, utf8.RuneCountInString(seen) >= clippedMin
}

// isDashLine：整行都是「╌」（確認框裡指令上下的虛線）。
func isDashLine(l string) bool {
	t := strings.TrimSpace(l)
	return t != "" && strings.Trim(t, "╌") == ""
}

func parseConfirmDialog(screen string) (confirmDialog, bool) {
	if isTrustScreen(screen) || !isConfirmDialog(screen) {
		return confirmDialog{}, false
	}
	lines := strings.Split(screen, "\n")
	q := -1
	for i, l := range lines {
		if containsFold(l, "Do you want to proceed?") {
			q = i
		}
	}
	if q < 0 {
		return confirmDialog{}, false
	}
	top := 0
	for i := q; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" && strings.Trim(t, "─") == "" {
			top = i
			break
		}
	}
	d := confirmDialog{}
	end := len(lines)
	for i := q + 1; i < len(lines); i++ {
		l := lines[i]
		if containsFold(l, "Esc to cancel") {
			end = i
			break
		}
		m := optionLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		d.options = append(d.options, dialogOption{n: n, label: m[3]})
		if m[1] != "" {
			d.cursor = n
		}
	}
	body := make([]string, 0, end-top)
	for _, l := range lines[top:end] {
		body = append(body, strings.TrimRight(strings.ReplaceAll(l, dialogCursor, " "), " "))
	}
	d.body = strings.Join(body, "\n")
	return d, len(d.options) > 0
}

// questionDialog 是畫面上原生的選擇題（AskUserQuestion，ECL-58）。樣本：testdata/spike/screens/question-dialog.txt、
// question-dialog-sidepane.txt（右邊有她開著的檔案，每行「│」後面是別的東西）。
// 「☐ 小標」那一行開始、到「Enter to select · ↑/↓ to navigate」那一行；選項是編號行（說明在下一行縮排），
// 「N. Type something.」是自己打字、「N. Chat about this」不是答案。tabs＝小標那一行有好幾題（多題一起問，要一題一題切）。
// 2.1.341（DEV-169，question-dialog-341.txt、question-dialog-tabs-341.txt、question-dialog-typed-341.txt）：
// 小標那一行改成「Ask · 小標」（多題是「Ask  小標1   小標2   Submit」，沒有 ☐）；打字那一項改成「Type something else」、
// 沒有「Chat about this」；footer 小寫，游標停在打字那一項時 enter to select 變成 enter to submit。
type questionDialog struct {
	options []dialogOption
	cursor  int
	typeN   int
	body    string
	tabs    bool
}

const questionChat = "Chat about this"

// questionTypes：自己打字的那一項，2.1.341 以前是「Type something.」，之後是「Type something else」。逐字比（不分大小寫），
// 模型自己出的「Type something custom」這種選項不算。
var questionTypes = []string{"Type something.", "Type something else"}

// questionFooters：選擇題最後一行（跟「↑/↓」同一行）。游標停在打字那一項時是 submit（2.1.341，question-dialog-typed-341.txt）。
var questionFooters = []string{"Enter to select", "Enter to submit"}

// questionHeader：2.1.341 起選擇題的小標行「Ask · 小標」或多題的「Ask  小標1   小標2   Submit」（之前是「☐ 小標」）。
var questionHeader = regexp.MustCompile(`(?i)^\s*Ask(\s+·\s+|\s{2,})\S`)

// isTypeLabel：自己打字的那一項（「Type something.」「Type something else」）。
func isTypeLabel(label string) bool {
	return slices.ContainsFunc(questionTypes, func(t string) bool { return equalFold(label, t) })
}

// isRuleLine：一整行都是橫線（框的上緣）。
func isRuleLine(l string) bool {
	t := strings.TrimSpace(l)
	return t != "" && strings.Trim(t, "─") == ""
}

// isQuestionFooter：這一行是選擇題的最後一行。
func isQuestionFooter(l string) bool {
	return strings.Contains(l, "↑/↓") && slices.ContainsFunc(questionFooters, func(f string) bool { return containsFold(l, f) })
}

// beforeSidePane：一行裡「│」以後是右邊別的窗格（選項行、小標行用）。行首就是「│」的（題目框）不切。
func beforeSidePane(l string) string {
	if i := strings.Index(l, "│"); i > 0 {
		return l[:i]
	}
	return l
}

func parseQuestionDialog(screen string) (questionDialog, bool) {
	lines := strings.Split(screen, "\n")
	end := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if isQuestionFooter(beforeSidePane(lines[i])) {
			end = i
			break
		}
	}
	if end < 0 {
		return questionDialog{}, false
	}
	// 選項從尾行往上找，只收連續遞減到 1 的編號行（N、N-1…1）：題目或說明裡的「1. …」清單不會被當成選項。
	var opts []dialogOption
	cursor, first := 0, -1
	for i := end - 1; i >= 0; i-- {
		m := optionLine.FindStringSubmatch(beforeSidePane(lines[i]))
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil || (len(opts) > 0 && n != opts[0].n-1) {
			continue
		}
		opts = append([]dialogOption{{n: n, label: strings.TrimSpace(m[3])}}, opts...)
		if m[1] != "" {
			cursor = n
		}
		if n == 1 {
			first = i
			break
		}
	}
	if first < 0 {
		return questionDialog{}, false
	}
	// 小標在選擇題框裡：往上找到框的上緣（一整行橫線）就停，對話區裡像小標的字（TodoWrite 的 ☐、「Ask  …」）不算。
	top := -1
	for i := first; i >= 0; i-- {
		l := beforeSidePane(lines[i])
		if strings.ContainsAny(l, "☐☒✔") || questionHeader.MatchString(l) {
			top = i
			break
		}
		if isRuleLine(l) {
			break
		}
	}
	if top < 0 {
		return questionDialog{}, false
	}
	d := questionDialog{options: opts, cursor: cursor}
	for _, o := range opts {
		if isTypeLabel(o.label) {
			d.typeN = o.n
		}
	}
	head := beforeSidePane(lines[top])
	d.tabs = strings.Count(head, "☐")+strings.Count(head, "☒")+strings.Count(head, "✔") > 1 || containsFold(head, "Submit")
	// body：小標到第一個選項之間（題目），比對看板那一題用。
	body := make([]string, 0, first-top)
	for _, l := range lines[top:first] {
		body = append(body, strings.TrimRight(l, " "))
	}
	d.body = strings.Join(body, "\n")
	return d, true
}

// sameQuestion：兩次抓的畫面選項都一樣（游標不算；題目另外用 questionOnScreen 比，右邊窗格會變不能整段比）。
func sameQuestion(a, b questionDialog) bool {
	if len(a.options) != len(b.options) {
		return false
	}
	for i := range a.options {
		if a.options[i] != b.options[i] {
			return false
		}
	}
	return true
}

// labelOf：編號 n 那一項現在畫面上寫的字（沒有回空字串）。
func (d questionDialog) labelOf(n int) string {
	for _, o := range d.options {
		if o.n == n {
			return o.label
		}
	}
	return ""
}

// pick：答案剛好是哪個選項的標籤（「Type something.」「Chat about this」不算）。找不到回 0。
func (d questionDialog) pick(answer string) int {
	answer = strings.TrimSpace(answer)
	for _, o := range d.options {
		if isTypeLabel(o.label) || equalFold(o.label, questionChat) {
			continue
		}
		if o.label == answer {
			return o.n
		}
	}
	return 0
}

// questionOnScreen：看板那一題的題目開頭出現在畫面上的選擇題裡（去掉空白與框線比，畫面會折行、右邊可能有別的窗格，只比前 16 個字）。
func questionOnScreen(body, text string) bool {
	strip := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '│' {
				return -1
			}
			return r
		}, s)
	}
	want := []rune(strip(text))
	if len(want) == 0 {
		return false
	}
	if len(want) > 16 {
		want = want[:16]
	}
	return strings.Contains(strip(body), string(want))
}

// choice：允許＝標籤剛好是「Yes」的那一項（不選「Yes, and always allow…」「switch to auto mode」這種會改設定的）；
// 拒絕＝標籤是「No」或以「No,」「No 」開頭的那一項（都不分大小寫）。找不到回 0。
func (d confirmDialog) choice(allow bool) int {
	for _, o := range d.options {
		if allow && equalFold(o.label, "Yes") {
			return o.n
		}
		if !allow && (equalFold(o.label, "No") || hasPrefixFold(o.label, "No,") || hasPrefixFold(o.label, "No ")) {
			return o.n
		}
	}
	return 0
}

// trustHeaders：信任框第一行的標題，下一行就是問的資料夾（trust-folder.txt、trust-add-dir.txt）。
var trustHeaders = []string{"Accessing workspace:", "Adding a new directory:"}

// trustDirNext：信任框路徑下一行的開頭（2.1.309 trust-folder.txt、2.1.326 trust-add-dir.txt）。
// 路徑太長被折成兩行時，下一行是路徑的後半，對不上這些就當認不出來。
var trustDirNext = []string{"Quick safety check", "This session hasn't"}

// trustDir：信任框問的是哪個資料夾（標題下一個非空行）；認不出來回空字串（之後一律交給主人回答，不自動按）。
// 只在 isTrustScreen 為真時用。半截路徑可能剛好切在列過的資料夾結尾（列 /a/b、實際 /a/bcd），所以這些都當認不出來：
// 下一行不是說明句（被折行）、有省略號（被截斷）、長度碰到框的寬度（最上面那條橫線，可能被切）。
// 只在最後一條橫線之後（框裡）找標題：對話區引用的信任框字樣上面的資料夾不是框真的在問的；沒有橫線就認不出來。
func trustDir(screen string) string {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	r := lastRule(lines)
	if r < 0 {
		return ""
	}
	width := utf8.RuneCountInString(lines[r])
	for i := len(lines) - 3; i > r; i-- {
		if !isTrustHeader(lines[i]) {
			continue
		}
		dir, next := lines[i+1], lines[i+2]
		ok := filepath.IsAbs(dir) && !strings.Contains(dir, "…") && !strings.Contains(dir, "...") &&
			(width == 0 || utf8.RuneCountInString(dir) < width-2)
		// 沒錄過的說明句只在路徑沒有空白時採用：資料夾名有空白、在空白處折行，後半可能長得像一句話。
		ok = ok && (slices.ContainsFunc(trustDirNext, func(p string) bool { return hasPrefixFold(next, p) }) ||
			!strings.Contains(dir, " ") && isSentence(next))
		if !ok {
			return ""
		}
		return filepath.Clean(dir)
	}
	return ""
}

// isSentence：路徑下一行是沒錄過的說明句（平台改了寫法），不是折行的路徑後半：至少四個字、句號或問號結尾、第一個字沒有斜線。
func isSentence(l string) bool {
	words := strings.Fields(l)
	return len(words) >= 4 && !strings.Contains(words[0], "/") && strings.ContainsAny(l[len(l)-1:], ".?")
}

// dirListed：dir 是主人設定裡本來就列的資料夾（或在它底下）。listed 要是乾淨的絕對路徑。
func dirListed(dir string, listed []string) bool {
	if dir == "" {
		return false
	}
	for _, l := range listed {
		if dir == l || strings.HasPrefix(dir, l+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
