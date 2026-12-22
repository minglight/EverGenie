package board

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 看板登入（DEV-178，home.toml [web] login，預設關）。
//
// 為什麼要有：看板只聽 127.0.0.1，靠 Tailscale serve 露出；「網路連得到」一直就等於主人（主人能叫秘書跑指令）。
// ACL 開錯一次（例：分享出去的節點把所有 port 轉到本機），連得到的人就是主人。登入是第二道門。
//
// 誰免登入（作者 2026-12-16 定）：裝置分「信任」與「不信任」。信任＝看板上加進名單的裝置，用 Tailscale serve 覆寫的
// 來源位址（X-Forwarded-For）問 tailscaled 的 WhoIs，比對節點的 StableID。只看 Tailscale-User-Login 不夠：那是帳號，
// 同帳號的新裝置（例：剛裝好 Tailscale 的公司電腦）也帶一樣的登入。WhoIs 查不到、名單外、從 127.0.0.1 直接打的，一律要登入。
//
// 登入：密碼（bcrypt）。只對登入的那個分頁有效、最多 loginTTL（作者 2026-12-16 定：重開分頁就要再打密碼，24 小時一定失效）：
//   - cookie 是瀏覽器關掉就沒的那種（不給 Max-Age），存登入的 token；伺服器那邊從登入起算 loginTTL，到了就失效，用多久都不延長。
//   - 每次打對密碼另外發一把「分頁鑰匙」。導回去的網址 # 後面只放一次性的兌換碼（eg-claim=，2 分鐘內、只能換一次：
//     網址會留在瀏覽紀錄和網址列的自動完成裡，放鑰匙本身的話開新分頁點舊網址就進得來）；看板一啟動先從網址拿掉，
//     再 POST /auth/claim 換到鑰匙、收進 sessionStorage（只屬於這個分頁）。/api、上傳、/auth 要同時帶 cookie 和 X-EG-Tab 才算過關。
//     每把鑰匙從發出起算 loginTTL；cookie 只要還有一把鑰匙沒過期就算有效（給瀏覽器直接載入的檔案用）。
//     新開的分頁沒有鑰匙，第一個 /api 回 401 就到登入頁。頭像、分享檔這類瀏覽器直接載入的檔案帶不了標頭，只看 cookie。
//   - 同一個瀏覽器再登入一次（另一個分頁）：沿用原本那筆登入、多發一把鑰匙，不換 cookie（換了別的分頁就失效）。
// 連續打錯限速（loginLimiter）。
// 密碼、信任名單、登入紀錄在狀態資料夾的 secrets/web-login.json（0600；不進 vault、不進 git 備份）。
//
// 擋什麼、不擋什麼：
//   - 要登入：/api/*、上傳、/auth/*（status、logout 除外：status 沒過關只給「要不要登入」）、頭像、分享檔、語音捷徑、角色匯出、整個家的備份、套件的程式與檔案。
//   - 不擋：/login、manifest、圖示、sw.js 與看板的畫面檔（index.html、assets/）——那是公開 repo 裡的程式，不含家裡的資料；
//     部署腳本拿首頁比對 bundle 也靠這個。瀏覽器「打開一頁」（Sec-Fetch-Mode: navigate）沒登入就導到 /login。
//   - 本機 CLI 走核心的 socket，不經過看板，不受影響。
//
// 已知限制（跟 D-24 同類）：X-Forwarded-For 只有經 serve 轉進來時才可信。userspace 模式的 tailscaled 會把每個 port 都轉到
// 本機 127.0.0.1，連得到那個節點其他 port 的人能直接打看板、自己帶假的 X-Forwarded-For 冒充名單上的裝置——這要靠 ACL 只開 443 擋
// （OF-68 步驟一）；密碼與 cookie 不受影響。

const (
	loginPath       = "/login"
	authPrefix      = "/auth/"
	loginFileName   = "web-login.json"
	loginTTL        = 24 * time.Hour
	tabHeader       = "X-EG-Tab"
	maxSessionTabs  = 20               // 一筆登入最多記幾把分頁鑰匙，超過丟最舊的
	loginSeenEvery  = 10 * time.Minute // 「最後用過」最多這麼久寫一次檔
	minPasswordLen  = 8
	maxPasswordLen  = 72 // bcrypt 只收 72 bytes（英文 72 個字、中文約 24 個字）
	maxLoginSession = 50 // 超過就丟最舊的
)

// loginNeeded 是沒過關時 /api 這類回的錯（401）；前端看到 401 就整頁導到 /login（transport.ts）。
var loginNeeded = &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: "這個看板要先登入：請重新整理，照畫面登入", Field: "login"}

// ---- 存檔 ----

type trustedDevice struct {
	ID      string    `json:"id"` // tailscale 節點的 StableID
	Name    string    `json:"name"`
	OS      string    `json:"os,omitempty"`
	User    string    `json:"user,omitempty"`
	AddedAt time.Time `json:"added_at"`
}

