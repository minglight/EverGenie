package ship

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/minglight/evergenie/packages/official/admin/internal/run"
	"github.com/minglight/evergenie/sdk"
)

// 模式：做到哪裡為止。
const (
	ModeCheckOnly = "check-only" // 只合併、檢查、審查，不推 live、不部署
	ModeWorkshop  = "workshop"   // 只上 homes 的第一個（開發家）
	ModeAll       = "all"        // 開發家觀察沒事再上其他家
)

// Config 是 ~/.evergenie-release/ship.json。主機名、資料夾、帳號這些跟自己環境有關的值只寫在那裡，不寫進 repo。
type Config struct {
	Mode     string `json:"mode"`
	Checkout string `json:"checkout"` // 上線程式專用的 checkout；它的 origin 指到私人正本 live
	Mirror   string `json:"mirror"`   // live 複本的 git 網址（另一台部署時從那裡抓）；空＝沒有複本
	Public   string `json:"public"`   // 公開那份的 git 網址；空＝不做每週公開推送
	Homes    []Home `json:"homes"`    // 照上線的順序；第一個是先上去觀察的（開發家）

	Notify   NotifyConfig  `json:"notify"`
	Soak     SoakConfig    `json:"soak"`
	Quiet    QuietConfig   `json:"quiet"`
	Timezone string        `json:"timezone"` // 空＝這台的時區
	Publish  PublishConfig `json:"publish"`
	Review   ReviewConfig  `json:"review"`
	Check    CheckConfig   `json:"check"`
	SSH      []string      `json:"ssh"` // 看別台的家用的 ssh 指令

	loc  *time.Location
	path string
}

// Home 是一個要上線的家。
type Home struct {
	Name     string `json:"name"`      // 給主人看的名字
	Target   string `json:"target"`    // scripts/deploy.sh 的目標字
	Follows  string `json:"follows"`   // 部署工具會跟著哪個目標一起換它（自己不另外部署，退回時要另外退）
	Host     string `json:"host"`      // ssh 名稱；空＝這台
	Home     string `json:"home"`      // 家的資料夾；這台的家靠它找 socket、看板與紀錄
	Socket   string `json:"socket"`    // 核心 API socket；別台的家要寫
	BoardURL string `json:"board_url"` // 看板網址；別台的家要寫
	LogDir   string `json:"log_dir"`   // 每日紀錄的資料夾；空＝socket 旁邊的 logs
	Agent    string `json:"agent"`     // 測試對話開在哪個職位
	Repo     string `json:"repo"`      // 它從哪個程式資料夾部署；空＝部署工具的預設位置
}

type NotifyConfig struct {
	Home  string `json:"home"`  // 哪個家的看板收通知（homes 的 target）；任務單也查這個家
	Agent string `json:"agent"` // 通知掛在哪個職位、退件傳話給誰
	// Fallback：上面那個家送不到時依序改送哪幾個家。沒寫＝開發家、office、mini（有設定的才算）
	Fallback []string `json:"fallback"`
}

type SoakConfig struct {
	Green int `json:"green_minutes"`  // 綠級在開發家觀察多久
	Other int `json:"yellow_minutes"` // 黃級以上
	Final int `json:"final_minutes"`  // 全部上完之後再觀察多久
}

type QuietConfig struct {
	From string `json:"from"` // 這段時間不重開任何家；兩個一樣＝沒有安靜時段
	To   string `json:"to"`
}

type PublishConfig struct {
	Weekday   int    `json:"weekday"` // 0＝星期日
	Time      string `json:"time"`
	MaxChunks int    `json:"max_chunks"` // 推之前的隱私審查最多分幾段（一段＝review.chunk_bytes）；超過就不推、找人
}

