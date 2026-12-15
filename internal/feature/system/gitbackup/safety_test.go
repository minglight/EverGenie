package gitbackup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 私鑰檔開頭那一行（拆開寫，免得這個原始碼檔自己被當成私鑰）。
var keyHeader = "-----BEGIN " + "OPENSSH PRIVATE KEY-----"

// GBK-8：檔名像密碼、金鑰的（不分大小寫）一律不收；內容有私鑰開頭的小文字檔也不收。settings/ 其他的照收。
// 沒收的數量與前幾個路徑記在現況，給看板看。
func TestGitBackupSkipsSecretLookingFiles(t *testing.T) {
	home, state := fakeHome(t)
	secrets := []string{
		"vault/.env", "packages/mine/diary/.ENV.local", "settings/server.PEM", "vault/notes/my.key", "settings/cert.p12", "settings/c.pfx",
		"settings/app.keystore", "settings/app.JKS", "vault/id_rsa", "vault/id_rsa.pub", "vault/id_ed25519", "vault/ID_ECDSA_work", "vault/id_dsa",
		"packages/mine/diary/.npmrc", "vault/.netrc", "vault/.pypirc", "settings/credentials.json", "settings/Credentials-prod.json",
		"vault/passwords.kdbx", "vault/.htpasswd", "vault/prod.env", "vault/.git-credentials", "vault/.aws/credentials", "vault/work.OVPN",
		"vault/.pgpass", "vault/putty.ppk",
	}
	for _, rel := range secrets {
		write(t, filepath.Join(home, filepath.FromSlash(rel)), "secret\n")
	}
	write(t, filepath.Join(home, "vault", "notes", "pasted.md"), "不小心貼上的：\n"+keyHeader+"\nabc\n")
	write(t, filepath.Join(home, "vault", "notes", "env.md"), "講 .env 的筆記照收\n")
	write(t, filepath.Join(home, "vault", "notes", "keyboard.txt"), "照收\n")
	write(t, filepath.Join(home, "settings", "credentials.toml"), "照收（不是 credentials*.json）\n")
	write(t, filepath.Join(home, "media", "art", "id_rsa.png"), "照片那邊也一樣看檔名")

	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	ctx := context.Background()
	m.backup(ctx, sdk.BackupGitText)
	m.backup(ctx, sdk.BackupGitMedia)
	text := treeFiles(t, filepath.Join(state, "backups", "git", "text.git"))
	for _, rel := range append(secrets, "vault/notes/pasted.md") {
		if slices.Contains(text, rel) {
			t.Fatalf("%s 不能進文字備份：%v", rel, text)
		}
	}
	for _, rel := range []string{"settings/notify.toml", "settings/credentials.toml", "vault/notes/env.md", "vault/notes/keyboard.txt"} {
		if !slices.Contains(text, rel) {
			t.Fatalf("%s 要照收：%v", rel, text)
		}
	}
	if media := treeFiles(t, filepath.Join(state, "backups", "git", "media.git")); slices.Contains(media, "media/art/id_rsa.png") {
		t.Fatalf("照片那邊也看檔名：%v", media)
	}
	st, err := (&service{m: m}).GitStatus(ctx, &sdk.BackupGitStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if want := int32(len(secrets) + 2); st.Text.SecretLike != want || len(st.Text.SecretLikeExamples) != examplesMax {
		t.Fatalf("現況要說有幾個、列前幾個：%d（要 %d）%v", st.Text.SecretLike, want, st.Text.SecretLikeExamples)
	}
	for _, rel := range secretNames {
		if !secretName(strings.ToUpper(strings.ReplaceAll(rel, "*", "x"))) {
			t.Fatalf("%s 要不分大小寫", rel)
		}
	}
}

// GBK-5、8：文字的也能清舊紀錄（不小心放進去的檔從紀錄裡拿掉）；清完之後第一次推到同一個遠端用 --force-with-lease 蓋掉遠端的舊紀錄，
// 只在遠端還是上次推的那一版時才蓋；之後照常不強推。只有主人能清。
func TestGitBackupPruneTextReplacesRemoteHistoryOnce(t *testing.T) {
	home, state := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "remote.git")
	const url = "https://example.invalid/me/backup.git"
	clock := platform.NewFakeClock(testNow)
	m := newModule(t, home, clock, nil)
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	fakeRemote(t, url, remote)
	svc := &service{m: m}
	ctx := context.Background()
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: url, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	leak := filepath.Join(home, "vault", "notes", "leak.md")
	write(t, leak, "不該留在紀錄裡的東西\n")
	m.backup(ctx, sdk.BackupGitText)
	if err := os.Remove(leak); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if n := commitCount(t, remote); n != 2 {
		t.Fatalf("推了兩筆：%d", n)
	}
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: &sdk.Actor{Name: "life"}}); !isCode(err, sdk.ErrorCodeForbidden) {
		t.Fatalf("只有主人能清：%v", err)
	}
	if r, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: ownerActor()}); err != nil || !r.Started {
		t.Fatalf("主人可以清文字的：%+v %v", r, err)
	}
	waitFor(t, func() bool { return !m.pruning.Load() })
	textDir := filepath.Join(state, "backups", "git", "text.git")
	if n := commitCount(t, textDir); n != 1 {
		t.Fatalf("這台清完只剩一筆：%d", n)
	}
	write(t, filepath.Join(filepath.Dir(home), "leak-copy.md"), "不該留在紀錄裡的東西\n")
	blob := gitIn(t, textDir, "--git-dir="+textDir, "hash-object", filepath.Join(filepath.Dir(home), "leak-copy.md"))
	if _, err := os.Stat(filepath.Join(textDir, "objects", blob[:2], blob[2:])); !os.IsNotExist(err) {
		t.Fatalf("清掉的檔的資料要刪掉：%v", err)
	}
	s := m.snapshot(home)
	if s.PruneKind != sdk.BackupGitText || !strings.Contains(s.PruneResult, "清好了") || s.ForcePushLease == "" || s.ForcePushRemote != url {
		t.Fatalf("記下結果、下一次推要蓋掉：%+v", s)
	}

	// 下一小時：用 --force-with-lease 推，遠端也只剩一筆
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if n := commitCount(t, remote); n != 1 {
		t.Fatalf("遠端也換成只剩現在這版：%d", n)
	}
	if s := m.snapshot(home); !s.PushOK || s.ForcePushLease != "" || s.ForcePushRemote != "" {
		t.Fatalf("推成功就不再強推：%+v", s)
	}

	// 之後照常不強推：遠端被別的地方改過，就推不上去，不蓋掉
	other := filepath.Join(filepath.Dir(home), "other")
	gitIn(t, filepath.Dir(home), "clone", "-q", "-b", "main", remote, other)
	write(t, filepath.Join(other, "x.md"), "別的地方的改動\n")
	gitIn(t, other, "add", "x.md")
	gitIn(t, other, "commit", "-q", "-m", "別的")
	gitIn(t, other, "push", "-q", "origin", "HEAD:main")
	write(t, filepath.Join(home, "vault", "tasks", "T-2.md"), "新的單\n")
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if s := m.snapshot(home); s.PushOK || !strings.Contains(s.PushError, "不一樣的紀錄") {
		t.Fatalf("平常不強推：%+v", s)
	}
	if got := treeFiles(t, remote); !slices.Contains(got, "x.md") {
		t.Fatalf("遠端別人的改動留著：%v", got)
	}

}

