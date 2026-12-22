package board

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/app"
	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// 看板登入（DEV-178）。

const (
	tsHost     = "genie-amy-office.example.ts.net"
	phoneIP    = "100.64.0.10"
	laptopIP   = "100.64.0.20"
	goodPW     = "moon-light-123"
	loginOnWeb = "login=true\n"
)

// fakeWhois：phoneIP 是 phone、laptopIP 是 laptop，其他查不到。
func fakeWhois(e *env) {
	e.m.whois.run = func(_ context.Context, ip, _ string) (*whoisNode, error) {
		switch ip {
		case phoneIP:
			return &whoisNode{ID: "nPHONE", Name: "amy-iphone", OS: "iOS", User: "amy@example.com"}, nil
		case laptopIP:
			return &whoisNode{ID: "nLAPTOP", Name: "work-laptop", OS: "windows", User: "amy@example.com"}, nil
		}
		return nil, errors.New("not found")
	}
}

// req 組一個請求：from 是 serve 轉進來的 tailnet 位址（空＝本機直接打）；headers 一對一對。
func req(method, target, body, from string, headers ...string) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	if from != "" {
		r.Host = tsHost
		r.Header.Set("X-Forwarded-For", from)
	}
	if method == http.MethodPost && body != "" && !strings.Contains(body, "=") {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			r.Host = headers[i+1]
			continue
		}
		r.Header.Add(headers[i], headers[i+1])
	}
	return r
}

func serve(e *env, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func loginForm(e *env, pw, from string, headers ...string) *httptest.ResponseRecorder {
	body := url.Values{"password": {pw}, "next": {"/tasks"}}.Encode()
	r := req(http.MethodPost, loginPath, body, from, headers...)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return serve(e, r)
}

func sessionCookie(t *testing.T, e *env, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == e.m.cookieName() && c.Value != "" {
			return c
		}
	}
	t.Fatalf("沒有發登入 cookie：%d %v", w.Code, w.Header())
	return nil
}

// ticket 是打對密碼拿到的：cookie＋這個分頁的鑰匙（導回網址 #eg-tab= 後面那段）。
type ticket struct {
	cookie *http.Cookie
	tab    string
}

func ticketOf(t *testing.T, e *env, w *httptest.ResponseRecorder) ticket {
	t.Helper()
	c := sessionCookie(t, e, w)
	return ticket{cookie: c, tab: tabOf(t, e, w, c)}
}

// claimCode：導回去的網址 #eg-claim= 後面的兌換碼。
func claimCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	loc := w.Header().Get("Location")
	i := strings.Index(loc, "#eg-claim=")
	if i < 0 {
		t.Fatalf("導回去的網址沒有兌換碼：%q", loc)
	}
	return loc[i+len("#eg-claim="):]
}

func claim(e *env, code string, c *http.Cookie, from string) *httptest.ResponseRecorder {
	r := req(http.MethodPost, authPrefix+"claim", `{"code":"`+code+`"}`, from)
	if c != nil {
		r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
	}
	return serve(e, r)
}

// tabOf：照看板啟動時那樣，拿兌換碼換分頁鑰匙。
func tabOf(t *testing.T, e *env, w *httptest.ResponseRecorder, c *http.Cookie) string {
	t.Helper()
	res := claim(e, claimCode(t, w), c, laptopIP)
	if res.Code != http.StatusOK {
		t.Fatalf("換鑰匙：%d %s", res.Code, res.Body.String())
	}
	return decode[struct {
		Tab string `json:"tab"`
	}](t, res).Tab
}

// on：帶 cookie 和分頁鑰匙（看板自己打 /api 的樣子）。
func (tk ticket) on(r *http.Request) *http.Request {
	r.AddCookie(&http.Cookie{Name: tk.cookie.Name, Value: tk.cookie.Value})
	if tk.tab != "" {
		r.Header.Set(tabHeader, tk.tab)
	}
	return r
}

func status(t *testing.T, e *env, from string, tk *ticket) authStatus {
	t.Helper()
	r := req(http.MethodPost, authPrefix+"status", "{}", from)
	if tk != nil {
		tk.on(r)
	}
	return decode[authStatus](t, serve(e, r))
}

// setPassword 在還沒開登入時設好密碼（沒開登入＝誰都算主人）。
func setPassword(t *testing.T, e *env, pw string) {
	t.Helper()
	w := serve(e, req(http.MethodPost, authPrefix+"set_password", `{"password":"`+pw+`"}`, ""))
	if w.Code != http.StatusOK {
		t.Fatalf("設密碼：%d %s", w.Code, w.Body.String())
	}
}

