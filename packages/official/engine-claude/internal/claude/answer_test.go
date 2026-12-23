package claude

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

// 逾時後留在畫面上的確認，主人從看板回答時由引擎替他按（ECL-37、ENG-14、DEV-46 S3）。
// 按鍵順序用 testdata/spike/screens 的真實畫面：permission-dialog（1 Yes／2 Yes, and always…／3 switch to auto／4 No）、
// hook-ask-dialog（1 Yes／2 No）。

func keysOf(v *engEnv) []string {
	var out []string
	for _, c := range v.tmux.callsOf("key") {
		out = append(out, c.Arg)
	}
	return out
}

func permission() *sdk.Pending {
	return &sdk.Pending{ID: "p1", Kind: sdk.PendingKindPermission, Tool: "Bash", Summary: "touch DENY-ME"}
}

// Guards: REQ-377
func TestAnswerApprovalPressesSampleKeys(t *testing.T) {
	cases := []struct {
		screen string
		allow  bool
		want   string
	}{
		{"permission-dialog.txt", true, "1"},  // 允許只按剛好是 Yes 的那一項，不按「永遠允許」或「切換模式」
		{"permission-dialog.txt", false, "4"}, // 拒絕＝No
		{"hook-ask-dialog.txt", true, "1"},
		{"hook-ask-dialog.txt", false, "2"},
	}
	for _, c := range cases {
		v := newEngEnv(t)
		v.tmux.setAlive("code", true)
		v.tmux.setScreen("code", readScreen(t, c.screen))
		// 按數字就選定（spike 2）：確認框收掉。
		v.tmux.onKey = func(string, string) (string, bool) { return readScreen(t, "remote-control-active.txt"), true }
		p := permission()
		if c.screen == "hook-ask-dialog.txt" {
			p.Summary = "touch a-ask.txt && echo \"exit=$?\""
		}
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: c.allow, Message: "不要"}})
		if err != nil || !r.Answered {
			t.Fatalf("%s allow=%v：要答成功：%+v %v", c.screen, c.allow, r, err)
		}
		if got := keysOf(v); strings.Join(got, ",") != c.want {
			t.Fatalf("%s allow=%v：按鍵 %v，要 %s（確認框收掉就不補 Enter）", c.screen, c.allow, got, c.want)
		}
		if len(v.tmux.callsOf("paste")) != 0 {
			t.Fatal("代答不貼任何文字")
		}
	}
}

// Guards: REQ-377
func TestAnswerApprovalEnterOnlyWhenSameDialogStays(t *testing.T) {
	// 數字只移動了游標（同一個確認框、游標停在那一項）→ 補一個 Enter。
	v := newEngEnv(t)
	v.tmux.setAlive("code", true)
	screen := readScreen(t, "permission-dialog.txt")
	v.tmux.setScreen("code", screen)
	v.tmux.onKey = func(_, key string) (string, bool) {
		if key == "4" {
			moved := strings.Replace(screen, dialogCursor+" 1. Yes", "  1. Yes", 1)
			return strings.Replace(moved, "   4. No", " "+dialogCursor+" 4. No", 1), true
		}
		return readScreen(t, "remote-control-active.txt"), true
	}
	r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: permission(), Decision: &sdk.Decision{}})
	if err != nil || !r.Answered || strings.Join(keysOf(v), ",") != "4,Enter" {
		t.Fatalf("游標停在 No 還開著要補 Enter：%+v %v %v", r, err, keysOf(v))
	}
	// 按完換成另一個確認框（內容不同）→ 不補 Enter（Enter 會變成對新確認框按「Yes」）。
	v = newEngEnv(t)
	v.tmux.setAlive("code", true)
	v.tmux.setScreen("code", screen)
	v.tmux.onKey = func(string, string) (string, bool) {
		return strings.Replace(screen, "touch DENY-ME", "rm -rf build", -1), true
	}
	r, err = v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: permission(), Decision: &sdk.Decision{Allow: true}})
	if err != nil || !r.Answered || strings.Join(keysOf(v), ",") != "1" {
		t.Fatalf("換了一個確認框不能補 Enter：%+v %v %v", r, err, keysOf(v))
	}
}

