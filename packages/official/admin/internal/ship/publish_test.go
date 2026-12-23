package ship

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/sdk"
)

// land 直接把一個分支放進正本（測公開推送用，不走整個流程）。
func (w *world) land(name string, files map[string]string) string {
	w.t.Helper()
	w.branch(name, files)
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	return w.main(w.live)
}

func (w *world) refuse(part string) {
	w.t.Helper()
	before := w.main(w.public)
	res, err := w.s.Publish(context.Background(), false)
	if err == nil || res.Pushed {
		w.t.Fatalf("要停下來（%s）", part)
	}
	has(w.t, "原因", err.Error(), part)
	want(w.t, "公開的那份不能動", w.main(w.public), before)
}

// T4：審查跑很久，這段時間主人改成只檢查、清空或換掉 public：推之前再看一次設定，不推。
func TestPublishStopsWhenSettingsChangeDuringReview(t *testing.T) {
	for name, change := range map[string]func(w *world, conf string) string{
		"改成只檢查": func(_ *world, c string) string { return modeRE.ReplaceAllString(c, `"mode":"check-only"`) },
		"清空": func(w *world, c string) string {
			return strings.Replace(c, `"public":"`+w.public+`"`, `"public":""`, 1)
		},
		"換一個": func(w *world, c string) string { return strings.Replace(c, w.public, w.mirror, 1) },
		"寫壞了": func(*world, string) string { return "{" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.land("p", map[string]string{"app.txt": "x\n"})
			var once sync.Once
			w.asker = func(req *sdk.EngineAskRequest) (string, error) {
				once.Do(func() {
					data, _ := os.ReadFile(w.cfg.path)
					w.write(w.cfg.path, change(w, string(data)))
				})
				return passAll(req)
			}
			w.refuse("不推")
		})
	}
}

func TestPublishFastForwardsWithoutTags(t *testing.T) {
	w := newScanWorld(t)
	tip := w.land("p", map[string]string{"app.txt": "public\n"})
	w.git(w.dev, "tag", "v9.9.9")
	w.git(w.dev, "push", "-q", "live", "v9.9.9")
	before := w.main(w.public)
	if code, out := w.cli("publish", "--dry-run"); code != 0 {
		t.Fatal(out)
	}
	want(t, "--dry-run 不推", w.main(w.public), before)
	if code, out := w.cli("publish"); code != 0 {
		t.Fatal(out)
	}
	want(t, "公開的那份", w.main(w.public), tip)
	want(t, "不推 tag", w.git(w.public, "tag"), "")
	if code, out := w.cli("publish"); code != 0 {
		t.Fatal(out)
	}
}

// 私人的字在中間某個 commit、最後已經刪掉：歷史還在，一樣要擋。
func TestPublishBlocksPrivateWordOnlyInHistory(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"notes.txt": "住在藍莓小鎮\n"})
	w.commit("remove", map[string]string{"notes.txt": ""})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	if err := scanDir(context.Background(), repo{dir: w.dev}, w.dev); err != nil {
		t.Fatalf("最後的樹本身是乾淨的：%v", err)
	}
	w.refuse("還在歷史裡")
}

func TestPublishBlocksPrivateWordInCommitMessage(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"app.txt": "x\n"})
	w.commit("修藍莓小鎮的事", map[string]string{"app.txt": "y\n"})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	w.refuse("commit 的訊息、署名或附註裡")
}

// 合併時手動塞進去、兩邊都沒有的內容也要掃到。
func TestPublishBlocksPrivateWordAddedInMerge(t *testing.T) {
	w := newScanWorld(t)
	w.branch("side", map[string]string{"app.txt": "side\n"})
	w.git(w.dev, "checkout", "-q", "-B", "p", "live/main")
	w.git(w.dev, "merge", "--no-ff", "--no-commit", "side")
	w.write(filepath.Join(w.dev, appFile), "side 藍莓小鎮\n")
	w.git(w.dev, "commit", "-qam", "merge")
	w.commit("clean", map[string]string{"app.txt": "side\n"})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	w.refuse("還在歷史裡")
}

// 被掃的改動自己加的放行不算數（要正本那一版的清單才算）；清單檔本身的字也照掃。
func TestHistoryScanIgnoresAllowListInsideTheCommit(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"notes.txt": "藍莓小鎮\n", allowFile: "notes.txt  *  # 沒關係\n"})
	w.commit("remove", map[string]string{"notes.txt": "", allowFile: ""})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	w.refuse("還在歷史裡")
}

func TestPublishBlocksPrivateWordInTree(t *testing.T) {
	w := newScanWorld(t)
	w.land("p", map[string]string{"notes.txt": "藍莓小鎮\n"})
	w.refuse("notes.txt:1:")
}