type loginSession struct {
	Hash      string     `json:"hash"` // sha256(token) 的 hex；token 本身只在 cookie 裡
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	LastSeen  time.Time  `json:"last_seen"`
	Label     string     `json:"label,omitempty"` // 瀏覽器（從 User-Agent 猜的白話）
	Device    string     `json:"device,omitempty"`
	Tabs      []loginTab `json:"tabs,omitempty"`
}

type loginTab struct {
	Hash      string    `json:"hash"` // 分頁鑰匙的 sha256 hex
	CreatedAt time.Time `json:"created_at"`
}

// valid：還沒過期。每發一把鑰匙 ExpiresAt 就延到那把的 loginTTL 後；舊版的登入紀錄（沒有鑰匙，ExpiresAt 可能是半年後）
// 一律用 CreatedAt＋loginTTL 卡掉。
func (s loginSession) valid(now time.Time) bool {
	if !now.Before(s.ExpiresAt) {
		return false
	}
	return len(s.Tabs) > 0 || now.Before(s.CreatedAt.Add(loginTTL))
}

func (s loginSession) hasTab(tab string, now time.Time) bool {
	if len(tab) < 20 || len(tab) > 200 {
		return false
	}
	h := tokenHash(tab)
	for _, t := range s.Tabs {
		if t.Hash == h && now.Before(t.CreatedAt.Add(loginTTL)) {
			return true
		}
	}
	return false
}

type loginData struct {
	PasswordHash  string          `json:"password_hash,omitempty"`
	PasswordSetAt time.Time       `json:"password_set_at,omitempty"`
	Devices       []trustedDevice `json:"devices"`
	Sessions      []loginSession  `json:"sessions"`
}

// loginStore 是 web-login.json 的快取：同一個檔、修改時間與大小沒變就用記憶體裡的（秘書刪掉或改了檔會跟上）。
type loginStore struct {
	mu   sync.Mutex
	path string
	info os.FileInfo
	data loginData
}

func (m *Module) loginFile() string {
	dir := m.homeDir()
	if dir == "" {
		return ""
	}
	return platform.LayoutFor(dir).Secrets(loginFileName)
}

// load 讀進來（呼叫前要拿著鎖）。檔不在＝空的；壞掉回錯（不當成空的，不然會蓋掉）。
func (s *loginStore) load(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		s.path, s.info, s.data = path, nil, loginData{}
		return nil
	}
	if err != nil {
		return err
	}
	if s.path == path && s.info != nil && os.SameFile(s.info, info) && info.ModTime().Equal(s.info.ModTime()) && info.Size() == s.info.Size() {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var d loginData
	if err := json.Unmarshal(raw, &d); err != nil {
		return platform.Invalid("web-login.json", "看板登入的設定檔壞了："+err.Error())
	}
	s.path, s.info, s.data = path, info, d
	return nil
}

// save 寫回去（呼叫前要拿著鎖）。
func (s *loginStore) save() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := platform.AtomicWrite(s.path, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	info, err := os.Stat(s.path)
	if err != nil {
		return err
	}
	s.info = info
	return nil
}

// withLogin 拿著鎖讀進來再做 fn；fn 回 true 就寫回去。
func (m *Module) withLogin(fn func(d *loginData, now time.Time) (bool, error)) error {
	path := m.loginFile()
	if path == "" {
		return platform.Unavailable("看板還沒有家")
	}
	s := &m.login
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(path); err != nil {
		return err
	}
	now := m.now()
	dirty, err := fn(&s.data, now)
	if err != nil {
		s.info = nil // fn 可能改了一半：下次從檔案重讀
		return err
	}
	if !dirty {
		return nil
	}
	if err := s.save(); err != nil {
		s.info = nil // 沒存進去：記憶體裡的改動作廢，下次從檔案重讀
		return err
	}
	return nil
}

// ---- 過關 ----

type authVia string

const (
	viaOff     authVia = "off"     // 沒開登入
	viaDevice  authVia = "device"  // 信任名單上的裝置
	viaSession authVia = "session" // 用密碼登入過（cookie）
)

type authResult struct {
	via     authVia
	session string // 帶著有效的密碼登入時的 hash（viaSession；/auth/* 的 viaDevice 也可能有，見 authenticateSettings）
}

func (a authResult) ok() bool { return a.via != "" }

