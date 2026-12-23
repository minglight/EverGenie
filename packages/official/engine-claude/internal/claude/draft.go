package claude

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 還在打的那段（ECL-61，DEV-150）：平台要等整則訊息（連同後面的工具參數）生成完才寫進對話記錄，
// 秘書「先回一句再叫工具」的那句在畫面上 2～4 秒就出現、進記錄卻要 10 秒以上。跟隨對話時從畫面抓出
// 最後一段還沒進記錄的話，當成 draft 先送給看板；正式那則寫進記錄後看板換掉。

const draftBullet = "⏺ "

// 工具的狀態字（新版畫面圓點後面、或縮兩格接在話後面）：不是秘書說的話。
// 後面一定接數字（「Ran 2 shell commands」「Searched for 3 patterns」），英文的話剛好用 Read、Did 開頭不會誤判。
const draftStatusWords = `(Ran|Running|Read|Reading|Wrote|Writing|Edited|Editing|Updated|Updating|Searched|Searching|Listed|Listing|Fetched|Fetching|Called|Calling|Created|Creating|Did|Doing) (for )?\d`

// 畫面上縮兩格、但不是秘書說的話：工具的狀態與結果。
var draftStatusLine = regexp.MustCompile(`^  (⎿|… |` + draftStatusWords + `)`)

// 「⏺ Bash(…)」（舊版畫面）、「⏺ Running 1 shell command…」（新版）是工具，不是話。
var draftToolCall = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_.:-]*\(|` + draftStatusWords + `)`)

// 平台自己的通知（「⏺ Agent "查文件" finished · 6m 43s」；名字太長會折行，所以只看開頭）：不是話。
var draftNotice = regexp.MustCompile(`^(Agent|Background command|Background task) "`)

// 轉圈那行（「✽ Ideating… (3s · ↓ 20 tokens)」；圓點閃爍時可能只剩縮排）：有它才是秘書正在忙。
// 做完的那行（「✻ Crunched for 17s」）沒有「…」。
var draftSpinner = regexp.MustCompile(`^(\S |  )?[A-Z][a-z]+…`)

// 畫面上跟話擠在同一行、但不是話的字（WEB-171 雜訊）：話後面的「 · summary」標記，
// 和隔一大段空白靠右的狀態字（「No changes this session」「+50 files edited before this session (show)」）。
// 只切認得的狀態字：表格、對齊的程式碼也會有一大段空白，不能切。「 · summary」剛好折到下一行時切不掉（少見，接受）。
var draftTrailer = regexp.MustCompile(`\S\s{3,}(\S.*(this session|\(show\)))\s*$`)

func cleanDraftLine(line string) string {
	if loc := draftTrailer.FindStringIndex(line); loc != nil {
		_, size := utf8.DecodeRuneInString(line[loc[0]:])
		line = line[:loc[0]+size]
	}
	return strings.TrimSuffix(strings.TrimRight(line, " "), " · summary")
}

// 整行靠右的狀態字：前面空了一大段。
var draftRightAligned = regexp.MustCompile(`^\s{20,}\S`)

