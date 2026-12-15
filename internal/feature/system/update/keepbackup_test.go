package update

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 更新前的備份只留最新一份（UPD-16）：更早的 upgrade-*／deploy-* 收掉；換不回去的紀錄要用的、
// 退回還用得到的（整理過資料、現在就是那一版）不收；別種備份（rollback-*、資料夾裡的小備份）不碰。
func TestKeepNewestUpdateBackup(t *testing.T) {
	e := newUpEnv(t)
	dir := platform.RuntimeDir(e.home, "backups")
	if err := os.MkdirAll(filepath.Join(dir, "trust"), 0o700); err != nil {
		t.Fatal(err)
	}
	touch := func(name string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

	oldUp := touch("upgrade-0.1.0-0.2.0.tgz")
	oldDeploy := touch("deploy-0.2.0-0.3.0-20261101-010101.tgz")
	rescued := touch("upgrade-0.0.9-0.1.0.tgz")
	needed := touch("deploy-0.3.0-0.4.0-20261110-010101.tgz")
	other := touch("rollback-20261101-0.1.0.tgz")
	small := touch(filepath.Join("trust", "20261101.toml"))
	keep := touch("deploy-0.4.0-0.4.0-20261121-010101.tgz")

	if err := writeRescue(e.home, upgradeRescue{From: "0.0.9", To: "0.1.0", Backup: rescued}); err != nil {
		t.Fatal(err)
	}
	if err := AppendUpgradeHistory(e.home, UpgradeHistory{At: time.Now(), Kind: "upgrade", From: "0.3.0", To: "0.4.0", OK: true, Migrations: []string{"m"}, Backup: needed}); err != nil {
		t.Fatal(err)
	}

	keepNewestUpdateBackup(e.home, keep)
	if exists(oldUp) || exists(oldDeploy) {
		t.Fatal("更早的更新前備份要收掉")
	}
	for _, p := range []string{keep, rescued, needed, other, small} {
		if !exists(p) {
			t.Fatalf("%s 不該刪", filepath.Base(p))
		}
	}

	// 換不回去的紀錄清掉、又有一次整理過資料的更新：只留最新那份
	removeRescue(e.home)
	newer := touch("deploy-0.4.0-0.5.0-20261122-010101.tgz")
	if err := AppendUpgradeHistory(e.home, UpgradeHistory{At: time.Now(), Kind: "upgrade", From: "0.4.0", To: "0.5.0", OK: true, Migrations: []string{"n"}, Backup: newer}); err != nil {
		t.Fatal(err)
	}
	keepNewestUpdateBackup(e.home, newer)
	if exists(needed) || exists(keep) || exists(rescued) || !exists(newer) || !exists(other) {
		t.Fatal("只留最新那份更新前備份")
	}
}

// 退回期限（UPD-17）：整理過資料、沒確認也沒退回的升級滿 7 天，核心替主人記一筆確認（auto），
// 更新前的備份只留最新一份；之後「退回上一版」照確認過的規矩拒絕。沒滿期限、沒整理資料、有換不回去的紀錄、
// 正在升級（鎖被拿著）、退回做到一半停了都不動。
func TestExpireRollbackAfterWindow(t *testing.T) {
	e := newUpEnv(t)
	dir := platform.RuntimeDir(e.home, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	touch := func(name string, age time.Duration) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	day := 24 * time.Hour

	older := touch("deploy-0.1.0-0.2.0-20261101-010101.tgz", 30*day)
	pending := touch("deploy-0.2.0-0.3.0-20261121-060000.tgz", 24*day)
	newest := touch("deploy-0.3.0-0.3.1-20261210-140000.tgz", 5*day)
	other := touch("rollback-20261101-0.1.0.tgz", 30*day)
	if err := AppendUpgradeHistory(e.home, UpgradeHistory{At: now.Add(-24 * day), Kind: "upgrade", From: "0.2.0", To: "0.3.0", FromCommit: "abc", OK: true, Migrations: []string{"m"}, Backup: pending}); err != nil {
		t.Fatal(err)
	}

	// 還在期限內（看的是那次升級的時間）：不動
	if expireRollback(e.home, "0.3.1", now.Add(-24*day+6*day)) {
		t.Fatal("期限內不該記確認")
	}
	// 有換不回去的紀錄：不動
	if err := writeRescue(e.home, upgradeRescue{From: "0.3.0", To: "0.3.1"}); err != nil {
		t.Fatal(err)
	}
	if expireRollback(e.home, "0.3.1", now) {
		t.Fatal("有換不回去的紀錄時不該動")
	}
	removeRescue(e.home)
	// 正在升級（鎖被活著的行程拿著）：不動
	lock := filepath.Join(UpgradeDir(e.home), UpgradeLockFile)
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte(strconv.Itoa(os.Getppid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if expireRollback(e.home, "0.3.1", now) {
		t.Fatal("正在升級時不該動")
	}
	_ = os.Remove(lock)
	// 退回做到一半停了：現在跑的是那次升級前的版本（再按一次退回要接著做完），或 state.json 是停在一半的退回
	if expireRollback(e.home, "0.2.0", now) {
		t.Fatal("退回換完程式、資料還沒回去時不該動")
	}
	statePath := filepath.Join(UpgradeDir(e.home), UpgradeStateFile)
	if err := platform.WriteJSONFile(statePath, sdk.UpdateState{Kind: sdk.UpdateKindRollback, Outcome: sdk.UpdateOutcomeStranded}); err != nil {
		t.Fatal(err)
	}
	if expireRollback(e.home, "0.3.1", now) {
		t.Fatal("退回停在一半時不該動")
	}
	_ = os.Remove(statePath)
	if !exists(pending) || !exists(older) {
		t.Fatal("上面幾種情況都不能刪備份")
	}

	if !expireRollback(e.home, "0.3.1", now) {
		t.Fatal("滿 7 天要記確認")
	}
	hist := ReadUpgradeHistory(e.home)
	last := hist[len(hist)-1]
	if last.Kind != "accept" || !last.Auto || last.To != "0.3.0" || PendingAcceptance(e.home) != nil {
		t.Fatalf("要記一筆 auto 的確認，記了 %+v", last)
	}
	if exists(pending) || exists(older) || !exists(newest) || !exists(other) {
		t.Fatal("只留最新一份更新前備份，別種備份不碰")
	}
	if expireRollback(e.home, "0.3.1", now.Add(day)) {
		t.Fatal("記過了不該再記")
	}
	n := len(ReadUpgradeHistory(e.home))

	// 沒整理資料的升級：沒有被保護的備份，不用記
	if err := AppendUpgradeHistory(e.home, UpgradeHistory{At: now.Add(-20 * day), Kind: "upgrade", From: "0.3.0", To: "0.3.1", FromCommit: "def", OK: true, Backup: newest}); err != nil {
		t.Fatal(err)
	}
	if expireRollback(e.home, "0.3.1", now) || len(ReadUpgradeHistory(e.home)) != n+1 {
		t.Fatal("沒整理資料的升級不該替主人確認")
	}
}

// 期限到了自動確認的升級：退回上一版拒絕，原因講清楚是過了期限、備份收掉了（不說「備份還留著」）。
func TestRollbackRefusesAfterAutoAccept(t *testing.T) {
	e := newUpEnv(t)
	u, _, _ := e.upgrader(platform.UpdateChannelRelease)
	if err := AppendUpgradeHistory(e.home, UpgradeHistory{At: time.Now().Add(-10 * 24 * time.Hour), Kind: "upgrade", From: "0.2.0", To: "0.3.0", FromCommit: "abc", OK: true, Migrations: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := AppendUpgradeHistory(e.home, UpgradeHistory{At: time.Now(), Kind: "accept", From: "0.2.0", To: "0.3.0", OK: true, Auto: true}); err != nil {
		t.Fatal(err)
	}
	err := u.Rollback(context.Background())
	if err == nil || !strings.Contains(err.Error(), "超過 7 天") || strings.Contains(err.Error(), "還留著") {
		t.Fatalf("要拒絕並說超過期限，結果 %v", err)
	}
}
