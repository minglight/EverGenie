package ship

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSubmitRefusesBadInput(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	ok := map[string]string{"--task": "DEV-1", "--branch": "b1", "--repo": w.dev, "--summary": "一句話"}
	try := func(change map[string]string, extra ...string) (int, string) {
		args := []string{"submit"}
		for k, v := range ok {
			if c, has := change[k]; has {
				v = c
			}
			args = append(args, k, v)
		}
		return w.cli(append(args, extra...)...)
	}
	for name, c := range map[string]map[string]string{"單號": {"--task": "dev"}, "分支": {"--branch": "nope"}, "選項當分支": {"--branch": "-x"}, "repo": {"--repo": w.dir}, "空的一句話": {"--summary": " "}, "兩行": {"--summary": "a\nb"}} {
		if code, out := try(c); code != 1 {
			t.Errorf("%s：%d %s", name, code, out)
		}
	}
	if code, _ := try(nil, "--shot", filepath.Join(w.dir, "none.png")); code != 1 {
		t.Error("截圖不在要說")
	}
	w.write(filepath.Join(w.dev, appFile), "還沒 commit\n")
	if code, out := try(nil); code != 1 || !strings.Contains(out, "沒 commit") {
		t.Errorf("有沒 commit 的改動：%d %s", code, out)
	}
	w.git(w.dev, "checkout", "-q", ".")
	if code, out := try(nil); code != 0 {
		t.Fatal(out)
	}
	if code, out := try(nil); code != 1 || !strings.Contains(out, "交過了") {
		t.Errorf("同一個 commit 交兩次：%d %s", code, out)
	}
	for _, args := range [][]string{{}, {"nope"}, {"undo"}, {"status", "x"}, {"submit", "--what", "x"}} {
		var out bytes.Buffer
		if code := Main(context.Background(), args, "/x", &out, &out); code != 2 {
			t.Errorf("%v 的結束碼 %d，要 2", args, code)
		}
	}
}

func TestStatusJSONAndHistory(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "FAILTEST\n"})
	w.submit("b1")
	w.reach(1, StateReturned)
	var got struct {
		Running bool
		Items   []Item
	}
	_, out := w.cli("status", "--json")
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Items) != 0 || got.Running {
		t.Fatalf("%v %s", err, out)
	}
	_, out = w.cli("status", "--history", "--json")
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Items) != 1 {
		t.Fatalf("%v %s", err, out)
	}
	if _, out = w.cli("status", "--history"); !strings.Contains(out, "退回給交件的人") {
		t.Error(out)
	}
}

// 同時交很多件，編號不重複、一件都不掉。
func TestConcurrentSubmitsGetDistinctIDs(t *testing.T) {
	s := Store{t.TempDir()}
	errs := make(chan error, 20)
	for range 20 {
		go func() { errs <- s.Add(&Item{Kind: KindChange, State: StateQueued}) }()
	}
	for range 20 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.List()
	if err != nil || len(items) != 20 || items[19].ID != 20 {
		t.Fatalf("%d 件 %v", len(items), err)
	}
}

// 進度檔壞了：什麼都不動，不當作沒有那一件。
func TestCorruptItemStopsEverything(t *testing.T) {
	w := newWorld(t)
	w.branch("b1", map[string]string{"app.txt": "x\n"})
	w.submit("b1")
	w.write(w.s.Store.itemPath(1), "{")
	if busy, err := w.s.Step(context.Background()); busy || err == nil {
		t.Fatalf("要停：%v %v", busy, err)
	}
}