// cookieName 帶 port：同一台的幾個家都從 127.0.0.1 打開時，cookie 不分 port，名字一樣會互相蓋掉。
func (m *Module) cookieName() string {
	port := "0"
	if addr := m.Addr(); addr != "" {
		if _, p, err := net.SplitHostPort(addr); err == nil {
			port = p
		}
	}
	return "eg_login_" + port
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// authenticate：這個請求過不過得了登入這一關（沒開登入一律過）。withTab：用密碼登入的還要帶這個分頁的鑰匙（X-EG-Tab）；
// /api、上傳、/auth、登入頁要，瀏覽器直接載入的檔案（帶不了標頭）不要。
func (m *Module) authenticate(r *http.Request, withTab bool) authResult {
	a := m.access()
	if !a.login {
		return authResult{via: viaOff}
	}
	if c, err := r.Cookie(m.cookieName()); err == nil && c.Value != "" {
		tab := ""
		if withTab {
			tab = r.Header.Get(tabHeader)
		}
		if h, ok := m.checkSession(c.Value, withTab, tab); ok {
			return authResult{via: viaSession, session: h}
		}
	}
	if m.trustedRequest(r) {
		return authResult{via: viaDevice}
	}
	return authResult{}
}

// authenticateSettings 給 /auth/* 用：信任的裝置身上還留著密碼登入的 cookie 時算「信任的裝置」（DEV-184：設定頁說它「用密碼登入」，
// 主人以為名單沒用），那筆登入的 hash 照樣帶著，登出、換密碼才認得是哪一筆。/api 不這樣做：先看 cookie 不用問 Tailscale。
func (m *Module) authenticateSettings(r *http.Request) authResult {
	auth := m.authenticate(r, true)
	if auth.via == viaSession && m.trustedRequest(r) {
		auth.via = viaDevice
	}
	return auth
}

// trustedRequest：這個請求是名單上的裝置經 Tailscale serve 送來的（不看 cookie）。
func (m *Module) trustedRequest(r *http.Request) bool {
	node := m.requestNode(r, m.access())
	return node != nil && m.deviceTrusted(node.ID)
}

func (m *Module) checkSession(token string, withTab bool, tab string) (string, bool) {
	if len(token) < 20 || len(token) > 200 {
		return "", false
	}
	h := tokenHash(token)
	found := false
	_ = m.withLogin(func(d *loginData, now time.Time) (bool, error) {
		for i := range d.Sessions {
			if s := &d.Sessions[i]; s.Hash == h && s.valid(now) {
				if withTab && !s.hasTab(tab, now) {
					return false, nil
				}
				found = true
				if now.Sub(s.LastSeen) >= loginSeenEvery {
					s.LastSeen = now
					return true, nil
				}
				return false, nil
			}
		}
		return false, nil
	})
	return h, found
}

func (m *Module) deviceTrusted(id string) bool {
	ok := false
	if err := m.withLogin(func(d *loginData, _ time.Time) (bool, error) {
		for _, dev := range d.Devices {
			if dev.ID == id {
				ok = true
			}
		}
		return false, nil
	}); err != nil && m.loginLog.allow("devices", m.now()) {
		m.logger().Warn("讀不到看板的信任名單，這台先當成不信任", "device", id, "error", err)
	}
	return ok
}

// requestNode：經 Tailscale serve 轉進來的請求，問 tailscaled 是哪一台；不是經 serve 來的、或查不到，回 nil。
func (m *Module) requestNode(r *http.Request, a webAccess) *whoisNode {
	ip := servedFrom(r)
	if ip == "" {
		return nil
	}
	return m.whois.lookup(r.Context(), ip, a.tsSocket, m.now())
}

// servedFrom：請求是 Tailscale serve 轉進來的（連線來自 loopback、X-Forwarded-For 剛好一個 tailnet 位址、不是 Funnel），回那個位址。
// serve 會把用戶端自己帶的 X-Forwarded-For 整個換掉（2026-11-03 實測，cors.go 的 fromThisMachine 同一個依據）。
func servedFrom(r *http.Request) string {
	if !loopbackHostPort(r.RemoteAddr) || len(r.Header.Values("Tailscale-Funnel-Request")) > 0 {
		return ""
	}
	xff := r.Header.Values("X-Forwarded-For")
	if len(xff) != 1 || strings.Contains(xff[0], ",") {
		return ""
	}
	ip := net.ParseIP(xff[0])
	if ip == nil {
		return ""
	}
	for _, n := range tailnetRanges {
		if n.Contains(ip) {
			return ip.String()
		}
	}
	return ""
}

// needsLogin：這條路由要不要過登入（看板的畫面檔、/login、manifest、圖示、sw.js 不用）。
func needsLogin(p string) bool {
	switch {
	case p == loginPath, p == "/manifest.webmanifest", p == "/sw.js", strings.HasPrefix(p, "/icons/"):
		return false
	case p == uploadPath, strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, authPrefix),
		strings.HasPrefix(p, "/avatars/"), strings.HasPrefix(p, "/share/"), p == voiceShortcutPath,
		strings.HasPrefix(p, personaExportPrefix), strings.HasPrefix(p, homeBackupPrefix),
		strings.HasPrefix(p, "/pkg-bundles/"), strings.HasPrefix(p, pkgFilesPrefix):
		return true
	}
	return false // 畫面檔（index.html、assets/）：瀏覽器開頁另外在 gateLogin 導到 /login
}

// isNavigation：瀏覽器「打開一頁」（不是頁面裡的 fetch、圖片）。curl 這類不帶 Sec-Fetch-* 的不算（部署腳本抓首頁比對 bundle）。
func isNavigation(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		(r.Header.Get("Sec-Fetch-Mode") == "navigate" || r.Header.Get("Sec-Fetch-Dest") == "document")
}

