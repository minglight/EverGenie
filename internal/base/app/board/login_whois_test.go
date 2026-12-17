package board

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
)

// 2026-12-17：名單上的筆電開頁還是被要密碼。認裝置那一層要扛得住「一開頁十幾個請求同時問、偶爾一次問不到」。

var (
	errWhoisDown = errors.New("tailscale 沒回")
	whoisT0      = time.Date(2026, 12, 17, 9, 17, 52, 0, time.UTC)
)

func macNode() *whoisNode { return &whoisNode{ID: "nMAC", Name: "work-laptop"} }

// waitWaiters：等到這個位址正在問、而且有 n 個請求在等結果（同步點，不用 sleep）。
func waitWaiters(t *testing.T, c *whoisCache, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		call := c.inflight[" "+laptopIP]
		ok := call != nil && call.waiters >= n
		c.mu.Unlock()
		if ok {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("等不到 %d 個請求排上", n)
}

// 一開頁同時一堆請求：同一個位址只跑一次 CLI，大家拿同一個結果。
func TestWhoisConcurrentLookupsRunOnce(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	c := &whoisCache{run: func(context.Context, string, string) (*whoisNode, error) {
		calls.Add(1)
		<-release
		return macNode(), nil
	}}
	const n = 15
	var wg sync.WaitGroup
	got := make([]*whoisNode, n)
	for i := range got {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			got[i] = c.lookup(context.Background(), laptopIP, "", whoisT0)
		}(i)
	}
	waitWaiters(t, c, n-1)
	close(release)
	wg.Wait()
	if k := calls.Load(); k != 1 {
		t.Fatalf("同時 %d 個請求跑了 %d 次 CLI，要 1 次", n, k)
	}
	for i, g := range got {
		if g == nil || g.ID != "nMAC" {
			t.Fatalf("第 %d 個請求拿到 %+v，要 nMAC", i, g)
		}
	}
}

// 第一個去問的暫時問不到：在等的請求拿到之前認到的；沒認到過就是 nil。
func TestWhoisWaitersGetKeptNodeWhenLeaderFails(t *testing.T) {
	for _, tc := range []struct {
		name  string
		known bool
	}{{"認到過", true}, {"沒認到過", false}} {
		t.Run(tc.name, func(t *testing.T) {
			release := make(chan struct{})
			fail := false
			c := &whoisCache{run: func(context.Context, string, string) (*whoisNode, error) {
				if fail {
					<-release
					return nil, errWhoisDown
				}
				return macNode(), nil
			}}
			if tc.known {
				c.lookup(context.Background(), laptopIP, "", whoisT0)
			}
			fail = true
			at := whoisT0.Add(2 * whoisTTL)
			var wg sync.WaitGroup
			got := make([]*whoisNode, 4)
			for i := range got {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					got[i] = c.lookup(context.Background(), laptopIP, "", at)
				}(i)
			}
			waitWaiters(t, c, len(got)-1)
			close(release)
			wg.Wait()
			for i, g := range got {
				if tc.known && (g == nil || g.ID != "nMAC") {
					t.Fatalf("第 %d 個拿到 %+v，要沿用 nMAC", i, g)
				}
				if !tc.known && g != nil {
					t.Fatalf("第 %d 個拿到 %+v，沒認到過要 nil", i, g)
				}
			}
		})
	}
}

