package ship

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 跟真的 scripts/deploy.sh 接起來跑：假的 ssh／evergenie／make／curl／launchctl 用部署測試那一套（scripts/lib/deploy-fakes.sh），
// 家與程式資料夾都在暫存資料夾。別的測試用的假部署只照它的說法演，這裡確認兩邊真的對得上。

const realBundle = `<script type="module" src="/assets/index-AAAAAA.js"></script>`

type realWorld struct {
	*world
	fake string
}

func newRealWorld(t *testing.T) realWorld {
	w := newWorld(t)
	r := realWorld{w, filepath.Join(w.dir, "fake")}
	root := repoRoot(t)
	setup := exec.Command("bash", "-c", `. "$1/scripts/lib/deploy-fakes.sh"; mkfakes "$2/fakebin"; fakestate "$2"`, "-", root, r.fake)
	setup.Env = cleanEnv()
	if out, err := setup.CombinedOutput(); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	w.write(filepath.Join(r.fake, "deploy.env"), "EVERGENIE_DEPLOY_MINI_HOST=test-mini\n")
	version, err := os.ReadFile(filepath.Join(root, "scripts/version.sh"))
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"HOME": r.fake + "/home", "PATH": r.fake + "/fakebin:$PATH", "EVERGENIE_FAKE": r.fake, "EVERGENIE_DEPLOY_ENV": r.fake + "/deploy.env",
		"EVERGENIE_DEPLOY_SELF_UPDATE": "0", "EVERGENIE_DEPLOY_OFFICE_HOST": "local",
		"EVERGENIE_DEPLOY_SHELL": "bash -c", "EVERGENIE_DEPLOY_TRIES": "2", "EVERGENIE_DEPLOY_GUARD_TRIES": "2", "EVERGENIE_DEPLOY_HOMES_FILE": r.fake + "/homes",
		"EVERGENIE_DEPLOY_MINI_REPO": w.repo("mini"), "EVERGENIE_DEPLOY_OFFICE_REPO": w.repo("office"),
		"EVERGENIE_DEPLOY_WORKSHOP_REPO": w.repo("workshop"), "EVERGENIE_DEPLOY_WORKSHOP_HOME": r.fake + "/ws",
		"EVERGENIE_DEPLOY_MINI_DEV_REPO": w.repo("mini-dev"), "EVERGENIE_DEPLOY_MINI_DEV_HOME": r.fake + "/devhome"}
	wrap := "#!/usr/bin/env bash\ncase \"$1\" in --check-rollback) ;; *) echo \"$*\" >>'" + filepath.Join(w.dir, "deploys") + "' ;; esac\n"
	for k, v := range vars {
		wrap += "export " + k + "=\"" + v + "\"\n"
	}
	// 任何一個不是假的就不跑：這支真的會連線、重開服務
	wrap += "for c in ssh evergenie make curl launchctl; do [ \"$(command -v $c)\" = '" + r.fake + "/fakebin/'$c ] || { echo \"$c 不是假的，不跑\"; exit 99; }; done\n"
	wrap += "exec '" + filepath.Join(root, "scripts/deploy.sh") + "' \"$@\"\n"
	w.write(filepath.Join(r.fake, "devhome", "home.toml"), "[runtime]\n")
	w.write(filepath.Join(r.fake, "ws", "home.toml"), "[runtime]\n")

	// 這個世界的 repo 要長得像真的：版本腳本、看板打包檔、bin/ 不進 git
	w.branch("setup", map[string]string{"scripts/version.sh": string(version), "scripts/deploy.sh": wrap, "./.gitignore": "bin/\nbin.*/\n",
		distDir + "index.html": realBundle + "\n", distDir + "assets/index-AAAAAA.js": "x\n"})
	for _, to := range []string{"live", w.mirror} {
		w.git(w.dev, "push", "-q", to, "setup:refs/heads/main")
	}
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		w.git(w.repo(h), "pull", "-q", "--ff-only", "origin", "main")
		v := r.describe(h)
		w.write(filepath.Join(w.repo(h), "bin", "evergenie"), "built:"+v+"\n")
		if h == "mini" || h == "office" {
			w.write(filepath.Join(w.repo(h), "bin", ".deployed-version"), v+"\n")
		}
		w.write(filepath.Join(r.fake, "running"), v+"\n")
		w.write(filepath.Join(r.fake, "running-dev"), v+"\n")
	}
	w.s.Homes = r
	return r
}

