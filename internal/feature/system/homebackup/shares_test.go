package homebackup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
)

// TestOldSharedFilesAreSweptButReferencedOnesKept（DEV-175，HBK-13）：附件資料夾是暫存，放超過 30 天的一般檔由定時工作清掉；
// vault 裡有寫到 /share/<名字> 的（任務單附件、待辦、筆記連結）不刪；新的留；子資料夾、符號連結、隱藏檔不碰。一天最多清一次；沙盒家照樣清。
func TestOldSharedFilesAreSweptButReferencedOnesKept(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		for _, v2 := range []bool{true, false} {
			home := fakeHome(t, "h", v2, 18001)
			if sandbox {
				toml := read(t, filepath.Join(home, "home.toml"))
				write(t, filepath.Join(home, "home.toml"), strings.Replace(toml, "[runtime]\n", "[runtime]\nsandbox = true\n", 1))
			}
			now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
			dir := platform.SharesDir(home)
			old := now.AddDate(0, 0, -31)
			put := func(name string, at time.Time) string {
				p := filepath.Join(dir, filepath.FromSlash(name))
				write(t, p, "x")
				if err := os.Chtimes(p, at, at); err != nil {
					t.Fatal(err)
				}
				return p
			}
			stale := put("1700000000-abcd-old.png", old)
			fresh := put("1765000000-abcd-new.png", now.AddDate(0, 0, -29))
			onTask := put("1700000000-aaaa-附件.pdf", old)
			inNote := put("1700000000-bbbb-diagram.png", old)
			encoded := put("1700000000-cccc-中文.png", old)
			inReminder := put("1700000000-dddd-r.txt", old)
			sub := put("folder/inside.png", old)
			hidden := put(".keep", old)
			target := filepath.Join(home, "outside.txt")
			write(t, target, "外面的")
			link := filepath.Join(dir, "1700000000-eeee-link.png")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(target, old, old); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(home, "vault", "tasks", "T-9.md"), "---\nattachments:\n  - /share/1700000000-aaaa-附件.pdf\n---\n內容\n")
			write(t, filepath.Join(home, "vault", "notes", "n.md"), "看這張 ![圖](/share/1700000000-bbbb-diagram.png)。還有 https://x.example/share/"+"1700000000-cccc-%E4%B8%AD%E6%96%87.png\n")
			write(t, filepath.Join(home, "vault", "reminders", "R-1.md"), "附件 /share/1700000000-dddd-r.txt。\n")

			m, clock, _, _ := newModule(t, home, now)
			m.tick(context.Background(), clock.Now())
			label := map[bool]string{true: "沙盒", false: "一般"}[sandbox] + map[bool]string{true: "第 2 版", false: "第 1 版"}[v2]
			if _, err := os.Stat(stale); err == nil {
				t.Fatalf("%s：放超過 30 天、沒人引用的要刪", label)
			}
			for _, keep := range []string{fresh, onTask, inNote, encoded, inReminder, sub, hidden, target} {
				if _, err := os.Stat(keep); err != nil {
					t.Fatalf("%s：%s 要留著：%v", label, keep, err)
				}
			}
			if _, err := os.Lstat(link); err != nil {
				t.Fatalf("%s：符號連結不碰：%v", label, err)
			}

			// 一天最多一次：同一天又多一個舊檔，下一輪不清；過了一天才清
			again := put("1700000000-ffff-again.png", old)
			clock.Set(now.Add(2 * time.Hour))
			m.tick(context.Background(), clock.Now())
			if _, err := os.Stat(again); err != nil {
				t.Fatalf("%s：一天內不再清：%v", label, err)
			}
			clock.Set(now.Add(25 * time.Hour))
			m.tick(context.Background(), clock.Now())
			if _, err := os.Stat(again); err == nil {
				t.Fatalf("%s：過了一天要再清", label)
			}
		}
	}
}

// vault 讀不完（例：有個資料夾讀不了）就整個不刪：寧可多留，不刪到還在用的。
func TestShareSweepKeepsEverythingWhenVaultCannotBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 讀得到沒有權限的資料夾")
	}
	home := fakeHome(t, "h", true, 18001)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	p := filepath.Join(platform.SharesDir(home), "1700000000-abcd-old.png")
	write(t, p, "x")
	old := now.AddDate(0, 0, -40)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(home, "vault", "locked")
	write(t, filepath.Join(locked, "x.md"), "/share/1700000000-abcd-old.png\n")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if n, ran := sweepSharesDaily(home, now); ran || n != 0 {
		t.Fatalf("讀不完 vault 不能刪：n=%d ran=%v", n, ran)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("檔要留著：%v", err)
	}
}

// TestShareReferencedByBareFileNameIsKept（DEV-175 第二輪 review，HBK-13）：vault 文字檔裡出現完整檔名（不一定寫成 /share/<名字>，
// 例如 JSON 的 "file": "<名字>"、清單裡只寫檔名）就算有引用、不刪；檔名的一部分（沒有前綴）不算。SharesUsedInVault 只回問的那些名字。
func TestShareReferencedByBareFileNameIsKept(t *testing.T) {
	home := fakeHome(t, "h", true, 18001)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -40)
	dir := platform.SharesDir(home)
	put := func(name string) string {
		p := filepath.Join(dir, name)
		write(t, p, "x")
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		return p
	}
	inJSON := put("1700000000-gggg-plan.pdf")
	inList := put("1700000000-hhhh-photo.png")
	partial := put("1700000000-iiii-report.pdf")
	write(t, filepath.Join(home, "vault", "data", "items.json"), `{"file":"1700000000-gggg-plan.pdf"}`+"\n")
	write(t, filepath.Join(home, "vault", "notes", "list.md"), "- 1700000000-hhhh-photo.png\n- 只寫 report.pdf 不算\n")

	used, err := SharesUsedInVault(home, []string{"1700000000-gggg-plan.pdf", "1700000000-hhhh-photo.png", "1700000000-iiii-report.pdf"})
	if err != nil {
		t.Fatal(err)
	}
	if !used["1700000000-gggg-plan.pdf"] || !used["1700000000-hhhh-photo.png"] || used["1700000000-iiii-report.pdf"] || len(used) != 2 {
		t.Fatalf("引用清單不對：%v", used)
	}
	if n, ran := sweepSharesDaily(home, now); !ran || n != 1 {
		t.Fatalf("要清掉一個：n=%d ran=%v", n, ran)
	}
	for _, keep := range []string{inJSON, inList} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("%s 要留著：%v", keep, err)
		}
	}
	if _, err := os.Stat(partial); err == nil {
		t.Fatal("只出現檔名的一部分不算引用")
	}
}