// draftFromScreen 從畫面（tmux capture-pane 的純文字）找最後一個主人輸入（❯ 開頭）之後、最後一段秘書說的話；
// 沒有、或秘書沒在忙（沒有轉圈那行：做完、被中斷、等主人回答）就回空字串。輸入框（最後一條分隔線以下）不算。新版畫面的工具標題（「⏺ Adding … to the journal」）
// 看起來跟話一樣，靠下一行接著「⎿」認出來。
func draftFromScreen(screen string) string {
	lines := strings.Split(strings.ReplaceAll(screen, "\r", ""), "\n")
	end := len(lines)
	// 輸入框上面那條分隔線：從下往上找第二條（輸入框上下各一條）。
	seps := 0
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "────") {
			seps++
			if seps == 2 {
				end = i
				break
			}
		}
	}
	lines = withoutSidePane(lines[:end])
	start := 0
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "❯ ") {
			start = i + 1
			break
		}
	}
	busy := false
	for _, line := range lines[start:] {
		if draftSpinner.MatchString(line) {
			busy = true
		}
	}
	if !busy {
		return ""
	}
	var last, cur []string // last：上一段確定是話的；cur：正在看的這段（nil＝不在話裡）
	keep := func() {
		if cur != nil {
			last = cur
		}
		cur = nil
	}
	for _, line := range lines[start:] {
		if draftRightAligned.MatchString(line) {
			continue // 靠右的狀態字（「+50 files edited before this session (show)」）：不是話，也不打斷這段
		}
		line = cleanDraftLine(line)
		switch {
		case strings.HasPrefix(line, draftBullet):
			keep()
			rest := strings.TrimRight(strings.TrimPrefix(line, draftBullet), " ")
			if !draftToolCall.MatchString(rest) && !draftNotice.MatchString(rest) {
				cur = []string{rest}
			}
		case cur == nil:
		case strings.HasPrefix(line, "  ⎿"):
			cur = nil // 圓點那段下面直接接結果（不管折了幾行）：是工具標題
		case strings.TrimSpace(line) == "":
			cur = append(cur, "")
		case strings.HasPrefix(line, "  ") && !draftStatusLine.MatchString(line):
			cur = append(cur, strings.TrimRight(strings.TrimPrefix(line, "  "), " "))
		default:
			// 工具狀態、轉圈、其他第一格開頭的行：這段話到這裡結束。
			keep()
		}
	}
	keep()
	return joinWrapped(last)
}

// 右邊開著檔案或差異時（她的畫面分成左右兩半），至少要有這麼多行、直線至少在第幾格，才當成分割線。
const (
	sidePaneMinLines = 8
	sidePaneMinCol   = 20
)

// withoutSidePane 只留左半邊的對話：右邊的窗格跟對話擠在同一行，不切掉的話檔案內容會被當成她說的話
// （作者 2026-12-23：泡泡裡跳出角色卡的字）。九成以上的行在同一格有「│」、轉圈那行也有，才算左右分割：
// 沒分割時轉圈那行不會有「│」，所以對話裡的表格、程式碼不會被切。lines 是輸入框以上的整個畫面。
func withoutSidePane(lines []string) []string {
	if len(lines) < sidePaneMinLines {
		return lines
	}
	bars := make([][]barCell, len(lines))
	count := map[int]int{}
	for i, l := range lines {
		bars[i] = barCells(l)
		for _, b := range bars[i] {
			count[b.col]++
		}
	}
	col := -1
	for c, n := range count {
		if c >= sidePaneMinCol && (col < 0 || n > count[col] || n == count[col] && c < col) {
			col = c
		}
	}
	if col < 0 || count[col]*10 < len(lines)*9 {
		return lines
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		// 少數字的寬度可能跟終端機算的不同：切在離分割線最近的那條。整行沒有「│」的（整行寬的提示）照留。
		best := -1
		out[i] = l
		for _, b := range bars[i] {
			if d := abs(b.col - col); best < 0 || d < best {
				best, out[i] = d, l[:b.at]
			}
		}
		if best != 0 && draftSpinner.MatchString(l) {
			return lines
		}
	}
	return out
}

type barCell struct{ col, at int } // 在畫面上第幾格、在字串裡第幾個 byte

func barCells(l string) []barCell {
	var out []barCell
	col, prev, joined := 0, 0, false // prev：前一個字佔幾格；joined：前面是 ZWJ，這個字併進前一個
	for i, r := range l {
		if r == '│' {
			out = append(out, barCell{col, i})
		}
		w := cellWidth(r)
		switch {
		case r == 0xFE0F: // 前一個字改用彩色圖示畫，佔兩格
			if prev == 1 {
				col, prev = col+1, 2
			}
			continue
		case r == 0x200D:
			joined = true
			continue
		case joined || w == 0:
			joined = false
			continue
		}
		col, prev = col+w, w
	}
	return out
}