func (r realWorld) describe(target string) string {
	c := exec.Command("scripts/version.sh")
	c.Dir, c.Env = r.repo(target), cleanEnv()
	out, err := c.Output()
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// Probe：這個家跑的就是它程式資料夾裡那份執行檔。
func (r realWorld) Probe(_ context.Context, h Home, since time.Time) (Probe, error) {
	p := Probe{Board: true, Since: since, At: r.s.Now()}
	data, err := os.ReadFile(filepath.Join(r.repo(h.Target), "bin", "evergenie"))
	if err != nil {
		p.Down = true
		return p, nil
	}
	p.Version = strings.TrimPrefix(strings.TrimSpace(string(data)), "built:")
	if r.sick[h.Target] == "new" && runs(p.Version, r.item(1).Merge) {
		p.Errors = []string{"app.broken"}
	}
	return p, nil
}

func (r realWorld) state(target string) string {
	return fmt.Sprintf("%s %s %s", r.serves(target), r.git(r.repo(target), "rev-parse", "--short=8", "HEAD"), r.git(r.repo(target), "rev-parse", "--abbrev-ref", "HEAD"))
}

// 一件從頭走到完：開發家 → mini（經 ssh、從複本讀，連 mini 開發家）→ office；每個家都是這一版，已經是最新的不重做。
func TestRealDeployShipsEverywhere(t *testing.T) {
	r := newRealWorld(t)
	r.one(map[string]string{"app.txt": "x\n"})
	it := r.reach(1, StateDone)
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		if run := it.Homes[h]; run == nil || !run.Changed || run.Skipped != "" {
			t.Errorf("%s 沒換：%+v", h, run)
		}
		want(t, h, r.state(h), "x "+it.Merge[:8]+" main")
	}
	if log, _ := os.ReadFile(filepath.Join(r.fake, "ssh.log")); !strings.Contains(string(log), "ssh test-mini ") {
		t.Error("mini 要經 ssh")
	}
	made, _ := os.ReadFile(filepath.Join(r.fake, "make.log"))
	out, err := exec.Command(filepath.Join(r.cfg.Checkout, "scripts/deploy.sh"), "office").CombinedOutput()
	if err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	has(t, "再部署一次", string(out), "已經是最新版")
	if again, _ := os.ReadFile(filepath.Join(r.fake, "make.log")); string(again) != string(made) {
		t.Error("已經是最新就不重做")
	}
}

// 上完才發現壞了：真的 --rollback 把每個家的執行檔與程式資料夾都退回去，下一件照樣快轉得上去。
func TestRealRollbackReturnsEverything(t *testing.T) {
	r := newRealWorld(t)
	before := map[string]string{}
	for _, h := range []string{"workshop", "mini", "mini-dev", "office"} {
		before[h] = r.state(h) + r.describe(h)
	}
	r.sick["office"] = "new"
	r.one(map[string]string{"app.txt": "x\n"})
	r.reach(1, StateRolled)
	want(t, "順序", r.deploys(), "workshop、mini、office、--rollback office、--rollback mini-dev、--rollback mini、--rollback workshop")
	for h, v := range before {
		want(t, h, r.state(h)+r.describe(h), v)
	}
	delete(r.sick, "office")
	r.branch("b2", map[string]string{"app.txt": "y\n"})
	r.submit("b2")
	r.reach(2, StateDone)
	want(t, "下一件", r.serves("mini"), "y")
}

// 部署工具自己發現壞了、自己換回（結束碼 1）：mini 那邊不用再退，開發家退掉，兩邊都回到上線前。
func TestRealAutoSwapBack(t *testing.T) {
	r := newRealWorld(t)
	before := r.state("mini") + r.state("workshop")
	it := r.one(map[string]string{"app.txt": "x\n"})
	r.until("輪到 mini", func() bool { it = r.item(1); return it.State == StateDeploy && it.Target == "mini" })
	r.write(filepath.Join(r.fake, "mode"), "doctor\n")
	r.write(filepath.Join(r.fake, "bad-version"), r.describe("workshop")+"\n")
	it = r.reach(1, StateRolled)
	has(t, "原因", it.Failure, "部署工具已經把它換回")
	want(t, "順序", r.deploys(), "workshop、mini、--rollback workshop")
	want(t, "都回到上線前", r.state("mini")+r.state("workshop"), before)
}

// 換回時程式資料夾退不動（有人改到同一個檔、沒 commit）：結束碼 3，停下來找人，不蓋掉那個改動，也不說退好了。
func TestRealRollbackBlockedByLocalEditStops(t *testing.T) {
	r := newRealWorld(t)
	r.one(map[string]string{"app.txt": "x\n"})
	r.reach(1, StateSoak)
	r.write(filepath.Join(r.repo("workshop"), appFile), "有人正在改\n")
	r.cli("undo", "1")
	p := r.stuck(1)
	has(t, "原因", p.Reason, "結束碼 3")
	has(t, "原因", p.Reason, "沒提交的改動")
	want(t, "別人的改動還在", r.serves("workshop"), "有人正在改")
	r.git(r.repo("workshop"), "checkout", "-q", "--", appFile)
	r.git(r.repo("workshop"), "reset", "-q", "--keep", "HEAD^") // 秘書照部署工具說的收好
	if r.git(r.repo("workshop"), "rev-parse", "HEAD") != r.item(1).Base {
		r.git(r.repo("workshop"), "reset", "-q", "--keep", r.item(1).Base)
	}
	r.cli("resume")
	r.reach(1, StateUndone)
}