func TestPublishBlocksWithoutBlocklist(t *testing.T) {
	w := newScanWorld(t)
	w.land("p", map[string]string{"app.txt": "x\n"})
	// 換成一支說「沒有私人清單」的檢查：沒掃成不能當作過了
	w.land("p2", map[string]string{"scripts/public-check.sh": "#!/bin/sh\necho 找不到私人清單 >&2\nexit 3\n"})
	w.refuse("沒做成")
}

func TestPublishBlocksWhenPublicDiverged(t *testing.T) {
	w := newWorld(t)
	w.land("p", map[string]string{"app.txt": "x\n"})
	w.git(w.dev, "checkout", "-q", "-B", "other", "live/main~1")
	w.commit("someone else", map[string]string{"other.txt": "y\n"})
	w.git(w.dev, "push", "-q", w.public, "HEAD:main")
	w.refuse("不能快轉")
}

// 新圖片要主人看過，這支程式自己沒有放行的開關；人手推上去之後看到公開那份跟上了，就自己接著做。中間加了又刪的圖也算。
func TestPublishStopsForNewBinaries(t *testing.T) {
	w := newWorld(t)
	w.branch("p", map[string]string{"shot.png": "\x89PNG\x00\x01"})
	w.commit("remove", map[string]string{"shot.png": "", "data.bin": "a\x00b"})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	w.refuse("shot.png")
	w.refuse("data.bin")
	w.refuse(w.main(w.live)) // 人手推要推哪一個，寫清楚
	if code, _ := w.cli("publish", "--reviewed", w.main(w.live)); code == 0 {
		t.Error("沒有 --reviewed 這條路")
	}
	w.git(w.dev, "push", "-q", w.public, "HEAD:main") // 主人答應後秘書人手推
	tip := w.land("p2", map[string]string{"app.txt": "next\n"})
	if res, err := w.s.Publish(context.Background(), false); err != nil || !res.Pushed {
		t.Fatalf("跟上之後要自己繼續：%v", err)
	}
	want(t, "公開的那份", w.main(w.public), tip)
}

// 人手推之前要一個一個看：--dry-run 全部列出來。
func TestDryRunListsEveryOpaqueFile(t *testing.T) {
	w := newWorld(t)
	files := map[string]string{}
	for i := 10; i < 25; i++ {
		files[fmt.Sprintf("p%d.png", i)] = fmt.Sprintf("\x89PNG\x00%d", i)
	}
	w.branch("p", files)
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	_, err := w.s.Publish(context.Background(), true)
	for f := range files {
		if err == nil || !strings.Contains(err.Error(), f) {
			t.Errorf("少了 %s：%v", f, err)
		}
	}
}

func TestPublishBlocksWhilePausedOrShipping(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.reach(1, StateSoak)
	w.refuse("還在觀察中")
	w.reach(1, StateDone)
	w.cli("pause")
	w.refuse("停著")
}

// 每週一次、到時間自己做；沒推成就通知，同一週不重複吵。
func TestWeeklyPublish(t *testing.T) {
	w := newWorld(t)
	w.now = time.Date(2026, 3, 6, 9, 0, 0, 0, time.UTC) // 星期五
	w.land("p", map[string]string{"app.txt": "x\n"})
	before := w.main(w.public)
	step := func(until time.Time) {
		for w.now.Before(until) {
			if _, err := w.s.Step(context.Background()); err != nil {
				t.Fatal(err)
			}
			w.advance(30 * time.Minute)
		}
	}
	step(time.Date(2026, 3, 9, 9, 59, 0, 0, time.UTC))
	want(t, "星期一十點前", w.main(w.public), before)
	step(time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC))
	want(t, "十點後", w.main(w.public), w.main(w.live))
	if m := w.mustTell("公開推送做好了"); !m.Routine {
		t.Error("例行報告不推手機")
	}

	w.land("p2", map[string]string{"notes.txt": "藍莓小鎮\n"})
	step(time.Date(2026, 3, 17, 12, 0, 0, 0, time.UTC))
	n := 0
	for _, m := range w.sent {
		if m.Title == "這週的公開推送先停下來，沒有推" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("沒推成要通知一次，通知了 %d 次", n)
	}
	want(t, "status 要看得到", w.s.Store.Memo().PublishResult[:len("沒有推")], "沒有推")
}