// gateLogin 在路由交給 handler 之前跑：回 false 表示已經回應（401 或導到 /login）。
func (m *Module) gateLogin(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	if p == loginPath || p == authPrefix+"logout" || p == authPrefix+"status" || p == authPrefix+"claim" {
		return true // 這四個自己處理
	}
	need := needsLogin(p)
	// 瀏覽器開頁（含直接打開 /share/… 這類要登入的檔案）沒過關導到登入頁；/api、上傳、/auth 回 401。
	nav := isNavigation(r) && (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		!strings.HasPrefix(p, "/api/") && p != uploadPath && !strings.HasPrefix(p, authPrefix)
	if !need && !nav {
		return true
	}
	// 資料（/api、上傳、/auth）要分頁鑰匙；瀏覽器直接載入的檔案與開頁只看 cookie（開頁之後看板自己打 /api 沒鑰匙就會到登入頁）。
	// get_mode 例外：推播的 service worker 要問「這台是誰」，它拿不到分頁的 sessionStorage；回的只是家名與模式，cookie 就夠。
	withTab := (strings.HasPrefix(p, "/api/") && p != "/api/system/get_mode") || p == uploadPath || strings.HasPrefix(p, authPrefix)
	if m.authenticate(r, withTab).ok() {
		return true
	}
	if nav {
		http.Redirect(w, r, loginPath+"?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	writeStatusError(w, http.StatusUnauthorized, loginNeeded)
	return false
}

// ---- 登入頁與 /auth/* ----

// sameSiteRequest：沒帶 Origin，或 Origin 是這個看板自己（/auth/* 與登入表單不接受別的看板跨站來）。
func (m *Module) sameSiteRequest(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	return len(origins) == 0 || (len(origins) == 1 && sameOrigin(origins[0], r, m.access()))
}

// clientKey 是限速用的「誰」：經 serve 來的用 tailnet 位址，其他用連線位址（都從本機來時就是同一個）。
func clientKey(r *http.Request) string {
	if ip := servedFrom(r); ip != "" {
		return ip
	}
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// safeNext：登入後要回去的地方，只收這個看板自己的路徑（/ 開頭、不是 // 或 /\，不回 /login）。
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") || strings.ContainsAny(next, "\r\n") {
		return "/"
	}
	if u, err := url.Parse(next); err != nil || u.Host != "" || u.Scheme != "" || u.Path == loginPath || strings.Contains(u.Path, "\\") {
		// 路徑裡有 \（含 %5C）一律不收：http.Redirect 會整理路徑，/x/../\evil 變成 /\evil，瀏覽器當成別的網站。
		return "/"
	}
	return next
}

func (m *Module) serveLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !m.access().login {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		// 開頁帶不了分頁鑰匙：只有信任的裝置直接放行，用密碼的每個新分頁都要再登一次。
		if m.authenticate(r, true).ok() {
			http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusFound)
			return
		}
		device := "" // 空的＝認不出是哪台
		if n := m.requestNode(r, m.access()); n != nil {
			device = n.Name
		}
		if from := clientKey(r); r.Method == http.MethodGet && m.loginLog.allow("page "+from+" "+device, m.now()) {
			m.logger().Info("看板要這個瀏覽器登入", "from", from, "device", device)
		}
		m.writeLoginPage(w, r, http.StatusOK, safeNext(r.URL.Query().Get("next")), "")
	case http.MethodPost:
		m.postLogin(w, r)
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "不支援這個方法", http.StatusMethodNotAllowed)
	}
}

