package platform

import (
	"strings"
	"unicode"
)

// ShareKeepDays：附件資料夾（SharesDir，看板上傳與 evergenie share 的檔）是暫存，放這麼多天（看修改時間）就清掉；
// vault 裡有引用的（任務單、待辦的附件、筆記的連結）不清（system HBK-13；給秘書的規則也照這個數字寫）。
const ShareKeepDays = 30

// ShareName keeps [A-Za-z0-9._-] and CJK letters, replaces the rest with "_", and caps the name at 80 characters.
// Shared by notify.Share and the web upload route (moved here from internal/notify).
func ShareName(base string) string {
	var b strings.Builder
	n := 0
	for _, r := range base {
		if n == 80 {
			break
		}
		switch {
		case r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'):
			b.WriteRune(r)
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		n++
	}
	return b.String()
}