// Guards: REQ-377
func TestAnswerApprovalRefusesWithoutDialog(t *testing.T) {
	for _, c := range []struct {
		name   string
		screen string
		alive  bool
		kind   sdk.PendingKind
		want   string
	}{
		{"畫面上沒有確認框（有人在別處答了）", "remote-control-active.txt", true, sdk.PendingKindPermission, sdk.AnswerNone},
		{"啟動時的信任資料夾不是權限確認", "trust-folder.txt", true, sdk.PendingKindPermission, sdk.AnswerNone},
		{"畫面上是權限確認框、不是選擇題：不代答", "permission-dialog.txt", true, sdk.PendingKindQuestion, sdk.AnswerUnsupported},
		{"session 不在", "permission-dialog.txt", false, sdk.PendingKindPermission, "gone"},
	} {
		v := newEngEnv(t)
		v.tmux.setAlive("code", c.alive)
		v.tmux.setScreen("code", readScreen(t, c.screen))
		p := permission()
		p.Kind = c.kind
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: true}})
		if err != nil || r.Answered || r.Reason != c.want {
			t.Fatalf("%s：要回 %s：%+v %v", c.name, c.want, r, err)
		}
		if len(v.tmux.callsOf("key")) != 0 {
			t.Fatalf("%s：不能按任何鍵", c.name)
		}
	}
	v := newEngEnv(t)
	if _, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: permission()}); !isCode(err, sdk.ErrorCodeInvalid) {
		t.Fatalf("沒有決定要擋：%v", err)
	}
}

// Guards: REQ-377
func TestParseConfirmDialogSamples(t *testing.T) {
	d, ok := parseConfirmDialog(readScreen(t, "permission-dialog.txt"))
	if !ok || len(d.options) != 4 || d.cursor != 1 || d.options[3].label != "No" || d.options[1].label != "Yes, and always allow access to" {
		t.Fatalf("四選一：%+v", d)
	}
	if !strings.Contains(d.body, "touch DENY-ME") || strings.Contains(d.body, dialogCursor) || strings.Contains(d.body, "Use the Bash tool") {
		t.Fatalf("body 只有確認框那一段、去掉游標：%q", d.body)
	}
	d, ok = parseConfirmDialog(readScreen(t, "hook-ask-dialog.txt"))
	if !ok || len(d.options) != 2 || d.choice(true) != 1 || d.choice(false) != 2 {
		t.Fatalf("兩選一：%+v", d)
	}
}

// 畫面上的確認框不是看板那一題（摘要對不上）：不按任何鍵，回 unsupported（確認留著，主人自己去終端機看）。
// Guards: REQ-377
func TestAnswerApprovalRefusesOtherDialog(t *testing.T) {
	v := newEngEnv(t)
	v.tmux.setAlive("code", true)
	v.tmux.setScreen("code", readScreen(t, "permission-dialog.txt"))
	p := permission()
	p.Summary = "rm -rf /tmp/something-else"
	r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: true}})
	if err != nil || r.Answered || r.Reason != sdk.AnswerUnsupported {
		t.Fatalf("對不上要回 unsupported：%+v %v", r, err)
	}
	if got := keysOf(v); len(got) != 0 {
		t.Fatalf("對不上不能按鍵：%v", got)
	}
}

// longAsk：指令比畫面高的那一題——hook 真的跑一次（記下整段指令），回看板拿到的 Pending。
func longAsk(t *testing.T, v *engEnv, command string) *sdk.Pending {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"hook_event_name": "PermissionRequest", "tool_name": "Bash", "tool_input": map[string]any{"command": command},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &hookEnv{home: v.home, host: &fakeHost{}}
	if _, code := h.run("PermissionRequest", payload); code != 0 || len(h.host.approvals) != 1 {
		t.Fatalf("hook 要問核心一次：exit=%d approvals=%d", code, len(h.host.approvals))
	}
	return &sdk.Pending{ID: "p1", Kind: sdk.PendingKindPermission, Tool: "Bash", Summary: h.host.approvals[0].Summary}
}

func longSample(t *testing.T) (screen, command string) {
	t.Helper()
	_, screen, _ = strings.Cut(readScreen(t, "permission-dialog-long-356.txt"), "\n") // 第一行是樣本說明，不在畫面上
	return screen, string(readFixture(t, "permission-dialog-long-356.command.txt"))
}

