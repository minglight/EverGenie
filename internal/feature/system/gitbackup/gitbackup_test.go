package gitbackup

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/engine/registry"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// GBK-1、2、3：第一次建 repo 並記一筆；沒變就不記；有變才記，作者固定、訊息帶時間；範圍跟整個家的備份一樣、照分法分兩堆。
func TestGitBackupCommitsOnlyWhenChanged(t *testing.T) {
	home, state := fakeHome(t)
	clock := platform.NewFakeClock(testNow)
	m := newModule(t, home, clock, nil)
	ctx := context.Background()
	if !m.backup(ctx, sdk.BackupGitText) || !m.backup(ctx, sdk.BackupGitMedia) {
		t.Fatal("第一次要建 repo 並記一筆")
	}
	text, media := filepath.Join(state, "backups", "git", "text.git"), filepath.Join(state, "backups", "git", "media.git")
	if got, want := treeFiles(t, text), []string{"home.toml", "packages/mine/diary/package.toml", "personas/mine/aki/card.md", "settings/notify.toml", "vault/tasks/T-1.md"}; !slices.Equal(got, want) {
		t.Fatalf("文字 repo 收的不對：%v", got)
	}
	if got := treeFiles(t, media); !slices.Equal(got, []string{"media/art/pic.png"}) {
		t.Fatalf("照片 repo 收的不對（附件暫存、秘密、狀態資料夾都不收）：%v", got)
	}
	if m.backup(ctx, sdk.BackupGitText) || m.backup(ctx, sdk.BackupGitMedia) {
		t.Fatal("沒變就不記")
	}
	clock.Advance(time.Hour)
	write(t, filepath.Join(home, "vault", "tasks", "T-1.md"), "改過了\n")
	if !m.backup(ctx, sdk.BackupGitText) {
		t.Fatal("有變要記")
	}
	if n := commitCount(t, text); n != 2 {
		t.Fatalf("文字 repo 要有 2 筆，有 %d", n)
	}
	who := gitIn(t, text, "--git-dir="+text, "log", "-1", "--format=%an <%ae>|%cn|%s", branch)
	if want := authorName + " <" + authorEmail + ">|" + authorName + "|備份 " + clock.Now().Format("2006-01-02 15:04"); who != want {
		t.Fatalf("作者固定、訊息帶時間：%q", who)
	}
	if err := os.Remove(filepath.Join(home, "personas", "mine", "aki", "card.md")); err != nil {
		t.Fatal(err)
	}
	m.backup(ctx, sdk.BackupGitText)
	if got := treeFiles(t, text); slices.Contains(got, "personas/mine/aki/card.md") {
		t.Fatalf("刪掉的檔下一筆就不在：%v", got)
	}
	s := m.snapshot(home)
	if s.Text.Error != "" || s.Text.Files != 4 || s.Text.Bytes <= 0 || !s.Text.LastAt.Equal(clock.Now()) || s.Media.Files != 1 {
		t.Fatalf("紀錄不對：%+v", s)
	}
}

// GBK-1：不讀寫家裡本來的 .git，家裡的 .gitignore 也不影響要收什麼。
func TestGitBackupIgnoresHomeOwnGit(t *testing.T) {
	home, state := fakeHome(t)
	gitIn(t, home, "init", "-q")
	write(t, filepath.Join(home, ".gitignore"), "vault/\n*.md\nsettings/\n")
	write(t, filepath.Join(home, ".gitattributes"), "* text=auto eol=lf\n*.md filter=lfs ident\n")
	write(t, filepath.Join(home, "vault", "notes", "crlf.md"), "第一行\r\n$Id$\r\n")
	before := snapshotDir(t, filepath.Join(home, ".git"))
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.backup(context.Background(), sdk.BackupGitText)
	got := treeFiles(t, filepath.Join(state, "backups", "git", "text.git"))
	for _, want := range []string{".gitignore", "settings/notify.toml", "vault/tasks/T-1.md", "personas/mine/aki/card.md"} {
		if !slices.Contains(got, want) {
			t.Fatalf("家裡的 .gitignore 不影響：少了 %s（%v）", want, got)
		}
	}
	for _, f := range got {
		if strings.HasPrefix(f, ".git/") {
			t.Fatalf("家裡的 .git 不收：%s", f)
		}
	}
	text := filepath.Join(state, "backups", "git", "text.git")
	if got := gitIn(t, text, "--git-dir="+text, "cat-file", "blob", branch+":vault/notes/crlf.md"); got != strings.TrimSpace("第一行\r\n$Id$") {
		t.Fatalf("家裡的 .gitattributes 不能改掉存進去的內容：%q", got)
	}
	if after := snapshotDir(t, filepath.Join(home, ".git")); after != before {
		t.Fatal("家裡本來的 .git 一點都不能動")
	}
}

