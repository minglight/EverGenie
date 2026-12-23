package ship

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/minglight/evergenie/sdk"
)

const (
	serviceName = "com." + sdk.ProductName + ".ship"
	shipName    = sdk.ProductName + "-ship"
	engineName  = sdk.ProductName + "-engine" // 裝好之後的名字；是哪一家的引擎由安裝時指定，這裡不管
)

// Install 把執行檔複製到固定的位置、寫好 launchd 設定並開起來。
// 跑的是複本，不是 repo 的 bin/：repo 換版或重編時，正在部署別人的這支不會被換掉。
type Install struct {
	Self   string // 這支執行檔
	Engine string // 引擎執行檔；空＝Self 旁邊唯一的那支 evergenie-engine-*
	Root   string // 試跑：當成家目錄用的資料夾；不碰 launchctl
	Path   string // 服務的 PATH
	Out    io.Writer

	launchctl func(args ...string) error
	wait      func(time.Duration)
}

func (in Install) Run() error {
	home := in.Root
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("找不到家目錄：%w", err)
		}
		home = h
	}
	engine := in.Engine
	if engine == "" {
		found, err := findEngine(filepath.Dir(in.Self))
		if err != nil {
			return err
		}
		engine = found
	}
	base := filepath.Join(home, releaseDir)
	bin := filepath.Join(base, "ship", "bin")
	for name, from := range map[string]string{shipName: in.Self, engineName: engine} {
		data, err := os.ReadFile(from)
		if err != nil {
			return fmt.Errorf("讀不到 %s", tilde(from))
		}
		if err := writeAtomic(filepath.Join(bin, name), data, 0o755); err != nil { // 改名換上去，正在跑的那支不受影響
			return fmt.Errorf("寫不進 %s：%w", tilde(bin), err)
		}
	}
	conf := filepath.Join(base, "ship.json")
	if _, err := os.Stat(conf); os.IsNotExist(err) {
		c := DefaultConfig()
		data, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return err
		}
		if err := writeAtomic(conf, append(data, '\n'), 0o600); err != nil {
			return err
		}
		fmt.Fprintf(in.Out, "寫了一份設定（只檢查、不上線的模式）：%s，請填上自己的值\n", conf)
	}
	logs := filepath.Join(base, "ship", "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return err
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", serviceName+".plist")
	if err := writeAtomic(plist, servicePlist(filepath.Join(bin, shipName), conf, logs, home, in.Path), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(in.Out, "裝好了：%s\n服務設定：%s\n", bin, plist)
	if err := in.link(home, filepath.Join(bin, shipName)); err != nil {
		return err
	}
	if in.Root != "" {
		fmt.Fprintln(in.Out, "試跑：沒有叫 launchctl")
		return nil
	}
	if _, err := LoadConfig(conf); err != nil {
		return fmt.Errorf("檔案都放好了，但設定還不能用，先不開服務：%w", err)
	}
	return in.reload(plist)
}

// link 在 ~/.local/bin 放入口（跟主程式的入口一樣是連結）。那裡已經有別的同名的就不動，只說要打完整路徑。
func (in Install) link(home, bin string) error {
	link := filepath.Join(home, ".local", "bin", shipName)
	if _, err := os.Lstat(link); err == nil {
		if to, _ := os.Readlink(link); to != bin {
			fmt.Fprintf(in.Out, "%s 本來就有別的東西，沒有動它；要用這支請打 %s\n", link, bin)
			return nil
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return fmt.Errorf("建不了 %s：%w", tilde(filepath.Dir(link)), err)
		}
		if err := os.Symlink(bin, link); err != nil {
			return fmt.Errorf("放不了入口 %s：%w", tilde(link), err)
		}
	}
	fmt.Fprintf(in.Out, "入口：%s\n", link)
	return nil
}

// reload 重開服務。做到一半的部署在自己的行程群組裡，不會跟著被關掉（AbandonProcessGroup）。
func (in Install) reload(plist string) error {
	ctl, wait := in.launchctl, in.wait
	if ctl == nil {
		ctl = func(args ...string) error {
			out, err := exec.Command("launchctl", args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("launchctl %s：%s", args[0], strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	if wait == nil {
		wait = time.Sleep
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_ = ctl("bootout", domain+"/"+serviceName) // 第一次裝時本來就沒有
	var err error
	for i := 0; i < 10; i++ { // 舊的還沒收完時會說忙
		if err = ctl("bootstrap", domain, plist); err == nil {
			fmt.Fprintln(in.Out, "服務開起來了")
			return nil
		}
		wait(time.Second)
	}
	return fmt.Errorf("服務開不起來：%w", err)
}

func findEngine(dir string) (string, error) {
	all, _ := filepath.Glob(filepath.Join(dir, sdk.ProductName+"-engine-*"))
	var found []string
	for _, f := range all {
		if !strings.HasSuffix(f, "-fake") {
			found = append(found, f)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("旁邊有 %d 支引擎執行檔，不知道要用哪一支：請用 --engine 指定", len(found))
	}
	return found[0], nil
}

func servicePlist(bin, conf, logs, home, path string) []byte {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	out := filepath.Join(logs, "serve.log")
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + serviceName + `</string>
  <key>ProgramArguments</key>
  <array><string>` + esc(bin) + `</string><string>serve</string><string>--config</string><string>` + esc(conf) + `</string></array>
  <key>EnvironmentVariables</key>
  <dict><key>HOME</key><string>` + esc(home) + `</string><key>PATH</key><string>` + esc(path) + `</string></dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>30</integer>
  <key>AbandonProcessGroup</key><true/>
  <key>StandardOutPath</key><string>` + esc(out) + `</string>
  <key>StandardErrorPath</key><string>` + esc(out) + `</string>
</dict>
</plist>
`)
}