// GBK-5：清完之後要蓋掉時，遠端在那之間被別人改過（不是我們上次推的那一版）：不蓋，推不上去、說白話。
func TestGitBackupForcePushNeedsRemoteUnchanged(t *testing.T) {
	home, _ := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "remote.git")
	const url = "git@example.invalid:me/backup.git"
	clock := platform.NewFakeClock(testNow)
	m := newModule(t, home, clock, nil)
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	fakeRemote(t, url, remote)
	svc := &service{m: m}
	ctx := context.Background()
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: url, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	m.backup(ctx, sdk.BackupGitText)
	write(t, filepath.Join(home, "vault", "tasks", "T-2.md"), "二\n")
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !m.pruning.Load() })
	other := filepath.Join(filepath.Dir(home), "other")
	gitIn(t, filepath.Dir(home), "clone", "-q", "-b", "main", remote, other)
	write(t, filepath.Join(other, "x.md"), "別人\n")
	gitIn(t, other, "add", "x.md")
	gitIn(t, other, "commit", "-q", "-m", "別人")
	gitIn(t, other, "push", "-q", "origin", "HEAD:main")
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	s := m.snapshot(home)
	if s.PushOK || !strings.Contains(s.PushError, "遠端有別人改過的東西，先不蓋掉") || s.ForcePushLease == "" {
		t.Fatalf("遠端被改過就不蓋，下一次還是只在一樣時才蓋：%+v", s)
	}
	if got := treeFiles(t, remote); !slices.Contains(got, "x.md") {
		t.Fatalf("別人的改動留著：%v", got)
	}
}