// 指令太長、確認框比畫面高：開頭捲掉了，看得到的那一段對得上整段指令就照樣替主人按。
func TestAnswerApprovalPressesWhenLongCommandIsClipped(t *testing.T) {
	screen, command := longSample(t)
	for _, c := range []struct {
		allow bool
		want  string
	}{{true, "1"}, {false, "2"}} {
		v := newEngEnv(t)
		v.tmux.setAlive("code", true)
		v.tmux.setScreen("code", screen)
		v.tmux.onKey = func(string, string) (string, bool) { return readScreen(t, "remote-control-active.txt"), true }
		p := longAsk(t, v, command)
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: c.allow}})
		if err != nil || !r.Answered || strings.Join(keysOf(v), ",") != c.want {
			t.Fatalf("allow=%v：要按 %s：%+v %v %v", c.allow, c.want, r, err, keysOf(v))
		}
	}
}

// 開頭捲掉時只要有一處對不上或分不清是哪一題，就不按任何鍵。asked 依序問，看板上是第一個。
func TestAnswerApprovalRefusesClippedDialogThatDiffers(t *testing.T) {
	screen, command := longSample(t)
	dash := strings.Repeat("╌", 40)
	_, tail, _ := strings.Cut(screen, "\n"+strings.Repeat("╌", 160)+"\n")
	for name, c := range map[string]struct {
		asked  []string
		screen string
		forget bool
	}{
		"中間差一個字":        {asked: []string{command}, screen: strings.Replace(screen, `"step-40"`, `"step-4X"`, 1)},
		"尾巴不一樣":         {asked: []string{command}, screen: strings.Replace(screen, "sort $L/exp.txt", "rm -rf $L", 1)},
		"看板那題後面還有一行":    {asked: []string{command + "\nrm -rf /srv/data"}, screen: screen},
		"另一題開頭不同尾巴一樣":   {asked: []string{command, "ssh prod 'rm -rf /srv' ; " + command}, screen: screen},
		"另一題前兩百字一樣":     {asked: []string{strings.Replace(command, `"step-40"`, `"step-XX"`, 1), command}, screen: screen},
		"看板那題對不上、別題對得上": {asked: []string{"ls", command}, screen: screen},
		"沒記到整段":         {asked: []string{command}, screen: screen, forget: true},
		"沒說有捲掉的行":       {asked: []string{command}, screen: strings.Replace(screen, " more lines", "", 1)},
		"框的上緣還在":        {asked: []string{command}, screen: strings.Repeat("─", 40) + "\n" + screen},
		"看得到的太少":        {asked: []string{command}, screen: " │ sort $L/exp.txt\n" + dash + "\n" + tail},
	} {
		v := newEngEnv(t)
		v.tmux.setAlive("code", true)
		v.tmux.setScreen("code", c.screen)
		p := longAsk(t, v, c.asked[0])
		for _, other := range c.asked[1:] {
			longAsk(t, v, other)
		}
		if c.forget {
			_ = os.RemoveAll(asksDir(v.home, "code"))
		}
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: true}})
		if err != nil || r.Answered || r.Reason != sdk.AnswerUnsupported || len(keysOf(v)) != 0 {
			t.Errorf("%s：不能按：%+v %v %v", name, r, err, keysOf(v))
		}
	}
}

