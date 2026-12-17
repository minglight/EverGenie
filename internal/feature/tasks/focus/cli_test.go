package focus

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/app/cmdline"
	"github.com/minglight/evergenie/sdk"
)

// 指令只用 sdk 的 client：開一個真的 unix socket 掛真的服務。
func TestFocusCommandsThroughCLI(t *testing.T) {
	src := &source{
		tasks:     []*sdk.Task{important("SEC-1", 1), important("SEC-2", 2)},
		reminders: []*sdk.Reminder{{ID: "R-7", Content: "繳費", Status: sdk.ReminderStatusTodo, ImportanceEffective: sdk.PriorityLevelNormal}},
	}
	m, _ := newModule(t, "", src)
	dir, err := os.MkdirTemp("/tmp", "hg-")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "api.sock")
	sctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- sdk.Serve(sctx, sock, map[string]any{"focus": &service{m: m}}) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		_ = os.RemoveAll(dir)
	})
	var c *sdk.Client
	for i := 0; i < 500 && c == nil; i++ {
		if conn, err := net.Dial("unix", sock); err == nil {
			conn.Close()
			c = sdk.Dial(sock)
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if c == nil {
		t.Fatal("socket never accepted a connection")
	}
	run := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := cmdline.Run(context.Background(), args, c, cmdline.IO{In: strings.NewReader(""), Out: &out, Err: &errb}, Commands(), "用法\n")
		return code, out.String(), errb.String()
	}
	t.Setenv("EVERGENIE_AGENT", "")
	if code, out, errb := run("focus", "add", "R-7"); code != 0 || !strings.Contains(out, "R-7") || !strings.Contains(out, `"how":"owner"`) {
		t.Fatalf("focus add 照編號找到待辦：%d %s %s", code, out, errb)
	}
	if code, out, errb := run("focus", "list"); code != 0 || !strings.Contains(out, "SEC-1") || !strings.Contains(out, "R-7") {
		t.Fatalf("focus list：%d %s %s", code, out, errb)
	}
	// 秘書（EVERGENIE_AGENT）拿掉主人放的被擋；她照主人的話放的、自動挑的可以換。
	t.Setenv("EVERGENIE_AGENT", "code")
	if code, _, errb := run("focus", "remove", "R-7"); code == 0 || !strings.Contains(errb, "主人自己放進今天三件") {
		t.Fatalf("秘書拿掉主人放的：%d %s", code, errb)
	}
	if code, out, errb := run("focus", "remove", "SEC-1"); code != 0 || !strings.Contains(out, "SEC-2") {
		t.Fatalf("秘書換掉自動挑的：%d %s %s", code, out, errb)
	}
	if code, out, errb := run("focus", "add", "--help"); code != 0 || !strings.Contains(out+errb, "只有主人說了才放進來或拿掉") {
		t.Fatalf("--help 印規則：%d %s %s", code, out, errb)
	}
}
