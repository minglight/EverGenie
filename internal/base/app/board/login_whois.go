package board

import (
	"context"
	"encoding/json"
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
	whoisTTL     = time.Minute      // 查到的記多久
	whoisMissTTL = 10 * time.Second // 查不到的記多久（不要每個請求都跑一次 CLI）
	whoisTimeout = 3 * time.Second
)

// whoisNode 是一台 tailnet 裝置。ID 是節點的 StableID（換位址、改名都不變）。
type whoisNode struct {
	ID   string
	Name string // 機器名（MagicDNS 名字的第一段）
	OS   string
	User string // 登入的帳號（tag 機器是空的）
}

type whoisEntry struct {
	node *whoisNode
	at   time.Time
}

type whoisCache struct {
	mu      sync.Mutex
	entries map[string]whoisEntry // socket + " " + ip → 結果
	// run 是真的去問（測試換掉）；回 nil 表示查不到。
	run func(ctx context.Context, ip, socket string) *whoisNode
}

func (c *whoisCache) lookup(ctx context.Context, ip, socket string, now time.Time) *whoisNode {
	key := socket + " " + ip
	c.mu.Lock()
	if e, ok := c.entries[key]; ok {
		ttl := whoisTTL
		if e.node == nil {
			ttl = whoisMissTTL
		}
		if now.Sub(e.at) < ttl {
			c.mu.Unlock()
			return e.node
		}
	}
	run := c.run
	c.mu.Unlock()
	if run == nil {
		run = tailscaleWhois
	}
	node := run(ctx, ip, socket)
	c.mu.Lock()
	if c.entries == nil || len(c.entries) > 1000 {
		c.entries = map[string]whoisEntry{}
	}
	c.entries[key] = whoisEntry{node: node, at: now}
	c.mu.Unlock()
	return node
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

func tailscaleWhois(ctx context.Context, ip, socket string) *whoisNode {
	bin := tailscaleBin()
	if bin == "" {
		return nil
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
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseWhois(out)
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