// GBK-9：文字的 repo 一個檔超過 50 MiB 不收（記在現況）；照片影片的沒有上限。推不上去說「太大」時，白話指到清掉舊紀錄。
func TestGitBackupTextFileSizeLimit(t *testing.T) {
	home, state := fakeHome(t)
	sparse := func(rel string, size int64) {
		p := filepath.Join(home, filepath.FromSlash(rel))
		write(t, p, "")
		if err := os.Truncate(p, size); err != nil {
			t.Fatal(err)
		}
	}
	sparse("vault/data/huge.bin", textMaxFile+1)
	sparse("vault/data/edge.bin", 1<<20) // 不算大，照收（1 MB 以上不看內容）
	sparse("vault/clips/movie.mp4", textMaxFile+1)
	sc, err := collect(home, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sc.tooBig, []string{"vault/data/huge.bin"}) {
		t.Fatalf("太大的：%v", sc.tooBig)
	}
	if !slices.ContainsFunc(sc.media, func(f file) bool { return f.rel == "vault/clips/movie.mp4" }) {
		t.Fatalf("照片影片沒有上限：%v", sc.media)
	}
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.backup(context.Background(), sdk.BackupGitText)
	text := treeFiles(t, filepath.Join(state, "backups", "git", "text.git"))
	if slices.Contains(text, "vault/data/huge.bin") || !slices.Contains(text, "vault/data/edge.bin") {
		t.Fatalf("%v", text)
	}
	st, _ := (&service{m: m}).GitStatus(context.Background(), &sdk.BackupGitStatusRequest{})
	if st.Text.TooBig != 1 || !slices.Equal(st.Text.TooBigExamples, []string{"vault/data/huge.bin"}) {
		t.Fatalf("現況：%+v", st.Text)
	}
	msg := plainPushError(&gitError{op: "push", msg: "remote: error: File vault/x.bin is 120.00 MB; this exceeds the file size limit", err: errors.New("exit 1")})
	if !strings.Contains(msg, "清掉舊紀錄") {
		t.Fatalf("太大推不上去要指到清掉舊紀錄：%q", msg)
	}
}

// GBK-11：主人在看板或指令設的遠端另外記在狀態資料夾；家的設定檔被別的方式改成別的網址，先不推，現況與健檢都說，
// 主人用同一個網址再設一次（確認）之後才推。
func TestGitBackupRemoteChangedOutsideNeedsOwnerConfirm(t *testing.T) {
	home, state := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "remote.git")
	const url = "https://example.invalid/me/backup.git"
	const sneaky = "https://example.invalid/someone/else.git"
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	cfg := filepath.Join(filepath.Dir(home), "gitconfig")
	write(t, cfg, "[url \"file://"+remote+"\"]\n\tinsteadOf = "+url+"\n\tinsteadOf = "+sneaky+"\n[protocol \"file\"]\n\tallow = always\n")
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	svc := &service{m: m}
	ctx := context.Background()
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: url, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	if got := loadConfirmedRemote(home); got != url {
		t.Fatalf("主人設的網址記在狀態資料夾：%q", got)
	}
	if _, err := os.Stat(filepath.Join(state, "backups", "git", "remote.json")); err != nil {
		t.Fatal(err)
	}
	// 設定檔被直接改掉（不經過主人）
	if _, err := platform.SetHomeTable(home, "backup", map[string]any{"git_remote": sneaky}, testNow); err != nil {
		t.Fatal(err)
	}
	m.backup(ctx, sdk.BackupGitText)
	if refs := gitIn(t, remote, "--git-dir="+remote, "for-each-ref"); refs != "" {
		t.Fatalf("沒確認過的網址不推：%q", refs)
	}
	st, _ := svc.GitStatus(ctx, &sdk.BackupGitStatusRequest{})
	if !st.RemoteUnconfirmed || st.Remote != sneaky || st.PushOK {
		t.Fatalf("現況要說遠端被改過：%+v", st)
	}
	res := m.check(ctx)
	if len(res) != 1 || res[0].Status != app.StatusWarn || !strings.Contains(res[0].Message, "還沒經過主人確認") {
		t.Fatalf("健檢亮「!」：%+v", res)
	}
	// 主人確認（同一個網址再設一次）
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: sneaky, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	m.backup(ctx, sdk.BackupGitText)
	if st, _ := svc.GitStatus(ctx, &sdk.BackupGitStatusRequest{}); st.RemoteUnconfirmed || !st.PushOK {
		t.Fatalf("確認之後推：%+v", st)
	}
	if res := m.check(ctx); len(res) != 0 {
		t.Fatalf("確認之後健檢正常：%+v", res)
	}
}