// cellWidth：這個字在終端機佔幾格（對過 tmux）。
func cellWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me) || r >= 0x1F3FB && r <= 0x1F3FF: // 組合字、膚色
		return 0
	case r >= 0xFF61 && r <= 0xFFDC || r >= 0xFFE8 && r <= 0xFFEE: // 半形片假名這類
		return 1
	case isWide(r) || unicode.Is(unicode.Hangul, r) || r >= 0x1F300 && r <= 0x1FAFF || unicode.Is(wideSymbols, r):
		return 2
	}
	return 1
}

// wideSymbols：U+2xxx 裡佔兩格的圖示（✅ ❌ ⭐ ⚡ 這些；Unicode East Asian Width＝W）。
var wideSymbols = &unicode.RangeTable{R16: []unicode.Range16{
	{0x231A, 0x231B, 1}, {0x23E9, 0x23EC, 1}, {0x23F0, 0x23F0, 1}, {0x23F3, 0x23F3, 1}, {0x25FD, 0x25FE, 1},
	{0x2614, 0x2615, 1}, {0x2648, 0x2653, 1}, {0x267F, 0x267F, 1}, {0x2693, 0x2693, 1}, {0x26A1, 0x26A1, 1},
	{0x26AA, 0x26AB, 1}, {0x26BD, 0x26BE, 1}, {0x26C4, 0x26C5, 1}, {0x26CE, 0x26CE, 1}, {0x26D4, 0x26D4, 1},
	{0x26EA, 0x26EA, 1}, {0x26F2, 0x26F3, 1}, {0x26F5, 0x26F5, 1}, {0x26FA, 0x26FA, 1}, {0x26FD, 0x26FD, 1},
	{0x2705, 0x2705, 1}, {0x270A, 0x270B, 1}, {0x2728, 0x2728, 1}, {0x274C, 0x274C, 1}, {0x274E, 0x274E, 1},
	{0x2753, 0x2755, 1}, {0x2757, 0x2757, 1}, {0x2795, 0x2797, 1}, {0x27B0, 0x27B0, 1}, {0x27BF, 0x27BF, 1},
	{0x2B1B, 0x2B1C, 1}, {0x2B50, 0x2B50, 1}, {0x2B55, 0x2B55, 1},
}}

func abs(n int) int { return max(n, -n) }

// joinWrapped 把畫面折行接回來：空行是分段、清單項目各自一行；其他折行兩邊都是中文或碰到全形標點就直接黏，否則補一個空白。
func joinWrapped(lines []string) string {
	var b strings.Builder
	prevBlank := true
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case t == "":
			if !prevBlank {
				b.WriteString("\n\n")
			}
			prevBlank = true
			continue
		case prevBlank:
		case draftListItem.MatchString(t):
			b.WriteByte('\n')
		case needsSpace(b.String(), t):
			b.WriteByte(' ')
		}
		b.WriteString(t)
		prevBlank = false
	}
	return strings.TrimSpace(b.String())
}

var draftListItem = regexp.MustCompile(`^([-*•]|\d+[.)]) `)

func needsSpace(before, next string) bool {
	r := []rune(strings.TrimRight(before, " "))
	n := []rune(next)
	if len(r) == 0 || len(n) == 0 {
		return false
	}
	a, z := r[len(r)-1], n[0]
	if isWidePunct(a) || isWidePunct(z) {
		return false
	}
	return !(isWide(a) && isWide(z))
}

func isWidePunct(r rune) bool { return (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) }

func isWide(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

// draftKey 只留字母、數字與漢字，用來比對畫面上的話跟記錄裡的是不是同一段（畫面會拿掉 markdown 符號、重新折行）。
func draftKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// draftCovered：這段話已經在記錄裡（是這一輪某則秘書文字的一部分）。
func draftCovered(draft string, said []string) bool {
	k := draftKey(draft)
	if k == "" {
		return true
	}
	for _, s := range said {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}