func snapshotDir(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b.WriteString(path + " " + info.ModTime().String() + " " + strconv.FormatInt(info.Size(), 10) + "\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// GBK-2：一律不收的、分法固定（看路徑：media/ 底下全部與照片影片聲音的副檔名，不分大小寫）。
func TestGitBackupScopeAndSplit(t *testing.T) {
	home, state := fakeHome(t)
	write(t, filepath.Join(home, "docs", "rules.md"), "規矩\n")
	write(t, filepath.Join(home, "docs", "clip.MP4"), "影片")
	write(t, filepath.Join(home, "vault", "notes", "photo.JPG"), "照片")
	write(t, filepath.Join(home, "vault", "notes", "voice.m4a"), "聲音")
	write(t, filepath.Join(home, "media", "notes.txt"), "media 底下的都算照片那邊")
	write(t, filepath.Join(home, "media", "art", "runs", "draft.png"), "過程稿")
	write(t, filepath.Join(home, "vault", "notes", "a.md.bak-20261201-x"), "舊複本")
	write(t, filepath.Join(home, "packages", "mine", "diary", "node_modules", "x.js"), "下載的")
	write(t, filepath.Join(home, "vault", ".DS_Store"), "系統")
	write(t, filepath.Join(home, ".restore", "staging", "x.md"), "還原的工作資料夾")
	write(t, filepath.Join(home, "runtime", "tmp.txt"), "暫存")
	for _, d := range registry.WorkDirNames() {
		write(t, filepath.Join(home, d, "settings.json"), "AI 程式的工作資料夾")
		write(t, filepath.Join(home, "vault", d, "x.json"), "AI 程式的工作資料夾")
	}
	if err := os.Symlink(filepath.Join(state, "secrets", "push.toml"), filepath.Join(home, "vault", "secret-link.toml")); err != nil {
		t.Fatal(err)
	}
	sc, err := collect(home, true)
	if err != nil {
		t.Fatal(err)
	}
	names := func(fs []file) []string {
		out := []string{}
		for _, f := range fs {
			out = append(out, f.rel)
		}
		return out
	}
	text, media := names(sc.text), names(sc.media)
	if want := []string{"docs/rules.md", "home.toml", "packages/mine/diary/package.toml", "personas/mine/aki/card.md", "settings/notify.toml", "vault/tasks/T-1.md"}; !slices.Equal(text, want) {
		t.Fatalf("文字：%v", text)
	}
	if want := []string{"docs/clip.MP4", "media/art/pic.png", "media/notes.txt", "vault/notes/photo.JPG", "vault/notes/voice.m4a"}; !slices.Equal(media, want) {
		t.Fatalf("照片影片：%v", media)
	}
	for _, c := range []struct {
		rel   string
		media bool
	}{{"a.HEIC", true}, {"b/c.Tiff", true}, {"x.flac", true}, {"x.md", false}, {"x.pdf", false}, {"media/x.md", true}, {"mediax/y.md", false}} {
		if isMedia(c.rel, "media") != c.media {
			t.Fatalf("%s 分錯了", c.rel)
		}
	}
}

// GBK-4：只推文字那個；照片影片就算設了遠端也不推（程式裡擋）。
func TestGitBackupPushesTextOnly(t *testing.T) {
	home, state := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "remote.git")
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	fakeRemote(t, "https://example.invalid/me/backup.git", remote)
	svc := &service{m: m}
	if _, err := svc.SetGitRemote(context.Background(), &sdk.BackupSetGitRemoteRequest{Remote: "https://example.invalid/me/backup.git", By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	m.backup(context.Background(), sdk.BackupGitText)
	m.backup(context.Background(), sdk.BackupGitMedia)
	st, err := svc.GitStatus(context.Background(), &sdk.BackupGitStatusRequest{})
	if err != nil || !st.PushOK || st.PushError != "" || st.Remote == "" {
		t.Fatalf("文字要推成功：%+v %v", st, err)
	}
	got := treeFiles(t, remote)
	if !slices.Contains(got, "vault/tasks/T-1.md") || slices.Contains(got, "media/art/pic.png") {
		t.Fatalf("遠端只有文字：%v", got)
	}
	media := repo{bin: mustGit(t), dir: filepath.Join(state, "backups", "git", "media.git"), home: home, kind: sdk.BackupGitMedia}
	if err := media.push(context.Background(), "https://example.invalid/me/backup.git", ""); !errors.Is(err, errMediaNeverPushed) {
		t.Fatalf("照片影片永遠不推：%v", err)
	}
	if refs := gitIn(t, remote, "--git-dir="+remote, "for-each-ref", "--format=%(refname)"); refs != branch {
		t.Fatalf("遠端只有文字那一條：%q", refs)
	}
}

// fakeRemote 讓 git 把假的 https 網址換成本機的資料夾（只在這個測試的環境變數裡，不動這台電腦的 git 設定）。
func fakeRemote(t *testing.T, url, dir string) {
	t.Helper()
	cfg := filepath.Join(filepath.Dir(dir), "gitconfig")
	write(t, cfg, "[url \"file://"+dir+"\"]\n\tinsteadOf = "+url+"\n[protocol \"file\"]\n\tallow = always\n")
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func mustGit(t *testing.T) string {
	t.Helper()
	bin, err := findGit()
	if err != nil {
		t.Skip("這台沒有 git")
	}
	return bin
}

// GBK-4：推不上去超過一天才通知一次，好了之後再壞才會再通知；健檢超過一天亮「!」。
func TestGitBackupPushFailureNotifiesOnceAfterADay(t *testing.T) {
	home, _ := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "later.git")
	clock := platform.NewFakeClock(testNow)
	notes := &fakeNotes{}
	m := newModule(t, home, clock, notes)
	fakeRemote(t, "git@example.invalid:me/backup.git", remote)
	if _, err := (&service{m: m}).SetGitRemote(context.Background(), &sdk.BackupSetGitRemoteRequest{Remote: "git@example.invalid:me/backup.git", By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m.backup(ctx, sdk.BackupGitText)
	s := m.snapshot(home)
	if s.PushOK || s.PushError == "" || notes.count() != 0 {
		t.Fatalf("第一次推不上去：記原因、還不通知：%+v（%d 則）", s, notes.count())
	}
	if strings.Contains(s.PushError, "git@") || strings.Contains(s.PushError, "fatal") {
		t.Fatalf("原因要白話：%q", s.PushError)
	}
	for i := 0; i < 3; i++ {
		clock.Advance(13 * time.Hour)
		m.backup(ctx, sdk.BackupGitText)
	}
	if notes.count() != 1 {
		t.Fatalf("超過一天通知一次，發了 %d 則", notes.count())
	}
	n := notes.sent[0]
	if n.Lane != sdk.NotifyLaneSystem || n.Agent != "system" || n.URL != "/settings/machine" || n.Urgent {
		t.Fatalf("通知放系統那一欄、連到備份頁：%+v", n)
	}
	if res := failing(m.snapshot(home), clock.Now()); len(res) != 1 || res[0].Status != app.StatusWarn {
		t.Fatalf("健檢亮「!」：%+v", res)
	}
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if s := m.snapshot(home); !s.PushOK || s.PushNotified || !s.PushFailSince.IsZero() {
		t.Fatalf("好了之後清掉：%+v", s)
	}
	if res := failing(m.snapshot(home), clock.Now()); len(res) != 0 {
		t.Fatalf("好了之後健檢正常：%+v", res)
	}
	if notes.count() != 1 {
		t.Fatalf("好了不再通知，發了 %d 則", notes.count())
	}
}

// GBK-4：網址的樣子。
func TestGitBackupValidRemote(t *testing.T) {
	ok := []string{"", "git@github.com:me/backup.git", "ssh://git@example.com/me/backup.git", "https://github.com/me/backup.git", "example.com:me/b.git"}
	for _, s := range ok {
		if _, err := ValidRemote(s); err != nil {
			t.Fatalf("%q 要收：%v", s, err)
		}
	}
	bad := []string{"ssh://-oProxyCommand=x/b.git", "ssh://-me@example.com/b.git", "https://me:token@github.com/me/b.git", "https://token@github.com/me/b.git", "ssh://me:pw@example.com/b.git", "http://github.com/me/b.git",
		"file:///tmp/x", "ext::sh -c x", "-oProxyCommand=x:y", "github.com", "https://github.com/", "/tmp/repo", "https://github.com/me/b.git?x=1", "a b:c"}
	for _, s := range bad {
		if _, err := ValidRemote(s); err == nil {
			t.Fatalf("%q 不能收", s)
		}
	}
	if _, err := ValidRemote("https://me:token@github.com/me/b.git"); err == nil || !strings.Contains(err.Error(), "帳號或密碼") {
		t.Fatalf("帶帳密的要說清楚：%v", err)
	}
}

// GBK-4、5：改遠端、清舊紀錄只有主人能做；看現況誰都可以。
func TestGitBackupOwnerOnly(t *testing.T) {
	home, _ := fakeHome(t)
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	svc := &service{m: m}
	ctx := context.Background()
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: "git@github.com:me/b.git", By: &sdk.Actor{Name: "life"}}); !isCode(err, sdk.ErrorCodeForbidden) {
		t.Fatalf("秘書不能改遠端：%v", err)
	}
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitMedia, By: &sdk.Actor{Name: "life"}}); !isCode(err, sdk.ErrorCodeForbidden) {
		t.Fatalf("秘書不能清舊紀錄：%v", err)
	}
	if _, err := svc.GitStatus(ctx, &sdk.BackupGitStatusRequest{}); err != nil {
		t.Fatalf("誰都可以看：%v", err)
	}
	if readRemote(home) != "" {
		t.Fatal("被擋的不能寫進設定")
	}
	r, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: "git@github.com:me/b.git", By: ownerActor()})
	if err != nil || r.Remote != "git@github.com:me/b.git" || readRemote(home) != r.Remote || r.Backup == "" {
		t.Fatalf("主人可以改，寫進 home.toml（留舊檔備份）：%+v %v", r, err)
	}
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: "https://me:token@github.com/me/b.git", By: ownerActor()}); !isCode(err, sdk.ErrorCodeInvalid) {
		t.Fatalf("帶帳密的網址主人也不能設：%v", err)
	}
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{By: ownerActor()}); err != nil || readRemote(home) != "" {
		t.Fatalf("清掉＝不推：%v", err)
	}
}