// 同一個進度資料夾只會有一支常駐；叫停就停。
func TestOnlyOneServe(t *testing.T) {
	w := newWorld(t)
	unlock, err := w.s.Store.lock("serve.lock", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Serve(context.Background()); !errors.Is(err, errLocked) {
		t.Fatalf("第二支要說已經有了：%v", err)
	}
	unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.s.Serve(ctx); err != nil {
		t.Fatal(err)
	}
}

// 環境一直有問題（正本連不上）：先重試，試很多次還是不行才停下來找人。
func TestPersistentTroubleStops(t *testing.T) {
	w := newWorld(t)
	for i := 1; i <= failLimit; i++ {
		if p := w.s.Store.Paused(); p != nil {
			t.Fatalf("第 %d 次就停了", i)
		}
		w.s.trouble(context.Background(), errors.New("連不上正本"))
	}
	w.mustTell("連不上正本")
	if p := w.s.Store.Paused(); p == nil || p.Kind != pauseStuck {
		t.Errorf("%+v", p)
	}
}

// 主人叫停跟程式自己停下來是兩件事：誰先誰後都不會蓋掉另一個，等人處理的解除之後主人的叫停還在。
func TestOwnerPauseAndStuckAreSeparate(t *testing.T) {
	owner, stuck := Pause{Kind: pauseOwner, Reason: "先不要"}, Pause{Kind: pauseStuck, Item: 3, Reason: "換不回去"}
	for _, order := range [][]Pause{{owner, stuck}, {stuck, owner}} {
		s := Store{t.TempDir()}
		for _, p := range order {
			if err := s.SetPause(p); err != nil {
				t.Fatal(err)
			}
		}
		if p := s.Paused(); p.Kind != pauseStuck || p.Item != 3 || p.Reason != "換不回去" {
			t.Errorf("先說等人處理的：%+v", p)
		}
		left, err := s.Resume()
		if err != nil || left == nil || left.Reason != "先不要" {
			t.Errorf("主人的叫停要還在：%+v %v", left, err)
		}
		if left, err := s.Resume(); err != nil || left != nil || s.Paused() != nil {
			t.Errorf("再解除一次才全部繼續：%+v %v", left, err)
		}
	}
}

func TestLoadConfigRejectsMistakes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ship.json")
	for name, c := range map[string]struct{ text, says string }{
		"打錯欄位":    {`{"mod":"all"}`, "mod"},
		"模式":      {`{"mode":"yes"}`, "mode"},
		"時間":      {`{"quiet":{"from":"22","to":"07:00"}}`, "HH:MM"},
		"時區":      {`{"timezone":"Mars/Base"}`, "timezone"},
		"別台沒寫位置":  {`{"homes":[{"target":"workshop","agent":"a"},{"target":"mini","host":"other","agent":"a"}]}`, "socket"},
		"跟著不在的家":  {`{"homes":[{"target":"workshop","agent":"a"},{"target":"mini-dev","follows":"mini","agent":"a"}]}`, "跟著"},
		"一次全部":    {`{"homes":[{"target":"workshop","agent":"a"},{"target":"all","agent":"a"}]}`, "不是可以自動上線的家"},
		"別的家":     {`{"homes":[{"target":"workshop","agent":"a"},{"target":"family","agent":"a"}]}`, "不是可以自動上線的家"},
		"備援的家不在":  {`{"notify":{"home":"workshop","agent":"a","fallback":["mini"]}}`, "notify.fallback"},
		"沒寫職位":    {`{"homes":[{"target":"workshop"}]}`, "agent"},
		"重複":      {`{"homes":[{"target":"workshop","agent":"a"},{"target":"workshop","agent":"a"}]}`, "重複"},
		"通知的家不在":  {`{"homes":[{"target":"mini","agent":"a"}]}`, "notify.home"},
		"觀察 0 分鐘": {`{"soak":{"green_minutes":0}}`, "green_minutes"},
	} {
		if err := os.WriteFile(p, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s：%v", name, err)
		}
	}
	if err := os.WriteFile(p, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(p)
	if err != nil || c.Mode != ModeCheckOnly || c.Homes[0].Target != "workshop" {
		t.Errorf("什麼都沒寫＝只檢查：%+v %v", c, err)
	}
	if _, err := LoadConfig(p + ".none"); err == nil || !strings.Contains(err.Error(), "install") {
		t.Errorf("沒有設定檔要說怎麼做：%v", err)
	}
}

func TestQuietWindow(t *testing.T) {
	c := &Config{loc: time.UTC, Quiet: QuietConfig{From: "22:00", To: "07:01"}}
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", "2026-03-03 "+s); return v }
	for s, quiet := range map[string]bool{"21:59": false, "22:00": true, "23:59": true, "00:00": true, "07:00": true, "07:01": false, "12:00": false} {
		if _, got := c.quietUntil(at(s)); got != quiet {
			t.Errorf("%s：%v", s, got)
		}
	}
	if until, ok := c.room(at("21:30"), time.Hour); ok || until.Format("02 15:04") != "04 07:01" {
		t.Errorf("來不及要等到隔天早上：%v %v", until, ok)
	}
	c.Quiet = QuietConfig{From: "13:00", To: "14:00"}
	if _, q := c.quietUntil(at("13:30")); !q {
		t.Error("同一天之內的時段")
	}
	c.Quiet = QuietConfig{From: "00:00", To: "00:00"}
	if _, q := c.quietUntil(at("00:00")); q {
		t.Error("兩個一樣＝沒有安靜時段")
	}
}

// install --root：檔案都放好、不叫 launchctl；再裝一次不蓋掉主人填好的設定。
func TestInstallDryRoot(t *testing.T) {
	src, root := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{"evergenie-ship": "ship", "evergenie-engine-one": "engine", "evergenie-engine-fake": "fake"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	in := Install{Self: filepath.Join(src, "evergenie-ship"), Root: root, Path: "/a&b:/usr/bin", Out: &out,
		launchctl: func(args ...string) error { t.Errorf("不能叫 launchctl：%v", args); return nil }}
	if err := in.Run(); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, ".evergenie-release")
	for f, text := range map[string]string{"ship/bin/evergenie-ship": "ship", "ship/bin/evergenie-engine": "engine"} {
		data, _ := os.ReadFile(filepath.Join(base, f))
		info, err := os.Stat(filepath.Join(base, f))
		if string(data) != text || err != nil || info.Mode().Perm() != 0o755 {
			t.Errorf("%s：%q %v", f, data, err)
		}
	}
	plist, err := os.ReadFile(filepath.Join(root, "Library", "LaunchAgents", "com.evergenie.ship.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"<string>serve</string>", filepath.Join(base, "ship", "bin", "evergenie-ship"), "/a&amp;b:/usr/bin", "AbandonProcessGroup", "KeepAlive"} {
		has(t, "plist", string(plist), s)
	}
	conf := filepath.Join(base, "ship.json")
	if c, err := LoadConfig(conf); err != nil || c.Mode != ModeCheckOnly {
		t.Fatalf("預設要是只檢查：%v", err)
	}
	if err := os.WriteFile(conf, []byte(`{"mode":"workshop"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := in.Run(); err != nil {
		t.Fatal(err)
	}
	if c, _ := LoadConfig(conf); c.Mode != ModeWorkshop {
		t.Error("設定被蓋掉了")
	}
	link := filepath.Join(root, ".local", "bin", "evergenie-ship")
	if to, err := os.Readlink(link); err != nil || to != filepath.Join(base, "ship", "bin", "evergenie-ship") {
		t.Errorf("入口指到 %q：%v", to, err)
	}
	_ = os.Remove(link)
	if err := os.WriteFile(link, []byte("別人的"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := in.Run(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(link); string(data) != "別人的" {
		t.Errorf("別人的同名檔被蓋掉了：%q", data)
	}
	has(t, "說明", out.String(), "本來就有別的東西，沒有動它")
	if err := os.WriteFile(filepath.Join(src, "evergenie-engine-two"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := in.Run(); err == nil || !strings.Contains(err.Error(), "--engine") {
		t.Errorf("兩支引擎不能猜：%v", err)
	}
}

// 開服務：先收掉舊的，系統說忙就再試。
func TestInstallReloadsService(t *testing.T) {
	var calls []string
	busy := 2
	in := Install{Out: &bytes.Buffer{}, wait: func(time.Duration) {}, launchctl: func(args ...string) error {
		calls = append(calls, args[0])
		if args[0] == "bootstrap" && busy > 0 {
			busy--
			return errors.New("busy")
		}
		return nil
	}}
	if err := in.reload("x.plist"); err != nil {
		t.Fatal(err)
	}
	want(t, "順序", strings.Join(calls, " "), "bootout bootstrap bootstrap bootstrap")
}

// 舊的輸出放一個月就清掉；還在用的不動。
func TestOldLogsArePruned(t *testing.T) {
	w := newWorld(t)
	w.now = time.Now()
	for name, age := range map[string]int{"0001-check.log": 40, "0002-check.log": 3, "0001-check.d/ci.log": 40} {
		p := filepath.Join(w.s.logs(), name)
		w.write(p, "x")
		old := time.Now().AddDate(0, 0, -age)
		for _, f := range []string{p, filepath.Dir(p)} {
			if err := os.Chtimes(f, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.s.prune()
	left, _ := filepath.Glob(filepath.Join(w.s.logs(), "*"))
	if len(left) != 1 || filepath.Base(left[0]) != "0002-check.log" {
		t.Errorf("留下 %v", left)
	}
}
