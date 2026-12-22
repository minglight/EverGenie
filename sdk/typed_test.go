package sdk

import "testing"

// 送給秘書的文字：開頭看不見的字拿掉、/ ! # 換全形；比對時改寫前後對得上（DEV-182）。
func TestSafeLeadingAndTypedKey(t *testing.T) {
	for in, want := range map[string]string{
		"/export x":      "／export x",
		" /model sonnet": "／model sonnet",
		"\n/permissions": "／permissions",
		"\u3000\t /x":    "／x",
		"\uFEFF\u200B/x": "／x",
		"!x":             "！x",
		"#x":             "＃x",
		"看 /tmp":         "看 /tmp",
		"／已經是全形":         "／已經是全形",
		"![a](/share/b)": "！[a](/share/b)",
	} {
		if got := SafeLeading(in); got != want {
			t.Errorf("SafeLeading(%q) = %q，要 %q", in, got, want)
		}
	}
	for _, original := range []string{"/x", "!x", "#x", "![a](/share/b)", "  寄到 kid@example.org 給我"} {
		sent := SafeLeading(CleanTyped(original))
		locked := typedLockAt(sent)
		for _, typed := range []string{sent, locked} {
			if TypedKey(typed) != TypedKey(original) {
				t.Errorf("%q 送出成 %q 要對得上原文", original, typed)
			}
		}
	}
	if got := CleanTyped("a\x1b[201~b\r\nc\x9bd\x7f"); got != "a[201~b\ncd" {
		t.Errorf("CleanTyped：%q", got)
	}
}

func typedLockAt(s string) string {
	out := []rune{}
	for _, r := range s {
		if r == '@' {
			r = '＠'
		}
		out = append(out, r)
	}
	return string(out)
}
