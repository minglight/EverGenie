package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/minglight/evergenie/sdk"
)

// 家長鎖（DEV-182）：家長替孩子建了一個家，鎖上之後孩子在看板上、孩子的秘書在對話裡都改不了「秘書能做什麼」
// （職責與附加規則、規矩、角色、權限、套件、排程、帳號）；只有在這台電腦上直接下指令（owner(cli)）才改得動。
// 看板上不做解鎖（沒有家長密碼），要改就在那台電腦上 `evergenie config set parental.locked false`，改完再鎖回去。
//
// 三層各擋各的，名單都在這個檔：
//   - 看板（app/board）：鎖上時 ParentalBlocks 命中的方法與兩個上傳入口一律回 403。
//   - 核心 API（app.HTTPServer）：鎖上時秘書身分（不是主人、不是 system）呼叫 ParentalBlocks 命中的方法回 403。
//   - 引擎：開 session 時帶 EngineStartRequest.Locked，引擎只放行它自己的名單（各引擎套件的說明卡）；
//     核心的動作檢查（session 的 CheckAction）另外把「改設定」那一類一律擋下。

// Parental 是 home.toml 的 [parental]。
type Parental struct {
	Locked  bool   `toml:"locked"`  // 預設 false；沒有這段＝跟以前一樣
	Manager string `toml:"manager"` // 選填：看板寫「這個家由〈manager〉管理」；沒填寫「家長」
	// Web：鎖上時秘書可不可以上網（搜尋與讀網頁）；預設 false＝不行。沒鎖時不看（照權限等級）。
	// 聊什麼主題、適不適齡是秘書規則管的，程式不判斷。
	Web bool `toml:"web"`
	// WebDomains：選填，Web 開著時只准讀這些網站（網域，例 "kids.example.org"；子網域另外列），搜尋關掉。
	// 這是硬限制（引擎只放行這些網域）；空＝不限網站。
	WebDomains []string `toml:"web_domains"`
	// ManagerHomes：選填，家長自己的家（資料夾路徑，可寫 ~/…）。那個家的秘書在同一台電腦上對這個家下指令時，
	// 指令列把她當成家長（owner(cli)）——家長跟自己的秘書說一句，就由她來改孩子的家（cmdline.ParentDelegate）。
	// 這個家自己的秘書永遠不算；沒列的家的秘書照舊是秘書身分。
	ManagerHomes []string `toml:"manager_homes"`
	// ManagerAgents：選填，manager_homes 那些家裡哪些職位（職位 id，例 "life"）算家長；沒寫＝那些家的任何秘書都算。
	ManagerAgents []string `toml:"manager_agents"`
}

// parentalAgentID 是職位 id 的格式（跟名冊一樣：小寫英文開頭，後面小寫英數字與 -）。
var parentalAgentID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ParentalLockedEnv 是鎖上的秘書對話帶的環境變數（值 "1"，引擎開鎖上的對話時設，見引擎套件的說明卡）：指令列看到它就不准
// 換到別的家（--home、另一個家的 socket）、不准以家長身分下指令（app CLI-5）。秘書改不了：鎖上的對話只能跑名單上的指令。
const ParentalLockedEnv = sdk.EnvParentalLocked

// parentalDomain 是一個網域：小寫英數字與 -，用 . 分成至少兩段，每段不以 - 開頭或結尾（中文網域寫 punycode）。
var parentalDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// parentalManagerMax：manager 最多幾個字（看板一行放得下）。
const parentalManagerMax = 20

// DefaultParentalManager 是沒填 manager 時的稱呼。
const DefaultParentalManager = "家長"