type ReviewConfig struct {
	EngineBin      string         `json:"engine_bin"`    // 空＝安裝時放在旁邊的那一支
	EngineConfig   map[string]any `json:"engine_config"` // 帳號設定，原樣交給引擎
	Model          string         `json:"model"`
	Effort         string         `json:"effort"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	ChunkBytes     int            `json:"chunk_bytes"` // 一次給審查的人看多少
	MaxChunks      int            `json:"max_chunks"`  // 分超過幾段就不審、升紅
}

type CheckConfig struct {
	Command        []string `json:"command"` // 完整檢查；在 checkout 裡跑
	TimeoutMinutes int      `json:"timeout_minutes"`
	DeployMinutes  int      `json:"deploy_minutes"` // 一次部署最多等多久；也拿來算會不會碰到安靜時段
}

// targets 是部署工具認得、上線程式可以動的家，與沒寫 repo 時它從哪個資料夾部署（跟 scripts/deploy.sh 的預設一樣）。
// 部署工具的 all、還有以後別的目標都不收：這支只能動主人答應過的這幾個家。
var targets = map[string]string{"workshop": "", "mini-dev": "", "mini": "-deploy", "office": "-deploy"}

func workBase() string {
	name := "owner"
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	return "~/Workspace/" + name + "/" + sdk.ProductName
}

// DefaultConfig 是沒寫的欄位的值。資料夾照部署工具的放法：~/Workspace/<登入名>/ 底下。
func DefaultConfig() Config {
	base := workBase()
	return Config{
		Mode:     ModeCheckOnly,
		Checkout: base + "-ship",
		Homes:    []Home{{Name: "開發家", Target: "workshop", Home: base + "-workshop", Agent: "admin"}},
		Notify:   NotifyConfig{Home: "workshop", Agent: "admin"},
		Soak:     SoakConfig{Green: 10, Other: 30, Final: 30},
		Quiet:    QuietConfig{From: "22:00", To: "07:01"},
		Publish:  PublishConfig{Weekday: 1, Time: "10:00", MaxChunks: 40},
		Review:   ReviewConfig{Effort: "high", TimeoutSeconds: 1200, ChunkBytes: 160_000, MaxChunks: 4},
		Check:    CheckConfig{Command: []string{"scripts/release-check.sh"}, TimeoutMinutes: 180, DeployMinutes: 15},
		SSH:      []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4"},
	}
}

// releaseDir 是發版工具在開發機上放設定與狀態的資料夾（家目錄底下），跟部署工具的 deploy.env 同一個。
const releaseDir = "." + sdk.ProductName + "-release"

// DefaultConfigPath 是設定檔的位置。
func DefaultConfigPath() string { return filepath.Join(expand("~"), releaseDir, "ship.json") }

// LoadConfig 讀設定檔；欄位打錯字、值不對都回白話錯誤（猜錯設定比停下來危險）。
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("還沒有設定檔 %s：先跑 evergenie-ship install，再把自己的主機名與資料夾填進去", tilde(path))
	}
	if err != nil {
		return nil, fmt.Errorf("讀不到設定檔 %s，請檢查存取權限", tilde(path))
	}
	c := DefaultConfig()
	c.Homes = nil
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("設定檔 %s 看不懂：%v", tilde(path), err)
	}
	if len(c.Homes) == 0 {
		c.Homes = DefaultConfig().Homes
	}
	c.path = path
	return &c, c.finish()
}

var clockRE = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// finish 驗值、展開 ~、補上從家的設定檔算得出來的位置。
func (c *Config) finish() error {
	switch c.Mode {
	case ModeCheckOnly, ModeWorkshop, ModeAll:
	default:
		return fmt.Errorf("設定的 mode 要是 %s、%s 或 %s，現在是「%s」", ModeCheckOnly, ModeWorkshop, ModeAll, c.Mode)
	}
	c.loc = time.Local
	if c.Timezone != "" {
		loc, err := time.LoadLocation(c.Timezone)
		if err != nil {
			return fmt.Errorf("設定的 timezone「%s」不是認得的時區名稱", c.Timezone)
		}
		c.loc = loc
	}
	for name, v := range map[string]string{"quiet.from": c.Quiet.From, "quiet.to": c.Quiet.To, "publish.time": c.Publish.Time} {
		if !clockRE.MatchString(v) {
			return fmt.Errorf("設定的 %s 要寫成 HH:MM，現在是「%s」", name, v)
		}
	}
	if c.Publish.Weekday < 0 || c.Publish.Weekday > 6 {
		return fmt.Errorf("設定的 publish.weekday 要是 0（星期日）到 6")
	}
	for name, v := range map[string]int{"soak.green_minutes": c.Soak.Green, "soak.yellow_minutes": c.Soak.Other, "soak.final_minutes": c.Soak.Final,
		"check.timeout_minutes": c.Check.TimeoutMinutes, "check.deploy_minutes": c.Check.DeployMinutes, "review.timeout_seconds": c.Review.TimeoutSeconds,
		"review.chunk_bytes": c.Review.ChunkBytes, "review.max_chunks": c.Review.MaxChunks, "publish.max_chunks": c.Publish.MaxChunks} {
		if v <= 0 {
			return fmt.Errorf("設定的 %s 要大於 0", name)
		}
	}
	if len(c.Check.Command) == 0 || len(c.SSH) == 0 {
		return fmt.Errorf("設定的 check.command 與 ssh 不能是空的")
	}
	c.Checkout = expand(c.Checkout)
	c.Review.EngineBin = expand(c.Review.EngineBin)
	seen := map[string]bool{}
	for i := range c.Homes {
		h := &c.Homes[i]
		if h.Target == "" || seen[h.Target] {
			return fmt.Errorf("設定的 homes 每一個都要有自己的 target，不能空白或重複（第 %d 個）", i+1)
		}
		suffix, ok := targets[h.Target]
		if !ok {
			return fmt.Errorf("設定的 homes：target「%s」不是可以自動上線的家，只能是 workshop、mini、mini-dev、office", h.Target)
		}
		if h.Repo == "" {
			h.Repo = workBase() + suffix
		}
		if h.Follows != "" && !seen[h.Follows] {
			return fmt.Errorf("設定的 homes：%s 跟著 %s，%s 要寫在它前面", h.Target, h.Follows, h.Follows)
		}
		seen[h.Target] = true
		if h.Name == "" {
			h.Name = h.Target
		}
		if h.Agent == "" {
			return fmt.Errorf("設定的 homes：%s 要寫 agent（上線後用哪個職位試一句話）", h.Target)
		}
		if h.Host != "" {
			if h.Socket == "" || h.BoardURL == "" {
				return fmt.Errorf("設定的 homes：%s 在別台，要寫 socket 與 board_url", h.Target)
			}
			continue // 別台的路徑不在這台展開
		}
		h.Home, h.Socket, h.LogDir, h.Repo = expand(h.Home), expand(h.Socket), expand(h.LogDir), expand(h.Repo)
	}
	if c.Homes[0].Follows != "" {
		return fmt.Errorf("設定的 homes 第一個是先上去觀察的家，不能跟著別的家")
	}
	if !seen[c.Notify.Home] {
		return fmt.Errorf("設定的 notify.home「%s」不在 homes 裡", c.Notify.Home)
	}
	for _, t := range c.Notify.Fallback {
		if !seen[t] {
			return fmt.Errorf("設定的 notify.fallback「%s」不在 homes 裡", t)
		}
	}
	return nil
}

// Root 是進度與紀錄的資料夾：設定檔旁邊的 ship/。
func (c *Config) Root() string { return filepath.Join(filepath.Dir(c.path), "ship") }

func (c *Config) home(target string) (Home, bool) {
	for _, h := range c.Homes {
		if h.Target == target {
			return h, true
		}
	}
	return Home{}, false
}

// notifyHomes 是通知依序試哪幾個家：平常那個，送不到再換下一個。
func (c *Config) notifyHomes() []Home {
	order := c.Notify.Fallback
	if order == nil {
		order = []string{"workshop", "office", "mini"}
	}
	var out []Home
	seen := map[string]bool{}
	for _, t := range append([]string{c.Notify.Home}, order...) {
		if h, ok := c.home(t); ok && !seen[t] {
			seen[t] = true
			out = append(out, h)
		}
	}
	return out
}

// lonely：收得到通知的家只有一個時要說的警告；它自己壞了的話，停下來、退回都沒有人知道。
func (c *Config) lonely() string {
	if len(c.notifyHomes()) > 1 {
		return ""
	}
	return "注意：設定裡能收通知的家只有一個，它壞了就沒有人會知道這支停下來；homes 要把每個家都列上"
}

// located 補上這台的家的 socket、看板與紀錄位置；每次用的時候才讀那個家的設定（它可能剛改過 port）。
func (h Home) located() (Home, error) {
	if h.Host == "" && (h.Socket == "" || h.BoardURL == "") {
		p, err := run.PeekHome(h.Home)
		if err != nil {
			return h, err
		}
		if h.Socket == "" {
			h.Socket = filepath.Join(p.Runtime, "sockets", "api.sock")
		}
		if h.BoardURL == "" && p.BoardPort > 0 {
			h.BoardURL = fmt.Sprintf("http://127.0.0.1:%d/", p.BoardPort)
		}
	}
	if h.LogDir == "" {
		h.LogDir = filepath.Join(filepath.Dir(filepath.Dir(h.Socket)), "logs")
	}
	return h, nil
}

// quietUntil：t 在安靜時段裡就回結束的時間。
func (c *Config) quietUntil(t time.Time) (time.Time, bool) {
	t = t.In(c.loc)
	from, to := clockOn(t, c.Quiet.From), clockOn(t, c.Quiet.To)
	switch {
	case c.Quiet.From == c.Quiet.To:
		return time.Time{}, false
	case from.Before(to): // 同一天之內
		return to, !t.Before(from) && t.Before(to)
	case t.Before(to): // 跨過半夜，已經是後半段
		return to, true
	case !t.Before(from):
		return clockOn(t.AddDate(0, 0, 1), c.Quiet.To), true
	}
	return time.Time{}, false
}

// room 看從 t 起有沒有 need 這麼長的時間不碰到安靜時段；沒有就回要等到什麼時候。
func (c *Config) room(t time.Time, need time.Duration) (time.Time, bool) {
	if until, quiet := c.quietUntil(t); quiet {
		return until, false
	}
	if until, quiet := c.quietUntil(t.Add(need)); quiet {
		return until, false
	}
	return time.Time{}, true
}

func clockOn(day time.Time, hhmm string) time.Time {
	var h, m int
	_, _ = fmt.Sscanf(hhmm, "%d:%d", &h, &m)
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, day.Location())
}

func expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// tilde 把家目錄寫成 ~：給人看的字不帶登入名。
func tilde(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return strings.ReplaceAll(p, h+"/", "~/")
	}
	return p
}
