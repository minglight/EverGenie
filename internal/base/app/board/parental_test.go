package board

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minglight/evergenie/internal/base/platform"
	"github.com/minglight/evergenie/sdk"
)

// recordingAPI 是假的核心 API：什麼都回 200 {}，記下被打到的路徑（看板有沒有轉過去）。
type recordingAPI struct {
	mu    sync.Mutex
	paths []string
}

func (r *recordingAPI) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.paths = append(r.paths, req.URL.Path)
		r.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
}

func (r *recordingAPI) saw(path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.paths, path)
}

func (r *recordingAPI) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.paths)
}

const parentalTOML = "\n[parental]\nlocked = %t\n%s"

// parentalEnv 起一個看板，家的 home.toml 加上 [parental]；回看板、假 API、家。
func parentalEnv(t *testing.T, locked bool, manager string) (http.Handler, *recordingAPI, string) {
	t.Helper()
	e := newEnv(t, "")
	m := ""
	if manager != "" {
		m = fmt.Sprintf("manager = %q\n", manager)
	}
	appendHome(t, e.home, fmt.Sprintf(parentalTOML, locked, m))
	api := &recordingAPI{}
	b := New(Deps{Assets: e.as, Agents: e.agents, API: api, Clock: platform.NewFakeClock(time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC))})
	b.SetHome(e.home)
	return viaLoopback(b.Handler()), api, e.home
}

func appendHome(t *testing.T, home, extra string) {
	t.Helper()
	path := filepath.Join(home, "home.toml")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(old)+extra)
}

// lockedBody 是打表上方法時帶的內容：session.command 要是換模型才算改設定，其他空的就好（看板在讀內容前就該擋下）。
func lockedBody(service, method string) string {
	if service == "session" && method == "command" {
		return `{"session":"code","command":"model","arg":"opus"}`
	}
	if service == "system" && method == "backup_sweep" {
		return `{"run":true}` // 現在就清備份才算；只看報告不擋（TestParentalLockLeavesEverydayUseOpen）
	}
	return `{}`
}

// 家長鎖上時，看板開放的方法裡、表上每一個（改秘書能做什麼的）都回 403 與白話訊息，而且不轉給核心。
func TestParentalLockRejectsSettingsWritesFromBoard(t *testing.T) {
	h, api, _ := parentalEnv(t, true, "爸爸")
	checked := 0
	for _, sm := range platform.ParentalLockedMethods() {
		service, method, _ := strings.Cut(sm, "/")
		if !allowedAPI[service][method] {
			continue // 看板本來就不開（例 agents.add_rule、system.set_config），回 404
		}
		checked++
		w := post(h, "/api/"+sm, lockedBody(service, method))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s：鎖上要回 403，是 %d：%s", sm, w.Code, w.Body.String())
			continue
		}
		if e := decodeErr(t, w); e.Code != sdk.ErrorCodeForbidden || e.Message != "這個家由爸爸管理，這裡不能改。" {
			t.Errorf("%s：訊息要白話寫誰管理：%+v", sm, e)
		}
	}
	if checked < 40 {
		t.Fatalf("看板開放又在表上的方法只檢查到 %d 個，表或 allowedAPI 少了東西", checked)
	}
	if n := api.count(); n != 0 {
		t.Fatalf("擋下的請求不該轉給核心，轉了 %d 個：%v", n, api.paths)
	}
}