func TestLoginOffBehavesAsBefore(t *testing.T) {
	e := newEnv(t, "")
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", "")); w.Code == http.StatusUnauthorized {
		t.Fatalf("沒開登入的 /api 不能要登入：%d", w.Code)
	}
	if w := serve(e, req(http.MethodGet, "/", "", "", "Sec-Fetch-Mode", "navigate")); w.Code != http.StatusOK {
		t.Fatalf("沒開登入的首頁：%d", w.Code)
	}
	if w := serve(e, req(http.MethodGet, loginPath, "", "")); w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("沒開登入時 /login 導回首頁：%d %v", w.Code, w.Header())
	}
	if st := status(t, e, "", nil); st.Enabled || st.Via != string(viaOff) {
		t.Fatalf("status：%+v", st)
	}
}

func TestLoginOnBlocksDataAndRedirectsPages(t *testing.T) {
	e := newEnv(t, loginOnWeb)
	fakeWhois(e)
	calls := e.api.calls
	for _, p := range []string{"/api/tasks/accept", "/api/session/watch", uploadPath} {
		w := serve(e, req(http.MethodPost, p, "{}", phoneIP))
		if er := decodeErr(t, w); w.Code != http.StatusUnauthorized || er.Field != "login" {
			t.Fatalf("%s 沒登入：%d %+v", p, w.Code, er)
		}
	}
	if e.api.calls != calls {
		t.Fatalf("沒登入的請求不能交給 api")
	}
	for _, p := range []string{"/avatars/code.png", "/share/x.png", "/pkg-bundles/x.js", voiceShortcutPath, personaExportPrefix + "x", homeBackupPrefix + "x"} {
		if w := serve(e, req(http.MethodGet, p, "", phoneIP)); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s 沒登入：%d", p, w.Code)
		}
	}
	// 瀏覽器開頁導到 /login，帶著原本的路徑。
	w := serve(e, req(http.MethodGet, "/tasks/DEV-1?x=1", "", phoneIP, "Sec-Fetch-Mode", "navigate"))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/login?next="+url.QueryEscape("/tasks/DEV-1?x=1") {
		t.Fatalf("開頁：%d %v", w.Code, w.Header())
	}
	// 不是瀏覽器開頁（部署腳本 curl 首頁比對 bundle）照給畫面檔；manifest、圖示、sw.js、登入頁不擋。
	for _, p := range []string{"/", "/manifest.webmanifest", loginPath} {
		if w := serve(e, req(http.MethodGet, p, "", "")); w.Code != http.StatusOK {
			t.Fatalf("%s：%d", p, w.Code)
		}
	}
	if w := serve(e, req(http.MethodGet, loginPath, "", "")); !strings.Contains(w.Body.String(), `name="password"`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("登入頁：%s %v", w.Body.String(), w.Header())
	}
	// 沒過關的 status 不給名單。
	st := status(t, e, phoneIP, nil)
	if !st.Enabled || st.Via != "" || st.HasPassword || st.ThisDevice != nil {
		t.Fatalf("沒過關的 status：%+v", st)
	}
}