func (p *Parental) validate() error {
	p.Manager = strings.TrimSpace(p.Manager)
	if utf8.RuneCountInString(p.Manager) > parentalManagerMax || strings.ContainsAny(p.Manager, "\r\n") {
		return Invalid("parental.manager", "管理這個家的人的稱呼請寫一行、20 個字以內（例：爸爸），或不寫（看板寫「家長」）")
	}
	if len(p.WebDomains) > 0 && !p.Web {
		return Invalid("parental.web_domains", "寫了可以上的網站，但沒有開上網：要讓秘書上這些網站請把 parental.web 設成 true；不要上網就把 web_domains 清空")
	}
	for i, m := range p.ManagerHomes {
		m = strings.TrimSpace(m)
		if m == "" || !(filepath.IsAbs(m) || strings.HasPrefix(m, "~/")) || strings.ContainsAny(m, "\r\n") {
			return Invalid("parental.manager_homes", fmt.Sprintf("家長的家第 %d 項「%s」要寫那個家的資料夾完整路徑（例 ~/Workspace/me/my-home）", i+1, p.ManagerHomes[i]))
		}
		p.ManagerHomes[i] = m
	}
	agents := map[string]bool{}
	for i, a := range p.ManagerAgents {
		a = strings.TrimSpace(a)
		if !parentalAgentID.MatchString(a) {
			return Invalid("parental.manager_agents", fmt.Sprintf("算家長的職位第 %d 項「%s」要寫職位 id（小寫英文開頭，例 life）", i+1, p.ManagerAgents[i]))
		}
		if agents[a] {
			return Invalid("parental.manager_agents", fmt.Sprintf("算家長的職位第 %d 項「%s」重複了", i+1, p.ManagerAgents[i]))
		}
		agents[a] = true
		p.ManagerAgents[i] = a
	}
	if len(p.ManagerAgents) > 0 && len(p.ManagerHomes) == 0 {
		return Invalid("parental.manager_agents", "寫了算家長的職位，但沒寫家長的家：請先在 parental.manager_homes 寫家長自己的家")
	}
	seen := map[string]bool{}
	for i, d := range p.WebDomains {
		d = strings.ToLower(strings.TrimSpace(d))
		if len(d) > 253 || !parentalDomain.MatchString(d) {
			return Invalid("parental.web_domains", fmt.Sprintf("可以上的網站第 %d 項「%s」不是網域：只寫網域本身，例 kids.example.org，不要 http://、路徑、萬用字元或空白", i+1, p.WebDomains[i]))
		}
		if seen[d] {
			return Invalid("parental.web_domains", fmt.Sprintf("可以上的網站第 %d 項「%s」重複了", i+1, p.WebDomains[i]))
		}
		seen[d] = true
		p.WebDomains[i] = d
	}
	return nil
}

// ManagerAgent：manager_homes 那個家的職位 agent 算不算家長（manager_agents 沒寫＝都算）。
func (p Parental) ManagerAgent(agent string) bool {
	return len(p.ManagerAgents) == 0 || slices.Contains(p.ManagerAgents, agent)
}

// ManagerName 是看板上寫的稱呼：沒填就是「家長」。
func (p Parental) ManagerName() string {
	if m := strings.TrimSpace(p.Manager); m != "" {
		return m
	}
	return DefaultParentalManager
}

// ParentalMessage 是鎖上時被擋下的白話訊息（看板與秘書看到的都是這句）。
func ParentalMessage(p Parental) string {
	return "這個家由" + p.ManagerName() + "管理，這裡不能改。"
}

// ParentalForbidden 是鎖上時擋下的錯誤（forbidden，看板回 403）。
func ParentalForbidden(p Parental) error {
	return Forbidden(ParentalMessage(p))
}

// parentalLocked 是鎖上時不准改的方法（單一正本）：會改變秘書能做什麼的寫入。
// 看板（owner(web)）與秘書都照這張表擋；在這台電腦上直接下指令的主人（owner(cli)）與核心自己（system）不擋。
// 不在表上（孩子照常用）：聊天與 session 的其他方法、通知（含偏好、推播訂閱）、任務單、待辦、Goal、今天三件、
// 傳話、套件的資料（vault）、所有讀的方法、system.set_mode／set_chat_display（只是顯示）、web.set_menu_prefs（選單怎麼排）。
var parentalLocked = map[string]map[string]bool{
	"rules":   methodSet("save", "restore", "decide"),
	"package": methodSet("install", "uninstall", "set_enabled", "reload", "set_extension", "install_go", "fork", "sync", "upgrade", "new"),
	// add_rule（customize add）、create、archive、rename、swap、link 看板本來就不開，秘書從指令叫也擋。
	"agents":   methodSet("set_field", "set_account", "assign", "set_knowledge", "add_rule", "create", "archive", "rename", "swap", "link"),
	"personas": methodSet("create", "copy", "update", "set_status", "set_style", "test", "import", "pack_sync"),
	// backup_sweep 只擋 run=true（現在就清過期的備份）；只看上次的報告照常（見 ParentalBlocks）。
	"system": methodSet("set_permission_levels", "save_account", "set_work_max", "update_apply", "update_decide", "update_rollback", "set_config", "backup_sweep"),
	// create：整個家的備份含 settings、密鑰以外的所有設定與秘書的資料，做好就能從看板下載（下載另外擋，board WEB-203）。
	"backup": methodSet("create", "restore", "set_git_remote", "prune_git_history"),
	// 排程：秘書的定時工作也是「秘書能做什麼」；立刻跑也擋（跑的是家長排的工作）。
	"scheduler": methodSet("save_job", "set_job", "remove_job", "run_job"),
	// 秘書送的權限申請：孩子不能核准，也不能撤銷家長核准過的。
	"policy": methodSet("decide", "revoke"),
	// 對話指令只擋換模型、換思考力度（改設定、改花費）；清掉、整理、停止照常（見 ParentalBlocks）。
	"session": methodSet("command"),
	// 看板連多台、手機連線：改的是誰連得進來、這台對外開不開。
	"web": methodSet("set_sites", "set_allow_boards", "set_owner_login", "phone_setup", "phone_close_funnel"),
}