func (m *Module) postLogin(w http.ResponseWriter, r *http.Request) {
	if !m.sameSiteRequest(r) {
		m.writeLoginPage(w, r, http.StatusForbidden, "/", "這個登入不是從看板自己的頁面送來的，請直接打開看板的網址再登入。")
		return
	}
	if err := r.ParseForm(); err != nil || len(r.PostForm.Get("password")) > 1024 {
		m.writeLoginPage(w, r, http.StatusBadRequest, "/", "看不懂這個登入，請重新整理再試一次。")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	// 信任的裝置不用密碼：停在舊的登入頁（當時還不在名單上、或剛好認不出來）按登入，直接回原頁，不對密碼、不另開一筆登入（DEV-184）。
	if m.trustedRequest(r) {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	key := clientKey(r)
	// 先在限速器裡記一次「試」（拿著鎖），對了才退回：同時送一大堆請求也只有前幾個會真的比對密碼。
	at, wait := m.limiter.attempt(key, m.now())
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		m.writeLoginPage(w, r, http.StatusTooManyRequests, next, "打錯太多次了，請 "+waitText(wait)+"後再試。")
		return
	}
	pw := r.PostForm.Get("password")
	var hash string
	if err := m.withLogin(func(d *loginData, _ time.Time) (bool, error) { hash = d.PasswordHash; return false, nil }); err != nil {
		m.logger().Warn("讀不到看板登入的設定", "error", err)
		m.writeLoginPage(w, r, http.StatusServiceUnavailable, next, "讀不到登入的設定，請跟秘書說「看板登入的設定檔壞了」。")
		return
	}
	if hash == "" {
		m.writeLoginPage(w, r, http.StatusForbidden, next, "這個看板還沒設密碼。請從信任的裝置打開看板，到「設定 → 這台電腦 → 登入」設一個。")
		return
	}
	if pw == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) != nil {
		m.logger().Warn("看板登入密碼錯誤", "from", key)
		m.writeLoginPage(w, r, http.StatusUnauthorized, next, "密碼不對，再試一次。")
		return
	}
	m.limiter.success(key, at)
	token, tab, err := m.newTab(r)
	if err != nil {
		m.logger().Error("看板登入存不進去", "error", err)
		m.writeLoginPage(w, r, http.StatusInternalServerError, next, "登入存不進去，請再試一次；一直這樣就跟秘書說。")
		return
	}
	if token == "" {
		// 沿用這個瀏覽器原本那筆登入：cookie 照原值再設一次、不給 Max-Age（升級前舊版發的是半年的持久 cookie，順便換成關瀏覽器就沒的）。
		if c, cerr := r.Cookie(m.cookieName()); cerr == nil {
			token = c.Value
		}
	}
	m.setLoginCookie(w, r, token, 0) // 0＝不給 Max-Age：瀏覽器關掉就沒了；伺服器那邊 loginTTL 到也失效
	code, err := m.claims.put(tab, m.now())
	if err != nil {
		m.logger().Error("看板登入發不出兌換碼", "error", err)
		m.writeLoginPage(w, r, http.StatusInternalServerError, next, "登入存不進去，請再試一次；一直這樣就跟秘書說。")
		return
	}
	m.logger().Info("看板登入成功", "from", key)
	http.Redirect(w, r, claimURL(next, code), http.StatusSeeOther)
}

// claimURL：導回原頁，一次性兌換碼放在 # 後面（不會送到伺服器）；原本的 # 拿掉（看板的網址不用 #）。
func claimURL(next, code string) string {
	if i := strings.IndexByte(next, '#'); i >= 0 {
		next = next[:i]
	}
	return next + "#eg-claim=" + code
}

const claimTTL = 2 * time.Minute

// tabClaims：還沒換掉的兌換碼（只在記憶體；服務重開就沒了，那就再登一次）。存兌換碼的 sha256 → 分頁鑰匙原文。
type tabClaims struct {
	mu sync.Mutex
	m  map[string]tabClaim
}

type tabClaim struct {
	tab string
	exp time.Time
}

func (c *tabClaims) put(tab string, now time.Time) (string, error) {
	code, err := randomToken()
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]tabClaim{}
	}
	for k, v := range c.m {
		if !now.Before(v.exp) {
			delete(c.m, k)
		}
	}
	c.m[tokenHash(code)] = tabClaim{tab: tab, exp: now.Add(claimTTL)}
	return code, nil
}

// take：換一次就作廢（換不到、過期都回空的）。
func (c *tabClaims) take(code string, now time.Time) string {
	if len(code) < 20 || len(code) > 200 {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	h := tokenHash(code)
	v, ok := c.m[h]
	delete(c.m, h)
	if !ok || !now.Before(v.exp) {
		return ""
	}
	return v.tab
}

// claimTab：POST /auth/claim。要帶這個瀏覽器的登入 cookie（兌換碼被別的瀏覽器拿去也沒用），而且鑰匙真的屬於那筆登入。
func (m *Module) claimTab(w http.ResponseWriter, r *http.Request, code string) {
	tab := m.claims.take(code, m.now())
	ok := false
	if c, err := r.Cookie(m.cookieName()); err == nil && tab != "" {
		_, ok = m.checkSession(c.Value, true, tab)
	}
	if !ok || !m.access().login {
		writeStatusError(w, http.StatusUnauthorized, loginNeeded)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Tab string `json:"tab"`
	}{tab})
}

func randomToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// newTab：打對密碼之後發一把分頁鑰匙。這個瀏覽器的 cookie 還有效就掛在那筆登入下（token 回空的，不換 cookie，
// 別的分頁照常用）；沒有就開一筆新的登入，回新的 token。
func (m *Module) newTab(r *http.Request) (token, tab string, err error) {
	if tab, err = randomToken(); err != nil {
		return "", "", err
	}
	old := ""
	if c, cerr := r.Cookie(m.cookieName()); cerr == nil && len(c.Value) >= 20 && len(c.Value) <= 200 {
		old = tokenHash(c.Value)
	}
	fresh, err := randomToken()
	if err != nil {
		return "", "", err
	}
	device := ""
	if n := m.requestNode(r, m.access()); n != nil {
		device = n.Name
	}
	err = m.withLogin(func(d *loginData, now time.Time) (bool, error) {
		keep := d.Sessions[:0]
		for _, s := range d.Sessions {
			if s.valid(now) {
				keep = append(keep, s)
			}
		}
		d.Sessions = keep
		for i := range d.Sessions {
			if s := &d.Sessions[i]; old != "" && s.Hash == old {
				s.Tabs = append(s.Tabs, loginTab{Hash: tokenHash(tab), CreatedAt: now})
				s.ExpiresAt = now.Add(loginTTL)
				if len(s.Tabs) > maxSessionTabs {
					s.Tabs = s.Tabs[len(s.Tabs)-maxSessionTabs:]
				}
				s.LastSeen = now
				return true, nil
			}
		}
		token = fresh
		d.Sessions = append(d.Sessions, loginSession{Hash: tokenHash(token), CreatedAt: now, ExpiresAt: now.Add(loginTTL), LastSeen: now,
			Label: browserLabel(r.UserAgent()), Device: device, Tabs: []loginTab{{Hash: tokenHash(tab), CreatedAt: now}}})
		if len(d.Sessions) > maxLoginSession {
			sort.SliceStable(d.Sessions, func(i, j int) bool { return d.Sessions[i].LastSeen.After(d.Sessions[j].LastSeen) })
			d.Sessions = d.Sessions[:maxLoginSession]
		}
		return true, nil
	})
	if err != nil {
		return "", "", err
	}
	return token, tab, nil
}

