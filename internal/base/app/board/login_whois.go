package board

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// 認裝置（DEV-178）：拿 serve 覆寫的來源位址問 tailscaled「這是哪一台」（`tailscale whois --json <ip>`）。
// 用 CLI、不直接打 LocalAPI：macOS 的 Tailscale App 的 LocalAPI 位置跟一般 tailscaled 不同，CLI 自己會找；
// 另一份 tailscaled（例：userspace 模式）用 home.toml 的 web.tailscale_socket 指過去。

// tailscaleAppCLI 是 macOS Tailscale App 內附的 CLI（跟 system/host 的 AppCLI 同一支；底層不 import 業務模組）。
const tailscaleAppCLI = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"

const (
	whoisTTL      = time.Minute      // 認到的記多久
	whoisMissTTL  = 10 * time.Second // 認不出的多久後再問（不要每個請求都跑一次 CLI）
	whoisStaleTTL = 10 * time.Minute // 暫時問不到時，這段時間內認到過的照舊算；失敗紀錄同一個位址也這麼久最多一筆
	whoisTimeout  = 3 * time.Second
	whoisTries    = 2 // 暫時問不到再問一次（剛開頁同時一堆請求、Tailscale 剛醒時偶爾慢）
)

// errWhoisNoPeer：tailscaled 明確回「tailnet 上沒有這個位址」（`peer not found`）。跟暫時問不到不同：不重問、不沿用舊結果。
var errWhoisNoPeer = errors.New("tailnet 上沒有這個位址的裝置")

// whoisNode 是一台 tailnet 裝置。ID 是節點的 StableID（換位址、改名都不變）。
type whoisNode struct {
	ID   string
	Name string // 機器名（MagicDNS 名字的第一段）
	OS   string
	User string // 登入的帳號（tag 機器是空的）
}

type whoisEntry struct {
	node     *whoisNode // 最近一次認到的（nil：沒認到過，或 tailscaled 說沒有這個位址）
	okAt     time.Time  // node 是什麼時候認到的
	at       time.Time  // 最近一次問
	failed   bool       // 最近一次是暫時問不到（逾時、指令失敗）
	loggedAt time.Time  // 最近一次留失敗紀錄
}

// fresh：不用再問，直接拿結果。
func (e whoisEntry) fresh(now time.Time) bool {
	if e.node != nil && !e.failed {
		return now.Sub(e.at) < whoisTTL
	}
	return now.Sub(e.at) < whoisMissTTL
}

// known：現在算數的結果（暫時問不到時，whoisStaleTTL 內認到過的照舊算）。
func (e whoisEntry) known(now time.Time) *whoisNode {
	if e.node != nil && now.Sub(e.okAt) < whoisStaleTTL {
		return e.node
	}
	return nil
}

type whoisCall struct {
	done    chan struct{}
	node    *whoisNode
	waiters int // 在等這次結果的請求數（測試用來確定大家都排上了）
}

// whoisFailure 是一次沒認到的紀錄內容。kept 不是 nil：暫時問不到，沿用之前認到的。
type whoisFailure struct {
	IP   string
	Err  error
	Kept *whoisNode
}

// whoisCache 記「這個位址是哪一台」。2026-12-17 主人在名單上的筆電還是被要密碼：一開頁十幾個請求各自跑 CLI，
// 任何一個慢了或失敗就把剛認到的蓋成「認不出」記 10 秒，這段時間每個請求都 401、整頁被丟到登入頁，而且沒留紀錄。所以：
// 同一個位址同時只問一次（其他請求等結果）、暫時問不到再問一次、暫時問不到不蓋掉剛認到的、沒認到留紀錄（同一個位址 10 分鐘最多一筆）。
type whoisCache struct {
	mu       sync.Mutex
	entries  map[string]whoisEntry // socket + " " + ip → 結果
	inflight map[string]*whoisCall
	// run 是真的去問（測試換掉）：沒有這個位址回 errWhoisNoPeer（或 nil, nil），其他 error 算暫時問不到。
	run func(ctx context.Context, ip, socket string) (*whoisNode, error)
	// onFail：沒認到時叫，寫紀錄用（在鎖外）。
	onFail func(whoisFailure)
}

func (c *whoisCache) lookup(ctx context.Context, ip, socket string, now time.Time) *whoisNode {
	key := socket + " " + ip
	c.mu.Lock()
	e := c.entries[key]
	if e.fresh(now) {
		c.mu.Unlock()
		return e.known(now)
	}
	if call, busy := c.inflight[key]; busy {
		call.waiters++
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.node
		case <-ctx.Done():
			return e.known(now)
		}
	}
	call := &whoisCall{done: make(chan struct{})}
	if c.inflight == nil {
		c.inflight = map[string]*whoisCall{}
	}
	c.inflight[key] = call
	run := c.run
	c.mu.Unlock()
	if run == nil {
		run = tailscaleWhois
	}
	return c.ask(ctx, run, key, ip, socket, now, call)
}

