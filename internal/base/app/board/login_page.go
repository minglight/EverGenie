package board

import (
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"net/http"
)

// 登入頁（DEV-178）：伺服器直接畫，沒有 JavaScript 也能登入（表單 POST /login），樣式跟離線頁（sw.js）同一套。

// loginScript：停在登入頁的分頁自己再問一次要不要登入（DEV-184：分頁留在登入頁好幾天，那台早就在名單上了，主人還是看到要密碼）。
// 回到這個分頁時馬上問，看得到的時候每 15 秒問一次；已經是信任的裝置、或看板關掉登入了，就回原本那頁。
// 只跳一次就不再問：原本那頁是下載檔案時畫面會留在這裡，一直跳就一直下載；開得慢的頁也會被重新發。
// （決定要跳之後 busy 就留著 true。腳本裡不要寫註解：html/template 會把它拿掉，CSP 的 sha256 就對不上、整段不跑。）
const loginScript = `
(function () {
  var next = document.querySelector("input[name=next]").value, busy = false, timer = 0;
  function check() {
    if (busy || document.visibilityState !== "visible") return;
    busy = true;
    fetch("/auth/status", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" })
      .then(function (res) { return res.ok ? res.json() : {}; })
      .then(function (st) {
        if (st.via !== "device" && st.via !== "off") { busy = false; return; }
        clearInterval(timer);
        window.location.replace(next);
      })
      .catch(function () { busy = false; });
  }
  document.addEventListener("visibilitychange", check);
  window.addEventListener("pageshow", check);
  window.addEventListener("focus", check);
  timer = setInterval(check, 15000);
})();
`

// loginCSP：只准跑上面那一段（用內容的 sha256 認），只准連自己。
var loginCSP = func() string {
	sum := sha256.Sum256([]byte(loginScript))
	return "default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) +
		"'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'"
}()

var loginPage = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="zh-Hant-TW">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="color-scheme" content="light dark">
<meta name="robots" content="noindex">
<title>登入看板</title>
<style>
:root { --bg: #f7f6f3; --fg: #1f1d1a; --muted: #6b665e; --line: #e2ded6; --btn: #1f1d1a; --btn-fg: #fff; --err: #b3261e; }
@media (prefers-color-scheme: dark) {
  :root { --bg: #171614; --fg: #ece9e3; --muted: #a39d93; --line: #34312c; --btn: #ece9e3; --btn-fg: #171614; --err: #f2b8b5; }
}
* { box-sizing: border-box; }
html, body { margin: 0; height: 100%; background: var(--bg); color: var(--fg); }
body { display: flex; align-items: center; justify-content: center; padding: 24px 16px;
  font: 16px/1.6 -apple-system, BlinkMacSystemFont, "PingFang TC", "Noto Sans TC", sans-serif; }
main { max-width: 360px; width: 100%; display: flex; flex-direction: column; gap: 12px; }
h1 { margin: 0; font-size: 20px; text-align: center; }
p { margin: 0; color: var(--muted); }
form { display: flex; flex-direction: column; gap: 12px; }
label { font-size: 14px; color: var(--muted); }
input[type=password] { min-height: 44px; padding: 0 12px; border-radius: 10px; border: 1px solid var(--line);
  background: transparent; color: var(--fg); font: inherit; }
button { min-height: 44px; padding: 0 20px; border-radius: 999px; border: 0;
  background: var(--btn); color: var(--btn-fg); font: inherit; font-weight: 600; cursor: pointer; }
.err { color: var(--err); }
.hint { font-size: 14px; border-top: 1px solid var(--line); padding-top: 12px; }
</style>
</head>
<body>
<main data-testid="login-page">
<h1>登入看板</h1>
<p data-testid="login-why">{{if .Known}}這台裝置不在信任名單上，要先登入。{{else}}現在認不出這是哪台裝置，要先登入。如果它在信任名單上，等一下會自己進去；也可以看看這台的 Tailscale 有沒有開。{{end}}</p>
{{if .Error}}<p class="err" role="alert" data-testid="login-error">{{.Error}}</p>{{end}}
<form method="post" action="/login">
<input type="hidden" name="next" value="{{.Next}}">
<label for="password">密碼</label>
<input type="password" id="password" name="password" autocomplete="current-password" required autofocus>
<button type="submit">登入</button>
</form>
<p class="hint">登入只對這個分頁有效：重新打開分頁、或過了 24 小時，要再打一次密碼（信任的裝置不用）。忘了密碼：從信任的裝置打開看板，到「設定 → 這台電腦 → 登入」重設。</p>
</main>
<script>` + loginScript + `</script>
</body>
</html>
`))

// known：認得出是哪台裝置（只是不在名單上）；認不出時換一句說法，不然主人會以為名單沒用。
func (m *Module) writeLoginPage(w http.ResponseWriter, r *http.Request, status int, next, msg string) {
	known := m.requestNode(r, m.access()) != nil
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", loginCSP)
	w.WriteHeader(status)
	_ = loginPage.Execute(w, struct {
		Next, Error string
		Known       bool
	}{next, msg, known})
}