// 鎖上時孩子照常用的：聊天、待辦、任務單、Goal、通知偏好、套件的資料（習慣）、對話的清掉與停止、顯示設定、選單。
func TestParentalLockLeavesEverydayUseOpen(t *testing.T) {
	h, api, _ := parentalEnv(t, true, "")
	for path, body := range map[string]string{
		"/api/reminders/create":    `{"content":"寫作業"}`,
		"/api/session/chat":        `{"session":"code","text":"你好"}`,
		"/api/session/command":     `{"session":"code","command":"clear"}`,
		"/api/notify/set_prefs":    `{}`,
		"/api/vault/put":           `{"record":{"kind":"habits.checkin","fields":{}}}`,
		"/api/tasks/create":        `{"title":"做實驗"}`,
		"/api/goals/create":        `{"title":"看完一本書"}`,
		"/api/system/set_mode":     `{"mode":"simple"}`,
		"/api/web/set_menu_prefs":  `{}`,
		"/api/web/get_agents":      `{}`,
		"/api/personas/list":       `{}`,
		"/api/scheduler/list_jobs": `{}`,
		"/api/system/backup_sweep": `{}`,
	} {
		w := post(h, path, body)
		if w.Code == http.StatusForbidden {
			t.Errorf("%s：鎖上也要照常，卻回 403：%s", path, w.Body.String())
		}
		if !api.saw(path) {
			t.Errorf("%s：鎖上也要轉給核心（回 %d：%s）", path, w.Code, w.Body.String())
		}
	}
}

// 沒鎖（locked = false，或沒有 [parental]）時，表上的方法照舊轉給核心。
func TestParentalUnlockedForwardsSettingsWrites(t *testing.T) {
	h, api, _ := parentalEnv(t, false, "爸爸")
	for _, path := range []string{"/api/rules/save", "/api/agents/set_field", "/api/package/set_enabled", "/api/scheduler/save_job", "/api/policy/decide"} {
		if w := post(h, path, `{}`); w.Code == http.StatusForbidden || !api.saw(path) {
			t.Errorf("沒鎖時 %s 要轉給核心（回 %d：%s）", path, w.Code, w.Body.String())
		}
	}
	e := newEnv(t, "") // 沒有 [parental] 這段
	api = &recordingAPI{}
	b := New(Deps{Assets: e.as, Agents: e.agents, API: api})
	b.SetHome(e.home)
	if w := post(viaLoopback(b.Handler()), "/api/rules/save", `{}`); w.Code == http.StatusForbidden || !api.saw("/api/rules/save") {
		t.Fatalf("沒有 [parental] 時跟以前一樣（回 %d：%s）", w.Code, w.Body.String())
	}
}

// 鎖上時角色匯入與整個家的備份還原的上傳都回 403（沒填 manager 寫「家長」），不留檔。
func TestParentalLockRejectsUploads(t *testing.T) {
	h, _, home := parentalEnv(t, true, "")
	for name, w := range map[string]*httptest.ResponseRecorder{
		"角色匯入": personaUpload(h, []byte("PK zip")),
		"備份還原": homeBackupUpload(h, []byte("PK zip")),
	} {
		if w.Code != http.StatusForbidden {
			t.Errorf("%s：鎖上要回 403，是 %d：%s", name, w.Code, w.Body.String())
		}
	}
	w := personaUpload(h, []byte("PK zip"))
	if e := decodeErr(t, w); e.Message != "這個家由家長管理，這裡不能改。" {
		t.Fatalf("沒填 manager 要寫「家長」：%+v", e)
	}
	for _, dir := range []string{filepath.Join(home, "runtime", "persona-import", "uploads"), filepath.Join(home, "runtime", "home-backup", "uploads")} {
		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
			t.Fatalf("擋下的上傳不該留檔：%s 有 %d 個", dir, len(entries))
		}
	}
}

