package platform

import "strings"

// 夜間清掉對話之前，請秘書把昨天的事寫成幾行（DEV-186，主人 2026-12-22：清除之後想看到前一天的摘要）。
// 夜間整理（tasks 的 job）與凌晨補清（session）用同一段要求；回覆由 session 在清掉之前讀走（SES-80）。

// NightSummaryMark 是摘要那則回覆的第一行；沒有這一行就當成沒寫，不亂抓別的話。
const NightSummaryMark = "【昨天的摘要】"

// nightSummaryMax 是摘要最多留幾個字：看板卡片與開場都會帶，不能太長。
const nightSummaryMax = 600

// NightSummaryAsk 是請她寫摘要的那段。
const NightSummaryAsk = "最後一則回覆請這樣寫（系統會存起來，清掉這段對話之後放在看板最上面給主人看，你明天開場也讀得到；不會推播）：\n" +
	"第一行只寫「" + NightSummaryMark + "」，下面 1 到 5 行，每行「- 」開頭，用白話寫昨天到現在：跟主人聊了什麼、做完什麼、還沒做完或在等主人的是什麼。" +
	"提到單號附一句白話；夜間整理本身不用寫；沒有特別的事就只寫一行「- 沒有特別的事」。"

// NightSummaryOf 從一則回覆取出摘要；沒有照格式寫回空字串。
func NightSummaryOf(reply string) string {
	lines := strings.Split(reply, "\n")
	at := -1
	for i, line := range lines { // 標記要自己一行；前面先提到這幾個字的不算，取最後一個
		if strings.Trim(strings.TrimSpace(line), "*# ") == NightSummaryMark {
			at = i
		}
	}
	if at < 0 {
		return ""
	}
	r := []rune(strings.TrimSpace(strings.Join(lines[at+1:], "\n")))
	if len(r) > nightSummaryMax {
		r = append(r[:nightSummaryMax], '…')
	}
	return string(r)
}