func TestLoginPasswordSessionIsPerTabAndLogout(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)

	if w := loginForm(e, "wrong-password", laptopIP); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "密碼不對") {
		t.Fatalf("打錯：%d %s", w.Code, w.Body.String())
	}
	w := loginForm(e, goodPW, laptopIP)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/tasks#eg-claim=") {
		t.Fatalf("登入：%d %v", w.Code, w.Header())
	}
	tk := ticketOf(t, e, w)
	c := tk.cookie
	// 瀏覽器關掉就沒的 cookie（沒有 Max-Age、Expires），HttpOnly、Secure、Lax。
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 0 || !c.Expires.IsZero() || strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age") {
		t.Fatalf("cookie 要關瀏覽器就沒、HttpOnly、Secure、Lax：%+v", c)
	}
	// 同一個分頁（cookie＋鑰匙）：過。
	if w := serve(e, tk.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code == http.StatusUnauthorized {
		t.Fatalf("帶 cookie 和鑰匙還要登入：%d", w.Code)
	}
	// 新開的分頁＝只有 cookie、沒有鑰匙：/api 401，登入頁要再打密碼（不直接放行）。
	only := ticket{cookie: c}
	if w := serve(e, only.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("沒鑰匙的分頁：%d", w.Code)
	}
	if w := serve(e, only.on(req(http.MethodGet, loginPath+"?next=%2Ftasks", "", laptopIP))); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "login-page") {
		t.Fatalf("新分頁開登入頁要給表單：%d %v", w.Code, w.Header())
	}
	// 別人的鑰匙、亂猜的鑰匙都不算。
	if w := serve(e, ticket{cookie: c, tab: strings.Repeat("y", 43)}.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("假鑰匙：%d", w.Code)
	}
	// 瀏覽器直接載入的檔案（帶不了標頭）只看 cookie。
	if w := serve(e, only.on(req(http.MethodGet, "/avatars/x.png", "", laptopIP))); w.Code == http.StatusUnauthorized {
		t.Fatalf("頭像只看 cookie：%d", w.Code)
	}
	// 第二個分頁再登一次：沿用同一筆登入（不換 cookie），兩個分頁都能用。
	w2 := loginForm(e, goodPW, laptopIP, "Cookie", c.Name+"="+c.Value)
	if again := sessionCookie(t, e, w2); w2.Code != http.StatusSeeOther || again.Value != c.Value || again.MaxAge != 0 {
		t.Fatalf("第二個分頁登入沿用同一個 cookie（照原值、不給 Max-Age 再設一次）：%d %+v", w2.Code, again)
	}
	tk2 := ticket{cookie: c, tab: tabOf(t, e, w2, c)}
	for i, x := range []ticket{tk, tk2} {
		if w := serve(e, x.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code == http.StatusUnauthorized {
			t.Fatalf("第 %d 個分頁：%d", i+1, w.Code)
		}
	}
	st := status(t, e, laptopIP, &tk)
	if st.Via != string(viaSession) || len(st.Sessions) != 1 || !st.Sessions[0].Current || !st.HasPassword {
		t.Fatalf("status：%+v", st)
	}
	if st := status(t, e, laptopIP, &only); st.Via != "" || len(st.Sessions) != 0 {
		t.Fatalf("沒鑰匙的 status 不給名單：%+v", st)
	}
	// 檔案權限 0600、不在 vault；不存 cookie、鑰匙、密碼原文。
	file := platform.LayoutFor(e.home).Secrets(loginFileName)
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("web-login.json：%v %v", info, err)
	}
	raw, _ := os.ReadFile(file)
	if strings.Contains(string(raw), c.Value) || strings.Contains(string(raw), tk.tab) || strings.Contains(string(raw), goodPW) || strings.Contains(string(raw), "eg-claim") {
		t.Fatal("檔案裡不能有 cookie、鑰匙或密碼原文")
	}
	// 假 cookie 不算。
	if w := serve(e, ticket{cookie: &http.Cookie{Name: c.Name, Value: strings.Repeat("x", 43)}, tab: tk.tab}.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("假 cookie：%d", w.Code)
	}
	// 每把鑰匙從發出起 24 小時一定失效：一直在用也不延長；隔天快到時才登的那把，自己算 24 小時。
	clock := e.m.d.Clock.(*platform.FakeClock)
	clock.Advance(loginTTL - time.Hour)
	if w := serve(e, tk.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code == http.StatusUnauthorized {
		t.Fatalf("快到 24 小時還能用：%d", w.Code)
	}
	tk3 := ticket{cookie: c, tab: tabOf(t, e, loginForm(e, goodPW, laptopIP, "Cookie", c.Name+"="+c.Value), c)}
	clock.Advance(2 * time.Hour)
	if w := serve(e, tk.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("第一把過了 24 小時：%d", w.Code)
	}
	if w := serve(e, tk3.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code == http.StatusUnauthorized {
		t.Fatalf("剛才才登的那把不該跟著過期：%d", w.Code)
	}
	clock.Advance(loginTTL)
	if w := serve(e, ticket{cookie: c}.on(req(http.MethodGet, "/avatars/x.png", "", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("鑰匙全過期，cookie 也不算：%d", w.Code)
	}
	clock.Advance(-(loginTTL + time.Hour)) // 回到第一把剛過期、tk3 還有效的時候
	if w := serve(e, tk3.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code == http.StatusUnauthorized {
		t.Fatalf("登出前 tk3 要還能用：%d", w.Code)
	}
	// 登出之後同一個 cookie、鑰匙都不能再用。
	if w := serve(e, tk3.on(req(http.MethodPost, authPrefix+"logout", "{}", laptopIP))); w.Code != http.StatusOK {
		t.Fatalf("登出：%d", w.Code)
	}
	if w := serve(e, tk3.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("登出後：%d", w.Code)
	}
}

// 兌換碼：只能換一次、要帶同一個瀏覽器的登入 cookie、2 分鐘內有效。網址留在瀏覽紀錄裡也換不到第二次。
func TestLoginClaimCodeIsOneShot(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	w := loginForm(e, goodPW, laptopIP)
	c := sessionCookie(t, e, w)
	code := claimCode(t, w)
	if res := claim(e, code, nil, laptopIP); res.Code != http.StatusUnauthorized {
		t.Fatalf("沒 cookie 換：%d", res.Code)
	}
	// 上面那次已經用掉（換不到也作廢）：再登一次拿新的。
	w = loginForm(e, goodPW, laptopIP, "Cookie", c.Name+"="+c.Value)
	code = claimCode(t, w)
	if res := claim(e, code, c, laptopIP); res.Code != http.StatusOK {
		t.Fatalf("第一次換：%d %s", res.Code, res.Body.String())
	}
	if res := claim(e, code, c, laptopIP); res.Code != http.StatusUnauthorized {
		t.Fatalf("同一個兌換碼第二次：%d", res.Code)
	}
	w = loginForm(e, goodPW, laptopIP, "Cookie", c.Name+"="+c.Value)
	code = claimCode(t, w)
	e.m.d.Clock.(*platform.FakeClock).Advance(claimTTL + time.Second)
	if res := claim(e, code, c, laptopIP); res.Code != http.StatusUnauthorized {
		t.Fatalf("過期的兌換碼：%d", res.Code)
	}
	// 別的瀏覽器（另一筆有效登入）拿到這個瀏覽器的兌換碼也換不到。
	other := sessionCookie(t, e, loginForm(e, goodPW, "100.64.3.3"))
	w = loginForm(e, goodPW, laptopIP, "Cookie", c.Name+"="+c.Value)
	if res := claim(e, claimCode(t, w), other, laptopIP); res.Code != http.StatusUnauthorized {
		t.Fatalf("別筆登入的 cookie 換：%d", res.Code)
	}
}

// 推播的 service worker 問「這台是誰」（get_mode）拿不到分頁鑰匙：只要 cookie。其他 /api 照樣要鑰匙。
func TestLoginGetModeNeedsOnlyCookie(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	only := ticket{cookie: sessionCookie(t, e, loginForm(e, goodPW, laptopIP))}
	pass := func(r *http.Request) bool { return e.m.gateLogin(httptest.NewRecorder(), r) }
	if !pass(only.on(req(http.MethodPost, "/api/system/get_mode", "{}", laptopIP))) {
		t.Fatal("get_mode 只帶 cookie 要過")
	}
	if pass(req(http.MethodPost, "/api/system/get_mode", "{}", laptopIP)) {
		t.Fatal("get_mode 什麼都沒帶不能過")
	}
	if pass(only.on(req(http.MethodPost, "/api/system/get_health", "{}", laptopIP))) {
		t.Fatal("其他 /api 只帶 cookie 不能過")
	}
}

// 舊版發的登入（半年、沒有分頁鑰匙）：升級後一律要重登。
func TestLoginOldLongSessionsNoLongerCount(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	token := strings.Repeat("o", 43)
	now := e.m.now()
	if err := e.m.withLogin(func(d *loginData, _ time.Time) (bool, error) {
		d.Sessions = append(d.Sessions, loginSession{Hash: tokenHash(token), CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(180 * 24 * time.Hour), LastSeen: now})
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	old := ticket{cookie: &http.Cookie{Name: e.m.cookieName(), Value: token}}
	if w := serve(e, old.on(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("沒鑰匙的舊登入：%d", w.Code)
	}
	e.m.d.Clock.(*platform.FakeClock).Advance(23 * time.Hour)
	if w := serve(e, old.on(req(http.MethodGet, "/avatars/x.png", "", laptopIP))); w.Code != http.StatusUnauthorized {
		t.Fatalf("舊登入過了建立後 24 小時，連檔案也不行：%d", w.Code)
	}
}

func TestLoginRateLimited(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	for i := 0; i < limitPerKey; i++ {
		if w := loginForm(e, "nope-nope", laptopIP); w.Code != http.StatusUnauthorized {
			t.Fatalf("第 %d 次：%d", i+1, w.Code)
		}
	}
	w := loginForm(e, goodPW, laptopIP)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || len(w.Result().Cookies()) != 0 {
		t.Fatalf("打錯 %d 次之後連對的也先擋：%d %v", limitPerKey, w.Code, w.Header())
	}
	// 別的來源不受影響（全部加起來還沒到上限）。
	if w := loginForm(e, goodPW, phoneIP); w.Code != http.StatusSeeOther {
		t.Fatalf("別的來源：%d", w.Code)
	}
	e.m.d.Clock.(*platform.FakeClock).Advance(limitWindow)
	if w := loginForm(e, goodPW, laptopIP); w.Code != http.StatusSeeOther {
		t.Fatalf("等過時間之後：%d", w.Code)
	}
}

func TestLoginRateLimitOverall(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	for i := 0; i < limitOverall; i++ {
		ip := "100.64.1." + string(rune('0'+i%10)) + string(rune('0'+i/10))
		loginForm(e, "nope-nope", ip)
	}
	if w := loginForm(e, goodPW, phoneIP); w.Code != http.StatusTooManyRequests {
		t.Fatalf("全部加起來打錯 %d 次之後：%d", limitOverall, w.Code)
	}
}

func TestLoginTrustedDeviceSkipsLogin(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	// 還沒開登入時，從手機把它加進名單。
	if w := serve(e, req(http.MethodPost, authPrefix+"trust_device", "{}", phoneIP)); w.Code != http.StatusOK {
		t.Fatalf("加進名單：%d %s", w.Code, w.Body.String())
	}
	// 本機直接打（沒有 serve 的來源位址）認不出裝置。
	if w := serve(e, req(http.MethodPost, authPrefix+"trust_device", "{}", "")); w.Code != http.StatusBadRequest {
		t.Fatalf("認不出裝置要說：%d", w.Code)
	}
	rewriteWeb(t, e, loginOnWeb)
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP)); w.Code == http.StatusUnauthorized {
		t.Fatalf("信任的手機還要登入：%d", w.Code)
	}
	if w := serve(e, req(http.MethodGet, "/", "", phoneIP, "Sec-Fetch-Mode", "navigate")); w.Code != http.StatusOK {
		t.Fatalf("信任的手機開頁：%d", w.Code)
	}
	st := status(t, e, phoneIP, nil)
	if st.Via != string(viaDevice) || st.ThisDevice == nil || !st.ThisDevice.Trusted || len(st.Devices) != 1 || st.Devices[0].Name != "amy-iphone" {
		t.Fatalf("status：%+v", st)
	}
	for name, r := range map[string]*http.Request{
		"同帳號的別台":        req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP),
		"查不到的位址":        req(http.MethodPost, "/api/tasks/accept", "{}", "100.64.9.9"),
		"兩個轉送位址":        req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP+", 100.64.9.9"),
		"Funnel 進來的":    req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP, "Tailscale-Funnel-Request", "?1"),
		"不是 tailnet 位址": req(http.MethodPost, "/api/tasks/accept", "{}", "1.2.3.4"),
	} {
		if w := serve(e, r); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s：%d", name, w.Code)
		}
	}
	// 不是從 loopback 連進來的（看板只聽 127.0.0.1；保險）不認轉送位址。
	r := req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP)
	r.RemoteAddr = "100.64.0.10:4444"
	if w := serve(e, r); w.Code != http.StatusUnauthorized {
		t.Fatalf("不是 loopback：%d", w.Code)
	}
	// 最後一台、又沒密碼：不准移（移了誰都進不來）。
	if w := serve(e, req(http.MethodPost, authPrefix+"untrust_device", `{"id":"nPHONE"}`, phoneIP)); w.Code != http.StatusBadRequest {
		t.Fatalf("移掉最後一台又沒密碼：%d %s", w.Code, w.Body.String())
	}
	if w := serve(e, req(http.MethodPost, authPrefix+"set_password", `{"password":"`+goodPW+`"}`, phoneIP)); w.Code != http.StatusOK {
		t.Fatalf("信任的手機設密碼：%d %s", w.Code, w.Body.String())
	}
	// 有密碼了就能移；移除之後就要登入。
	if w := serve(e, req(http.MethodPost, authPrefix+"untrust_device", `{"id":"nPHONE"}`, phoneIP)); w.Code != http.StatusOK {
		t.Fatalf("移除：%d %s", w.Code, w.Body.String())
	}
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", phoneIP)); w.Code != http.StatusUnauthorized {
		t.Fatalf("移除後：%d", w.Code)
	}
}

