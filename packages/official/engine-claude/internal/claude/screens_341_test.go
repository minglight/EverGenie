package claude

import (
	"reflect"
	"strings"
	"testing"
)

// DEV-169：Claude Code 2.1.341 把確認框的 footer 改成小寫（enter to confirm · esc to cancel／esc to exit）。
// 只認大寫「Enter to confirm」的時候，信任框認不出來，新對話全卡在啟動中、也沒通知主人。
// 樣本是 2026-12-10 用 2.1.341 實機錄的（testdata/spike/screens/*-341.txt）。

// 兩種信任框（工作資料夾、--add-dir）都認得：問的資料夾、游標位置都對。
func TestTrust341Recognised(t *testing.T) {
	cases := []struct{ file, dir string }{
		{"trust-folder-341.txt", "/tmp/hg-spike/run"},
		{"trust-add-dir-341.txt", "/tmp/hg-spike/run/extra"},
	}
	for _, c := range cases {
		screen := readScreen(t, c.file)
		if !strings.Contains(screen, "enter to confirm") {
			t.Fatalf("%s：樣本應該是小寫的 footer", c.file)
		}
		if onYes, ok := trustCursor(screen); !ok || onYes {
			t.Errorf("%s：要認得、游標在 No：onYes=%v ok=%v", c.file, onYes, ok)
		}
		if onYes, ok := trustCursor(cursorOnYes(screen)); !ok || !onYes {
			t.Errorf("%s：游標移到 Yes 也要認得：onYes=%v ok=%v", c.file, onYes, ok)
		}
		if got := trustDir(screen); got != c.dir {
			t.Errorf("%s：問的資料夾 %q，要 %q", c.file, got, c.dir)
		}
		if looseTrustScreen(screen) {
			t.Errorf("%s：認得的框不能再算成「格式對不上」", c.file)
		}
		if !isConfirmDialog(screen) {
			t.Errorf("%s：框開著時送話要先擋下", c.file)
		}
	}
}

// 設定裡列的資料夾照樣替她按 Yes（↓＋Enter），新對話自己過框，不會卡在啟動中。
func TestTrust341ListedAutoTrusted(t *testing.T) {
	for _, c := range []struct{ file, dir string }{
		{"trust-folder-341.txt", "/tmp/hg-spike/run"},
		{"trust-add-dir-341.txt", "/tmp/hg-spike/run/extra"},
	} {
		v := newEngEnv(t)
		repo := t.TempDir()
		listedRepo(t, v, repo)
		v.start("code", nil)
		v.tmux.setScreen("code", strings.Replace(readScreen(t, c.file), c.dir+"\n", repo+"\n", 1))
		v.e.scanBoot("code", true)
		if keys := keysOf(v); !reflect.DeepEqual(keys, []string{"Down", "Enter"}) {
			t.Errorf("%s：要替她按 ↓＋Enter：%v", c.file, keys)
		}
		if got := promptsOf(t, v); len(got) != 0 {
			t.Errorf("%s：自己按掉了就不用登記給主人：%+v", c.file, got)
		}
	}
}

// 大小寫怎麼換都一樣認得（平台下次再改大小寫也不會整台卡住）。
func TestTrustScreenIgnoresCase(t *testing.T) {
	screen := readScreen(t, "trust-folder.txt")
	for _, variant := range []string{strings.ToUpper(screen), strings.ToLower(screen)} {
		if onYes, ok := trustCursor(variant); !ok || onYes {
			t.Errorf("換了大小寫也要認得：onYes=%v ok=%v\n%s", onYes, ok, variant)
		}
	}
}

// 權限確認框：選項照讀、允許按 1、拒絕按 4；框的範圍停在小寫的「esc to cancel」那一行，不會一路收到畫面最底下。
func TestPermission341Parsed(t *testing.T) {
	screen := readScreen(t, "permission-dialog-341.txt")
	if !isConfirmDialog(screen) || isTrustScreen(screen) || looseTrustScreen(screen) {
		t.Fatal("2.1.341 的權限確認框要算確認框、不是信任框")
	}
	d, ok := parseConfirmDialog(screen)
	if !ok {
		t.Fatal("要讀得出權限確認框")
	}
	var labels []string
	for _, o := range d.options {
		labels = append(labels, o.label)
	}
	if len(d.options) != 4 || d.options[0].label != "Yes" || d.options[3].label != "No" || d.cursor != 1 {
		t.Fatalf("選項或游標不對：%q cursor=%d", labels, d.cursor)
	}
	if got := d.choice(true); got != 1 {
		t.Errorf("允許要按 1：%d", got)
	}
	if got := d.choice(false); got != 4 {
		t.Errorf("拒絕要按 4：%d", got)
	}
	if strings.Contains(d.body, "esc to cancel") || !strings.Contains(d.body, "touch spike-a.txt") {
		t.Errorf("框的範圍要從上緣到 footer 之前：\n%s", d.body)
	}
}