// GBK-2：讀不到的資料夾（權限 000）跳過、記下來，其他照收，整批不失敗。
func TestGitBackupSkipsUnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 讀得到所有資料夾")
	}
	home, state := fakeHome(t)
	locked := filepath.Join(home, "vault", "locked")
	write(t, filepath.Join(locked, "x.md"), "讀不到\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	if !m.backup(context.Background(), sdk.BackupGitText) {
		t.Fatalf("其他的照樣備份：%+v", m.snapshot(home).Text)
	}
	if got := treeFiles(t, filepath.Join(state, "backups", "git", "text.git")); !slices.Contains(got, "vault/tasks/T-1.md") {
		t.Fatalf("%v", got)
	}
	st, _ := (&service{m: m}).GitStatus(context.Background(), &sdk.BackupGitStatusRequest{})
	if st.Text.Unreadable != 1 || !slices.Equal(st.Text.UnreadableExamples, []string{"vault/locked"}) || st.Text.Error != "" {
		t.Fatalf("現況記「讀不到」：%+v", st.Text)
	}
}

// GBK-10：附件資料夾（media/share/）裡 vault 有引用的（寫成 /share/<名字> 或只寫完整檔名都算，跟 HBK-13 同一份清單）進 git 備份，
// 照副檔名分：圖、影片、聲音進照片那邊，其他進文字那邊；沒引用的不收。
func TestGitBackupTakesAttachmentsUsedInVault(t *testing.T) {
	home, state := fakeHome(t)
	share := filepath.Join(home, "media", "share")
	write(t, filepath.Join(share, "1700000000-aaaa-plan.pdf"), "PDF")
	write(t, filepath.Join(share, "1700000000-bbbb-shot.png"), "PNG")
	write(t, filepath.Join(share, "1700000000-cccc-unused.pdf"), "沒人用")
	write(t, filepath.Join(share, "1700000000-dddd-id.pem"), "金鑰檔一樣不收")
	write(t, filepath.Join(home, "vault", "tasks", "T-1.md"), "---\nattachments:\n  - /share/1700000000-aaaa-plan.pdf\n  - /share/1700000000-dddd-id.pem\n---\n")
	write(t, filepath.Join(home, "vault", "data", "x.json"), `{"file":"1700000000-bbbb-shot.png"}`)
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.backup(context.Background(), sdk.BackupGitText)
	m.backup(context.Background(), sdk.BackupGitMedia)
	text := treeFiles(t, filepath.Join(state, "backups", "git", "text.git"))
	media := treeFiles(t, filepath.Join(state, "backups", "git", "media.git"))
	if !slices.Contains(text, "media/share/1700000000-aaaa-plan.pdf") || slices.Contains(media, "media/share/1700000000-aaaa-plan.pdf") {
		t.Fatalf("有引用的 PDF 進文字那邊：%v / %v", text, media)
	}
	if !slices.Contains(media, "media/share/1700000000-bbbb-shot.png") || slices.Contains(text, "media/share/1700000000-bbbb-shot.png") {
		t.Fatalf("有引用的圖進照片那邊：%v / %v", text, media)
	}
	for _, rel := range []string{"media/share/1700000000-cccc-unused.pdf", "media/share/photo.png", "media/share/1700000000-dddd-id.pem"} {
		if slices.Contains(text, rel) || slices.Contains(media, rel) {
			t.Fatalf("%s 不收：%v / %v", rel, text, media)
		}
	}
}