// 在等結果的請求被取消（瀏覽器關頁）：馬上回，不卡住。
func TestWhoisWaiterCancelReturns(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	c := &whoisCache{run: func(context.Context, string, string) (*whoisNode, error) {
		<-release
		return macNode(), nil
	}}
	go c.lookup(context.Background(), laptopIP, "", whoisT0)
	// 先等上面那個佔好「去問」的位置：不然後開的那個可能先跑、變成去問的（run 不看 ctx），取消就收不回來。
	waitWaiters(t, c, 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *whoisNode, 1)
	go func() { done <- c.lookup(ctx, laptopIP, "", whoisT0) }()
	waitWaiters(t, c, 1)
	cancel()
	select {
	case n := <-done:
		if n != nil {
			t.Fatalf("沒認到過、被取消時拿到 %+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("被取消的請求卡住了")
	}
}

// 剛認到的，下一次暫時問不到不能蓋成「認不出」；留一筆紀錄，10 分鐘內同一個位址不再記。
func TestWhoisFailureKeepsRecentNode(t *testing.T) {
	fail := false
	var logged []whoisFailure
	c := &whoisCache{
		run: func(context.Context, string, string) (*whoisNode, error) {
			if fail {
				return nil, errWhoisDown
			}
			return macNode(), nil
		},
		onFail: func(f whoisFailure) { logged = append(logged, f) },
	}
	if n := c.lookup(context.Background(), laptopIP, "", whoisT0); n == nil {
		t.Fatal("第一次就該認到")
	}
	fail = true
	if n := c.lookup(context.Background(), laptopIP, "", whoisT0.Add(2*whoisTTL)); n == nil || n.ID != "nMAC" {
		t.Fatalf("認到過的、暫時問不到時拿到 %+v，要照舊是 nMAC", n)
	}
	if len(logged) != 1 || logged[0].Kept == nil || !errors.Is(logged[0].Err, errWhoisDown) {
		t.Fatalf("問不到要留一筆「沿用」紀錄，留了 %+v", logged)
	}
	// 10 秒後再問、還是問不到：照舊算認到的，但不再記。
	if n := c.lookup(context.Background(), laptopIP, "", whoisT0.Add(2*whoisTTL+whoisMissTTL)); n == nil {
		t.Fatal("暫時問不到時照舊要算認到")
	}
	if len(logged) != 1 {
		t.Fatalf("同一個位址 %s 內只記一筆，記了 %d 筆", whoisStaleTTL, len(logged))
	}
	// 太久沒認到就不算了，也再記一筆。
	if n := c.lookup(context.Background(), laptopIP, "", whoisT0.Add(2*whoisTTL+whoisStaleTTL)); n != nil {
		t.Fatalf("超過 %s 沒認到過還算 %+v", whoisStaleTTL, n)
	}
	if len(logged) != 2 || logged[1].Kept != nil {
		t.Fatalf("過了 %s 要再記一筆「認不出」，記了 %+v", whoisStaleTTL, logged)
	}
}

// 同一個位址認到另一台：馬上換成新的，不沿用舊的。
func TestWhoisNewNodeReplacesOld(t *testing.T) {
	id := "nMAC"
	c := &whoisCache{run: func(context.Context, string, string) (*whoisNode, error) {
		return &whoisNode{ID: id}, nil
	}}
	c.lookup(context.Background(), laptopIP, "", whoisT0)
	id = "nOTHER"
	if n := c.lookup(context.Background(), laptopIP, "", whoisT0.Add(whoisTTL)); n == nil || n.ID != "nOTHER" {
		t.Fatalf("認到另一台時拿到 %+v", n)
	}
}

// tailscaled 明確說沒有這個位址：不重問、不沿用舊的；10 秒內不再問，之後再問。
func TestWhoisNoPeerIsDefinite(t *testing.T) {
	var calls atomic.Int32
	gone := false
	var logged []whoisFailure
	c := &whoisCache{
		run: func(context.Context, string, string) (*whoisNode, error) {
			calls.Add(1)
			if gone {
				return nil, nil // 跟 errWhoisNoPeer 同一回事
			}
			return macNode(), nil
		},
		onFail: func(f whoisFailure) { logged = append(logged, f) },
	}
	c.lookup(context.Background(), laptopIP, "", whoisT0)
	gone = true
	at := whoisT0.Add(whoisTTL)
	if n := c.lookup(context.Background(), laptopIP, "", at); n != nil {
		t.Fatalf("說沒有這個位址還沿用 %+v", n)
	}
	if calls.Load() != 2 {
		t.Fatalf("說沒有就不重問：跑了 %d 次，要 2 次", calls.Load())
	}
	if len(logged) != 1 || !errors.Is(logged[0].Err, errWhoisNoPeer) || logged[0].Kept != nil {
		t.Fatalf("紀錄：%+v", logged)
	}
	c.lookup(context.Background(), laptopIP, "", at.Add(whoisMissTTL-time.Second))
	if calls.Load() != 2 {
		t.Fatalf("%s 內不再問：跑了 %d 次", whoisMissTTL, calls.Load())
	}
	c.lookup(context.Background(), laptopIP, "", at.Add(whoisMissTTL))
	if calls.Load() != 3 {
		t.Fatalf("%s 後要再問：跑了 %d 次", whoisMissTTL, calls.Load())
	}
}

// 第一次暫時問不到、再問一次成功：當作認到，不留紀錄。
func TestWhoisRetriesOnce(t *testing.T) {
	var calls atomic.Int32
	logged := 0
	c := &whoisCache{
		run: func(context.Context, string, string) (*whoisNode, error) {
			if calls.Add(1) == 1 {
				return nil, errWhoisDown
			}
			return macNode(), nil
		},
		onFail: func(whoisFailure) { logged++ },
	}
	if n := c.lookup(context.Background(), laptopIP, "", whoisT0); n == nil || n.ID != "nMAC" {
		t.Fatalf("再問一次成功要認到，拿到 %+v", n)
	}
	if calls.Load() != whoisTries || logged != 0 {
		t.Fatalf("問了 %d 次、紀錄 %d 筆；要 %d 次、0 筆", calls.Load(), logged, whoisTries)
	}
}

// 問的時候出事（panic）：這個位址不能一直卡著，下一個請求照樣能問。
func TestWhoisPanicDoesNotWedge(t *testing.T) {
	boom := true
	c := &whoisCache{run: func(context.Context, string, string) (*whoisNode, error) {
		if boom {
			panic("boom")
		}
		return macNode(), nil
	}}
	func() {
		defer func() { _ = recover() }()
		c.lookup(context.Background(), laptopIP, "", whoisT0)
	}()
	boom = false
	done := make(chan *whoisNode, 1)
	go func() { done <- c.lookup(context.Background(), laptopIP, "", whoisT0.Add(whoisMissTTL)) }()
	select {
	case n := <-done:
		if n == nil {
			t.Fatal("出事之後再問要認得到")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("出事之後這個位址卡住了")
	}
}

// 使用者情境：名單上的裝置認到一次之後 whois 暫時問不到，照樣免密碼。
func TestLoginTrustedDeviceSurvivesWhoisHiccup(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	if w := serve(e, req(http.MethodPost, authPrefix+"trust_device", "{}", phoneIP)); w.Code != http.StatusOK {
		t.Fatalf("加進名單：%d %s", w.Code, w.Body.String())
	}
	rewriteWeb(t, e, loginOnWeb)
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP)); w.Code == http.StatusUnauthorized {
		t.Fatal("名單上的裝置要免密碼")
	}
	e.m.whois.run = func(context.Context, string, string) (*whoisNode, error) { return nil, errWhoisDown }
	e.m.d.Clock.(*platform.FakeClock).Advance(2 * whoisTTL)
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP)); w.Code == http.StatusUnauthorized {
		t.Fatal("whois 暫時問不到，剛認到的名單裝置不能被丟到登入頁")
	}
}

// tailscaleWhois 分得出「沒有這個位址」和「指令失敗」。
func TestTailscaleWhoisErrors(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "tailscale")
	script := "#!/bin/sh\ncase \"$3\" in\n  " + phoneIP + ") echo 'peer not found' >&2; exit 1;;\n  *) echo 'connection refused' >&2; exit 1;;\nesac\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(tailscaleBinEnv, fake)
	if _, err := tailscaleWhois(context.Background(), phoneIP, ""); !errors.Is(err, errWhoisNoPeer) {
		t.Fatalf("peer not found 要回 errWhoisNoPeer，回 %v", err)
	}
	_, err := tailscaleWhois(context.Background(), laptopIP, "")
	if err == nil || errors.Is(err, errWhoisNoPeer) || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("指令失敗要帶原因、不算沒有這個位址：%v", err)
	}
}
