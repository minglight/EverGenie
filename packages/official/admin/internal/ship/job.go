package ship

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// 部署與完整檢查要跑很久。它們開在自己的行程群組、輸出與結束碼寫進檔案，上線程式被關掉或重開時不會跟著死，
// 重開後照檔案接著等，不會把部署做到一半的家丟著、也不會重跑一次檢查。

var (
	errJobLost    = errors.New("做到一半不見了（電腦重開或行程被關掉），沒有留下結束碼")
	errJobTimeout = errors.New("等太久還沒做完，那支指令還在跑")
)

// Job 是一個可以接著等的指令。Name 要在整個隊伍裡唯一。
type Job struct {
	Name string
	Dir  string
	Env  []string // 加在乾淨環境後面
	Argv []string
	Max  time.Duration
	Kill bool // 逾時就關掉它（檢查可以關，部署不行：關到一半比慢還糟）
	// Waiting：現在是不是在排隊等別人（重型測試的鎖）。等的時間不算在 Max 裡。
	Waiting func() bool
}

const startGrace = 2 * time.Second

// sleptGap：看一次到下一次之間，牆上的時鐘多走了這麼久，就是電腦睡過（或時鐘被調過）。
const sleptGap = 2 * time.Minute

type jobs struct {
	dir  string // logs/
	poll time.Duration
	wall func() time.Time // 牆上的時鐘；空＝time.Now
}

func (j jobs) clock() time.Time {
	if j.wall != nil {
		return j.wall()
	}
	return time.Now().Round(0) // 不帶單調時鐘：它在電腦睡著時不走，看不出睡過
}

// slept：這個指令跑的時候電腦睡過，它的逾時或失敗可能是睡醒造成的。
func (j jobs) slept(name string) bool {
	_, err := os.Stat(j.path(name, ".slept"))
	return err == nil
}

// busy：開始過、還沒留下結束碼、行程也還在。
func (j jobs) busy(name string) bool {
	if _, done := j.exit(name); done || !j.started(name) {
		return false
	}
	_, alive := j.alive(name)
	return alive
}

func (j jobs) path(name, ext string) string { return filepath.Join(j.dir, name+ext) }

// started：這個名字的指令開始過了。
func (j jobs) started(name string) bool {
	_, err := os.Stat(j.path(name, ".start"))
	return err == nil
}

// forget 讓同一個名字可以重做；舊的輸出留成 .old.log。
func (j jobs) forget(name string) {
	_ = os.Rename(j.path(name, ".log"), j.path(name, ".old.log"))
	for _, ext := range []string{".start", ".pid", ".rc", ".slept"} {
		_ = os.Remove(j.path(name, ext))
	}
}

// run 開始（或接著等）一個指令，回結束碼。ctx 取消時不關掉它，下次叫同一個名字會接著等。
func (j jobs) run(ctx context.Context, job Job) (int, error) {
	if !j.started(job.Name) {
		if err := j.start(job); err != nil {
			return 0, err
		}
	}
	began := j.clock()
	if info, err := os.Stat(j.path(job.Name, ".start")); err == nil {
		began = info.ModTime()
	}
	from := func(t time.Time) { // 改從 t 開始算；重開後接著等也從這裡算
		began = t
		_ = os.Chtimes(j.path(job.Name, ".start"), t, t)
	}
	missing, last := 0, j.clock()
	for n := 0; ; n++ {
		now := j.clock()
		if gap := now.Sub(last); gap > sleptGap { // 睡著的時間不算在時限裡
			from(began.Add(gap))
			_ = os.WriteFile(j.path(job.Name, ".slept"), nil, 0o600)
		}
		if last = now; began.After(now) { // 時鐘往回跳：不然會多等一大段
			from(now)
		}
		if rc, ok := j.exit(job.Name); ok {
			return rc, nil
		}
		if job.Waiting != nil && n%10 == 0 && job.Waiting() {
			from(now)
		}
		pid, alive := j.alive(job.Name)
		if !alive {
			if missing++; missing > 3 && now.Sub(began) > startGrace { // 剛開始還沒寫 pid 不算不見
				if rc, ok := j.exit(job.Name); ok {
					return rc, nil
				}
				return 0, errJobLost
			}
		} else {
			missing = 0
		}
		if alive && job.Max > 0 && now.Sub(began) > job.Max {
			if job.Kill {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
			return 0, errJobTimeout
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(j.poll):
		}
	}
}

// kill 關掉還在跑的（取消還沒上線的件用）。
func (j jobs) kill(name string) {
	if pid, ok := j.alive(name); ok {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

func (j jobs) start(job Job) error {
	if err := os.MkdirAll(j.dir, 0o700); err != nil {
		return err
	}
	// $0..$2 是記 pid、輸出、結束碼的檔，後面才是真的指令
	const script = `echo $$ >"$0"; out="$1"; rc="$2"; shift 2; "$@" >"$out" 2>&1 </dev/null; echo $? >"$rc.tmp" && mv "$rc.tmp" "$rc"`
	args := append([]string{"-c", script, j.path(job.Name, ".pid"), j.path(job.Name, ".log"), j.path(job.Name, ".rc")}, job.Argv...)
	cmd := exec.Command("/bin/sh", args...)
	cmd.Dir = job.Dir
	cmd.Env = append(cleanEnv(), job.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// 先落到硬碟再開始：斷電後要知道這件事開始過，不能當成沒做又做一次
	if err := writeAtomic(j.path(job.Name, ".start"), nil, 0o600); err != nil {
		return err
	}
	began := j.clock()
	_ = os.Chtimes(j.path(job.Name, ".start"), began, began)
	if err := cmd.Start(); err != nil {
		j.forget(job.Name)
		return fmt.Errorf("開不起來：%w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (j jobs) exit(name string) (int, bool) {
	data, err := os.ReadFile(j.path(name, ".rc"))
	if err != nil {
		return 0, false
	}
	rc, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, false
	}
	for _, p := range []string{j.path(name, ".log"), j.path(name, ".rc"), j.dir} { // 照結果往下做之前先落到硬碟
		_ = syncFile(p)
	}
	return rc, true
}

// alive：pid 還在，而且真的是我們開的那個（重開機後同一個號碼可能是別人）。
func (j jobs) alive(name string) (int, bool) {
	data, err := os.ReadFile(j.path(name, ".pid"))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 {
		return 0, false
	}
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return pid, err == nil && strings.Contains(string(out), j.path(name, ".pid"))
}

func (j jobs) log(name string) string {
	data, _ := os.ReadFile(j.path(name, ".log"))
	return string(data)
}

// cleanEnv 是給子行程的環境：拿掉 EVERGENIE_*、舊名 HG_*（會讓測試與部署指到別的家）和 GIT_*（會讓 git 看別的 repo）。
func cleanEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "EVERGENIE_") || strings.HasPrefix(kv, "HG_") || strings.HasPrefix(kv, "GIT_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// tail 取最後幾行有字的，給通知用；家目錄寫成 ~。
func tail(s string, lines int) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, " \r\t"); strings.TrimSpace(l) != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) > lines {
		keep = keep[len(keep)-lines:]
	}
	return tilde(strings.Join(keep, "\n"))
}