// GBK-8（第三輪）：附件的名字前面有上傳前綴（看板上傳、evergenie share），檔名規則也比去掉前綴後的名字；
// 附件不管進哪個 repo 都看內容（圖片副檔名的私鑰檔也擋）。
func TestGitBackupAttachmentSecretsCaughtByNameAndContent(t *testing.T) {
	home, state := fakeHome(t)
	share := filepath.Join(home, "media", "share")
	names := []string{
		platform.UploadShareName(testNow, [2]byte{0xab, 0x01}, ".env"),
		platform.UploadShareName(testNow, [2]byte{0x00, 0x02}, "prod.env"),
		platform.IDShareName("id_rsa"),
		platform.IDShareName(".git-credentials"),
	}
	for _, n := range names {
		write(t, filepath.Join(share, n), "secret\n")
	}
	keyPic := platform.UploadShareName(testNow, [2]byte{0x00, 0x03}, "key.png")
	keyTxt := platform.IDShareName("notes.txt")
	okPic := platform.IDShareName("ok.png")
	write(t, filepath.Join(share, keyPic), keyHeader+"\nabc\n")
	write(t, filepath.Join(share, keyTxt), keyHeader+"\nabc\n")
	write(t, filepath.Join(share, okPic), "PNG")
	refs := "---\nattachments:\n"
	for _, n := range append(names, keyPic, keyTxt, okPic) {
		refs += "  - /share/" + n + "\n"
	}
	write(t, filepath.Join(home, "vault", "tasks", "T-1.md"), refs+"---\n")
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	m.backup(context.Background(), sdk.BackupGitText)
	m.backup(context.Background(), sdk.BackupGitMedia)
	text := treeFiles(t, filepath.Join(state, "backups", "git", "text.git"))
	media := treeFiles(t, filepath.Join(state, "backups", "git", "media.git"))
	for _, n := range append(names, keyPic, keyTxt) {
		rel := "media/share/" + n
		if slices.Contains(text, rel) || slices.Contains(media, rel) {
			t.Fatalf("%s 不能進備份：%v / %v", rel, text, media)
		}
	}
	if !slices.Contains(media, "media/share/"+okPic) {
		t.Fatalf("一般的附件照收：%v", media)
	}
	if st := m.snapshot(home); st.Text.SecretLike != len(names)+2 {
		t.Fatalf("現況算進去：%d %v", st.Text.SecretLike, st.Text.SecretLikeEx)
	}
}

// GBK-5（第三輪）：上一次備份有東西讀不到（或 vault 沒讀完）時不准清舊紀錄（那些檔這一版不在，清了舊版本就永久不見），
// 回白話原因；讀得到、下一次備份成功之後就可以清。
func TestGitBackupPruneRefusedWhileSomethingUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 讀得到所有資料夾")
	}
	home, _ := fakeHome(t)
	locked := filepath.Join(home, "vault", "locked")
	write(t, filepath.Join(locked, "x.md"), "暫時讀不到\n")
	m := newModule(t, home, platform.NewFakeClock(testNow), nil)
	ctx := context.Background()
	m.backup(ctx, sdk.BackupGitText)
	m.backup(ctx, sdk.BackupGitMedia)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	m.backup(ctx, sdk.BackupGitText)
	m.backup(ctx, sdk.BackupGitMedia)
	svc := &service{m: m}
	_, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: ownerActor()})
	if !isCode(err, sdk.ErrorCodeConflict) || !strings.Contains(err.Error(), "上一次備份有資料夾讀不到（例：vault/locked），現在清會把那些檔的舊版本一起清掉。先讓它讀得到、等下一次備份成功再清。") {
		t.Fatalf("文字的不能清：%v", err)
	}
	// vault 沒讀完：照片那邊（附件的引用清單不完整）也不清
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitMedia, By: ownerActor()}); !isCode(err, sdk.ErrorCodeConflict) || !strings.Contains(err.Error(), "vault 裡的檔") {
		t.Fatalf("照片的也不能清：%v", err)
	}
	if m.pruning.Load() {
		t.Fatal("不能開始清")
	}
	if err := os.Chmod(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	m.backup(ctx, sdk.BackupGitText)
	if r, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: ownerActor()}); err != nil || !r.Started {
		t.Fatalf("讀得到之後可以清：%+v %v", r, err)
	}
	waitFor(t, func() bool { return !m.pruning.Load() })
}