// 說明很長、指令只看得到最後一小截（或全捲掉）：看得到的就是看板那題的整段才按，剛好跟看板那題一樣的字不算。
func TestAnswerApprovalClippedWithLittleCommandVisible(t *testing.T) {
	dash, more := strings.Repeat("╌", 40), "\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n ↑ 9 more lines\n esc to cancel\n"
	long := "npm ci && " + strings.Repeat("echo step && ", 20) + "\ngit push --force origin main"
	for name, c := range map[string]struct {
		asked  []string
		screen string
		want   bool
	}{
		"整段都看得到":         {[]string{"git push"}, " │ git push\n" + dash + "\n │ 說明" + more, true},
		"畫面是別題的最後一行":     {[]string{"git push", long}, " │ git push --force origin main\n" + dash + "\n │ 說明" + more, false},
		"看板那題只看得到最後一行":   {[]string{long}, " │ git push --force origin main\n" + dash + "\n │ 說明" + more, false},
		"指令全捲掉、說明裡有一樣的字": {[]string{"git status", long}, " │ 先跑 git status 看看\n │ 說明" + more, false},
		"指令全捲掉、只有這一題":    {[]string{"git status"}, " │ 先跑 git status 看看\n │ 說明" + more, false},
	} {
		v := newEngEnv(t)
		v.tmux.setAlive("code", true)
		v.tmux.setScreen("code", c.screen)
		v.tmux.onKey = func(string, string) (string, bool) { return readScreen(t, "remote-control-active.txt"), true }
		p := longAsk(t, v, c.asked[0])
		for _, other := range c.asked[1:] {
			longAsk(t, v, other)
		}
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: true}})
		if err != nil || r.Answered != c.want {
			t.Errorf("%s：answered 要 %v：%+v %v", name, c.want, r, err)
		}
	}
}

// 別題同時在等、但內容分得清楚：照樣按得到。
func TestAnswerApprovalClippedWithUnrelatedAsks(t *testing.T) {
	screen, command := longSample(t)
	v := newEngEnv(t)
	v.tmux.setAlive("code", true)
	v.tmux.setScreen("code", strings.Replace(screen, "第 40 步", "❯ 40 步", 1))
	p := longAsk(t, v, "\n"+strings.Replace(command, "第 40 步", "❯ 40 步", 1))
	p.Summary = strings.TrimSpace(p.Summary) // 核心存檔再讀回來會少掉開頭的換行
	longAsk(t, v, "ls")
	r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: true}})
	if err != nil || !r.Answered {
		t.Fatalf("要按得到：%+v %v", r, err)
	}
}

// 按完之後畫面一模一樣：可能是排在後面、結尾一樣的下一題，補 Enter 就等於沒問主人就允許它。
func TestAnswerApprovalClippedNeverPressesEnterToAllow(t *testing.T) {
	screen, command := longSample(t)
	v := newEngEnv(t)
	v.tmux.setAlive("code", true)
	v.tmux.setScreen("code", screen)
	v.tmux.onKey = func(string, string) (string, bool) { return screen, true }
	r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: longAsk(t, v, command), Decision: &sdk.Decision{Allow: true}})
	if err != nil || !r.Answered || strings.Join(keysOf(v), ",") != "1" {
		t.Fatalf("只能按 1：%+v %v %v", r, err, keysOf(v))
	}
}

// 開頭看得到時，別題也不能被當成看板那一題：前 24 字一樣、看板那題剛好是別題的開頭、前 200 字一樣。
func TestAnswerApprovalRefusesOtherDialogWithSameStart(t *testing.T) {
	long := "cd web && echo " + strings.Repeat("a", 220) + "\n"
	for name, c := range map[string]struct {
		board, other, shown string // other 空＝沒有別題
		noRecord            bool
		want                bool
	}{
		"就是看板那題":       {board: "cd web\npnpm exec playwright test --list", other: "cd web\npnpm exec playwright test --wipe", shown: "cd web\npnpm exec playwright test --list", want: true},
		"前 24 字一樣的別題":  {board: "cd web\npnpm exec playwright test --list", other: "cd web\npnpm exec playwright test --wipe", shown: "cd web\npnpm exec playwright test --wipe"},
		"看板那題是別題的開頭":   {board: "git push", other: "git push --force origin main", shown: "git push --force origin main"},
		"別題是看板那題的開頭":   {board: "git push --force origin main", other: "git push", shown: "git push --force origin main", want: true},
		"前 200 字一樣的別題": {board: long + "ls", other: long + "rm -rf /srv", shown: long + "rm -rf /srv"},
		"沒有紀錄、留著很短的別題": {board: "git status && ls", other: "ls", shown: "git status && ls", noRecord: true, want: true},
	} {
		v := newEngEnv(t)
		v.tmux.setAlive("code", true)
		rule, dash := strings.Repeat("─", 40), strings.Repeat("╌", 40)
		v.tmux.setScreen("code", rule+"\n Bash command\n"+dash+"\n │ "+strings.ReplaceAll(c.shown, "\n", "\n │ ")+"\n"+dash+"\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n esc to cancel\n")
		v.tmux.onKey = func(string, string) (string, bool) { return readScreen(t, "remote-control-active.txt"), true }
		p := longAsk(t, v, c.board)
		if c.noRecord {
			_ = os.RemoveAll(asksDir(v.home, "code"))
		}
		longAsk(t, v, c.other)
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{Allow: true}})
		if err != nil || r.Answered != c.want {
			t.Errorf("%s：answered 要 %v：%+v %v", name, c.want, r, err)
		}
	}
}