func methodSet(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

// ParentalBlocksAny 回這個方法在不在表上（不看請求內容）：在表上才需要讀請求內容交給 ParentalBlocks。
func ParentalBlocksAny(service, method string) bool { return parentalLocked[service][method] }

// ParentalBlocks 回這個方法在鎖上時要不要擋；body 是請求內容（session.command 要看是哪個指令、system.backup_sweep 要看
// run，解不開就擋）。
func ParentalBlocks(service, method string, body []byte) bool {
	if !parentalLocked[service][method] {
		return false
	}
	if service == "system" && method == "backup_sweep" {
		var req struct {
			Run bool `json:"run"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return true
		}
		return req.Run
	}
	if service == "session" && method == "command" {
		var req struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return true
		}
		switch req.Command {
		case "clear", "compact", "interrupt":
			return false
		}
	}
	return true
}

// ParentalLockedMethods 回表上的「服務/方法」（測試與說明卡對照用），順序不固定。
func ParentalLockedMethods() []string {
	var out []string
	for svc, methods := range parentalLocked {
		for m := range methods {
			out = append(out, svc+"/"+m)
		}
	}
	return out
}

// parentalMaxAge：同一份 home.toml 最多沿用幾秒就重讀一次（修改時間的精度不夠時也不會一直讀到舊的）。
const parentalMaxAge = 5 * time.Second

// ParentalWatch 每次問都看一下 home.toml 有沒有改（同一個檔、修改時間與大小都沒變、讀過不到 parentalMaxAge 就用上一次的），
// 改了 [parental] 不用重開核心就生效。讀不到或不是合格的 TOML 沿用上一次的結果；第一次就讀不到（還沒有上一次）當成鎖上、
// 其他用最嚴的（寧可擋：讀不到不能變成沒鎖）；TOML 讀得懂但 [parental] 寫錯
// （例：網站名單格式不對）照寫的 locked 算、其他用最嚴的（不能上網、稱呼「家長」），不會因為寫錯一項就變成沒鎖。零值可以直接用。
type ParentalWatch struct {
	mu       sync.Mutex
	dir      string
	info     os.FileInfo
	loadedAt time.Time
	cur      Parental
}

// Get 回這個家現在的家長鎖設定；dir 空回沒鎖。
func (w *ParentalWatch) Get(dir string) Parental {
	w.mu.Lock()
	defer w.mu.Unlock()
	if dir == "" {
		return Parental{}
	}
	if w.dir != dir {
		// 第一次（或換了家）還沒讀成功過：先當成鎖上、最嚴（不能上網、稱呼家長），讀成功才換成寫的設定。
		w.dir, w.info, w.loadedAt, w.cur = dir, nil, time.Time{}, Parental{Locked: true}
	}
	now := time.Now()
	info, err := os.Stat(filepath.Join(dir, "home.toml"))
	if err != nil {
		return w.cur
	}
	if w.info != nil && os.SameFile(w.info, info) && info.ModTime().Equal(w.info.ModTime()) && info.Size() == w.info.Size() && now.Sub(w.loadedAt) < parentalMaxAge {
		return w.cur
	}
	data, err := os.ReadFile(filepath.Join(dir, "home.toml"))
	if err != nil {
		return w.cur
	}
	var raw struct {
		Parental Parental `toml:"parental"`
	}
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return w.cur
	}
	if raw.Parental.validate() != nil {
		raw.Parental = Parental{Locked: raw.Parental.Locked}
	}
	w.info, w.loadedAt, w.cur = info, now, raw.Parental
	return w.cur
}