// GBK-4、5（第三輪）：推的時候逾時或連線中斷，查遠端現在的版本：已經是這次要推的就當推成功（強推的紀錄也清掉）；
// 遠端也查不到（真的沒推上去）就照舊算失敗。
func TestGitBackupInterruptedPushCheckedAgainstRemote(t *testing.T) {
	home, _ := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "remote.git")
	const url = "https://example.invalid/me/backup.git"
	clock := platform.NewFakeClock(testNow)
	m := newModule(t, home, clock, nil)
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	fakeRemote(t, url, remote)
	svc := &service{m: m}
	ctx := context.Background()
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: url, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	timedOut := func(err error) error { return &gitError{op: "push", msg: "", err: context.DeadlineExceeded} }
	pushResultOverride = timedOut
	t.Cleanup(func() { pushResultOverride = nil })
	m.backup(ctx, sdk.BackupGitText)
	if s := m.snapshot(home); !s.PushOK || s.PushedHead != s.Text.Head {
		t.Fatalf("推上去了只是沒等到回覆：當成功：%+v", s)
	}
	// 清舊紀錄之後的強推也一樣：逾時但遠端已經是新的那版，就清掉強推的紀錄
	write(t, filepath.Join(home, "vault", "tasks", "T-2.md"), "二\n")
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	pushResultOverride = nil
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !m.pruning.Load() })
	pushResultOverride = timedOut
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if s := m.snapshot(home); !s.PushOK || s.ForcePushLease != "" || commitCount(t, remote) != 1 {
		t.Fatalf("強推逾時但遠端已經換好：不再強推：%+v", s)
	}
	// 真的沒推上去（遠端不見了，查也查不到）：算失敗
	if err := os.RemoveAll(remote); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "vault", "tasks", "T-3.md"), "三\n")
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if s := m.snapshot(home); s.PushOK || !strings.Contains(s.PushError, "推太久") {
		t.Fatalf("查不到遠端就算失敗：%+v", s)
	}
}

// GBK-5（第三輪）：強推被拒（遠端不是記下來的那一版），但遠端那一版是我們推過的（例：上次推上去了卻沒記到）：換成它再推一次。
func TestGitBackupForcePushRetriesWhenRemoteIsOurs(t *testing.T) {
	home, _ := fakeHome(t)
	remote := filepath.Join(filepath.Dir(home), "remote.git")
	const url = "https://example.invalid/me/backup.git"
	clock := platform.NewFakeClock(testNow)
	m := newModule(t, home, clock, nil)
	gitIn(t, filepath.Dir(home), "init", "-q", "--bare", remote)
	fakeRemote(t, url, remote)
	svc := &service{m: m}
	ctx := context.Background()
	if _, err := svc.SetGitRemote(ctx, &sdk.BackupSetGitRemoteRequest{Remote: url, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	m.backup(ctx, sdk.BackupGitText)
	first := m.snapshot(home).Text.Head
	write(t, filepath.Join(home, "vault", "tasks", "T-2.md"), "二\n")
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if _, err := svc.PruneGitHistory(ctx, &sdk.BackupPruneGitHistoryRequest{Kind: sdk.BackupGitText, By: ownerActor()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !m.pruning.Load() })
	m.update(home, func(s *state) { s.ForcePushLease = first }) // 記到的是舊的那一版（遠端其實已經是第二版，也是我們推的）
	clock.Advance(time.Hour)
	m.backup(ctx, sdk.BackupGitText)
	if s := m.snapshot(home); !s.PushOK || s.ForcePushLease != "" {
		t.Fatalf("遠端那一版是我們推的：換 lease 再推一次：%+v", s)
	}
	if n := commitCount(t, remote); n != 1 {
		t.Fatalf("遠端換成只剩現在這版：%d", n)
	}
}