func TestLoginChangePasswordNeedsCurrentAndRevokesOthers(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	a := ticketOf(t, e, loginForm(e, goodPW, laptopIP))
	b := ticketOf(t, e, loginForm(e, goodPW, "100.64.3.3"))

	withCookie := func(r *http.Request, tk ticket) *http.Request { return tk.on(r) }
	w := serve(e, withCookie(req(http.MethodPost, authPrefix+"set_password", `{"current":"wrong","password":"brand-new-pw"}`, laptopIP), a))
	if er := decodeErr(t, w); w.Code != http.StatusBadRequest || er.Field != "current" {
		t.Fatalf("舊密碼打錯：%d %+v", w.Code, er)
	}
	w = serve(e, withCookie(req(http.MethodPost, authPrefix+"set_password", `{"current":"`+goodPW+`","password":"short"}`, laptopIP), a))
	if er := decodeErr(t, w); w.Code != http.StatusBadRequest || er.Field != "password" {
		t.Fatalf("太短：%d %+v", w.Code, er)
	}
	w = serve(e, withCookie(req(http.MethodPost, authPrefix+"set_password", `{"current":"`+goodPW+`","password":"brand-new-pw"}`, laptopIP), a))
	if w.Code != http.StatusOK {
		t.Fatalf("換密碼：%d %s", w.Code, w.Body.String())
	}
	if w := serve(e, withCookie(req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP), a)); w.Code == http.StatusUnauthorized {
		t.Fatal("換密碼的這個登入要留著")
	}
	if w := serve(e, withCookie(req(http.MethodPost, "/api/tasks/accept", "{}", "100.64.3.3"), b)); w.Code != http.StatusUnauthorized {
		t.Fatalf("其他登入要登出：%d", w.Code)
	}
	if w := loginForm(e, goodPW, phoneIP); w.Code != http.StatusUnauthorized {
		t.Fatalf("舊密碼不能再用：%d", w.Code)
	}
	if w := loginForm(e, "brand-new-pw", phoneIP); w.Code != http.StatusSeeOther {
		t.Fatalf("新密碼：%d", w.Code)
	}
	// 用 cookie 登入的把裝置加進名單也要打對密碼（偷到 cookie 的人不能把自己的裝置加進去）。
	w = serve(e, withCookie(req(http.MethodPost, authPrefix+"trust_device", "{}", laptopIP), a))
	if er := decodeErr(t, w); w.Code != http.StatusBadRequest || er.Field != "current" {
		t.Fatalf("沒打密碼就加進名單：%d %+v", w.Code, er)
	}
	if w := serve(e, withCookie(req(http.MethodPost, authPrefix+"trust_device", `{"current":"brand-new-pw"}`, laptopIP), a)); w.Code != http.StatusOK {
		t.Fatalf("把筆電加進名單：%d %s", w.Code, w.Body.String())
	}
	// 信任的裝置忘了密碼可以直接重設（不用舊密碼）。
	if w := serve(e, req(http.MethodPost, authPrefix+"set_password", `{"password":"reset-from-device"}`, laptopIP)); w.Code != http.StatusOK {
		t.Fatalf("信任的裝置重設：%d %s", w.Code, w.Body.String())
	}
}