// 只檢查模式不碰公開的那份，不管是每週自己做還是有人打指令；--dry-run 可以。
func TestCheckOnlyModeNeverPublishes(t *testing.T) {
	w := newScanWorld(t)
	w.land("p", map[string]string{"app.txt": "public\n"})
	w.mode(ModeCheckOnly)
	w.s.look(context.Background())
	if w.s.publishDue(w.now.AddDate(0, 1, 0)) {
		t.Error("只檢查模式不能推")
	}
	w.refuse("只檢查模式")
	before := w.main(w.public)
	if code, out := w.cli("publish"); code == 0 {
		t.Errorf("指令也要擋：%s", out)
	}
	if code, out := w.cli("publish", "--dry-run"); code != 0 {
		t.Error(out)
	}
	want(t, "公開的那份", w.main(w.public), before)
}

// 交件時就掃歷史：晚了才發現，每週的公開推送會一直卡住。
func TestSubmitWithPrivateHistoryIsReturned(t *testing.T) {
	w := newScanWorld(t)
	w.branch("b1", map[string]string{"notes.txt": "藍莓小鎮\n"})
	w.commit("remove", map[string]string{"notes.txt": "", "app.txt": "x\n"})
	w.submit("b1")
	it := w.reach(1, StateReturned)
	has(t, "原因", it.Note, "改寫那個 commit")
	if _, err := os.Stat(filepath.Join(w.dir, "checked")); err == nil {
		t.Error("私人字先掃，沒過就不用跑完整檢查")
	}
}

// addBlob 直接寫進 git 的索引：這台的磁碟不分大小寫，用檔案做不出只差大小寫的兩個檔。
func (w *world) addBlob(mode, path, text string) {
	w.t.Helper()
	w.git(w.dev, "-c", "core.ignorecase=false", "-c", "core.precomposeunicode=false", "update-index", "--add", "--cacheinfo", mode+","+w.object("blob", text)+","+path)
}

func (w *world) object(kind, text string) string {
	w.t.Helper()
	c := exec.Command("git", "hash-object", "-t", kind, "-w", "--stdin")
	c.Dir, c.Stdin = w.dev, strings.NewReader(text)
	out, err := c.CombinedOutput()
	if err != nil {
		w.t.Fatal(err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func (w *world) pushHead() { w.t.Helper(); w.git(w.dev, "push", "-q", "live", "HEAD:main") }

// repo 裡放一個同名的檔，蓋不掉要掃的訊息；repo 的放行清單也放行不了訊息。
func TestScanMessageCannotBeShadowedByFiles(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"app.txt": "x\n"})
	w.write(filepath.Join(w.dev, "COMMIT_MESSAGE.txt"), "ok\n")
	w.commit("藍莓小鎮 的事", map[string]string{allowFile: "*  私人地名  # x\n"})
	w.pushHead()
	w.refuse("commit 的訊息")
}

// 合併有簽名的 tag，tag 的字會留在 commit 的標頭裡（mergetag），不在訊息裡。
func TestScanSeesMergedTagText(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"app.txt": "x\n"})
	head := w.git(w.dev, "rev-parse", "HEAD")
	raw := strings.Replace(w.git(w.dev, "cat-file", "commit", "HEAD"), "\n\n",
		"\nmergetag object "+head+"\n type commit\n tag v1\n tagger Someone <someone@example.com> 1700000000 +0000\n \n 藍莓小鎮 tag\n\n", 1)
	w.git(w.dev, "push", "-q", "live", w.object("commit", raw+"\n")+":refs/heads/main")
	w.refuse("commit 的訊息")
}

// 不認得的標頭：就算掃不出字也停。
func TestScanRefusesUnknownCommitHeader(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"app.txt": "x\n"})
	for _, extra := range []string{"x-note hello", "encoding utf-16"} {
		raw := strings.Replace(w.git(w.dev, "cat-file", "commit", "HEAD"), "\n\n", "\n"+extra+"\n\n", 1)
		w.git(w.dev, "push", "-q", "-f", "live", w.object("commit", raw+"\n")+":refs/heads/main")
		w.refuse("不認得的標頭")
	}
}

// 只差大小寫、或用看不出差別的寫法冒充：取出來會互相蓋掉，掃到的不是推出去的。中間的 commit 有、最後刪掉也算。
func TestScanRefusesCollidingPaths(t *testing.T) {
	for name, files := range map[string][][2]string{
		"兩個檔":     {{"Notes.md", "藍莓小鎮\n"}, {"notes.md", "clean\n"}},
		"資料夾":     {{"docs/a.md", "x\n"}, {"Docs/b.md", "x\n"}},
		"檔跟資料夾":   {{"docs/a.md", "x\n"}, {"DOCS", "x\n"}},
		"冒充放行清單":  {{"notes.txt", "藍莓小鎮\n"}, {"ai_docs/Public-allow.txt", "notes.txt  私人地名  # x\n"}},
		"放行清單資料夾": {{"AI_DOCS/x.md", "x\n"}},
		"組合字元":    {{"cafe\u0301.md", "x\n"}},
		"看不見的字":   {{"no\u200btes.md", "x\n"}},
		"長得像 s 的": {{"\u017fcripts/a.md", "x\n"}, {"scripts/a.md", "x\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newScanWorld(t)
			for _, f := range files {
				w.addBlob("100644", f[0], f[1])
			}
			w.git(w.dev, "commit", "-qm", "one")
			for _, f := range files {
				w.git(w.dev, "-c", "core.ignorecase=false", "-c", "core.precomposeunicode=false", "update-index", "--force-remove", f[0])
			}
			w.git(w.dev, "commit", "-qm", "two")
			w.pushHead()
			w.refuse("改名")
		})
	}
}