// ask 真的去問，結果寫回快取、交給在等的請求；run 出事（panic）也一定收尾，不讓這個位址一直卡著。
func (c *whoisCache) ask(ctx context.Context, run func(context.Context, string, string) (*whoisNode, error), key, ip, socket string, now time.Time, call *whoisCall) (node *whoisNode) {
	err := errors.New("問到一半出事")
	var fail *whoisFailure
	defer func() {
		c.mu.Lock()
		prev := c.entries[key]
		if len(c.entries) >= 1000 {
			c.prune(now)
		}
		if c.entries == nil {
			c.entries = map[string]whoisEntry{}
		}
		switch {
		case err == nil:
			c.entries[key] = whoisEntry{node: node, okAt: now, at: now, loggedAt: prev.loggedAt}
		case errors.Is(err, errWhoisNoPeer):
			node = nil
			c.entries[key] = whoisEntry{at: now, loggedAt: prev.loggedAt}
		default:
			prev.at, prev.failed = now, true
			node = prev.known(now)
			c.entries[key] = prev
		}
		if err != nil {
			if cur := c.entries[key]; cur.loggedAt.IsZero() || now.Sub(cur.loggedAt) >= whoisStaleTTL {
				cur.loggedAt = now
				c.entries[key] = cur
				fail = &whoisFailure{IP: ip, Err: err, Kept: node}
			}
		}
		call.node = node
		delete(c.inflight, key)
		onFail := c.onFail
		c.mu.Unlock()
		close(call.done)
		if fail != nil && onFail != nil {
			onFail(*fail)
		}
	}()
	for i := 0; i < whoisTries; i++ {
		node, err = run(ctx, ip, socket)
		if err == nil && node == nil {
			err = errWhoisNoPeer
		}
		if err == nil || errors.Is(err, errWhoisNoPeer) {
			break
		}
	}
	return node
}

// prune 在快取太大時清掉太久沒問的（鎖裡叫）；還是太大才整份清空。
func (c *whoisCache) prune(now time.Time) {
	for k, e := range c.entries {
		if now.Sub(e.at) >= whoisStaleTTL {
			delete(c.entries, k)
		}
	}
	if len(c.entries) >= 1000 {
		c.entries = map[string]whoisEntry{}
	}
}

// tailscaleBinEnv 指定 tailscale CLI（測試用假的；跟 system/host 的 TailscaleBinEnv 同一個名字）。
const tailscaleBinEnv = "EVERGENIE_TAILSCALE_BIN"

func tailscaleBin() string {
	if p := strings.TrimSpace(sdk.Getenv(tailscaleBinEnv)); p != "" {
		if lp, err := exec.LookPath(p); err == nil {
			return lp
		}
		return ""
	}
	if _, err := os.Stat(tailscaleAppCLI); err == nil {
		return tailscaleAppCLI
	}
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	return ""
}

func tailscaleWhois(ctx context.Context, ip, socket string) (*whoisNode, error) {
	bin := tailscaleBin()
	if bin == "" {
		return nil, errors.New("找不到 tailscale 指令")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), whoisTimeout)
	defer cancel()
	args := []string{}
	if socket != "" {
		args = append(args, "--socket="+socket)
	}
	args = append(args, "whois", "--json", ip)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = whoisEnv(os.Environ())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "peer not found") {
			return nil, errWhoisNoPeer
		}
		if r := []rune(msg); len(r) > 200 {
			msg = string(r[:200])
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("tailscale whois 超過 %s 沒回：%w", whoisTimeout, ctx.Err())
		}
		return nil, fmt.Errorf("tailscale whois：%w：%s", err, msg)
	}
	n := parseWhois(out)
	if n == nil {
		return nil, errors.New("tailscale whois 回的內容看不懂")
	}
	return n, nil
}

// whoisEnv 讓 Tailscale App 內附的那支程式當指令跑：服務由 launchd 起來、沒有終端機時，
// 它會以為要開視窗（"The Tailscale GUI failed to start"），每台裝置都認不出來（DEV-178 在開發家實測踩到；
// 同一個坑見 system/host 的 withTerm）。TAILSCALE_BE_CLI 是 Tailscale 自己認的開關，另外缺 TERM 就補一個。
func whoisEnv(env []string) []string {
	out := append([]string(nil), env...)
	hasTerm := false
	for _, kv := range out {
		if strings.HasPrefix(kv, "TERM=") {
			hasTerm = true
		}
	}
	if !hasTerm {
		out = append(out, "TERM=dumb")
	}
	return append(out, "TAILSCALE_BE_CLI=1")
}

// parseWhois 讀 `tailscale whois --json` 的輸出；沒有 StableID 的不算。
func parseWhois(raw []byte) *whoisNode {
	var w struct {
		Node *struct {
			StableID     string
			Name         string
			ComputedName string
			Hostinfo     struct{ OS, Hostname string }
			Tags         []string
		}
		UserProfile *struct{ LoginName string }
	}
	if json.Unmarshal(raw, &w) != nil || w.Node == nil || w.Node.StableID == "" {
		return nil
	}
	name := w.Node.ComputedName
	if name == "" {
		name, _, _ = strings.Cut(strings.TrimSuffix(w.Node.Name, "."), ".")
	}
	if name == "" {
		name = w.Node.Hostinfo.Hostname
	}
	n := &whoisNode{ID: w.Node.StableID, Name: name, OS: w.Node.Hostinfo.OS}
	if w.UserProfile != nil && len(w.Node.Tags) == 0 && !strings.HasPrefix(w.UserProfile.LoginName, "tagged-devices") {
		n.User = w.UserProfile.LoginName
	}
	return n
}