func TestLoginRejectsCrossSite(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	if w := loginForm(e, goodPW, laptopIP, "Origin", "https://evil.example"); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Fatalf("別的網站送來的登入：%d", w.Code)
	}
	if w := loginForm(e, goodPW, laptopIP, "Origin", "https://"+tsHost); w.Code != http.StatusSeeOther {
		t.Fatalf("自己的頁面送來的登入：%d %s", w.Code, w.Body.String())
	}
	if w := serve(e, req(http.MethodPost, authPrefix+"status", "{}", laptopIP, "Origin", "https://evil.example")); w.Code != http.StatusForbidden {
		t.Fatalf("別的網站問 status：%d", w.Code)
	}
}

func TestLoginSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "/",
		"/tasks?x=1":           "/tasks?x=1",
		"//evil.example/":      "/",
		"/\\evil.example":      "/",
		"https://evil.example": "/",
		"tasks":                "/",
		"/login":               "/",
		"/x/../\\evil.example": "/",
		"/./%5Cevil.example":   "/",
		"/a\r\nSet-Cookie:":    "/",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q)=%q，要 %q", in, got, want)
		}
	}
}

func TestParseWhois(t *testing.T) {
	user := parseWhois([]byte(`{"Node":{"StableID":"nA","Name":"amy-iphone.example.ts.net.","ComputedName":"amy-iphone","Hostinfo":{"OS":"iOS"}},"UserProfile":{"LoginName":"amy@example.com"}}`))
	if user == nil || user.ID != "nA" || user.Name != "amy-iphone" || user.OS != "iOS" || user.User != "amy@example.com" {
		t.Fatalf("一般裝置：%+v", user)
	}
	tagged := parseWhois([]byte(`{"Node":{"StableID":"nB","Name":"office.example.ts.net.","Tags":["tag:server"]},"UserProfile":{"LoginName":"office.example.ts.net"}}`))
	if tagged == nil || tagged.Name != "office" || tagged.User != "" {
		t.Fatalf("tag 機器：%+v", tagged)
	}
	for _, bad := range []string{``, `{}`, `{"Node":{"Name":"x"}}`, `nope`} {
		if parseWhois([]byte(bad)) != nil {
			t.Fatalf("%q 不能算", bad)
		}
	}
}