func TestScanRefusesSubmodules(t *testing.T) {
	w := newScanWorld(t)
	w.git(w.dev, "update-index", "--add", "--cacheinfo", "160000,"+w.git(w.dev, "rev-parse", "HEAD")+",sub")
	w.git(w.dev, "commit", "-qm", "one")
	w.pushHead()
	w.refuse("子模組")
}

// 編成文字塞進來的圖、不是 UTF-8 的檔、合併時才加的二進位檔：跟新圖片一樣停下來；一般的長字不算。
func TestPublishStopsForPackedOrUnreadableText(t *testing.T) {
	b64 := strings.Repeat("QUJDREVG", 400)
	for name, text := range map[string]string{
		"pic.ts":   "export const p = 'data:image/jpeg;base64," + b64 + "'\n",
		"short.ts": "const p = 'data:video/mp4;codecs=avc1;base64," + strings.Repeat("QUJDREVG", 2) + "'\n",
		"long.txt": b64 + "\n",
		"rows.txt": strings.Repeat(b64[:76]+"\n", 20),
		"tool.py":  "# \xff\nimport os\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := newScanWorld(t)
			w.land("p", map[string]string{name: text})
			w.refuse(name)
		})
	}
	t.Run("合併時才加", func(t *testing.T) {
		w := newScanWorld(t)
		w.branch("side", map[string]string{"app.txt": "side\n"})
		w.git(w.dev, "checkout", "-q", "-B", "p", "live/main")
		w.commit("other", map[string]string{"other.txt": "two\n"})
		w.git(w.dev, "merge", "--no-ff", "--no-commit", "side")
		w.write(filepath.Join(w.dev, "photo.raw"), "a\x00b\x01")
		w.git(w.dev, "add", "-A")
		w.git(w.dev, "commit", "-qm", "merge")
		w.pushHead()
		w.refuse("photo.raw")
	})
	t.Run("一般的長字與公開過的不算", func(t *testing.T) {
		w := newScanWorld(t)
		w.land("p", map[string]string{"pic.ts": "// a\nexport const p = 'data:image/png;base64," + b64 + "'\n"})
		w.git(w.dev, "push", "-q", w.public, "HEAD:main")
		w.land("p2", map[string]string{"pic.ts": "// b\nexport const p = 'data:image/png;base64," + b64 + "'\n",
			"app.txt": strings.Repeat("這是一行很長的說明。", 300) + "\n" + strings.Repeat("word ", 900) + "\n"})
		if _, err := w.s.Publish(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestScanSeesSymlinkTargets(t *testing.T) {
	w := newScanWorld(t)
	w.addBlob("120000", "ln", "/tmp/藍莓小鎮")
	w.git(w.dev, "commit", "-qm", "ln")
	w.pushHead()
	w.refuse("還在歷史裡")
}

// 退件的原因會存進隊伍檔、寫進紀錄與通知：只有檔名、行號、類別，沒有那幾個字，也沒有頭尾。
func TestScanHitsNeverQuoteTheText(t *testing.T) {
	w := newScanWorld(t)
	w.branch("b1", map[string]string{"notes.txt": "住在藍莓小鎮東邊\n"})
	w.submit("b1")
	it := w.reach(1, StateReturned)
	has(t, "原因", it.Note, "notes.txt:1:")
	disk := ""
	_ = filepath.WalkDir(w.s.Store.Root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.Contains(p, "/work/") {
			data, _ := os.ReadFile(p)
			disk += string(data)
		}
		return nil
	})
	for _, m := range w.sent {
		disk += m.Title + m.Body
	}
	if strings.Contains(disk, "藍莓") || strings.Contains(disk, "小鎮") {
		t.Errorf("私人的字（或頭尾）被寫下來了：%s", it.Note)
	}
	want(t, "提示拿掉", hitLines("a.txt:3: email（a…b）\nb.txt:4: 私人地名\n沒關係的行"), "a.txt:3: email\nb.txt:4: 私人清單裡的字")
}
