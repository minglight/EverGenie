package sdk

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// 送進秘書對話的文字（人或秘書打的字）在引擎與核心之間共用的規則（DEV-182）。引擎送出前照 CleanTyped、SafeLeading 改寫
// （鎖上的家另把 @ 換全形）；核心拿原文去對對話紀錄時兩邊都先過 TypedKey，改寫過的字才對得上。

// CleanTyped：拿掉 C0 控制字元（保留 \n、\t；\r\n 與單獨的 \r 換成 \n）、DEL、C1 控制字元與不是 UTF-8 的位元組。
// 括號貼上的內容裡有 ESC[201~ 會提早結束貼上、後面變成真的按鍵，所以送出前一律先清。
func CleanTyped(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		switch {
		case r == utf8.RuneError && size == 1:
			continue // 不是 UTF-8（例：單獨的 0x9b，8 位元的 CSI）
		case r == '\r':
			b.WriteByte('\n')
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// invisibleLead：開頭要拿掉的字——空白、換行、全形空白，以及 BOM 與零寬字（看不見，卻會讓「第一個字」不是畫面上的第一個字）。
func invisibleLead(r rune) bool {
	switch r {
	case '\uFEFF', '\u200B', '\u200C', '\u200D', '\u2060':
		return true
	}
	return unicode.IsSpace(r)
}

// TrimTypedLead 拿掉開頭的空白、換行、全形空白、BOM 與零寬字。
func TrimTypedLead(text string) string { return strings.TrimLeftFunc(text, invisibleLead) }

// typedWide 是開頭會被平台當成指令的半形字與換上的全形字：/ 斜線指令、! 終端機指令、# 寫進記憶檔。
var typedWide = [][2]string{{"/", "／"}, {"!", "！"}, {"#", "＃"}}

// SafeLeading 拿掉開頭看不見的字；第一個字是 /、!、# 就換成全形 ／、！、＃（平台送出前自己也會去掉開頭的空白，
// 所以只補空白擋不住）。
func SafeLeading(text string) string {
	text = TrimTypedLead(text)
	for _, p := range typedWide {
		if rest, ok := strings.CutPrefix(text, p[0]); ok {
			return p[1] + rest
		}
	}
	return text
}

// typedNarrow 把送出時可能換過的全形字換回半形（SafeLeading 換的開頭，加上鎖上的家整段換的 ＠）。
var typedNarrow = strings.NewReplacer("／", "/", "！", "!", "＃", "#", "＠", "@")

// TypedKey 是比對用的正規化：CleanTyped、拿掉開頭看不見的字，並把 ／！＃＠ 當成 /!#@。原文與對話紀錄裡的字兩邊都過這裡再比。
func TypedKey(text string) string {
	return typedNarrow.Replace(TrimTypedLead(CleanTyped(text)))
}