// 鎖不鎖每個請求看 home.toml：改了不用重開看板就生效。
func TestParentalLockFollowsHomeTomlWithoutRestart(t *testing.T) {
	h, api, home := parentalEnv(t, false, "")
	if w := post(h, "/api/rules/save", `{}`); w.Code == http.StatusForbidden || !api.saw("/api/rules/save") {
		t.Fatalf("沒鎖時要轉給核心（回 %d）", w.Code)
	}
	path := filepath.Join(home, "home.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, strings.Replace(string(data), "locked = false", "locked = true\nmanager = \"媽媽\"", 1))
	w := post(h, "/api/rules/save", `{}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("改成鎖上之後要馬上擋，是 %d：%s", w.Code, w.Body.String())
	}
	if e := decodeErr(t, w); e.Message != "這個家由媽媽管理，這裡不能改。" {
		t.Fatalf("訊息要跟著新的 manager：%+v", e)
	}
}

// 鎖上時看板登入的設定（改密碼、移掉信任的裝置、登出別的登入）回 403；看登入狀態照常。
func TestParentalLockRejectsLoginSettings(t *testing.T) {
	e := newEnv(t, "")
	appendHome(t, e.home, fmt.Sprintf(parentalTOML, true, ""))
	for _, name := range []string{"set_password", "untrust_device", "revoke_session"} {
		w := serve(e, req(http.MethodPost, authPrefix+name, `{"password":"brand-new-pw","id":"x"}`, ""))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s：鎖上要回 403，是 %d：%s", name, w.Code, w.Body.String())
		}
	}
	if w := serve(e, req(http.MethodPost, authPrefix+"status", "{}", "")); w.Code != http.StatusOK {
		t.Fatalf("看登入狀態照常：%d %s", w.Code, w.Body.String())
	}
}

// noticeAPI 是假的核心 API：notify.get 照 id 回那則通知的來源，其他回 200 {}；記下轉過去的 notify.answer。
type noticeAPI struct {
	recordingAPI
	sources map[string]string
}

func (n *noticeAPI) Handler() http.Handler {
	rec := n.recordingAPI.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/api/notify/get" {
			rec.ServeHTTP(w, req)
			return
		}
		var in struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(req.Body).Decode(&in)
		src, ok := n.sources[in.ID]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"not_found","message":"沒有"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(sdk.NotifyGetResponse{Notification: &sdk.Notification{ID: in.ID, Source: src}})
	})
}

// 家長鎖上時，看板不能回答權限申請與認領職位的通知（回答了就會改秘書能做什麼），回 403、不轉給核心；
// 其他通知（秘書的提問、Goal 確認、系統提醒）照常；沒鎖時都照常（DEV-182 第二輪 M-A）。
func TestParentalLockRejectsPolicyAndClaimAnswers(t *testing.T) {
	for _, locked := range []bool{true, false} {
		e := newEnv(t, "")
		appendHome(t, e.home, fmt.Sprintf(parentalTOML, locked, "manager = \"爸爸\"\n"))
		api := &noticeAPI{sources: map[string]string{"M-1": sdk.NotifySourcePolicy, "M-2": sdk.NotifySourcePackage, "M-3": "", "M-4": sdk.NotifySourceGoals, "M-5": "system.alert"}}
		b := New(Deps{Assets: e.as, Agents: e.agents, API: api, Clock: platform.NewFakeClock(time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC))})
		b.SetHome(e.home)
		h := viaLoopback(b.Handler())
		for id, blocked := range map[string]bool{"M-1": locked, "M-2": locked, "M-3": false, "M-4": false, "M-5": false, "M-404": locked} {
			w := post(h, "/api/notify/answer", `{"id":"`+id+`","text":"核准"}`)
			if blocked {
				if w.Code != http.StatusForbidden || decodeErr(t, w).Message != "這個家由爸爸管理，這裡不能改。" {
					t.Errorf("鎖上 %s：要 403，是 %d：%s", id, w.Code, w.Body.String())
				}
				continue
			}
			if w.Code == http.StatusForbidden {
				t.Errorf("locked=%v %s：要照常，卻回 403", locked, id)
			}
		}
		n := 0
		api.mu.Lock()
		for _, p := range api.paths {
			if p == "/api/notify/answer" {
				n++
			}
		}
		api.mu.Unlock()
		if want := map[bool]int{true: 3, false: 6}[locked]; n != want {
			t.Errorf("locked=%v：轉給核心的回答要 %d 個，是 %d", locked, want, n)
		}
	}
}

// 家長鎖上時不能從看板做整個家的備份（backup.create 在表上），也不能下載這台電腦上的備份（/home-backup/ 回 403）；
// 沒鎖照常下載（DEV-182 第三輪）。
func TestParentalLockRejectsHomeBackupCreateAndDownload(t *testing.T) {
	for _, locked := range []bool{true, false} {
		h, api, home := parentalEnv(t, locked, "爸爸")
		write(t, filepath.Join(platform.HomeBackupDir(home, "manual"), "home-20261116-103000.egbackup"), "archive")
		w := get(h, "/home-backup/manual/home-20261116-103000.egbackup")
		create := post(h, "/api/backup/create", `{}`)
		if locked {
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "這個家由爸爸管理") {
				t.Errorf("鎖上時下載要 403：%d %s", w.Code, w.Body.String())
			}
			if create.Code != http.StatusForbidden || api.saw("/api/backup/create") {
				t.Errorf("鎖上時做備份要 403、不轉給核心：%d", create.Code)
			}
			continue
		}
		if w.Code != http.StatusOK || w.Body.String() != "archive" {
			t.Errorf("沒鎖照常下載：%d %q", w.Code, w.Body.String())
		}
		if !api.saw("/api/backup/create") {
			t.Error("沒鎖照常做備份")
		}
	}
}

// 看板收到的 JSON 最上層（與看板會讀的 record）有重複的 key（含大小寫不同）一律 400、不轉給核心：Go 的 JSON 解碼器鍵名不分大小寫、
// 重複取最後一個，看板的檢查跟核心看到的會不一樣（DEV-182 第四輪）。所有家都這樣，沒鎖也一樣。更深的自由內容（紀錄的欄位、
// 資料、篩選條件）不查：大小寫不同的兩個鍵是使用者的資料，照常轉給核心（WEB-203）。
func TestBoardRejectsDuplicateJSONKeys(t *testing.T) {
	for _, locked := range []bool{true, false} {
		h, api, _ := parentalEnv(t, locked, "爸爸")
		for _, c := range []struct{ path, body string }{
			{"/api/session/command", `{"session":"kid","command":"model","Command":"clear","arg":"opus"}`},
			{"/api/session/command", `{"session":"kid","command":"clear","command":"model","arg":"opus"}`},
			{"/api/system/backup_sweep", `{"run":true,"Run":false}`},
			{"/api/web/get_phone", `{"Local":true,"local":true}`},
			{"/api/vault/put", `{"record":{"kind":"habits.checkin","Kind":"agent","id":"x"}}`},
		} {
			if w := post(h, c.path, c.body); w.Code != http.StatusBadRequest {
				t.Errorf("鎖=%v %s %s：要 400，是 %d %s", locked, c.path, c.body, w.Code, w.Body.String())
			}
		}
		if n := api.count(); n != 0 {
			t.Fatalf("重複 key 的請求不該轉給核心：%v", api.paths)
		}
		// 巢狀的自由內容照常轉。
		if w := post(h, "/api/notify/list", `{"filter":{"agent":"a","AGENT":"b"}}`); w.Code == http.StatusBadRequest {
			t.Errorf("鎖=%v 巢狀的鍵不查：%d %s", locked, w.Code, w.Body.String())
		}
	}
	for body, want := range map[string]bool{
		`{"a":1,"b":{"a":2},"c":[{"a":1},{"a":2}]}`: false,
		`{"a":1,"A":2}`:                             true,
		`{"k":1,"\u212a":2}`:                        true, // Kelvin 符號照 Go 的解碼器也算 k
		`{"x":{"k":1,"\u212a":2}}`:                  false,
		`{"record":{"fields":{"note":1,"Note":2}}}`: false,
		`{"record":{"id":"a","ID":"b"}}`:            true,
		`[{"a":1,"a":2}]`:                           false,
		`{"s":"a","ſ":1,"S":2}`:                     true,
		`not json`:                                  false,
	} {
		if got := duplicateJSONKeys([]byte(body)); got != want {
			t.Errorf("duplicateJSONKeys(%s) = %v，要 %v", body, got, want)
		}
	}
}