func isCode(err error, code sdk.ErrorCode) bool {
	var se *sdk.Error
	return errors.As(err, &se) && se.Code == code
}

// GBK-5：每月估一次，超過門檻一個月只問一次；主人按了才清，清完只剩一筆；文字那個永遠不清。
func TestGitBackupMediaPrune(t *testing.T) {
	home, state := fakeHome(t)
	old := pruneAskBytes
	pruneAskBytes = 1000
	t.Cleanup(func() { pruneAskBytes = old })
	clock := platform.NewFakeClock(testNow)
	notes := &fakeNotes{}
	m := newModule(t, home, clock, notes)
	ctx := context.Background()
	big := strings.Repeat("舊照片", 2000)
	write(t, filepath.Join(home, "media", "art", "old.png"), big)
	m.backup(ctx, sdk.BackupGitMedia) // 這個月看過了：還沒有舊紀錄
	if notes.count() != 0 {
		t.Fatalf("還沒有舊紀錄不問：%d", notes.count())
	}
	if err := os.Remove(filepath.Join(home, "media", "art", "old.png")); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitMedia)
	if notes.count() != 0 {
		t.Fatal("同一個月只看一次")
	}
	clock.Set(time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
	write(t, filepath.Join(home, "media", "art", "new.png"), "新")
	m.backup(ctx, sdk.BackupGitMedia)
	if notes.count() != 1 || m.snapshot(home).Reclaimable < int64(len(big))/2 {
		t.Fatalf("下個月看：超過門檻問一次（%d 則，%d）", notes.count(), m.snapshot(home).Reclaimable)
	}
	if !strings.Contains(notes.sent[0].Context, "找不回來") || notes.sent[0].URL != "/settings/machine" {
		t.Fatalf("通知要說清楚、連到備份頁：%+v", notes.sent[0])
	}
	clock.Advance(time.Hour)
	write(t, filepath.Join(home, "media", "art", "new2.png"), "新2")
	m.backup(ctx, sdk.BackupGitMedia)
	if notes.count() != 1 {
		t.Fatal("一個月只問一次")
	}
	media := filepath.Join(state, "backups", "git", "media.git")
	if commitCount(t, media) < 3 {
		t.Fatal("清之前有好幾筆")
	}
	svc := &service{m: m}
	if r, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitMedia, By: ownerActor()}); err != nil || !r.Started {
		t.Fatalf("主人可以清：%+v %v", r, err)
	}
	waitFor(t, func() bool { return !m.pruning.Load() })
	if n := commitCount(t, media); n != 1 {
		t.Fatalf("清完只剩一筆，有 %d", n)
	}
	if got := treeFiles(t, media); !slices.Equal(got, []string{"media/art/new.png", "media/art/new2.png", "media/art/pic.png"}) {
		t.Fatalf("現在這版留著：%v", got)
	}
	write(t, filepath.Join(filepath.Dir(home), "old-copy.png"), big)
	blob := gitIn(t, media, "--git-dir="+media, "hash-object", filepath.Join(filepath.Dir(home), "old-copy.png"))
	if _, err := os.Stat(filepath.Join(media, "objects", blob[:2], blob[2:])); !os.IsNotExist(err) {
		t.Fatalf("舊照片的資料要刪掉：%v", err)
	}
	if packs, _ := filepath.Glob(filepath.Join(media, "objects", "pack", "*.pack")); len(packs) != 0 {
		t.Fatalf("不重新打包（不要另外一份空間）：%v", packs)
	}
	if s := m.snapshot(home); s.Reclaimable != 0 || !strings.Contains(s.PruneResult, "清好了") {
		t.Fatalf("結果記下來：%+v", s)
	}
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{By: ownerActor()}); !isCode(err, sdk.ErrorCodeInvalid) {
		t.Fatalf("要說清哪一個：%v", err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等太久")
}

// GBK-3：同一個 repo 不會疊在一起做（上一次或清舊紀錄還在做，這一次略過）。
func TestGitBackupDoesNotOverlap(t *testing.T) {
	home, state := fakeHome(t)
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.textLock.Lock()
	if m.backup(context.Background(), sdk.BackupGitText) {
		t.Fatal("拿不到鎖要略過")
	}
	m.textLock.Unlock()
	if _, err := os.Stat(filepath.Join(state, "backups", "git", "text.git")); !os.IsNotExist(err) {
		t.Fatalf("略過的那次什麼都不做：%v", err)
	}
	if !m.backup(context.Background(), sdk.BackupGitText) {
		t.Fatal("鎖放開之後照常做")
	}
}

// GBK-7：沒有 git 健檢亮「!」（白話＋下一步），看板也看得到原因；不算備份失敗。
func TestGitBackupHealthWithoutGit(t *testing.T) {
	home, _ := fakeHome(t)
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.gitPath = func() (string, error) { return "", errNoGit }
	if m.backup(context.Background(), sdk.BackupGitText) {
		t.Fatal("沒有 git 不做")
	}
	res := m.check(context.Background())
	if len(res) != 1 || res[0].Status != app.StatusWarn || !strings.Contains(res[0].Message, "沒有 git") || res[0].Fix == "" {
		t.Fatalf("健檢：%+v", res)
	}
	st, err := (&service{m: m}).GitStatus(context.Background(), &sdk.BackupGitStatusRequest{})
	if err != nil || st.Problem == "" || st.Text.Error != "" {
		t.Fatalf("看板看得到原因、不算失敗：%+v %v", st, err)
	}
	if got := m.Checks(); len(got) != 1 || !strings.HasPrefix(got[0].Name, "data.") {
		t.Fatalf("健檢放「資料」那一組：%+v", got)
	}
}

// GBK-3：備份一直沒做成超過一天健檢亮「!」。
func TestGitBackupFailingOverADayWarns(t *testing.T) {
	now := testNow
	s := state{}
	s.Media.FailingSince, s.Media.Error = now.Add(-25*time.Hour), "這台電腦的空間不夠"
	s.Text.FailingSince = now.Add(-time.Hour)
	res := failing(s, now)
	if len(res) != 1 || res[0].Status != app.StatusWarn || !strings.Contains(res[0].Message, "照片影片") {
		t.Fatalf("%+v", res)
	}
}

// 模組交出的三個方法掛得上 API（sdk 認得、簽名對）。
func TestGitBackupRoutesMount(t *testing.T) {
	for _, r := range New(Deps{}).Routes() {
		if err := sdk.MountMethods(http.NewServeMux(), r.Service, r.Impl, r.Methods); err != nil {
			t.Fatal(err)
		}
	}
}

// GBK-1、2：第 1 版佈局的家：repo 放 <家>/runtime/git-backup/；圖庫 runtime/art/ 進照片那個，其他 runtime/ 與秘密檔不收。
func TestGitBackupLayoutV1(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	write(t, filepath.Join(home, "home.toml"), "[user]\nname = \"測試主人\"\ntimezone = \"Asia/Taipei\"\n[slots]\ndefault = \"life\"\n[slots.life]\nlabel = \"生活\"\nremind = \"08:30\"\ncheck = \"18:00\"\n"+
		"[accounts]\ndefault = \"main\"\n[accounts.main]\nengine = \"test-engine\"\n[web]\nport = 18732\n[sessions]\nautostart = false\n[runtime]\nmachine = \"t\"\n")
	write(t, filepath.Join(home, "vault", "tasks", "T-1.md"), "單\n")
	write(t, filepath.Join(home, "runtime", "art", "pic.png"), "ART")
	write(t, filepath.Join(home, "runtime", "share", "tmp.png"), "暫存")
	write(t, filepath.Join(home, "runtime", "logs", "a.jsonl"), "log")
	write(t, filepath.Join(home, "secrets", "push.toml"), "private = \"秘密\"\n")
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.backup(context.Background(), sdk.BackupGitText)
	m.backup(context.Background(), sdk.BackupGitMedia)
	dir := filepath.Join(home, "runtime", "git-backup")
	if got := treeFiles(t, filepath.Join(dir, "text.git")); !slices.Equal(got, []string{"home.toml", "vault/tasks/T-1.md"}) {
		t.Fatalf("文字：%v", got)
	}
	if got := treeFiles(t, filepath.Join(dir, "media.git")); !slices.Equal(got, []string{"runtime/art/pic.png"}) {
		t.Fatalf("照片：%v", got)
	}
}

// GBK-2：讀不到的檔跳過，不讓整個 repo 一直備份不成。
func TestGitBackupSkipsUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 讀得到所有檔")
	}
	home, state := fakeHome(t)
	locked := filepath.Join(home, "vault", "notes", "locked.md")
	write(t, locked, "讀不到\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	if !m.backup(context.Background(), sdk.BackupGitText) {
		t.Fatalf("其他的檔照樣備份：%+v", m.snapshot(home).Text)
	}
	got := treeFiles(t, filepath.Join(state, "backups", "git", "text.git"))
	if slices.Contains(got, "vault/notes/locked.md") || !slices.Contains(got, "vault/tasks/T-1.md") {
		t.Fatalf("%v", got)
	}
}
