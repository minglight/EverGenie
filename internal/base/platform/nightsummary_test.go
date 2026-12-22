package platform

import (
	"strings"
	"testing"
)

// 摘要從自成一行的標記之後開始取；沒照格式寫回空的，太長會截。
func TestNightSummaryOf(t *testing.T) {
	for in, want := range map[string]string{
		"整理好了": "",
		"等一下寫【昨天的摘要】給你":                                   "",
		NightSummaryMark + "\n- 一\n- 二\n":                 "- 一\n- 二",
		"會照【昨天的摘要】寫\n\n**" + NightSummaryMark + "**\n- 一": "- 一",
	} {
		if got := NightSummaryOf(in); got != want {
			t.Fatalf("%q → %q，要 %q", in, got, want)
		}
	}
	if got := []rune(NightSummaryOf(NightSummaryMark + "\n" + strings.Repeat("字", 900))); len(got) != nightSummaryMax+1 {
		t.Fatalf("要截短：%d", len(got))
	}
}
