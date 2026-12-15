package homebackup

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
)

// 上傳與分享的暫存（DEV-175，HBK-13）：附件資料夾（platform.SharesDir：第 1 版 <家>/runtime/share/，第 2 版 <家>/media/share/）
// 是暫存區，放超過 platform.ShareKeepDays 天的一般檔刪掉；檔名寫在 vault/ 任何文字檔裡（任務單、待辦的附件、筆記的連結都是 /share/<名字>）的不刪。
const (
	// shareSweepEvery：一天最多清一次（掃 vault 要讀每個檔）。
	shareSweepEvery = 24 * time.Hour
	// shareRefMaxFile：比這大的檔不讀（不會是筆記或紀錄）。
	shareRefMaxFile = 8 << 20
)

// shareRef 找 /share/<名字>：名字到空白、引號、括號、角括號、直線、反引號為止。
var shareRef = regexp.MustCompile("/share/([^\\s\"'()<>\\[\\]|`]+)")

// shareSweepState 記上次清的時間（狀態資料夾，跟上傳備份的暫存放在一起）。
type shareSweepState struct {
	LastRun time.Time `json:"last_run"`
	Removed int       `json:"removed"`
}

func shareSweepStatePath(home string) string {
	return platform.RuntimeDir(home, "home-backup", "share-sweep.json")
}

// sweepSharesDaily：距離上次超過一天才清一次（沙盒家照樣清）；回這次刪了幾個、有沒有真的跑。
func sweepSharesDaily(home string, now time.Time) (int, bool) {
	path := shareSweepStatePath(home)
	var st shareSweepState
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	if !st.LastRun.IsZero() && now.Sub(st.LastRun) < shareSweepEvery && !now.Before(st.LastRun) {
		return 0, false
	}
	n, err := sweepShares(home, now)
	if err != nil {
		return 0, false // vault 讀不完：這次不刪，下一輪再試
	}
	st = shareSweepState{LastRun: now, Removed: n}
	if data, err := json.Marshal(st); err == nil {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		_ = platform.AtomicWrite(path, data, 0o600)
	}
	return n, true
}

// sweepShares 刪附件資料夾最上層、超過 platform.ShareKeepDays 天的一般檔；vault 裡有引用的不刪。子資料夾、符號連結、隱藏檔不碰。
// vault 沒讀完（權限、讀到一半出錯）就整個不刪：寧可多留，不能刪到還在用的。
func sweepShares(home string, now time.Time) (int, error) {
	dir := platform.SharesDir(home)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil // 沒有附件資料夾
	}
	cutoff := now.Add(-platform.ShareKeepDays * 24 * time.Hour)
	var old []string
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		old = append(old, e.Name())
	}
	if len(old) == 0 {
		return 0, nil
	}
	used, err := sharesUsedInVault(home)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, name := range old {
		if used[name] {
			continue
		}
		if os.Remove(filepath.Join(dir, name)) == nil {
			n++
		}
	}
	return n, nil
}

// sharesUsedInVault 掃一次 vault/ 底下所有一般檔，收集裡面寫到的 /share/<名字>（原樣、網址解碼後、去掉句尾標點的都算，寧可多留）。
// 不跟符號連結；太大的檔與看起來不是文字的檔不讀。
func sharesUsedInVault(home string) (map[string]bool, error) {
	used := map[string]bool{}
	root := filepath.Join(home, "vault")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if info.Size() > shareRefMaxFile {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !strings.Contains(string(data), "/share/") {
			return nil
		}
		for _, m := range shareRef.FindAllStringSubmatch(string(data), -1) {
			addShareName(used, m[1])
		}
		return nil
	})
	return used, err
}

func addShareName(used map[string]bool, name string) {
	names := []string{name}
	if dec, err := url.PathUnescape(name); err == nil && dec != name {
		names = append(names, dec)
	}
	for _, n := range names {
		n, _, _ = strings.Cut(n, "?")
		n, _, _ = strings.Cut(n, "#")
		used[n] = true
		used[strings.TrimRight(n, ".,;:!?。，、；：！？）】」』")] = true
	}
}