// 長指令在看板被拒之後，她改幾行（前 200 字一樣）再問：上一版的紀錄已經清掉，照樣按得到。
func TestAnswerApprovalClippedAfterDeniedRetry(t *testing.T) {
	screen, command := longSample(t)
	v := newEngEnv(t)
	v.tmux.setAlive("code", true)
	v.tmux.onKey = func(string, string) (string, bool) { return readScreen(t, "remote-control-active.txt"), true }
	for _, step := range []string{`"step-4X"`, `"step-40"`} {
		v.tmux.setScreen("code", strings.Replace(screen, `"step-40"`, step, 1))
		p := longAsk(t, v, strings.Replace(command, `"step-40"`, step, 1))
		r, err := v.e.AnswerApproval(context.Background(), &sdk.EngineAnswerApprovalRequest{Session: "code", Pending: p, Decision: &sdk.Decision{}})
		if err != nil || !r.Answered {
			t.Fatalf("%s：要按得到：%+v %v", step, r, err)
		}
	}
}

// 整段指令只在還沒結束時留著、只有主人讀得到：主人答了、動作做完、對話重開或結束就刪；壓縮不算重開。
func TestAskRecordsAreRemovedWhenSettled(t *testing.T) {
	const input = `"tool_name":"Bash","tool_input":{"command":"echo secret"}`
	for name, c := range map[string]struct {
		event, payload string
		left           int
	}{
		"動作做完":          {"PostToolUse", `{` + input + `}`, 0},
		"subagent 動作做完": {"PostToolUse", `{"agent_id":"a1",` + input + `}`, 0},
		"動作失敗":          {"PostToolUseFailure", `{` + input + `}`, 0},
		"這一輪結束（背景可能還有確認框）": {"Stop", `{}`, 1},
		"別的動作做完":           {"PostToolUse", `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, 1},
		"對話重開":             {"SessionStart", `{"source":"startup"}`, 0},
		"壓縮":               {"SessionStart", `{"source":"compact"}`, 1},
		"對話結束":             {"SessionEnd", `{"reason":"other"}`, 0},
	} {
		h := newHookEnv(t)
		h.run("PermissionRequest", []byte(`{`+input+`}`))
		fi, err := os.Stat(askFilePath(h.home, "code", "echo secret"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s：要記下來、只有主人讀得到：%v %v", name, fi, err)
		}
		h.run(c.event, []byte(c.payload))
		if got := len(openAsks(h.home, "code")); got != c.left {
			t.Errorf("%s：剩 %d 題，要 %d", name, got, c.left)
		}
	}
	h := newHookEnv(t)
	h.host.approval = &sdk.EngineHostRequestApprovalResponse{Decided: true, Decision: &sdk.Decision{Allow: true}}
	h.run("PermissionRequest", []byte(`{`+input+`}`))
	if got := len(openAsks(h.home, "code")); got != 0 {
		t.Errorf("主人在看板答了要刪：剩 %d", got)
	}
}

// 2.1.356 在指令每行前面畫「│」：很短的第一行（開頭 24 字跨行）也要認得。
func TestSummaryOnScreenIgnoresLineBars(t *testing.T) {
	if !summaryOnScreen(" Bash command\n │ cd web\n │ pnpm exec playwright test\n", "cd web\npnpm exec playwright test") {
		t.Fatal("行首的直線不算指令的字")
	}
	if summaryOnScreen(" │ cd web\n │ rm -rf dist\n", "cd web\npnpm exec playwright test") {
		t.Fatal("別的指令不能算同一題")
	}
}