func TestLoginDoctorWarnsWhenNobodyCanGetIn(t *testing.T) {
	e := newEnv(t, loginOnWeb)
	res := e.m.checkLogin(context.Background())
	if len(res) != 1 || res[0].Status != app.StatusWarn {
		t.Fatalf("沒密碼也沒裝置：%+v", res)
	}
	rewriteWeb(t, e, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	if res := e.m.checkLogin(context.Background()); len(res) != 0 {
		t.Fatalf("有密碼就不警告：%+v", res)
	}
}

func TestLoginStatusJSONShape(t *testing.T) {
	e := newEnv(t, "")
	raw, _ := json.Marshal(status(t, e, "", nil))
	for _, key := range []string{`"enabled"`, `"via"`, `"has_password"`, `"this_device"`, `"devices":[]`, `"sessions":[]`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("少了 %s：%s", key, raw)
		}
	}
	_ = sdk.ErrorCodeForbidden
}

// launchd 起的服務沒有終端機：whois 一定要帶 TAILSCALE_BE_CLI，不然 Tailscale App 那支程式會想開視窗、每台都認不出來。
func TestWhoisEnvForcesCLI(t *testing.T) {
	env := whoisEnv([]string{"PATH=/usr/bin"})
	if !slices.Contains(env, "TAILSCALE_BE_CLI=1") || !slices.Contains(env, "TERM=dumb") {
		t.Fatalf("whois 的環境 = %v，要有 TAILSCALE_BE_CLI=1 與 TERM", env)
	}
	if env := whoisEnv([]string{"TERM=xterm"}); slices.Contains(env, "TERM=dumb") {
		t.Fatalf("已經有 TERM 不該再補：%v", env)
	}
}

