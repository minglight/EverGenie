package ship

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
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
	res, err := w.s.Publish(context.Background(), false, "")
	if err == nil || res.Pushed {
		w.t.Fatalf("要停下來（%s）", part)
	}
	has(w.t, "原因", err.Error(), part)
	want(w.t, "公開的那份不能動", w.main(w.public), before)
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
	if err := scanDir(context.Background(), repo{w.dev}, w.dev); err != nil {
		t.Fatalf("最後的樹本身是乾淨的：%v", err)
	}
	w.refuse("還在歷史裡")
}

func TestPublishBlocksPrivateWordInCommitMessage(t *testing.T) {
	w := newScanWorld(t)
	w.branch("p", map[string]string{"app.txt": "x\n"})
	w.commit("修藍莓小鎮的事", map[string]string{"app.txt": "y\n"})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	w.refuse("COMMIT_MESSAGE")
}

// 合併時手動塞進去、兩邊都沒有的內容也要掃到。
func TestPublishBlocksPrivateWordAddedInMerge(t *testing.T) {
	w := newScanWorld(t)
	w.branch("side", map[string]string{"app.txt": "side\n"})
	w.git(w.dev, "checkout", "-q", "-B", "p", "live/main")
	w.git(w.dev, "merge", "--no-ff", "--no-commit", "side")
	w.write(filepath.Join(w.dev, "app.txt"), "side 藍莓小鎮\n")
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
	w.refuse("公開前檢查")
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

// 新圖片要人看過；看過的是哪一版就只放行哪一版。中間加了又刪的圖也算。
func TestPublishStopsForNewBinaries(t *testing.T) {
	w := newWorld(t)
	w.branch("p", map[string]string{"shot.png": "\x89PNG\x00\x01"})
	w.commit("remove", map[string]string{"shot.png": "", "data.bin": "a\x00b"})
	w.git(w.dev, "push", "-q", "live", "HEAD:main")
	w.refuse("shot.png")
	w.refuse("data.bin")
	if _, err := w.s.Publish(context.Background(), false, w.main(w.public)); err == nil {
		t.Error("看過的是別的版本，不能放行")
	}
	if code, out := w.cli("publish", "--reviewed", w.main(w.live)); code != 0 {
		t.Fatal(out)
	}
	want(t, "公開的那份", w.main(w.public), w.main(w.live))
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
	w.mustTell("公開推送做好了")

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

// 只檢查模式不碰公開的那份。
func TestCheckOnlyModeNeverPublishes(t *testing.T) {
	w := newWorld(t)
	w.cfg.Mode = ModeCheckOnly
	if w.s.publishDue(w.now.AddDate(0, 1, 0)) {
		t.Error("只檢查模式不能推")
	}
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
