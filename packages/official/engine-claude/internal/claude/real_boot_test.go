package claude

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 實機驗收（DEV-169）：用真的 tmux、真的 Claude Code 開一個新對話，家與 --add-dir 帶的資料夾都是第一次見到，
// 兩種信任框都會跳；引擎要自己認出來、替她按掉（都是設定裡列的資料夾），最後畫面停在輸入框，不會卡在啟動中。
// 平台每次改畫面的字，就用新版跑一次：
//
//	EVERGENIE_REAL_CLAUDE=<claude 執行檔> EVERGENIE_REAL_CLAUDE_CONFIG=<已登入的 CLAUDE_CONFIG_DIR> \
//	  go test ./packages/official/engine-claude/internal/claude -run TestRealClaudeBootPassesTrustDialogs -v
//
// 沒設 EVERGENIE_REAL_CLAUDE 就跳過（CI 與 make ci 不跑）。不送任何話，只開起來再關掉；
// 帳號設定裡會多記兩個暫存資料夾的信任紀錄。
func TestRealClaudeBootPassesTrustDialogs(t *testing.T) {
	bin := os.Getenv("EVERGENIE_REAL_CLAUDE")
	if bin == "" {
		t.Skip("實機驗收：設 EVERGENIE_REAL_CLAUDE=<claude 執行檔> 才跑")
	}
	configDir := os.Getenv("EVERGENIE_REAL_CLAUDE_CONFIG")
	if configDir == "" {
		t.Fatal("要設 EVERGENIE_REAL_CLAUDE_CONFIG（已登入的 CLAUDE_CONFIG_DIR）")
	}
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("找不到 tmux")
	}
	out, _ := exec.Command(bin, "--version").CombinedOutput()
	t.Logf("Claude Code：%s", strings.TrimSpace(string(out)))

	home := t.TempDir()  // 第一次見到：工作資料夾的信任框
	extra := t.TempDir() // 家外面、--add-dir 帶進來：加入資料夾的信任框
	socket := "eg-real-boot-test"
	t.Cleanup(func() { _ = exec.Command(tmuxBin, "-L", socket, "kill-server").Run() })

	var mu sync.Mutex
	var logs []string
	e := NewEngine(EngineDeps{
		Home: home, HookBin: "/usr/bin/true", ClaudeBin: bin,
		Tmux: &ExecTmux{Bin: tmuxBin, DefaultSocket: socket, ScriptDir: t.TempDir()},
		Log: func(s string) {
			mu.Lock()
			defer mu.Unlock()
			logs = append(logs, s)
			t.Log("引擎：" + s)
		},
	})
	ctx := context.Background()
	_, err = e.Start(ctx, &sdk.EngineStartRequest{
		Name: "realboot", Agent: "code", Account: "real",
		EngineConfig: map[string]any{"config_dir": configDir, "tmux_socket": socket},
		Rules:        []sdk.PolicyRule{{Action: sdk.ActionClassRead, Scope: extra}},
	})
	if err != nil {
		t.Fatalf("開不起來：%v", err)
	}
	t.Cleanup(func() { _, _ = e.Stop(ctx, &sdk.EngineStopRequest{Name: "realboot"}) })

	var screen string
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		if screen, err = e.d.Tmux.Capture("realboot"); err != nil {
			continue
		}
		if _, box := inputBox(screen); box && !isTrustScreen(screen) && !looseTrustScreen(screen) {
			break
		}
	}
	if _, box := inputBox(screen); !box || isTrustScreen(screen) || looseTrustScreen(screen) {
		t.Fatalf("90 秒內沒有過框、看不到輸入框（卡在啟動中）：\n%s", screen)
	}
	mu.Lock()
	defer mu.Unlock()
	pressed := map[string]bool{}
	for _, l := range logs {
		if strings.Contains(l, "替她按了 Yes") {
			for _, d := range []string{home, extra} {
				if strings.Contains(l, resolveDir(d)) || strings.Contains(l, d) {
					pressed[filepath.Base(d)] = true
				}
			}
		}
	}
	if !pressed[filepath.Base(home)] || !pressed[filepath.Base(extra)] {
		t.Fatalf("兩個框（工作資料夾、--add-dir）都要是引擎自己按掉的：%v", logs)
	}
	if got, err := e.ListBootPrompts(ctx, &sdk.EngineListBootPromptsRequest{}); err != nil || len(got.Prompts) != 0 {
		t.Fatalf("過了框就不該有登記給主人的提示：%v %+v", err, got)
	}
}
