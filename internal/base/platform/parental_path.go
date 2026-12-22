package platform

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/minglight/evergenie/sdk"
)

// ParentalReadable：家長鎖上時，秘書能拿來讀或分享的本機檔案（DEV-182，PLT-30）——照連結解開後在附件資料夾裡，或在家
// 最上層的可讀資料夾（sdk.ParentalReadableDirs：vault、personas、packages、media）底下；家的其他東西（home.toml 與備份、
// settings、secrets、runtime、任何 .bak-…）都不行。就算落在可讀的地方，家的密鑰檔（[secrets] file）與各帳號的
// engine_config.env_file 也不行（不分大小寫、硬連結也算），像密鑰或備份的檔名（sdk.ParentalDeniedNames：.env*、*.key、*.pem、
// *.p12、*.bak-*、id_*）也不行。不是完整路徑、解不開（不存在）、家的設定讀不懂都算不行。
// 分享檔案（notify.share）與指令讀檔的旗標（--file、--body-file…）共用這一條；引擎的讀檔名單（ECL-72）用同一份資料夾。
func ParentalReadable(path, home string) bool {
	if !filepath.IsAbs(path) || strings.TrimSpace(home) == "" {
		return false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	h, err := LoadHome(home)
	if err != nil {
		return false
	}
	resolve := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	under := func(p, dir string) bool {
		return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
	}
	// 密鑰檔、環境檔：比對不分大小寫（macOS 預設的磁碟不分），硬連結（同一個檔）也算。
	info, err := os.Stat(real)
	if err != nil {
		return false
	}
	for _, secret := range parentalSecretFiles(h) {
		sr := resolve(secret)
		if under(strings.ToLower(real), strings.ToLower(sr)) {
			return false
		}
		if si, err := os.Stat(sr); err == nil && os.SameFile(info, si) {
			return false
		}
	}
	roots := []string{resolve(h.Paths().Shares())}
	for _, dir := range sdk.ParentalReadableDirs() {
		roots = append(roots, resolve(filepath.Join(home, dir)))
	}
	for _, root := range roots {
		if !under(real, root) {
			continue
		}
		rel, err := filepath.Rel(root, real)
		return err == nil && !sdk.ParentalDeniedPath(rel) // .env、*.key、*.pem、*.p12、.bak-…、id_* 不行
	}
	return false
}

// parentalSecretFiles 是家的密鑰檔與各帳號的環境檔（可能放在家裡的可讀資料夾）。
func parentalSecretFiles(h *Home) []string {
	var out []string
	if s := h.SecretsPath(); s != "" {
		out = append(out, ExpandHome(s))
	}
	for _, v := range h.Accounts {
		table, _ := v.(map[string]any)
		ec, _ := table["engine_config"].(map[string]any)
		if f, _ := ec["env_file"].(string); strings.TrimSpace(f) != "" {
			out = append(out, ExpandHome(strings.TrimSpace(f)))
		}
	}
	return out
}

// ExpandTilde 把開頭的 `~`、`~/…`、`~別人/…` 換成完整路徑：`~` 與 `~/` 用 $HOME；`~別人` 一律當成不明的位置，
// 回 $HOME 的上一層加上那個名字（不去查別人的家目錄，比對時落在家外面就會被擋）。不是 `~` 開頭的照原樣回。
func ExpandTilde(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		h = string(filepath.Separator)
	}
	rest := p[1:]
	if rest == "" || strings.HasPrefix(rest, "/") {
		return filepath.Join(h, rest)
	}
	return filepath.Join(filepath.Dir(h), rest)
}
