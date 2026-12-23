package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/minglight/evergenie/sdk"
)

// Guards: REQ-77
func TestHookNeverFailsAndServeNeedsHome(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"hook"}, strings.NewReader(""), &out, &errOut); code != 0 || out.Len() != 0 {
		t.Fatalf("hook 沒給事件也要 exit 0 且不印：%d %q", code, out.String())
	}
	t.Setenv("EVERGENIE_HOME", "")
	t.Setenv("EVERGENIE_ENGINE_SOCKET", "")
	if code := run([]string{"serve"}, strings.NewReader(""), &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "EVERGENIE_HOME") {
		t.Fatalf("serve 沒有 EVERGENIE_HOME 要失敗並說明：%d %q", code, errOut.String())
	}
	if code := run([]string{"nope"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("不認得的子指令：%d", code)
	}
}

// account-defaults（ENG-19、ECL-64）：印一個 JSON 物件，是新家第一個帳號的 engine_config；沒有 CLAUDE_CONFIG_DIR 時是預設登入。
func TestAccountDefaultsPrintsEngineConfig(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	var out, errOut bytes.Buffer
	if code := run([]string{"account-defaults"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("結束碼 %d：%s", code, errOut.String())
	}
	if got := strings.TrimSpace(out.String()); got != `{"config_dir":"~/.claude","default_login":true}` {
		t.Fatalf("沒有 CLAUDE_CONFIG_DIR：%s", got)
	}
	out.Reset()
	t.Setenv("CLAUDE_CONFIG_DIR", "/Users/someone/.claude-work")
	if code := run([]string{"account-defaults"}, strings.NewReader(""), &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != `{"config_dir":"/Users/someone/.claude-work"}` {
		t.Fatalf("有 CLAUDE_CONFIG_DIR 就照它：%d %s", code, out.String())
	}
	out.Reset()
	t.Setenv("CLAUDE_CONFIG_DIR", "relative/dir")
	if code := run([]string{"account-defaults"}, strings.NewReader(""), &out, &errOut); code == 0 || out.Len() != 0 {
		t.Fatalf("相對路徑要非 0、不印設定：%d %s", code, out.String())
	}
}

// ask（ECL-73）：stdin 一個 JSON 請求、stdout 一個 JSON 回覆，走的是同一個 Ask（不開工具、帳號照 config_dir）；
// 看不懂的請求回 2、問不到回 1，都不在 stdout 印東西。
func TestAskReadsOneRequestAndPrintsOneReply(t *testing.T) {
	bin := t.TempDir()
	record := filepath.Join(t.TempDir(), "record")
	script := "#!/bin/sh\n{ echo \"CFG:$CLAUDE_CONFIG_DIR\"; echo \"ARGS:$*\"; echo STDIN; cat; } > " + record + "\n[ -z \"$ASK_TEST_FAIL\" ] || { echo 額度用完了 >&2; exit 1; }\necho 看過了\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	cfg := t.TempDir()
	req, _ := json.Marshal(sdk.EngineAskRequest{EngineConfig: map[string]any{"config_dir": cfg}, Model: "m1", Message: "請看這段"})

	var out, errOut bytes.Buffer
	if code := run([]string{"ask"}, bytes.NewReader(req), &out, &errOut); code != 0 {
		t.Fatalf("結束碼 %d：%s", code, errOut.String())
	}
	var res sdk.EngineAskResponse
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || res.Reply != "看過了" || res.Model != "m1" {
		t.Fatalf("回覆 %q：%+v %v", out.String(), res, err)
	}
	data, _ := os.ReadFile(record)
	for _, want := range []string{"CFG:" + cfg + "\n", "--disallowedTools *", "--no-session-persistence", "STDIN\n請看這段"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("claude 收到的少了 %q：%s", want, data)
		}
	}

	for name, c := range map[string]struct {
		in   string
		code int
		want string
	}{
		"不是 JSON":   {"hello", 2, "JSON"},
		"打錯欄位":      {`{"massage":"x"}`, 2, "massage"},
		"兩個請求":      {string(req) + string(req), 2, "一次只能問一個"},
		"沒有帳號設定":    {`{"message":"x"}`, 1, "config_dir"},
		"沒有要說的話":    {`{"engine_config":{"config_dir":"/x"}}`, 1, "請提供要說的話"},
		"claude 失敗": {string(req), 1, "額度用完了"},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "claude 失敗" {
				t.Setenv("ASK_TEST_FAIL", "1")
			}
			var out, errOut bytes.Buffer
			if code := run([]string{"ask"}, strings.NewReader(c.in), &out, &errOut); code != c.code || out.Len() != 0 || !strings.Contains(errOut.String(), c.want) {
				t.Fatalf("結束碼 %d、stdout %q、stderr %q", code, out.String(), errOut.String())
			}
		})
	}
}
