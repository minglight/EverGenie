package gitbackup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

var testNow = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

// fakeHome 在暫存資料夾建一個第 2 版的假家（不碰任何真的家）：設定、筆記、自己的角色與套件、圖庫、附件暫存、秘密檔，
// 還有不該進備份的東西（狀態資料夾的 log、官方角色）。
func fakeHome(t *testing.T) (home, state string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, state = filepath.Join(root, "home"), filepath.Join(root, "state")
	toml := "schema = 2\n[user]\nname = \"測試主人\"\ntimezone = \"Asia/Taipei\"\n[slots]\ndefault = \"life\"\n[slots.life]\nlabel = \"生活\"\nremind = \"08:30\"\ncheck = \"18:00\"\n" +
		"[accounts]\ndefault = \"main\"\n[accounts.main]\nengine = \"test-engine\"\n[web]\nport = 18731\n" +
		"[sessions]\nautostart = false\n[runtime]\nmachine = \"t\"\n[layout]\nversion = 2\nstate = \"" + state + "\"\n"
	write(t, filepath.Join(home, "home.toml"), toml)
	write(t, filepath.Join(home, "settings", "notify.toml"), "quiet = true\n")
	write(t, filepath.Join(home, "vault", "tasks", "T-1.md"), "第一張單\n")
	write(t, filepath.Join(home, "personas", "mine", "aki", "card.md"), "自己的角色\n")
	write(t, filepath.Join(home, "packages", "mine", "diary", "package.toml"), "name = \"diary\"\n")
	write(t, filepath.Join(home, "media", "art", "pic.png"), "ARTDATA")
	write(t, filepath.Join(home, "media", "share", "photo.png"), "暫存的附件")
	write(t, filepath.Join(state, "secrets", "push.toml"), "private = \"秘密\"\n")
	write(t, filepath.Join(state, "runtime", "logs", "a.jsonl"), "log\n")
	write(t, filepath.Join(state, "personas", "official", "card.md"), "官方角色\n")
	return home, state
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newModule 建一個指向假家的模組（沒有 git 就跳過）。
func newModule(t *testing.T, home string, clock platform.Clock, notes *fakeNotes) *Module {
	t.Helper()
	if _, err := findGit(); err != nil {
		t.Skip("這台沒有 git")
	}
	d := Deps{Clock: clock}
	if notes != nil {
		d.Notify = notes
	}
	m := New(d)
	m.SetHome(home)
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	return m
}

// gitIn 在測試裡直接跑 git（不讀這台電腦的 git 設定）。
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	bin, err := findGit()
	if err != nil {
		t.Skip("這台沒有 git")
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = localEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// treeFiles 列 repo 現在這版的檔（排好）。
func treeFiles(t *testing.T, gitDir string) []string {
	t.Helper()
	out := gitIn(t, gitDir, "--git-dir="+gitDir, "ls-tree", "-r", "--name-only", "--full-tree", branch)
	if out == "" {
		return nil
	}
	list := strings.Split(out, "\n")
	sort.Strings(list)
	return list
}

func commitCount(t *testing.T, gitDir string) int {
	t.Helper()
	n, err := strconv.Atoi(gitIn(t, gitDir, "--git-dir="+gitDir, "rev-list", "--count", branch))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

type fakeNotes struct {
	mu   sync.Mutex
	sent []*sdk.Notification
}

func (f *fakeNotes) Send(_ context.Context, n *sdk.Notification) (*sdk.Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, n)
	return n, nil
}

func (f *fakeNotes) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

func ownerActor() *sdk.Actor { return &sdk.Actor{Name: "owner(web)"} }