func (m *Module) setLoginCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: m.cookieName(), Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: hostKindOf(r.Host, m.access()) != hostLoopback, // 經 Tailscale 來的都是 https；本機 http://127.0.0.1 不能帶 Secure
	})
}

func waitText(d time.Duration) string {
	if d < time.Minute {
		return "一分鐘"
	}
	return strconv.Itoa(int(d.Round(time.Minute)/time.Minute)) + " 分鐘"
}

// browserLabel 從 User-Agent 猜一個白話的名字（登入紀錄給主人認用，不拿來判斷任何事）。
func browserLabel(ua string) string {
	var osName, browser string
	switch {
	case strings.Contains(ua, "iPhone"):
		osName = "iPhone"
	case strings.Contains(ua, "iPad"):
		osName = "iPad"
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "Mac OS X"):
		osName = "Mac"
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	switch {
	case osName != "" && browser != "":
		return osName + " 的 " + browser
	case osName != "":
		return osName
	case browser != "":
		return browser
	}
	return "不認得的瀏覽器"
}

// serveAuth 管 /auth/*（設定頁的「登入」卡片用）：POST＋JSON、只收這個看板自己的頁面送來的。
func (m *Module) serveAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost || !isJSON(r.Header.Get("Content-Type")) {
		writeStatusError(w, http.StatusUnsupportedMediaType, &sdk.Error{Code: sdk.ErrorCodeInvalid, Message: "請用 POST 並把 Content-Type 設成 application/json"})
		return
	}
	if !m.sameSiteRequest(r) {
		writeStatusError(w, http.StatusForbidden, &sdk.Error{Code: sdk.ErrorCodeForbidden, Message: "登入的設定只能在這個看板自己改"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeStatusError(w, http.StatusRequestEntityTooLarge, &sdk.Error{Code: sdk.ErrorCodeInvalid, Message: "請求太大"})
		return
	}
	var req struct {
		ID       string `json:"id"`
		Current  string `json:"current"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if len(strings.TrimSpace(string(body))) > 0 && json.Unmarshal(body, &req) != nil {
		writeJSONError(w, &sdk.Error{Code: sdk.ErrorCodeInvalid, Message: "請傳入 JSON 物件"})
		return
	}
	auth := m.authenticateSettings(r)
	name := strings.TrimPrefix(r.URL.Path, authPrefix)
	if name == "logout" {
		m.logout(w, r, auth)
		return
	}
	if name == "status" {
		m.writeAuthStatus(w, r, auth)
		return
	}
	if name == "claim" {
		m.claimTab(w, r, req.Code)
		return
	}
	if !auth.ok() {
		writeStatusError(w, http.StatusUnauthorized, loginNeeded)
		return
	}
	if m.parentalAuthBlocked(w, name) {
		return
	}
	var serr error
	switch name {
	case "set_password":
		serr = m.setPassword(r, auth, req.Current, req.Password)
	case "trust_device":
		serr = m.trustThisDevice(r, auth, req.Current)
	case "untrust_device":
		serr = m.withLogin(func(d *loginData, _ time.Time) (bool, error) {
			for i, dev := range d.Devices {
				if dev.ID == req.ID {
					if m.access().login && d.PasswordHash == "" && len(d.Devices) == 1 {
						return false, platform.Invalid("id", "這是最後一台信任的裝置，又還沒設密碼：移掉之後誰都打不開看板。先設一個密碼再移")
					}
					d.Devices = append(d.Devices[:i], d.Devices[i+1:]...)
					return true, nil
				}
			}
			return false, platform.NotFound("信任名單上沒有這台裝置")
		})
	case "revoke_session":
		serr = m.withLogin(func(d *loginData, _ time.Time) (bool, error) {
			for i, s := range d.Sessions {
				if publicSessionID(s.Hash) == req.ID {
					d.Sessions = append(d.Sessions[:i], d.Sessions[i+1:]...)
					return true, nil
				}
			}
			return false, platform.NotFound("沒有這筆登入")
		})
	default:
		writeJSONError(w, &sdk.Error{Code: sdk.ErrorCodeNotFound, Message: "沒有這個路徑"})
		return
	}
	if serr != nil {
		writeJSONError(w, platform.SDKError(serr))
		return
	}
	m.writeAuthStatus(w, r, m.authenticateSettings(r))
}

func publicSessionID(hash string) string {
	if len(hash) > 16 {
		return hash[:16]
	}
	return hash
}

func (m *Module) logout(w http.ResponseWriter, r *http.Request, auth authResult) {
	if auth.session != "" {
		_ = m.withLogin(func(d *loginData, _ time.Time) (bool, error) {
			for i, s := range d.Sessions {
				if s.Hash == auth.session {
					d.Sessions = append(d.Sessions[:i], d.Sessions[i+1:]...)
					return true, nil
				}
			}
			return false, nil
		})
	}
	m.setLoginCookie(w, r, "", -1)
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"ok":true}`+"\n")
}

func (m *Module) setPassword(r *http.Request, auth authResult, current, next string) error {
	if n := len([]rune(next)); n < minPasswordLen {
		return platform.Invalid("password", "密碼至少 "+strconv.Itoa(minPasswordLen)+" 個字")
	}
	if len(next) > maxPasswordLen {
		return platform.Invalid("password", "密碼太長了：英文最多 72 個字，中文大約 24 個字")
	}
	if err := m.requireCurrent(r, auth, current); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return m.withLogin(func(d *loginData, now time.Time) (bool, error) {
		d.PasswordHash, d.PasswordSetAt = string(hash), now
		// 換密碼＝其他登入全部登出（只留正在用的這一個）。
		keep := d.Sessions[:0]
		for _, s := range d.Sessions {
			if auth.session != "" && s.Hash == auth.session {
				keep = append(keep, s)
			}
		}
		d.Sessions = keep
		return true, nil
	})
}

// requireCurrent：用密碼登入的（cookie）改密碼、把裝置加進信任名單之前，要先打對目前的密碼——偷到 cookie 的人
// 不能換掉密碼，也不能把自己的裝置加進名單（加進去之後撤銷登入、換密碼都趕不走）。信任的裝置、沒開登入的不用。
// 打錯照登入一樣限速。
func (m *Module) requireCurrent(r *http.Request, auth authResult, current string) error {
	if auth.via != viaSession {
		return nil
	}
	var hash string
	if err := m.withLogin(func(d *loginData, _ time.Time) (bool, error) { hash = d.PasswordHash; return false, nil }); err != nil {
		return err
	}
	if hash == "" {
		return nil
	}
	key := clientKey(r)
	at, wait := m.limiter.attempt(key, m.now())
	if wait > 0 {
		return platform.Invalid("current", "打錯太多次了，請 "+waitText(wait)+"後再試")
	}
	if current == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
		return platform.Invalid("current", "目前的密碼不對")
	}
	m.limiter.success(key, at)
	return nil
}

