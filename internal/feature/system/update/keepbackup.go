package update

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
)

// 更新前的備份只留最新一份（UPD-16，2026-11-21 作者定）：每次更新（升級、下載版升級、部署）成功之後，
// runtime/backups/ 最上層更早的 upgrade-*.tgz、deploy-*.tgz 都收掉，只留這次的 keep。
// 只能退回最近一次更新，舊的那幾份用不到，整個家一份一份疊起來很佔空間。
// 更新沒成功（換回去了）不叫它：舊的照樣留著。不刪的例外：換不回去的紀錄（rescue.json）還要用的（UPD-14）；
// `--rollback` 可能還用得到的那份（最近一次整理過資料、還沒確認或退回的升級；能不能退由 Rollback 自己判斷，
// 例：整理過資料之後又部署一次沒整理資料的，之後只把程式換回去，還是能連資料退回）。所以最多兩份。
func keepNewestUpdateBackup(home, keep string) {
	if keep == "" {
		return
	}
	dir := filepath.Dir(keep)
	protect := map[string]bool{filepath.Clean(keep): true}
	for _, p := range RescueBackups(home) {
		protect[p] = true
	}
	if p := PendingAcceptance(home); p != nil && p.Backup != "" && len(p.Migrations) > 0 {
		protect[filepath.Clean(p.Backup)] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !isUpdateBackup(e) {
			continue
		}
		path := filepath.Join(dir, name)
		if protect[path] {
			continue
		}
		_ = os.Remove(path) // 刪不掉：下次更新成功再收
	}
}

// isUpdateBackup：runtime/backups/ 最上層的更新前備份（upgrade-*.tgz、deploy-*.tgz）。
func isUpdateBackup(e os.DirEntry) bool {
	name := e.Name()
	return e.Type().IsRegular() && strings.HasSuffix(name, ".tgz") && (strings.HasPrefix(name, "upgrade-") || strings.HasPrefix(name, "deploy-"))
}

// RollbackWindow 是整理過資料的升級還能「退回上一版」的期限（UPD-17，DEV-175，作者 2026-12-15）。
const RollbackWindow = 7 * 24 * time.Hour

// expireRollback：整理過資料、還沒確認也沒退回的那次升級（PendingAcceptance）滿 RollbackWindow，就替主人記一筆確認（accept，Auto），
// 再照 UPD-16 只留最新一份更新前的備份——不然那份退回用的備份會一直留著（一份可能將近 1 GB）。
// 之後「退回上一版」照 accept 的規矩拒絕。有換不回去的紀錄（rescue.json）或正在升級（拿不到鎖）就不動，下次再看。回有沒有記。
func expireRollback(home string, now time.Time) bool {
	if p := PendingAcceptance(home); p == nil || len(p.Migrations) == 0 || now.Sub(p.At) < RollbackWindow {
		return false
	}
	if readRescue(home) != nil {
		return false
	}
	u := &Upgrader{Home: home}
	unlock, err := u.lock()
	if err != nil {
		return false
	}
	defer unlock()
	p := PendingAcceptance(home) // 拿到鎖之後再看一次：等鎖的時候可能剛升級或退回過
	if p == nil || len(p.Migrations) == 0 || now.Sub(p.At) < RollbackWindow {
		return false
	}
	if err := AppendUpgradeHistory(home, UpgradeHistory{At: now, Kind: "accept", From: p.From, To: p.To, FromCommit: p.FromCommit, ToCommit: p.ToCommit, OK: true, Auto: true}); err != nil {
		return false
	}
	u.detail("rollback window over: %s -> %s auto-accepted; older update backups pruned", p.From, p.To)
	keepNewestUpdateBackup(home, newestUpdateBackup(home))
	return true
}

// newestUpdateBackup 回 runtime/backups/ 最上層最新的一份更新前備份（看修改時間）；沒有回空字串。
func newestUpdateBackup(home string) string {
	dir := platform.RuntimeDir(home, "backups")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var best string
	var bestAt time.Time
	for _, e := range entries {
		if !isUpdateBackup(e) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if best == "" || info.ModTime().After(bestAt) {
			best, bestAt = filepath.Join(dir, e.Name()), info.ModTime()
		}
	}
	return best
}
