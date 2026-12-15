package platform

import (
	"encoding/hex"
	"regexp"
	"strings"
	"time"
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

// 附件資料夾裡的名字都是「前綴-原檔名」，前綴讓同名的檔不會互蓋。產生的兩種寫法與解析放在一起（DEV-175，system GBK-8）：
//   - 看板上傳（board/upload.go）：<20060102-150405>-<4 位小寫十六進位>-<清過的原檔名>
//   - evergenie share（notify.Share）：<ULID，26 個 Crockford base32 大寫字>-<ShareName(原檔名)>
var (
	uploadSharePrefix = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{4}-`)
	idSharePrefix     = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}-`)
)

// UploadShareName 是看板上傳的附件名字；part 是已經清過的原檔名。
func UploadShareName(now time.Time, salt [2]byte, part string) string {
	return now.Format("20060102-150405") + "-" + hex.EncodeToString(salt[:]) + "-" + part
}

// IDShareName 是 evergenie share 的附件名字。
func IDShareName(base string) string { return NewID() + "-" + ShareName(base) }

// ShareOriginalName 去掉上面兩種前綴、回原檔名（清過的）；不是這兩種寫法就原樣回。
func ShareOriginalName(name string) string {
	for _, p := range []*regexp.Regexp{uploadSharePrefix, idSharePrefix} {
		if loc := p.FindStringIndex(name); loc != nil && loc[1] < len(name) {
			return name[loc[1]:]
		}
	}
	return name
}
