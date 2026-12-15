package update

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/minglight/evergenie/internal/base/engine/registry"
	"github.com/minglight/evergenie/internal/base/platform"
)

func tgzNames(t *testing.T, p string) []string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var out []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(h.Name, "/") {
			out = append(out, h.Name)
		}
	}
	sort.Strings(out)
	return out
}

func put(t *testing.T, p string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("x", size)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestBackupHomeLayoutV2：第 2 版的家（DEV-145），升級前的備份放狀態資料夾的 runtime/backups/，只收退回用得到的
// （DEV-175）：主人的 media/、角色不收；狀態資料夾就算設在家裡面也整個不收（包括備份自己）。
func TestBackupHomeLayoutV2(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "home.toml"), []byte("[layout]\nversion = 2\nstate = \".state\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(home, "vault", "task", "T-1.md"), 10)
	put(t, filepath.Join(home, "personas", "mine", "mina.md"), 10)
	put(t, filepath.Join(home, "media", "share", "small.txt"), 10)
	put(t, filepath.Join(home, "media", "art", "big.png"), 2<<20)
	put(t, filepath.Join(home, ".state", "runtime", "logs", "serve.log"), 10)
	put(t, filepath.Join(home, ".state", "secrets", "push.toml"), 10)
	put(t, filepath.Join(home, ".state", "personas", "athena.md"), 10)

	u := &Upgrader{Home: home, BackupMaxMB: 1}
	dest := platform.RuntimeDir(home, "backups", "upgrade-a-b.tgz")
	if want := filepath.Join(home, ".state", "runtime", "backups", "upgrade-a-b.tgz"); dest != want {
		t.Fatalf("備份位置：%s", dest)
	}
	if err := u.backupHome(dest); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(tgzNames(t, dest), ",")
	if want := "home.toml,vault/task/T-1.md"; got != want {
		t.Fatalf("備份內容：%s，要 %s", got, want)
	}
}

// TestUpdateBackupHoldsOnlyWhatRollbackUses（DEV-175，UPD-1）：更新前的備份只收 home.toml、settings/、vault/；角色照片、
// 自己的套件、AI 程式的工作資料夾、版本控制資料夾、.bak- 舊複本都不收。用這份備份退回，資料照樣回到備份那時。
func TestUpdateBackupHoldsOnlyWhatRollbackUses(t *testing.T) {
	home := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(home, filepath.FromSlash(rel)))
		return string(b)
	}
	write("home.toml", "[layout]\nversion = 2\nstate = \".state\"\n")
	write("settings/migrations.toml", "applied = []\n")
	write("settings/notify.toml", "x = 1\n")
	write("vault/tasks/T-1.md", "original")
	write("vault/tasks/T-1.md.bak-20261201-old", "舊複本")
	write("vault/.git/HEAD", "ref")
	write("personas/mine/mina/portrait.png", "照片")
	write("personas/mine/mina.md", "角色卡")
	write("packages/mine/demo/package.toml", "套件")
	write("media/art/a.png", "圖")
	write("docs/rules.md", "規矩")
	write(".git/HEAD", "ref")
	write(".bak-20261201-x/old.md", "舊")
	for _, d := range registry.WorkDirNames() {
		write(d+"/worktrees/copy/file.txt", "工作複本")
		write("vault/"+d+"/settings.json", "{}")
	}

	u := &Upgrader{Home: home}
	dest := platform.RuntimeDir(home, "backups", "upgrade-a-b.tgz")
	if err := u.backupHome(dest); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(tgzNames(t, dest), ",")
	if want := "home.toml,settings/migrations.toml,settings/notify.toml,vault/tasks/T-1.md"; got != want {
		t.Fatalf("更新前的備份內容：%s，要 %s", got, want)
	}

	// 升級後資料被整理過、多了新格式的紀錄；退回把資料還原，不碰角色、套件
	write("vault/tasks/T-1.md", "migrated")
	write("vault/tasks/T-new.md", "新格式")
	write("settings/migrations.toml", "applied = [\"x\"]\n")
	write("personas/mine/mina.md", "升級後修好的角色卡")
	if err := u.restoreHome(dest, true); err != nil {
		t.Fatal(err)
	}
	if read("vault/tasks/T-1.md") != "original" || read("settings/migrations.toml") != "applied = []\n" {
		t.Fatalf("退回後資料：%q %q", read("vault/tasks/T-1.md"), read("settings/migrations.toml"))
	}
	if _, err := os.Stat(filepath.Join(home, "vault", "tasks", "T-new.md")); err == nil {
		t.Fatal("升級後才有的紀錄要拿掉")
	}
	if read("personas/mine/mina.md") != "升級後修好的角色卡" || read("personas/mine/mina/portrait.png") != "照片" || read("packages/mine/demo/package.toml") != "套件" {
		t.Fatal("退回不碰角色與套件")
	}
}