// 選擇題（一題）：小標「Ask · Pick」、打字那一項是「Type something else」。
func TestQuestion341Parsed(t *testing.T) {
	d, ok := parseQuestionDialog(readScreen(t, "question-dialog-341.txt"))
	if !ok {
		t.Fatal("要讀得出 2.1.341 的選擇題")
	}
	if len(d.options) != 3 || d.cursor != 1 || d.typeN != 3 || d.tabs {
		t.Fatalf("選項、游標、打字那一項或多題判斷不對：%+v", d)
	}
	if !questionOnScreen(d.body, "Pick one") {
		t.Errorf("題目要在框裡：%q", d.body)
	}
	if got := d.pick("Beta"); got != 2 {
		t.Errorf("答 Beta 要按 2：%d", got)
	}
	if got := d.pick("Type something else"); got != 0 {
		t.Errorf("打字那一項不是答案：%d", got)
	}
}

// 兩題一起問：小標行「Ask  Pick   Color   Submit」算多題（引擎不代答，交給主人）。
func TestQuestion341Tabs(t *testing.T) {
	d, ok := parseQuestionDialog(readScreen(t, "question-dialog-tabs-341.txt"))
	if !ok || !d.tabs {
		t.Fatalf("要認出是多題：ok=%v %+v", ok, d)
	}
}

// 按了打字那一項、貼上字之後：footer 變成「enter to submit」也還是同一題，看得出字進了那一行，才補 Enter。
func TestQuestion341Typed(t *testing.T) {
	d, ok := parseQuestionDialog(readScreen(t, "question-dialog-typed-341.txt"))
	if !ok {
		t.Fatal("游標在打字那一項時（enter to submit）也要讀得出選擇題")
	}
	if !typedInto(d, 3, "gamma delta") {
		t.Fatalf("要看得出字進了第 3 項：%+v", d)
	}
	before, _ := parseQuestionDialog(readScreen(t, "question-dialog-341.txt"))
	// 主人打的字剛好以「Type som」開頭：還沒打字時那一行就是「Type something else」，不能當成字進去了。
	if typedInto(before, 3, "Type something else please") {
		t.Fatal("還沒打字（Type something else）不能算打進去了")
	}
}

// 打字那一項逐字比：模型自己出的「Type something custom」是一般選項，不是自己打字。
func TestTypeLabelIsExact(t *testing.T) {
	for _, l := range []string{"Type something.", "Type something else", "type something else"} {
		if !isTypeLabel(l) {
			t.Errorf("%q 是打字那一項", l)
		}
	}
	for _, l := range []string{"Type something custom", "Type something", "Typed"} {
		if isTypeLabel(l) {
			t.Errorf("%q 不是打字那一項", l)
		}
	}
}

// 選擇題的小標要在框裡：框上緣（整行橫線）上面的對話區有一行像小標的字，底下是別種「enter to select」選單，不能當成選擇題。
func TestQuestionHeaderNotAboveBoxRule(t *testing.T) {
	screen := "⏺ 排程表：\n  Ask  Who   When\n  ☐ 寫測試\n────────────────────────────────────────\n  Ready to code?\n  ❯ 1. Yes\n    2. No\n\n  ↑/↓ to navigate · enter to select · esc to cancel\n"
	if d, ok := parseQuestionDialog(screen); ok {
		t.Fatalf("框外的字不是選擇題的小標：%+v", d)
	}
}

// 換模型時平台問的那一題改成小寫也認得（ECL-71）。
func TestSwitchPromptLowercase(t *testing.T) {
	if !hasSwitchPrompt("  switch model?\n  ❯ 1. Yes\n    2. No\n") {
		t.Fatal("小寫的「switch model?」也要認得")
	}
}

// 清單裡的平台選單 footer 變小寫也認得、照樣判斷是擋住的（2.1.341 起「Enter to confirm」是小寫）。
func TestBlockerLowercaseFooter(t *testing.T) {
	menu := "  Teach auto mode about your environment?\n  ❯ 1. Yes\n    2. Not now\n    3. Don't show again\n  enter to confirm · esc to cancel\n"
	at := findBlocker(menu)
	if at == nil || !at.atBottom() {
		t.Fatalf("小寫 footer 的選單要認得、算在最底下：%+v", at)
	}
}
