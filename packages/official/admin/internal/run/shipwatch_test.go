package run

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 上線程式的心跳停超過 10 分鐘：通知主人一次；又動了再停才會再說。剛睡醒看到舊的心跳、沒裝過上線程式都不說。
func TestShipSilenceIsReported(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte("[admin]\nrepo = \"/nowhere\"\nrelease_state = \""+state+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 3, 10, 0, 0, 0, time.UTC)
	var sent []*sdk.NotifySendRequest
	s := NewService(newMemVault(), home, nil, io.Discard)
	s.Now = func() time.Time { return now }
	s.Notify = func(_ context.Context, r *sdk.NotifySendRequest) error { sent = append(sent, r); return nil }
	round := func(after time.Duration, want int, what string) {
		t.Helper()
		now = now.Add(after)
		if err := s.Round(context.Background(), TargetAll); err != nil {
			t.Fatal(err)
		}
		if len(sent) != want {
			t.Fatalf("%s：通知了 %d 次，要 %d 次", what, len(sent), want)
		}
	}
	beat := func() {
		if err := os.MkdirAll(filepath.Join(state, "ship"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, "ship", ShipBeatName), []byte(`{"at":"`+now.Format(time.RFC3339)+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	round(0, 0, "沒裝過")
	beat()
	round(9*time.Minute, 0, "還不到 10 分鐘")
	round(6*time.Hour, 0, "剛睡醒")
	beat()
	round(5*time.Minute, 0, "醒來後又動了")
	round(6*time.Minute, 0, "第一次看到停了")
	round(5*time.Minute, 1, "再看還是停著")
	round(time.Hour, 1, "同一次只說一次")
	again := NewService(newMemVault(), home, nil, io.Discard) // 家重開：記憶體沒了
	again.Now, again.Notify = s.Now, s.Notify
	s = again
	round(time.Minute, 1, "重開後第一次看到")
	round(time.Hour, 1, "重開也不再說同一次")
	if err := os.Rename(filepath.Join(state, "ship", ShipBeatName), filepath.Join(state, "ship", "moved")); err != nil {
		t.Fatal(err)
	}
	round(time.Hour, 1, "停掉時把心跳檔搬走了：不看")
	if m := sent[0]; m.Category != sdk.CategoryApprove || !m.Urgent || !strings.Contains(m.Title, "上線程式沒有在動") {
		t.Errorf("要會推的那種：%+v", m)
	}
	beat()
	round(time.Minute, 1, "好了")
	round(20*time.Minute, 1, "又停")
	round(5*time.Minute, 2, "再說一次")
	beat()
	round(-2*time.Hour, 2, "時鐘往回跳，第一次看到")
	round(5*time.Minute, 3, "心跳還停在未來的那個時間＝沒有在動")
}