// review #1：home.toml 讀壞時登入要沿用上一次（不能變成誰都進得來）。
func TestLoginStaysOnWhenHomeConfigBreaks(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP)); w.Code != http.StatusUnauthorized {
		t.Fatalf("開了登入：%d", w.Code)
	}
	path := filepath.Join(e.home, "home.toml")
	if err := os.WriteFile(path, []byte("[web\nport = oops\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP)); w.Code != http.StatusUnauthorized {
		t.Fatalf("設定讀壞了還要擋：%d", w.Code)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP)); w.Code != http.StatusUnauthorized {
		t.Fatalf("設定檔不見了還要擋：%d", w.Code)
	}
}

// review #2：同時送一大堆登入，真的比對密碼的不能超過限速的次數。
func TestLoginRateLimitHoldsUnderConcurrency(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	var wg sync.WaitGroup
	var tried atomic.Int32
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := loginForm(e, "wrong-password", laptopIP); w.Code == http.StatusUnauthorized {
				tried.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := tried.Load(); n > limitPerKey {
		t.Fatalf("同時送 40 個，有 %d 個真的比對了密碼（上限 %d）", n, limitPerKey)
	}
}

// review #3：密碼超過 bcrypt 的 72 bytes 要說白話，不是「內部錯誤」。
func TestLoginPasswordTooLongSaysSo(t *testing.T) {
	e := newEnv(t, "")
	w := serve(e, req(http.MethodPost, authPrefix+"set_password", `{"password":"`+strings.Repeat("月", 25)+`"}`, ""))
	if er := decodeErr(t, w); w.Code != http.StatusBadRequest || er.Field != "password" || !strings.Contains(er.Message, "太長") {
		t.Fatalf("太長：%d %+v", w.Code, er)
	}
	if w := serve(e, req(http.MethodPost, authPrefix+"set_password", `{"password":"`+strings.Repeat("月", 24)+`"}`, "")); w.Code != http.StatusOK {
		t.Fatalf("24 個中文字（72 bytes）要能設：%d %s", w.Code, w.Body.String())
	}
}

// review #8：瀏覽器直接打開要登入的檔案（/share/…）導到登入頁，不是給一段 JSON。
func TestLoginNavigationToProtectedFileRedirects(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	w := serve(e, req(http.MethodGet, "/share/a.png", "", laptopIP, "Sec-Fetch-Mode", "navigate"))
	if w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login?next=%2Fshare%2Fa.png") {
		t.Fatalf("開分享檔：%d %q", w.Code, w.Header().Get("Location"))
	}
	if w := serve(e, req(http.MethodGet, "/share/a.png", "", laptopIP)); w.Code != http.StatusUnauthorized {
		t.Fatalf("不是開頁（圖片）：%d", w.Code)
	}
}

// review #4：寫不進去時，記憶體裡不能留著沒存成的改動（畫面說失敗，密碼卻已經換掉）。
func TestLoginFailedSaveIsNotKeptInMemory(t *testing.T) {
	e := newEnv(t, "")
	setPassword(t, e, goodPW)
	dir := filepath.Dir(e.m.loginFile())
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if w := serve(e, req(http.MethodPost, authPrefix+"set_password", `{"password":"never-saved-pw"}`, "")); w.Code == http.StatusOK {
		t.Fatalf("資料夾不能寫還說成功：%d", w.Code)
	}
	_ = os.Chmod(dir, 0o700)
	rewriteWeb(t, e, loginOnWeb)
	if w := loginForm(e, goodPW, laptopIP); w.Code != http.StatusSeeOther {
		t.Fatalf("沒存成的新密碼不該生效，舊密碼要還能用：%d", w.Code)
	}
}

// DEV-184：信任的裝置停在舊的登入頁（之前認不出時留下的分頁），按登入時不用對密碼，直接回原頁、也不多開一筆登入。
func TestLoginStalePageOnTrustedDeviceNeedsNoPassword(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	setPassword(t, e, goodPW)
	if w := serve(e, req(http.MethodPost, authPrefix+"trust_device", "{}", phoneIP)); w.Code != http.StatusOK {
		t.Fatalf("加進名單：%d %s", w.Code, w.Body.String())
	}
	rewriteWeb(t, e, loginOnWeb)
	w := loginForm(e, "wrong-password", phoneIP)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/tasks" {
		t.Fatalf("信任的裝置送出登入頁：%d %q", w.Code, w.Header().Get("Location"))
	}
	if st := status(t, e, phoneIP, nil); len(st.Sessions) != 0 {
		t.Fatalf("不該多一筆密碼登入：%+v", st.Sessions)
	}
	// 名單外的照舊要對密碼；跨站送來的，信任的裝置也不收。
	if w := loginForm(e, "wrong-password", laptopIP); w.Code != http.StatusUnauthorized {
		t.Fatalf("名單外打錯：%d", w.Code)
	}
	if w := loginForm(e, goodPW, phoneIP, "Origin", "https://evil.example.com"); w.Code != http.StatusForbidden {
		t.Fatalf("跨站：%d", w.Code)
	}
}