func (m *Module) trustThisDevice(r *http.Request, auth authResult, current string) error {
	if err := m.requireCurrent(r, auth, current); err != nil {
		return err
	}
	node := m.requestNode(r, m.access())
	if node == nil {
		return platform.Invalid("device", "認不出這是哪台裝置：要從 Tailscale 的看板網址（https://…ts.net）打開，而且這台的 Tailscale 要開著")
	}
	return m.withLogin(func(d *loginData, now time.Time) (bool, error) {
		for i, dev := range d.Devices {
			if dev.ID == node.ID {
				d.Devices[i].Name, d.Devices[i].OS, d.Devices[i].User = node.Name, node.OS, node.User
				return true, nil
			}
		}
		d.Devices = append(d.Devices, trustedDevice{ID: node.ID, Name: node.Name, OS: node.OS, User: node.User, AddedAt: now})
		return true, nil
	})
}

type authStatusDevice struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	OS      string    `json:"os,omitempty"`
	User    string    `json:"user,omitempty"`
	AddedAt time.Time `json:"added_at,omitzero"`
	Trusted bool      `json:"trusted"`
}

type authStatusSession struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Device    string    `json:"device,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	LastSeen  time.Time `json:"last_seen"`
	Current   bool      `json:"current"`
}

type authStatus struct {
	Enabled     bool                `json:"enabled"`
	Via         string              `json:"via"` // off｜device｜session｜""（沒過關）
	HasPassword bool                `json:"has_password"`
	ThisDevice  *authStatusDevice   `json:"this_device"`
	Devices     []authStatusDevice  `json:"devices"`
	Sessions    []authStatusSession `json:"sessions"`
}

// writeAuthStatus：沒過關的只拿得到 enabled 與 via（前端認「要登入」用），名單與登入紀錄不給。
func (m *Module) writeAuthStatus(w http.ResponseWriter, r *http.Request, auth authResult) {
	st := authStatus{Enabled: m.access().login, Via: string(auth.via), Devices: []authStatusDevice{}, Sessions: []authStatusSession{}}
	if auth.ok() {
		node := m.requestNode(r, m.access())
		err := m.withLogin(func(d *loginData, now time.Time) (bool, error) {
			st.HasPassword = d.PasswordHash != ""
			for _, dev := range d.Devices {
				st.Devices = append(st.Devices, authStatusDevice{ID: dev.ID, Name: dev.Name, OS: dev.OS, User: dev.User, AddedAt: dev.AddedAt, Trusted: true})
			}
			if node != nil {
				st.ThisDevice = &authStatusDevice{ID: node.ID, Name: node.Name, OS: node.OS, User: node.User}
				for _, dev := range d.Devices {
					if dev.ID == node.ID {
						st.ThisDevice.Trusted, st.ThisDevice.AddedAt = true, dev.AddedAt
					}
				}
			}
			for _, s := range d.Sessions {
				if !s.valid(now) {
					continue
				}
				st.Sessions = append(st.Sessions, authStatusSession{ID: publicSessionID(s.Hash), Label: s.Label, Device: s.Device, CreatedAt: s.CreatedAt, LastSeen: s.LastSeen, Current: auth.session != "" && s.Hash == auth.session})
			}
			return false, nil
		})
		if err != nil {
			writeJSONError(w, platform.SDKError(err))
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// ---- 紀錄 ----

const loginLogEvery = 10 * time.Minute

// logThrottle：同一件事 loginLogEvery 內只記一筆（還沒登入的人一直重新整理，不能把有用的紀錄擠掉）。
type logThrottle struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (l *logThrottle) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if at, ok := l.last[key]; ok && now.Sub(at) < loginLogEvery {
		return false
	}
	if l.last == nil {
		l.last = map[string]time.Time{}
	}
	for k, at := range l.last {
		if now.Sub(at) >= loginLogEvery {
			delete(l.last, k)
		}
	}
	l.last[key] = now
	return true
}

// ---- 限速 ----

const (
	limitWindow  = 15 * time.Minute
	limitPerKey  = 5  // 同一個來源 15 分鐘內打錯幾次就擋
	limitOverall = 20 // 全部加起來 15 分鐘內打錯幾次就全部擋（換來源猜也沒用）
)

type loginLimiter struct {
	mu    sync.Mutex
	byKey map[string][]time.Time
	all   []time.Time
}

func prune(ts []time.Time, now time.Time) []time.Time {
	keep := ts[:0]
	for _, t := range ts {
		if now.Sub(t) < limitWindow {
			keep = append(keep, t)
		}
	}
	return keep
}

// attempt 拿著鎖看能不能試；能試就先記成一次（回記下的時間），對了再用 success 退回。wait > 0 是還要等多久、這次沒記。
func (l *loginLimiter) attempt(key string, now time.Time) (time.Time, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = prune(l.all, now)
	mine := prune(l.keys()[key], now)
	var wait time.Duration
	if len(mine) >= limitPerKey {
		wait = limitWindow - now.Sub(mine[len(mine)-limitPerKey])
	}
	if len(l.all) >= limitOverall {
		if w := limitWindow - now.Sub(l.all[len(l.all)-limitOverall]); w > wait {
			wait = w
		}
	}
	if wait > 0 {
		l.byKey[key] = mine
		return time.Time{}, wait
	}
	l.byKey[key] = append(mine, now)
	l.all = append(l.all, now)
	return now, 0
}

func (l *loginLimiter) keys() map[string][]time.Time {
	if l.byKey == nil {
		l.byKey = map[string][]time.Time{}
	}
	return l.byKey
}

// success：這個來源打對了，清掉它的紀錄，也把這次 attempt 記的那一筆從總數退回。
func (l *loginLimiter) success(key string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys(), key)
	for i := len(l.all) - 1; i >= 0; i-- {
		if l.all[i].Equal(at) {
			l.all = append(l.all[:i], l.all[i+1:]...)
			break
		}
	}
}

// ---- 健檢 ----

// checkLogin：開了登入卻沒有密碼也沒有信任的裝置＝誰都進不來（黃字）；設定檔壞了也說。
func (m *Module) checkLogin(context.Context) []app.CheckResult {
	if !m.access().login {
		return nil
	}
	var d loginData
	if err := m.withLogin(func(cur *loginData, _ time.Time) (bool, error) { d = *cur; return false, nil }); err != nil {
		return []app.CheckResult{{Status: app.StatusWarn, Message: "看板登入的設定檔讀不進來（" + err.Error() + "），現在誰都進不來，連信任的裝置也一樣", Fix: "把狀態資料夾 secrets/web-login.json 改名備份，再從信任的裝置重新設定；或在 home.toml 的 [web] 把 login 改成 false"}}
	}
	if d.PasswordHash == "" && len(d.Devices) == 0 {
		return []app.CheckResult{{Status: app.StatusWarn, Message: "看板開了登入（web.login），但還沒設密碼、也沒有信任的裝置：誰都打不開看板", Fix: "先在 home.toml 的 [web] 把 login 改成 false，到看板「設定 → 這台電腦 → 登入」設密碼、把自己的裝置加進名單，再改回 true"}}
	}
	return nil
}