// DEV-184：信任的裝置身上還留著密碼登入的 cookie，設定頁要說它是信任的裝置，不是「用密碼登入」；登出、換密碼照樣認得那筆登入。
func TestLoginStatusPrefersTrustedDeviceOverSession(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	tk := ticketOf(t, e, loginForm(e, goodPW, laptopIP))
	if st := status(t, e, laptopIP, &tk); st.Via != string(viaSession) {
		t.Fatalf("還沒信任：%q", st.Via)
	}
	if w := serve(e, tk.on(req(http.MethodPost, authPrefix+"trust_device", `{"current":"`+goodPW+`"}`, laptopIP))); w.Code != http.StatusOK {
		t.Fatalf("加進名單：%d %s", w.Code, w.Body.String())
	}
	st := status(t, e, laptopIP, &tk)
	if st.Via != string(viaDevice) || len(st.Sessions) != 1 || !st.Sessions[0].Current {
		t.Fatalf("信任之後：%+v", st)
	}
	if w := serve(e, tk.on(req(http.MethodPost, authPrefix+"set_password", `{"password":"another-pass-1"}`, laptopIP))); w.Code != http.StatusOK {
		t.Fatalf("信任的裝置換密碼不用舊密碼：%d %s", w.Code, w.Body.String())
	}
	if st := status(t, e, laptopIP, &tk); len(st.Sessions) != 1 {
		t.Fatalf("換密碼要留正在用的這筆：%+v", st.Sessions)
	}
	serve(e, tk.on(req(http.MethodPost, authPrefix+"logout", "{}", laptopIP)))
	if st := status(t, e, laptopIP, nil); len(st.Sessions) != 0 {
		t.Fatalf("登出要刪掉那筆：%+v", st.Sessions)
	}
}

// DEV-184：登入頁那段自動檢查要真的跑得動——CSP 的 sha256 要對得上送出去的內容（template 沒有改動它）。
func TestLoginPageScriptMatchesCSP(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	w := serve(e, req(http.MethodGet, loginPath+"?next=/tasks", "", laptopIP))
	_, rest, ok := strings.Cut(w.Body.String(), "<script>")
	script, _, ok2 := strings.Cut(rest, "</script>")
	if !ok || !ok2 {
		t.Fatalf("登入頁沒有自動檢查：%d", w.Code)
	}
	sum := sha256.Sum256([]byte(script))
	want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, want) || !strings.Contains(csp, "connect-src 'self'") {
		t.Fatalf("CSP 對不上：%s（要有 %s）", csp, want)
	}
}

// DEV-184：登入頁分得出「不在名單上」和「認不出是哪台」；紀錄同一個來源 10 分鐘一筆、HEAD 不記；名單讀不到也一樣。
func TestLoginPageWhyAndLogThrottle(t *testing.T) {
	e := newEnv(t, "")
	fakeWhois(e)
	setPassword(t, e, goodPW)
	rewriteWeb(t, e, loginOnWeb)
	var buf bytes.Buffer
	e.m.mu.Lock()
	e.m.log = slog.New(slog.NewTextHandler(&buf, nil))
	e.m.mu.Unlock()
	serve(e, req(http.MethodHead, loginPath, "", laptopIP))
	if strings.Contains(buf.String(), "看板要這個瀏覽器登入") {
		t.Fatalf("HEAD 不該記：%s", buf.String())
	}
	for range 5 {
		if w := serve(e, req(http.MethodGet, loginPath, "", laptopIP)); !strings.Contains(w.Body.String(), "這台裝置不在信任名單上") {
			t.Fatalf("認得但不在名單：%s", w.Body.String())
		}
		if w := serve(e, req(http.MethodGet, loginPath, "", "100.64.9.9")); !strings.Contains(w.Body.String(), "現在認不出這是哪台裝置") {
			t.Fatalf("認不出：%s", w.Body.String())
		}
	}
	if n := strings.Count(buf.String(), "看板要這個瀏覽器登入"); n != 2 {
		t.Fatalf("兩個來源各記一筆，記了 %d：%s", n, buf.String())
	}
	if err := os.WriteFile(e.m.loginFile(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if w := serve(e, req(http.MethodPost, "/api/tasks/accept", "{}", laptopIP)); w.Code != http.StatusUnauthorized {
			t.Fatalf("名單讀不到不能放行：%d", w.Code)
		}
	}
	if n := strings.Count(buf.String(), "讀不到看板的信任名單"); n != 1 {
		t.Fatalf("名單讀不到記一筆，記了 %d", n)
	}
}
